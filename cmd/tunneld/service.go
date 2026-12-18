package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"
)

//go:embed agent.plist
var plist string

//go:embed tunneld.service
var unit string

type service struct {
	Label, Host, Binary, Config, Path, Log string
	file, domain                           string
}

func (a app) service(host string) (service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return service{}, err
	}
	binary, err := os.Executable()
	if err != nil {
		return service{}, err
	}
	s := service{Host: host, Binary: binary, Config: filepath.Dir(a.root), Path: os.Getenv("PATH")}
	if runtime.GOOS == "darwin" {
		s.Label = "tunneld-" + host
		s.domain = fmt.Sprintf("gui/%d", os.Getuid())
		s.file = filepath.Join(home, "Library", "LaunchAgents", s.Label+".plist")
		s.Log = filepath.Join(home, "Library", "Logs", s.Label+".log")
	} else {
		s.Label = "tunneld@" + host + ".service"
		s.file = filepath.Join(s.Config, "systemd", "user", s.Label)
	}
	return s, nil
}

func (s service) render() ([]byte, error) {
	source := unit
	escape := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace
	if runtime.GOOS == "darwin" {
		source = plist
		escape = html.EscapeString
	}
	if strings.ContainsAny(s.Binary+s.Config+s.Path+s.Log, "\r\n") {
		return nil, errors.New("newline in service path")
	}
	s.Binary = escape(s.Binary)
	s.Config = escape(s.Config)
	s.Path = escape(s.Path)
	s.Log = escape(s.Log)
	var buf bytes.Buffer
	err := template.Must(template.New("service").Parse(source)).Execute(&buf, s)
	return buf.Bytes(), err
}

func command(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (s service) active() bool {
	if runtime.GOOS == "darwin" {
		return command("launchctl", "print", s.domain+"/"+s.Label) == nil
	}
	return command("systemctl", "--user", "is-active", "--quiet", s.Label) == nil
}

func (s service) start() error {
	if runtime.GOOS == "darwin" {
		return command("launchctl", "bootstrap", s.domain, s.file)
	}
	return command("systemctl", "--user", "enable", "--now", s.Label)
}

func (s service) stop() error {
	if runtime.GOOS == "darwin" {
		if !s.active() {
			return nil
		}
		return command("launchctl", "bootout", s.domain+"/"+s.Label)
	}
	return command("systemctl", "--user", "disable", "--now", s.Label)
}

func (s service) restart() error {
	if runtime.GOOS == "darwin" {
		if !s.active() {
			return s.start()
		}
		return command("launchctl", "kickstart", "-k", s.domain+"/"+s.Label)
	}
	return command("systemctl", "--user", "restart", s.Label)
}

func (s service) logs() error {
	cmd := exec.Command("journalctl", "--user", "--no-pager", "-n", "80", "-u", s.Label)
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("tail", "-n", "80", s.Log)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (s service) link() string { return filepath.Join(s.Config, "tunneld", "bin", s.Label) }

func (s service) install() (result error) {
	if _, err := os.Stat(s.file); err == nil {
		if s.active() {
			return nil
		}
		return s.start()
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0700); err != nil {
		return err
	}
	if s.Log != "" {
		if err := os.MkdirAll(filepath.Dir(s.Log), 0700); err != nil {
			return err
		}
		// Login Items uses the executable name, not the launchd label.
		if err := os.MkdirAll(filepath.Dir(s.link()), 0700); err != nil {
			return err
		}
		if err := os.Symlink(s.Binary, s.link()); err != nil {
			return err
		}
		defer func() {
			if result != nil {
				result = errors.Join(result, os.Remove(s.link()))
			}
		}()
		s.Binary = s.link()
	}
	data, err := s.render()
	if err != nil {
		return err
	}
	if err := writeFile(s.file, data); err != nil {
		return err
	}
	if err := s.start(); err != nil {
		return errors.Join(err, s.stop(), os.Remove(s.file))
	}
	return nil
}

func (s service) uninstall() error {
	if _, err := os.Stat(s.file); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if err := s.stop(); err != nil {
		return err
	}
	if err := os.Remove(s.file); err != nil {
		return errors.Join(err, s.start())
	}
	if runtime.GOOS == "linux" {
		return command("systemctl", "--user", "daemon-reload")
	}
	return os.Remove(s.link())
}
