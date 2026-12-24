package plan

import (
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

func TestDiffParams(t *testing.T) {
	f := &spec.File{Version: 1, Jails: map[string]spec.Jail{"db": {
		Release: "15.1-RELEASE", Params: map[string]string{"allow.sysvipc": "1"},
	}}}

	p, err := Diff(f, &state.State{Jails: map[string]*state.Jail{}}, Options{})
	if err != nil || len(p.Actions) != 1 || len(p.Actions[0].Params) != 1 {
		t.Fatalf("a new jail must carry its params: %+v %v", p, err)
	}

	st := &state.State{Jails: map[string]*state.Jail{"db": {Name: "db", Release: "15.1-RELEASE"}}}
	o := Options{Running: map[string]bool{"db": true}, Probes: map[string]Probe{"db": {ParamsOK: false}}}
	p, err = Diff(f, st, o)
	if err != nil || len(p.Blocking()) != 1 {
		t.Fatalf("missing params must block: %+v %v", p, err)
	}

	o.Probes["db"] = Probe{ParamsOK: true}
	if p, _ = Diff(f, st, o); !p.Empty() {
		t.Fatalf("expected no changes, got %+v", p)
	}
}
