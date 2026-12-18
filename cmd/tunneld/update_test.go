package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSupCheck(t *testing.T) {
	for _, tc := range []struct {
		current string
		want    checkResult
	}{{"v0.9.9", 0}, {"v0.10.0", 1}, {"v0.11.0", 1}, {"dev", 2}} {
		if got := check(tc.current, "v0.10.0", false); got != tc.want {
			t.Errorf("%s: got %d", tc.current, got)
		}
	}
	if check("v1.0.0", "v0.1.0", true) != 0 {
		t.Fatal("explicit downgrade skipped")
	}
}

func TestReleaseReplacement(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "tunneld", Size: 3, Mode: 0755}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good/checksums.txt":
			fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(buf.Bytes()), archiveName())
		case "/bad/checksums.txt":
			fmt.Fprintln(w, "wrong")
		default:
			w.Write(buf.Bytes())
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "tunneld")
	if err := os.WriteFile(path, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ dir, want string }{{"/bad", "old"}, {"/good", "new"}} {
		err := installRelease(path, server.URL+test.dir)
		if (err != nil) != (test.dir == "/bad") {
			t.Fatalf("%s: %v", test.dir, err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != test.want {
			t.Fatalf("%s: %v %s", test.dir, err, data)
		}
	}
}
