package plan

import (
	"testing"

	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

func TestDiffRestartsNotifiedService(t *testing.T) {
	f := &spec.File{Version: 1, Jails: map[string]spec.Jail{"web": {
		Release:  "15.1-RELEASE",
		Services: []string{"nginx"},
		Files:    []spec.Copy{{Src: "/s/nginx.conf", Dest: "/usr/local/etc/nginx/nginx.conf", Notify: "nginx"}},
	}}}
	st := &state.State{Jails: map[string]*state.Jail{"web": {Name: "web", Release: "15.1-RELEASE"}}}
	o := Options{
		Running: map[string]bool{"web": true},
		Probes:  map[string]Probe{"web": {Services: map[string]bool{"nginx": true}, Files: map[string]bool{}}},
	}
	p, err := Diff(f, st, o)
	if err != nil || len(p.Actions) != 1 || len(p.Actions[0].Restart) != 1 || p.Actions[0].Restart[0] != "nginx" {
		t.Fatalf("got %+v %v", p, err)
	}

	o.Probes["web"] = Probe{Services: map[string]bool{}, Files: map[string]bool{}}
	if p, _ = Diff(f, st, o); len(p.Actions) != 1 || len(p.Actions[0].Restart) != 0 {
		t.Fatalf("a service that is being enabled must not be restarted: %+v", p)
	}
}
