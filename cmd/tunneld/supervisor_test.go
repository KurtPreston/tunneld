package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	socket := forward{Name: "board", Host: "lab", Local: 9002, Socket: "/run/example.sock"}
	bad := forward{Name: "busy", Host: "lab", Local: 9001, Remote: 80}
	m := master{"lab", "socket", map[forward]bool{}}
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
