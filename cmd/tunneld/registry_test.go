package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPartialRegistry(t *testing.T) {
	a := app{t.TempDir()}
	if err := os.Mkdir(a.dir(), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"broken":   `{`,
		"invalid":  `{"name":"invalid","host":"lab","local":8000}`,
		"mismatch": `{"name":"other","host":"lab","local":8000,"remote":80}`,
		"site":     `{"name":"site","host":"lab","local":8000,"remote":80}`,
		"taken":    `{"name":"taken","host":"other","local":8000,"remote":81}`,
		"web":      `{"name":"web","host":"other","local":8001,"remote":81}`,
	} {
		if err := os.WriteFile(filepath.Join(a.dir(), name+".json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fs, err := a.read()
	if len(fs) != 2 || fs[0].Name != "site" || fs[1].Name != "web" {
		t.Fatalf("valid registrations: %v", fs)
	}
	for _, name := range []string{"broken", "invalid", "mismatch", "taken"} {
		if err == nil || !strings.Contains(err.Error(), name+".json") {
			t.Errorf("missing diagnostic for %s: %v", name, err)
		}
	}
	if err := a.change(fs[0], true, func(string, bool) error {
		t.Fatal("managed service with incomplete registry")
		return nil
	}); err == nil {
		t.Fatal("removed registration with incomplete registry")
	}
}

func TestRegistryScanFailure(t *testing.T) {
	a := app{t.TempDir()}
	if err := os.WriteFile(a.dir(), nil, 0600); err != nil {
		t.Fatal(err)
	} else if fs, err := a.read(); err == nil || fs != nil {
		t.Fatalf("expected failed scan, got %v, %v", fs, err)
	}
	if err := os.Remove(a.dir()); err != nil {
		t.Fatal(err)
	} else if err := os.MkdirAll(filepath.Join(a.dir(), "bad.json"), 0700); err != nil {
		t.Fatal(err)
	} else if fs, err := a.read(); err == nil || fs == nil || len(fs) != 0 {
		t.Fatalf("expected completed scan with no valid entries, got %v, %v", fs, err)
	}
}

func TestReverseListenerScope(t *testing.T) {
	f := forward{Name: "docs", Host: "lab", Reverse: true, Remote: 8080, Local: 80}
	other := f
	other.Name = "api"
	if err := other.validate([]forward{f}); err == nil {
		t.Fatal("accepted duplicate remote listener")
	}
	other.Host = "second"
	if err := other.validate([]forward{f}); err != nil {
		t.Fatal(err)
	}
	other.Host = f.Host
	other.Reverse = false
	if err := other.validate([]forward{f}); err != nil {
		t.Fatal(err)
	}
}

func TestSocketRegistration(t *testing.T) {
	a := app{t.TempDir()}
	manage := func(string, bool) error { return nil }
	f := forward{Name: "api", Host: "lab", LocalSocket: "/private/app/api.sock", RemoteSocket: "/run/app/api.sock"}
	g := forward{Name: "logs", Host: "lab", LocalSocket: "/private/app/log.sock", RemoteSocket: "/run/app/log.sock"}
	for _, item := range []forward{f, f, g} {
		if err := a.change(item, false, manage); err != nil {
			t.Fatal(err)
		}
	}
	fs, err := a.read()
	if err != nil || len(fs) != 2 || fs[0] != f || fs[1] != g {
		t.Fatalf("round trip: %v, %v", fs, err)
	}

	// A local path is exclusive across hosts.
	g.Host, g.Name, g.LocalSocket = "other", "copy", f.LocalSocket
	if err := g.validate(fs); err == nil {
		t.Fatal("accepted duplicate local socket")
	}
	for _, path := range []string{"", "relative.sock", "/tmp/../run/api", "/tmp/a:b", "/tmp/bad\\path"} {
		g.RemoteSocket = path
		if err := g.validate(nil); err == nil {
			t.Errorf("accepted remote socket %q", path)
		}
	}
}

func TestRegistry(t *testing.T) {
	manage := func(string, bool) error { return nil }
	a := app{t.TempDir()}
	f := forward{Name: "docs", Host: "lab", Local: 8080, Remote: 80}
	g := forward{Name: "api", Host: "other", Local: 9090, Remote: 80}
	for _, item := range []forward{f, f, g} {
		if err := a.change(item, false, manage); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []forward{{Name: "../bad", Host: "lab", Local: 42, Remote: 80}, {Name: "bad", Host: "-V", Local: 42, Remote: 80}, {Name: "busy", Host: "other", Local: 8080, Remote: 80}, {Name: "zero", Host: "lab", Local: 42}} {
		if err := a.change(bad, false, manage); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if err := a.change(f, true, manage); err != nil {
		t.Fatal(err)
	}

	fs, err := a.read()
	if err != nil || len(fs) != 1 || fs[0] != g {
		t.Fatalf("%v: %v", fs, err)
	}
}

func TestServiceLifecycle(t *testing.T) {
	a := app{t.TempDir()}
	f := forward{Name: "docs", Host: "lab", Local: 8000, Remote: 80}
	g := forward{Name: "api", Host: "lab", Local: 8001, Remote: 81}
	fail := func(string, bool) error { return errors.New("service unavailable") }
	if err := a.change(f, false, fail); err == nil {
		t.Fatal("expected service failure")
	}
	if fs, err := a.read(); err != nil || len(fs) != 0 {
		t.Fatalf("failed registration survived: %v %v", fs, err)
	}
	stops := 0
	manage := func(host string, stop bool) error {
		if stop {
			stops++
		}
		return nil
	}
	for _, item := range []forward{f, g} {
		if err := a.change(item, false, manage); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.change(f, true, manage); err != nil || stops != 0 {
		t.Fatalf("premature stop: %v", err)
	}
	if err := a.change(g, true, fail); err == nil {
		t.Fatal("expected stop failure")
	}
	if err := a.change(g, true, manage); err != nil || stops != 1 {
		t.Fatalf("retry stop: %v", err)
	}
}
