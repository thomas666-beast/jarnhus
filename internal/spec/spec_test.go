package spec

import (
	"strings"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/network"
)

const good = `
version: 1
jails:
  web:
    release: 15.1-RELEASE
    network:
      bridge: bridge0
      interface: vtnet0
      ip: 10.10.0.10/24
      gateway: 10.10.0.1
      nat: true
      ports: ["8000:8000", "8443"]
  db:
    release: 15.1-RELEASE
`

func TestParseGood(t *testing.T) {
	f, err := Parse(strings.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := f.Jails["web"].Config()
	if err != nil || cfg.Mode != network.Vnet || len(cfg.Ports) != 2 || cfg.Ports[1] != (network.Port{Host: 8443, Jail: 8443}) {
		t.Fatalf("bad config: %+v %v", cfg, err)
	}
	if cfg, _ := f.Jails["db"].Config(); cfg != nil {
		t.Fatalf("jail without network must have nil config, got %+v", cfg)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]string{
		"unknown field": strings.Replace(good, "nat: true", "nat: true\n      natt: 1", 1),
		"bad version":   strings.Replace(good, "version: 1", "version: 2", 1),
		"bad release":   strings.Replace(good, "15.1-RELEASE", "latest", 1),
		"bad ip":        strings.Replace(good, "10.10.0.10/24", "10.10.0.10", 1),
		"bad port":      strings.Replace(good, `"8443"`, `"99999"`, 1),
		"bad mode":      strings.Replace(good, "bridge: bridge0", "mode: bogus", 1),
		"empty":         "",
		"two documents": good + "\n---\nversion: 1\n",
	}
	for name, in := range cases {
		if _, err := Parse(strings.NewReader(in)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestConflicts(t *testing.T) {
	in := good + `  api:
    release: 15.1-RELEASE
    network:
      ip: 10.10.0.10/24
      ports: ["8000"]
`
	_, err := Parse(strings.NewReader(in))
	if err == nil || !strings.Contains(err.Error(), "ip 10.10.0.10") || !strings.Contains(err.Error(), "host port 8000") {
		t.Fatalf("want both conflicts reported, got %v", err)
	}
}
