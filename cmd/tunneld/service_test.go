package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstalledService(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := filepath.Join(home, "config & data")
	t.Setenv("XDG_CONFIG_HOME", config)
	name := "systemctl"
	if runtime.GOOS == "darwin" {
		name = "launchctl"
	}
	// Stub the service manager, never register a real user job from a test.
	if err := os.WriteFile(filepath.Join(home, name), []byte("#!/bin/sh\necho \"$*\" >> \"$HOME/actions\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home+":"+os.Getenv("PATH"))
	a := app{filepath.Join(config, "tunneld")}
	s, err := a.service("lab")
	if err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"add", "site", "--host", "lab", "--local", "8000"}); err != nil {
		t.Fatal(err)
	}
	socket := []string{"add", "api", "--host", "lab", "--local-socket", "/private/api.sock", "--remote-socket", "/run/api.sock"}
	for _, flag := range []string{"--local", "--remote", "--reverse"} {
		if err := run(append(socket, flag, "0")); err == nil {
			t.Errorf("accepted socket forward with %s", flag)
		}
	}
	if err := run(socket); err != nil {
		t.Fatal(err)
	} else if err := run([]string{"remove", "api"}); err != nil {
		t.Fatal(err)
	}
	board := []string{"add", "board", "--host", "lab", "--local", "8001", "--remote-socket", "/run/board.sock"}
	for _, flag := range []string{"--remote", "--reverse"} {
		if err := run(append(board, flag, "0")); err == nil {
			t.Errorf("accepted remote socket with %s", flag)
		}
	}
	if err := run(board); err != nil {
		t.Fatal(err)
	} else if err := run([]string{"remove", "board"}); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		if err := command("plutil", "-lint", s.file); err != nil {
			t.Fatal(err)
		}
		if dest, err := os.Readlink(s.link()); err != nil || dest != s.Binary {
			t.Fatalf("launcher %s: %v", dest, err)
		}
	} else if _, err := exec.LookPath("systemd-analyze"); err == nil {
		if err := command("systemd-analyze", "--user", "verify", s.file); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.restartActive(); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"remove", "site"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.file); !os.IsNotExist(err) {
		t.Fatalf("service survived removal: %v", err)
	}
	actions, err := os.ReadFile(filepath.Join(home, "actions"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"enable --now", "restart", "disable --now"}
	if runtime.GOOS == "darwin" {
		want = []string{"bootstrap", "kickstart", "bootout"}
	}
	for _, action := range want {
		if !strings.Contains(string(actions), action) {
			t.Fatalf("missing %s: %s", action, actions)
		}
	}
}
