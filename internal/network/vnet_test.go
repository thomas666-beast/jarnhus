package network

import (
	"strings"
	"testing"
)

func vnetCfg() Config {
	return Config{Mode: Vnet, Bridge: "bridge0", IP: "10.10.0.10/24", Gateway: "10.10.0.1"}
}

func vprep(t *testing.T, cfg Config, used Used) (Plan, error) {
	t.Helper()
	be, err := ForMode(Vnet, Options{PFDir: "/var/db/jarnhus/pf"})
	if err != nil {
		t.Fatal(err)
	}
	return be.Prepare("a", cfg, used)
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestVnetBridgedOnly(t *testing.T) {
	p, err := vprep(t, vnetCfg(), emptyUsed())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.ConfLines, "|") != `vnet|vnet.interface = "epair100b"|allow.raw_sockets` {
		t.Fatalf("unexpected conf lines: %v", p.ConfLines)
	}
	for _, want := range []string{"/sbin/ifconfig epair100 create up", "/sbin/ifconfig bridge0 addm epair100a up"} {
		if !has(p.PreStart, want) {
			t.Errorf("prestart missing %q: %v", want, p.PreStart)
		}
	}
	if p.Start[0] != "/sbin/ifconfig epair100b inet 10.10.0.10/24 up" || p.Start[1] != "/sbin/route add default 10.10.0.1" {
		t.Fatalf("unexpected start: %v", p.Start)
	}
	if !has(p.PostStop, "/sbin/ifconfig epair100a destroy") {
		t.Fatalf("poststop must destroy the epair: %v", p.PostStop)
	}
	if p.NeedsPF || len(p.Files) != 0 || len(p.Warnings) != 1 || p.Epair != "epair100" {
		t.Fatalf("unexpected plan: %+v", p)
	}
}

func TestVnetNATAndPorts(t *testing.T) {
	cfg := vnetCfg()
	cfg.NAT = true
	cfg.Interface = "em0"
	cfg.Ports = []Port{{Host: 8000, Jail: 8000}}
	p, err := vprep(t, cfg, emptyUsed())
	if err != nil {
		t.Fatal(err)
	}
	if !p.NeedsPF || len(p.Files) != 1 || p.Files[0].Path != "/var/db/jarnhus/pf/a.conf" {
		t.Fatalf("unexpected pf files: %+v", p.Files)
	}
	for _, want := range []string{
		"nat pass on em0 inet from 10.10.0.10 to any -> (em0)",
		"rdr pass on em0 inet proto tcp from any to (em0) port 8000 -> 10.10.0.10 port 8000",
	} {
		if !strings.Contains(p.Files[0].Content, want) {
			t.Errorf("rules missing %q:\n%s", want, p.Files[0].Content)
		}
	}
	alias := "/sbin/ifconfig bridge0 | /usr/bin/grep -q 'inet 10.10.0.1 ' || /sbin/ifconfig bridge0 inet 10.10.0.1/24 alias"
	if !has(p.PreStart, alias) {
		t.Fatalf("bridge gateway alias missing: %v", p.PreStart)
	}
	if !has(p.PostStart, "/sbin/pfctl -a jarnhus/a -f /var/db/jarnhus/pf/a.conf") {
		t.Fatalf("anchor load missing: %v", p.PostStart)
	}
	if !strings.Contains(p.PostStop[0], "-F all") {
		t.Fatalf("anchor flush must come first in poststop: %v", p.PostStop)
	}
	var persisted bool
	for _, op := range p.Pre {
		if strings.Join(op.Argv, " ") == "sysrc gateway_enable=YES" {
			persisted = true
		}
	}
	if !persisted {
		t.Fatal("forwarding not persisted")
	}
}

func TestVnetEpairSkipsUsed(t *testing.T) {
	u := emptyUsed()
	u.Epairs = map[string]string{"epair100": "other"}
	p, _ := vprep(t, vnetCfg(), u)
	if p.Epair != "epair101" {
		t.Fatalf("got %s", p.Epair)
	}
}

func TestVnetRejects(t *testing.T) {
	mod := func(f func(*Config)) Config { c := vnetCfg(); f(&c); return c }
	u := emptyUsed()
	u.IPs = map[string]string{"10.10.0.50": "other"}
	u.HostPorts = map[int]string{9000: "other"}
	cases := map[string]Config{
		"no gateway":       mod(func(c *Config) { c.Gateway = "" }),
		"gateway outside":  mod(func(c *Config) { c.Gateway = "10.20.0.1" }),
		"gateway is ip":    mod(func(c *Config) { c.Gateway = "10.10.0.10" }),
		"bad bridge":       mod(func(c *Config) { c.Bridge = "br; x" }),
		"ip in use":        mod(func(c *Config) { c.IP = "10.10.0.50/24" }),
		"nat no interface": mod(func(c *Config) { c.NAT = true }),
		"port zero":        mod(func(c *Config) { c.Interface = "em0"; c.Ports = []Port{{0, 80}} }),
		"port too big":     mod(func(c *Config) { c.Interface = "em0"; c.Ports = []Port{{80, 70000}} }),
		"duplicate port":   mod(func(c *Config) { c.Interface = "em0"; c.Ports = []Port{{80, 80}, {80, 81}} }),
		"port in use":      mod(func(c *Config) { c.Interface = "em0"; c.Ports = []Port{{9000, 80}} }),
	}
	for name, cfg := range cases {
		if _, err := vprep(t, cfg, u); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestVnetTeardown(t *testing.T) {
	be, _ := ForMode(Vnet, Options{PFDir: "/var/db/jarnhus/pf"})
	ops, _ := be.Teardown("a", vnetCfg())
	if len(ops) != 0 {
		t.Fatal("plain bridged jail has nothing to tear down")
	}
	cfg := vnetCfg()
	cfg.NAT = true
	ops, _ = be.Teardown("a", cfg)
	if len(ops) != 2 || strings.Join(ops[1].Argv, " ") != "rm -f /var/db/jarnhus/pf/a.conf" {
		t.Fatalf("unexpected teardown: %+v", ops)
	}
}
