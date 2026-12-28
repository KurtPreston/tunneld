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
	active       map[forward]os.FileInfo
}

func (m master) control(ctx context.Context, op string, f forward) error {
	// Only the master reads user SSH config. A control request must not
	// implicitly request other forwards declared there.
	args := []string{"-F", "/dev/null", "-S", m.socket, "-O", op}
	if f.LocalSocket != "" {
		args = append(args, "-L", f.LocalSocket+":"+f.RemoteSocket)
	} else if f.Reverse {
		args = append(args, "-R", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", f.Remote, f.Local))
	} else if f.RemoteSocket != "" {
		args = append(args, "-L", fmt.Sprintf("127.0.0.1:%d:%s", f.Local, f.RemoteSocket))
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

// Check at bind time so one unavailable directory doesn't block other forwards.
func checkListener(path string) error {
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return err
	} else if !dir.IsDir() || dir.Mode().Perm()&0077 != 0 || int(dir.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return errors.New("local socket requires a private directory owned by the current user")
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("local socket path already in use: %s", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (m master) listen(ctx context.Context, f forward) error {
	if f.LocalSocket != "" {
		if err := checkListener(f.LocalSocket); err != nil {
			return err
		}
	}
	if err := m.control(ctx, "forward", f); err != nil {
		return err
	} else if f.LocalSocket == "" {
		m.active[f] = nil
		return nil
	}
	info, err := os.Lstat(f.LocalSocket)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return errors.Join(fmt.Errorf("missing listener: %s", f.LocalSocket), err, m.control(ctx, "cancel", f))
	}
	m.active[f] = info
	return nil
}

// OpenSSH closes stream-local listeners but leaves their filesystem entries.
// Never remove a file or another listener that replaced ours.
func (m master) forget(f forward) {
	owned := m.active[f]
	delete(m.active, f)
	if owned == nil {
		return
	}
	current, err := os.Lstat(f.LocalSocket)
	if err == nil && current.Mode()&os.ModeSocket != 0 && os.SameFile(current, owned) {
		err = os.Remove(f.LocalSocket)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("cleaning up %s: %v", f.Name, err)
	}
}

type state struct {
	Connection string
	Results    map[string]string
}

func (m master) sync(ctx context.Context, fs []forward) (state, error) {
	s := state{"connected", map[string]string{}}
	for f, owned := range m.active {
		keep := slices.Contains(fs, f)
		if keep && owned != nil {
			current, err := os.Lstat(f.LocalSocket)
			keep = err == nil && current.Mode()&os.ModeSocket != 0 && os.SameFile(current, owned)
		}
		if !keep {
			if err := m.control(ctx, "cancel", f); err != nil {
				return s, err
			}
			m.forget(f)
		}
	}
	for _, f := range fs {
		if f.Host != m.host {
			continue
		}
		if _, active := m.active[f]; !active {
			if err := m.listen(ctx, f); err != nil {
				s.Results[f.Name] = err.Error()
				continue
			}
		}
		s.Results[f.Name] = "listening"
	}
	return s, nil
}

func (a app) statePath(host string) string { return filepath.Join(a.root, host+".status") }

func (a app) status() error {
	fs, readErr := a.read()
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
	return readErr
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
	m := master{host, filepath.Join(dir, "ctl"), map[forward]os.FileInfo{}}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", "-NT", "-S", m.socket,
		"-oControlMaster=yes", "-oControlPersist=no", "-oForkAfterAuthentication=no",
		"-oBatchMode=yes", "-oClearAllForwardings=yes",
		"-oStreamLocalBindMask=0177", "-oStreamLocalBindUnlink=no",
		"-oServerAliveInterval=15", "-oServerAliveCountMax=3", "-oConnectTimeout=15", host)
	cmd.Stderr = os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer func() {
		cancel()
		<-done
		for f := range m.active {
			m.forget(f)
		}
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	start := time.Now()
	previous := ""
	lastWarning := ""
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
			if err == nil {
				lastWarning = ""
			} else if err.Error() != lastWarning {
				log.Println(err)
				lastWarning = err.Error()
			}
			// A failed directory scan is not a request to cancel every listener.
			if fs == nil && err != nil {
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
