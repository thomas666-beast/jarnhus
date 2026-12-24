package plan

import (
	"bytes"
	"strings"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

const yml = `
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
      ports: ["8000:8000"]
`

const ymlPkgs = yml + `    packages: [nginx]
    services: [nginx]
`

func parse(t *testing.T, y string) *spec.File {
	t.Helper()
	f, err := spec.Parse(strings.NewReader(y))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func webJail() *state.Jail {
	return &state.Jail{
		Name: "web", Release: "15.1-RELEASE",
		Network: state.Network{
			Mode: "vnet", Bridge: "bridge0", Interface: "vtnet0", IP: "10.10.0.10/24",
			Gateway: "10.10.0.1", NAT: true, Epair: "epair100",
			Ports: []state.PortFwd{{Host: 8000, Jail: 8000}},
		},
	}
}

func stateOf(js ...*state.Jail) *state.State {
	st := &state.State{Jails: map[string]*state.Jail{}}
	for _, j := range js {
		st.Jails[j.Name] = j
	}
	return st
}

func TestCreateWhenMissing(t *testing.T) {
	p, err := Diff(parse(t, yml), stateOf(), Options{})
	if err != nil || len(p.Actions) != 1 || p.Actions[0].Kind != KindCreate {
		t.Fatalf("want one create, got %+v %v", p, err)
	}
}

func TestCreateCarriesProvisioning(t *testing.T) {
	p, _ := Diff(parse(t, ymlPkgs), stateOf(), Options{})
	a := p.Actions[0]
	if len(a.Install) != 1 || a.Install[0] != "nginx" || len(a.Enable) != 1 || a.Enable[0] != "nginx" {
		t.Fatalf("create must carry packages and services, got %+v", a)
	}
}

func TestIdempotent(t *testing.T) {
	p, err := Diff(parse(t, yml), stateOf(webJail()), Options{Running: map[string]bool{"web": true}})
	if err != nil || !p.Empty() {
		t.Fatalf("matching state must give an empty plan, got %+v %v", p, err)
	}
}

func TestStartWhenStopped(t *testing.T) {
	p, _ := Diff(parse(t, yml), stateOf(webJail()), Options{Running: map[string]bool{"web": false}})
	if len(p.Actions) != 1 || p.Actions[0].Kind != KindStart {
		t.Fatalf("want one start, got %+v", p)
	}
	p, _ = Diff(parse(t, yml), stateOf(webJail()), Options{})
	if !p.Empty() {
		t.Fatalf("unknown running state must not plan starts, got %+v", p)
	}
}

func TestChangeBlocks(t *testing.T) {
	j := webJail()
	j.Network.IP = "10.10.0.11/24"
	j.Release = "15.0-RELEASE"
	p, _ := Diff(parse(t, yml), stateOf(j), Options{})
	if len(p.Blocking()) != 1 || len(p.Actions[0].Changes) != 2 {
		t.Fatalf("want one change with two fields, got %+v", p)
	}
}

func TestPortOrderIgnored(t *testing.T) {
	y := strings.Replace(yml, `["8000:8000"]`, `["9000:9000", "8000:8000"]`, 1)
	j := webJail()
	j.Network.Ports = []state.PortFwd{{Host: 8000, Jail: 8000}, {Host: 9000, Jail: 9000}}
	if p, _ := Diff(parse(t, y), stateOf(j), Options{}); !p.Empty() {
		t.Fatalf("port order must not matter, got %+v", p)
	}
}

func TestPruneAndUnmanaged(t *testing.T) {
	old := &state.Jail{Name: "old", Release: "15.1-RELEASE", Network: state.Network{Mode: "none"}}
	p, _ := Diff(parse(t, yml), stateOf(webJail(), old), Options{})
	if len(p.Unmanaged) != 1 || len(p.Actions) != 0 {
		t.Fatalf("without prune, extra jail is only reported: %+v", p)
	}
	p, _ = Diff(parse(t, yml), stateOf(webJail(), old), Options{Prune: true})
	if len(p.Actions) != 1 || p.Actions[0].Kind != KindDestroy || p.Actions[0].Jail != "old" {
		t.Fatalf("prune must destroy the extra jail: %+v", p)
	}
}

func TestProvisionPlanned(t *testing.T) {
	f := parse(t, ymlPkgs)
	p, _ := Diff(f, stateOf(webJail()), Options{Probes: map[string]Probe{}})
	if len(p.Actions) != 1 || p.Actions[0].Kind != KindProvision ||
		len(p.Actions[0].Install) != 1 || len(p.Actions[0].Enable) != 1 {
		t.Fatalf("want one provision action, got %+v", p)
	}
	done := map[string]Probe{"web": {Packages: map[string]bool{"nginx": true}, Services: map[string]bool{"nginx": true}}}
	if p, _ := Diff(f, stateOf(webJail()), Options{Probes: done}); !p.Empty() {
		t.Fatalf("provisioned jail must give an empty plan, got %+v", p)
	}
	if p, _ := Diff(f, stateOf(webJail()), Options{}); !p.Empty() {
		t.Fatalf("unknown probes must not plan provisioning, got %+v", p)
	}
}

func TestProvisionBeforeStart(t *testing.T) {
	f := parse(t, ymlPkgs)
	p, _ := Diff(f, stateOf(webJail()), Options{Probes: map[string]Probe{}, Running: map[string]bool{"web": false}})
	if len(p.Actions) != 2 || p.Actions[0].Kind != KindProvision || p.Actions[1].Kind != KindStart {
		t.Fatalf("want provision then start, got %+v", p)
	}
}

func TestRender(t *testing.T) {
	var b bytes.Buffer
	p, _ := Diff(parse(t, ymlPkgs), stateOf(), Options{})
	p.Render(&b)
	out := b.String()
	if !strings.Contains(out, "+ create web") || !strings.Contains(out, "provision: install nginx; enable nginx") ||
		!strings.Contains(out, "1 to create") {
		t.Fatalf("unexpected render:\n%s", out)
	}
}
