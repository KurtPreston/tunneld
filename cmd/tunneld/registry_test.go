package main

import "testing"

func TestRegistry(t *testing.T) {
	a := app{t.TempDir()}
	f := forward{Name: "docs", Host: "lab", Local: 8080, Remote: 80}
	g := forward{Name: "api", Host: "other", Local: 9090, Remote: 80}
	for _, item := range []forward{f, f, g} {
		if err := a.edit(item, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []forward{{Name: "../bad", Host: "lab", Local: 42, Remote: 80}, {Name: "bad", Host: "-V", Local: 42, Remote: 80}, {Name: "busy", Host: "other", Local: 8080, Remote: 80}, {Name: "zero", Host: "lab", Local: 42}} {
		if err := a.edit(bad, false); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if err := a.edit(f, true); err != nil {
		t.Fatal(err)
	}
	fs, err := a.read()
	if err != nil || len(fs) != 1 || fs[0] != g {
		t.Fatalf("%v: %v", fs, err)
	}
}
