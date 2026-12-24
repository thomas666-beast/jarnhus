package plan

import (
	"strings"
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

func TestDiffOrdersCreatesByDependency(t *testing.T) {
	const rel = "15.1-RELEASE"
	f := &spec.File{Version: 1, Jails: map[string]spec.Jail{
		"web": {Release: rel, DependsOn: []string{"app"}},
		"app": {Release: rel, DependsOn: []string{"db"}},
		"db":  {Release: rel},
	}}
	p, err := Diff(f, &state.State{Jails: map[string]*state.Jail{}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range p.Actions {
		got = append(got, a.Jail)
	}
	if strings.Join(got, ",") != "db,app,web" {
		t.Fatalf("got %v", got)
	}
}
