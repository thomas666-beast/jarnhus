package network

import (
	// "errors"
	"strings"
	"testing"
)

func emptyUsed() Used {
	return Used{IPs: map[string]string{}, Loopbacks: map[string]string{}}
}

func shared(ip string) Config {
	return Config{Mode: Shared, Interface: "em0", IP: ip}
}

func prepare(t *testing.T, cfg Config, used Used) (Plan, error) {
	t.Helper()
	be, err := ForMode(cfg.Mode, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return be.Prepare("a", cfg, used)
}

func TestForMode(t *testing.T) {
	for _, m := range []Mode{Shared, Vnet} {
		if _, err := ForMode(m, Options{}); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if _, err := ForMode("bogus", Options{}); err == nil {
		t.Fatal("expected error for unknown mode")
	}
}

func TestSharedBasic(t *testing.T) {
	p, err := prepare(t, shared("10.0.0.10/24"), emptyUsed())
	if err != nil {
		t.Fatal(err)
	}
	if p.ConfLines[0] != `ip4.addr = "em0|10.0.0.10/24"` || p.ConfLines[1] != "ip6 = disable" {
		t.Fatalf("unexpected lines: %v", p.ConfLines)
	}
	if len(p.Pre) != 0 || p.Loopback != "" {
		t.Fatal("no host prep expected without loopback")
	}
}

func TestSharedLoopbackFirst(t *testing.T) {
	cfg := shared("10.0.0.10/24")
	cfg.LoopbackFirst = true
	p, err := prepare(t, cfg, emptyUsed())
	if err != nil {
		t.Fatal(err)
	}
	want := `ip4.addr = "lo1|127.0.1.1/32", "em0|10.0.0.10/24"`
	if p.ConfLines[0] != want || p.Loopback != "127.0.1.1" {
		t.Fatalf("got %v / %s", p.ConfLines, p.Loopback)
	}
	if len(p.Pre) != 2 || strings.Join(p.Pre[1].Argv, " ") != "sysrc cloned_interfaces+=lo1" {
		t.Fatalf("unexpected host ops: %+v", p.Pre)
	}
}

func TestLoopbackSkipsUsed(t *testing.T) {
	u := emptyUsed()
	u.Loopbacks["127.0.1.1"] = "other"
	cfg := shared("10.0.0.10/24")
	cfg.LoopbackFirst = true
	p, _ := prepare(t, cfg, u)
	if p.Loopback != "127.0.1.2" {
		t.Fatalf("got %s", p.Loopback)
	}
}

func TestSharedRejects(t *testing.T) {
	u := emptyUsed()
	u.IPs["10.0.0.10"] = "other"
	cases := map[string]Config{
		"ip in use":     shared("10.0.0.10/24"),
		"no cidr":       shared("10.0.0.11"),
		"ipv6":          shared("fd00::1/64"),
		"bad interface": {Mode: Shared, Interface: "em0; rm", IP: "10.0.0.12/24"},
		"nat":           {Mode: Shared, Interface: "em0", IP: "10.0.0.13/24", NAT: true},
		"ports":         {Mode: Shared, Interface: "em0", IP: "10.0.0.14/24", Ports: []Port{{80, 80}}},
		"bad gateway":   {Mode: Shared, Interface: "em0", IP: "10.0.0.15/24", Gateway: "nope"},
	}
	for name, cfg := range cases {
		if _, err := prepare(t, cfg, u); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestSharedGatewayWarns(t *testing.T) {
	cfg := shared("10.0.0.10/24")
	cfg.Gateway = "10.0.0.1"
	p, err := prepare(t, cfg, emptyUsed())
	if err != nil || len(p.Warnings) != 1 {
		t.Fatalf("expected one warning, got %v %v", p.Warnings, err)
	}
}

func TestHostIP(t *testing.T) {
	if HostIP("10.0.0.10/24") != "10.0.0.10" || HostIP("garbage") != "" {
		t.Fatal("HostIP mismatch")
	}
}
