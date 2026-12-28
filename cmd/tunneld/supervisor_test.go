package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSocketOwnership(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "tunneld-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	f := forward{Name: "api", Host: "lab", LocalSocket: filepath.Join(dir, "api.sock"), RemoteSocket: "/run/api.sock"}
	m := master{"lab", "ctl", map[forward]os.FileInfo{}}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	} else if checkListener(f.LocalSocket) == nil {
		t.Fatal("accepted shared socket directory")
	} else if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}

	// Model OpenSSH leaving its socket on disk after cancellation.
	bind := func() os.FileInfo {
		t.Helper()
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: f.LocalSocket, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		l.SetUnlinkOnClose(false)
		l.Close()
		info, err := os.Lstat(f.LocalSocket)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	m.active[f] = bind()
	if checkListener(f.LocalSocket) == nil {
		t.Fatal("accepted occupied path")
	}
	m.forget(f)
	if err := checkListener(f.LocalSocket); err != nil {
		t.Fatal(err)
	}

	// Another listener now owns the path; cleanup must leave it intact.
	m.active[f] = bind()
	if err := os.Rename(f.LocalSocket, f.LocalSocket+".old"); err != nil {
		t.Fatal(err)
	}
	replacement := bind()
	m.forget(f)
	if current, err := os.Lstat(f.LocalSocket); err != nil || !os.SameFile(current, replacement) {
		t.Fatalf("replacement socket lost: %v", err)
	}
}

func TestLiveChanges(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	script := `#!/bin/sh
echo "$@" >> "$LOG"
case "$*" in *:9001:*) exit 1;; esac
`
	t.Setenv("LOG", filepath.Join(dir, "calls"))
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	good := forward{Name: "ok", Host: "lab", Local: 9000, Remote: 80}
	socket := forward{Name: "board", Host: "lab", Local: 9002, RemoteSocket: "/run/example.sock"}
	bad := forward{Name: "busy", Host: "lab", Local: 9001, Remote: 80}
	m := master{"lab", "socket", map[forward]os.FileInfo{}}
	for range 2 {
		s, err := m.sync(t.Context(), []forward{bad, good, socket})
		if err != nil || s.Results["ok"] != "listening" || !strings.Contains(s.Results["busy"], "exit status") {
			t.Fatalf("%v %v", s, err)
		}
	}
	if _, err := m.sync(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(os.Getenv("LOG"))
	for _, op := range []string{"forward", "cancel"} {
		if strings.Count(string(calls), op+" -L 127.0.0.1:9002:/run/example.sock lab") != 1 {
			t.Fatalf("unexpected socket requests: %s", calls)
		}
	}
	if err != nil || strings.Count(string(calls), "forward -L 127.0.0.1:9000") != 1 || !strings.Contains(string(calls), "cancel -L") {
		t.Fatalf("%s %v", calls, err)
	}
}
