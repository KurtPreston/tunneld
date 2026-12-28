package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

type forward struct {
	Name         string `json:"name"`
	Host         string `json:"host"`
	Local        int    `json:"local,omitempty"`
	Remote       int    `json:"remote,omitempty"`
	Reverse      bool   `json:"reverse,omitempty"`
	LocalSocket  string `json:"localSocket,omitempty"`
	RemoteSocket string `json:"remoteSocket,omitempty"`
}

func (f forward) String() string {
	if f.LocalSocket != "" {
		return fmt.Sprintf("%s\t%s\t%s -> %s", f.Name, f.Host, f.LocalSocket, f.RemoteSocket)
	} else if f.Reverse {
		return fmt.Sprintf("%s\t%s\t%d <- %d", f.Name, f.Host, f.Local, f.Remote)
	} else if f.RemoteSocket != "" {
		return fmt.Sprintf("%s\t%s\t%d -> %s", f.Name, f.Host, f.Local, f.RemoteSocket)
	}
	return fmt.Sprintf("%s\t%s\t%d -> %d", f.Name, f.Host, f.Local, f.Remote)
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func (f forward) validate(others []forward) error {
	if !identifier.MatchString(f.Name) || !identifier.MatchString(f.Host) {
		return fmt.Errorf("invalid name or host alias: %q, %q", f.Name, f.Host)
	} else if f.LocalSocket != "" {
		if f.Reverse || f.Local != 0 || f.Remote != 0 || !socketPath(f.LocalSocket) || !socketPath(f.RemoteSocket) {
			return fmt.Errorf("%s: expected two absolute Unix socket paths without ports or reverse", f.Name)
		}
	} else if f.Local < 1 || f.Local > 65535 {
		return fmt.Errorf("invalid local port: %s", f)
	} else if f.RemoteSocket != "" {
		if f.Reverse || f.Remote != 0 || !socketPath(f.RemoteSocket) {
			return fmt.Errorf("%s: expected an absolute remote socket path without remote port or reverse", f.Name)
		}
	} else if f.Remote < 1 || f.Remote > 65535 {
		return fmt.Errorf("invalid remote port: %s", f)
	}
	for _, other := range others {
		busy := !other.Reverse && !f.Reverse && f.Local == other.Local && f.LocalSocket == other.LocalSocket
		if f.Reverse && other.Reverse {
			busy = f.Host == other.Host && f.Remote == other.Remote
		}
		if strings.EqualFold(f.Name, other.Name) || busy {
			return fmt.Errorf("%s conflicts with %s", f, other)
		}
	}
	return nil
}

// OpenSSH parses colon-delimited fields with bracket and backslash escapes.
func socketPath(path string) bool {
	return filepath.IsAbs(path) && path != "/" && filepath.Clean(path) == path &&
		!strings.ContainsAny(path, ":[]\\\x00\r\n\t")
}

func (a app) dir() string { return filepath.Join(a.root, "forwards.d") }

// A nil slice with an error means the directory couldn't be scanned.
// Otherwise the slice contains all valid entries, even if some were rejected.
func (a app) read() ([]forward, error) {
	entries, err := os.ReadDir(a.dir())
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	fs := make([]forward, 0, len(entries))
	var rejected []error
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(a.dir(), entry.Name())
		f, err := readForward(path, fs)
		if err != nil {
			rejected = append(rejected, fmt.Errorf("skipping %s: %w", path, err))
			continue
		}
		fs = append(fs, f)
	}
	return fs, errors.Join(rejected...)
}

func readForward(path string, others []forward) (forward, error) {
	var f forward
	data, err := os.ReadFile(path)
	if err != nil {
		return f, err
	} else if err := json.Unmarshal(data, &f); err != nil {
		return f, err
	} else if f.Name+".json" != filepath.Base(path) {
		return f, errors.New("name mismatch")
	}
	return f, f.validate(others)
}

func writeFile(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".new-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	closeErr := file.Close()
	if err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func lock(path string, mode int) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|mode); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

func (a app) edit(f forward, remove bool) error {
	return a.change(f, remove, func(host string, stop bool) error {
		s, err := a.service(host)
		if err != nil {
			return err
		}
		if stop {
			return s.uninstall()
		}
		return s.install()
	})
}

func (a app) change(f forward, remove bool, manage func(string, bool) error) error {
	if err := os.MkdirAll(a.dir(), 0700); err != nil {
		return err
	}
	guard, err := lock(filepath.Join(a.root, "registry.lock"), 0)
	if err != nil {
		return err
	}
	defer guard.Close()
	fs, err := a.read()
	if err != nil {
		return err
	}
	path := filepath.Join(a.dir(), f.Name+".json")
	for _, old := range fs {
		if old.Name == f.Name {
			if remove {
				for _, other := range fs {
					if other.Host == old.Host && other != old {
						return os.Remove(path)
					}
				}
				if err := manage(old.Host, true); err != nil {
					return err
				}
				if err := os.Remove(path); err != nil {
					return errors.Join(err, manage(old.Host, false))
				}
				return nil
			} else if old == f {
				return manage(f.Host, false)
			}
			return fmt.Errorf("remove %s before changing it", old.Name)
		}
	}
	if remove {
		return fmt.Errorf("unknown forward %q", f.Name)
	} else if err := f.validate(fs); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(path, append(data, '\n')); err != nil {
		return err
	}
	if err := manage(f.Host, false); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
