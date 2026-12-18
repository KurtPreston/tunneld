package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

type master struct {
	host, socket string
	active       map[forward]bool
}

func (m master) control(ctx context.Context, op string, f forward) error {
	// Only the master reads user SSH config. A control request must not
	// implicitly request other forwards declared there.
	args := []string{"-F", "/dev/null", "-S", m.socket, "-O", op}
	if f.Reverse {
		args = append(args, "-R", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", f.Remote, f.Local))
	} else if f.Socket != "" {
		args = append(args, "-L", fmt.Sprintf("127.0.0.1:%d:%s", f.Local, f.Socket))
	} else {
		args = append(args, "-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", f.Local, f.Remote))
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ssh", append(args, m.host)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", op, err, strings.TrimSpace(string(out)))
	}
	return nil
}

type state struct {
	Connection string
	Results    map[string]string
}

func (m master) sync(ctx context.Context, fs []forward) (state, error) {
	s := state{"connected", map[string]string{}}
	for f := range m.active {
		if !slices.Contains(fs, f) {
			if err := m.control(ctx, "cancel", f); err != nil {
				return s, err
			}
			delete(m.active, f)
		}
	}
	for _, f := range fs {
		if f.Host != m.host {
			continue
		}
		if !m.active[f] {
			if err := m.control(ctx, "forward", f); err != nil {
				s.Results[f.Name] = err.Error()
				continue
			}
			m.active[f] = true
		}
		s.Results[f.Name] = "listening"
	}
	return s, nil
}

func (a app) statePath(host string) string { return filepath.Join(a.root, host+".status") }

func (a app) status() error {
	fs, err := a.read()
	if err != nil {
		return err
	}
	for _, f := range fs {
		path := a.statePath(f.Host)
		guard, err := lock(path+".lock", syscall.LOCK_NB)
		if err == nil {
			guard.Close()
			fmt.Println(f, "\tstopped")
			continue
		} else if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			fmt.Println(f, "\tstarting")
			continue
		} else if err != nil {
			return err
		}
		var s state
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		result := s.Results[f.Name]
		if result == "" {
			result = "pending"
		}
		fmt.Println(f, "\t", s.Connection, result)
	}
	return nil
}

func (a app) supervise(host string) error {
	guard, err := lock(a.statePath(host)+".lock", syscall.LOCK_NB)
	if err != nil {
		return err
	}
	defer guard.Close()
	defer os.Remove(a.statePath(host))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := a.connect(ctx, host)
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(started) > time.Minute {
			delay = time.Second
		}
		log.Printf("%s: %v; reconnecting in %s", host, err, delay)
		if err := writeFile(a.statePath(host), []byte(`{"Connection":"reconnecting"}`)); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		delay = min(30*time.Second, 2*delay)
	}
	return nil
}

func (a app) connect(parent context.Context, host string) error {
	// Keep the socket below macOS's Unix path limit even with a long home path.
	dir, err := os.MkdirTemp("/tmp", "tunneld-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	m := master{host, filepath.Join(dir, "ctl"), map[forward]bool{}}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", "-NT", "-S", m.socket, "-oControlMaster=yes", "-oControlPersist=no", "-oForkAfterAuthentication=no", "-oBatchMode=yes", "-oClearAllForwardings=yes", "-oServerAliveInterval=15", "-oServerAliveCountMax=3", "-oConnectTimeout=15", host)
	cmd.Stderr = os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer func() { cancel(); <-done }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	start := time.Now()
	previous := ""
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return fmt.Errorf("master exited: %s", cmd.ProcessState)
		case <-ticker.C:
			if _, err := os.Stat(m.socket); err != nil {
				if time.Since(start) > 45*time.Second {
					return fmt.Errorf("control socket: %w", err)
				}
				continue
			}
			fs, err := a.read()
			if err != nil {
				log.Println(err)
				continue
			}
			s, err := m.sync(ctx, fs)
			if err != nil {
				return err
			}
			data, err := json.Marshal(s)
			if err != nil {
				return err
			}
			if string(data) != previous {
				if err := writeFile(a.statePath(host), data); err != nil {
					return err
				}
				log.Printf("%s: %s", host, data)
				previous = string(data)
			}
		}
	}
}
