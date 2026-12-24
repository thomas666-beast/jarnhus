package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	f, err := Parse(strings.NewReader("state_dir: ~/s\nnetwork:\n  bridge: bridge0\n  nat: true\n"))
	if err != nil || f.StateDir != "~/s" || f.Network.Bridge != "bridge0" || f.Network.NAT == nil || !*f.Network.NAT {
		t.Fatalf("got %+v %v", f, err)
	}
	if _, err := Parse(strings.NewReader("bogus: 1\n")); err == nil {
		t.Fatal("unknown keys must be rejected")
	}
	if _, err := Parse(strings.NewReader("")); err != nil {
		t.Fatalf("empty file must be valid, got %v", err)
	}
}

func TestExpand(t *testing.T) {
	cases := map[string]string{"~/x": "/home/u/x", "~": "/home/u", "/abs": "/abs", "~other": "~other", "rel/p": "rel/p"}
	for in, want := range cases {
		if got := Expand(in, "/home/u"); got != want {
			t.Errorf("Expand(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoadExplicit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte("state_dir: /tmp/x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, got, err := Load(p)
	if err != nil || f.StateDir != "/tmp/x" || got != p {
		t.Fatalf("got %+v %q %v", f, got, err)
	}
	if _, _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("a missing explicit config must be an error")
	}
}

func TestCandidatesSystemFirst(t *testing.T) {
	c := Candidates("/home/u")
	if len(c) != 2 || c[0] != SystemPath || c[1] != "/home/u/.config/jarnhus/config.yaml" {
		t.Fatalf("got %v", c)
	}
	if _, err := Parse(strings.NewReader(Sample)); err != nil {
		t.Fatalf("the sample must parse, got %v", err)
	}
}
