package plan

import (
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

func TestDiffFilesAndSteps(t *testing.T) {
	f := &spec.File{Version: 1, Jails: map[string]spec.Jail{"web": {
		Release: "15.1-RELEASE",
		Files:   []spec.Copy{{Src: "/s/hello.sh", Dest: "/root/hello.sh", Mode: "0755"}},
		Run: []spec.Step{
			{Name: "hello", Command: []string{"/root/hello.sh"}},
			{Name: "tick", Command: []string{"date"}, When: spec.WhenAlways},
		},
	}}}
	st := &state.State{Jails: map[string]*state.Jail{"web": {Name: "web", Release: "15.1-RELEASE"}}}
	o := Options{
		Running: map[string]bool{"web": true},
		Probes:  map[string]Probe{"web": {Files: map[string]bool{}, Steps: map[string]bool{}}},
	}

	p, err := Diff(f, st, o)
	if err != nil || len(p.Actions) != 1 {
		t.Fatalf("got %+v %v", p, err)
	}
	if a := p.Actions[0]; a.Kind != KindProvision || len(a.Files) != 1 || len(a.Steps) != 2 {
		t.Fatalf("got %+v", a)
	}

	o.Probes["web"] = Probe{Files: map[string]bool{"/root/hello.sh": true}, Steps: map[string]bool{"hello": true}}
	p, err = Diff(f, st, o)
	if err != nil || len(p.Actions) != 1 {
		t.Fatalf("got %+v %v", p, err)
	}
	if a := p.Actions[0]; len(a.Files) != 0 || len(a.Steps) != 1 || a.Steps[0].Name != "tick" {
		t.Fatalf("only the always step should remain, got %+v", a)
	}

	o.Probes["web"] = Probe{Files: map[string]bool{"/root/hello.sh": true}, Steps: map[string]bool{"hello": true}}
	f.Jails["web"] = spec.Jail{Release: "15.1-RELEASE", Files: f.Jails["web"].Files, Run: f.Jails["web"].Run[:1]}
	if p, _ = Diff(f, st, o); !p.Empty() {
		t.Fatalf("expected no changes, got %+v", p)
	}
}
