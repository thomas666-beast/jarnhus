package plan

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/thomas666-beast/jarnhus/internal/network"
	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

type Kind string

const (
	KindCreate    Kind = "create"
	KindChange    Kind = "change"
	KindProvision Kind = "provision"
	KindStart     Kind = "start"
	KindDestroy   Kind = "destroy"
)

var kindRank = map[Kind]int{KindCreate: 0, KindChange: 1, KindProvision: 2, KindStart: 3, KindDestroy: 4}

type FieldChange struct{ Field, From, To string }

type Action struct {
	Kind    Kind
	Jail    string
	Release string          // create
	Config  *network.Config // create; nil means no networking
	Params  []string        // create: jail.conf parameter lines
	Changes []FieldChange   // change
	Install []string        // create, provision: packages to install
	Enable  []string        // create, provision: rc services to enable
	Files   []spec.Copy     // create, provision: files to copy into the jail
	Steps   []spec.Step     // create, provision: commands to run in the jail
	Restart []string        // provision: running services to restart after files changed
}

type Plan struct {
	Actions   []Action
	Unmanaged []string // in state but not in the spec, left untouched unless pruning
}

// Probe is what a jail already has. Missing keys mean "not present".
type Probe struct {
	Packages map[string]bool
	Services map[string]bool
	// Files maps a destination path to true when the jail's copy already
	// matches the source file and mode.
	Files map[string]bool
	// Steps maps a step name to true when it already ran with the same command.
	Steps map[string]bool
	// ParamsOK is true when the jail's jail.conf has every params line.
	ParamsOK bool
}

type Options struct {
	// Prune destroys jails that exist in state but not in the spec.
	Prune bool
	// Running maps jail name to its live state. Nil means unknown, so no
	// start actions are planned.
	Running map[string]bool
	// Probes maps jail name to what it already has installed and enabled.
	// Nil means unknown, so no provision actions are planned.
	Probes map[string]Probe
}

func missing(want []string, have map[string]bool) []string {
	var out []string
	for _, w := range want {
		if !have[w] {
			out = append(out, w)
		}
	}
	return out
}

func pendingFiles(want []spec.Copy, current map[string]bool) []spec.Copy {
	var out []spec.Copy
	for _, c := range want {
		if !current[c.Dest] {
			out = append(out, c)
		}
	}
	return out
}

func pendingSteps(want []spec.Step, done map[string]bool) []spec.Step {
	var out []spec.Step
	for _, s := range want {
		if !s.Once() || !done[s.Name] {
			out = append(out, s)
		}
	}
	return out
}

// restartTargets lists the services named by notify on changed files. Services
// that are being enabled now start on their own, so they are left out.
func restartTargets(files []spec.Copy, enable []string, running bool) []string {
	if !running {
		return nil
	}
	skip := map[string]bool{}
	for _, e := range enable {
		skip[e] = true
	}
	var out []string
	for _, c := range files {
		if c.Notify != "" && !skip[c.Notify] {
			skip[c.Notify] = true
			out = append(out, c.Notify)
		}
	}
	return out
}

func Diff(f *spec.File, st *state.State, o Options) (Plan, error) {
	var p Plan
	order, err := f.Order()
	if err != nil {
		return Plan{}, err
	}
	depRank := make(map[string]int, len(order))
	for i, n := range order {
		depRank[n] = i
	}
	for _, name := range f.Names() {
		j := f.Jails[name]
		cfg, err := j.Config()
		if err != nil {
			return Plan{}, fmt.Errorf("jail %q: %w", name, err)
		}
		cur, ok := st.Jails[name]
		if !ok {
			p.Actions = append(p.Actions, Action{
				Kind: KindCreate, Jail: name, Release: j.Release, Config: cfg, Params: j.ParamLines(),
				Install: j.Packages, Enable: j.AllServices(), Files: j.AllFiles(), Steps: j.Run,
			})
			continue
		}
		ch := changes(j.Release, cfg, cur)
		if lines := j.ParamLines(); len(lines) > 0 && o.Probes != nil && !o.Probes[name].ParamsOK {
			ch = append(ch, FieldChange{"params", "missing in jail.conf", strings.Join(lines, " ")})
		}
		if len(ch) > 0 {
			p.Actions = append(p.Actions, Action{Kind: KindChange, Jail: name, Changes: ch})
			continue
		}
		if o.Probes != nil {
			pr := o.Probes[name]
			install, enable := missing(j.Packages, pr.Packages), missing(j.AllServices(), pr.Services)
			files, steps := pendingFiles(j.AllFiles(), pr.Files), pendingSteps(j.Run, pr.Steps)
			if len(install)+len(enable)+len(files)+len(steps) > 0 {
				p.Actions = append(p.Actions, Action{
					Kind: KindProvision, Jail: name, Install: install, Enable: enable, Files: files, Steps: steps,
					Restart: restartTargets(files, enable, o.Running[name]),
				})
			}
		}
		if o.Running != nil && !o.Running[name] {
			p.Actions = append(p.Actions, Action{Kind: KindStart, Jail: name})
		}
	}
	for name := range st.Jails {
		if _, ok := f.Jails[name]; ok {
			continue
		}
		if o.Prune {
			p.Actions = append(p.Actions, Action{Kind: KindDestroy, Jail: name})
		} else {
			p.Unmanaged = append(p.Unmanaged, name)
		}
	}
	sort.Strings(p.Unmanaged)
	rankOf := func(jail string) int {
		if r, ok := depRank[jail]; ok {
			return r
		}
		return len(order)
	}
	sort.SliceStable(p.Actions, func(i, k int) bool {
		a, b := p.Actions[i], p.Actions[k]
		if kindRank[a.Kind] != kindRank[b.Kind] {
			return kindRank[a.Kind] < kindRank[b.Kind]
		}
		if ra, rb := rankOf(a.Jail), rankOf(b.Jail); ra != rb {
			return ra < rb
		}
		return a.Jail < b.Jail
	})
	return p, nil
}

func fmtPorts(pairs [][2]int) string {
	sort.Slice(pairs, func(i, k int) bool {
		if pairs[i][0] != pairs[k][0] {
			return pairs[i][0] < pairs[k][0]
		}
		return pairs[i][1] < pairs[k][1]
	})
	s := make([]string, len(pairs))
	for i, p := range pairs {
		s[i] = fmt.Sprintf("%d:%d", p[0], p[1])
	}
	return strings.Join(s, ",")
}

func changes(rel string, cfg *network.Config, cur *state.Jail) []FieldChange {
	var out []FieldChange
	add := func(field, from, to string) {
		if from != to {
			out = append(out, FieldChange{field, from, to})
		}
	}
	want, wantMode := network.Config{}, "none"
	if cfg != nil {
		want, wantMode = *cfg, string(cfg.Mode)
	}
	n := cur.Network
	haveMode := n.Mode
	if haveMode == "" {
		haveMode = "none"
	}
	var havePorts, wantPorts [][2]int
	for _, p := range n.Ports {
		havePorts = append(havePorts, [2]int{p.Host, p.Jail})
	}
	for _, p := range want.Ports {
		wantPorts = append(wantPorts, [2]int{p.Host, p.Jail})
	}
	add("release", cur.Release, rel)
	add("network.mode", haveMode, wantMode)
	add("network.bridge", n.Bridge, want.Bridge)
	add("network.interface", n.Interface, want.Interface)
	add("network.ip", n.IP, want.IP)
	add("network.gateway", n.Gateway, want.Gateway)
	add("network.nat", fmt.Sprint(n.NAT), fmt.Sprint(want.NAT))
	add("network.loopback_first", fmt.Sprint(n.LoopbackFirst), fmt.Sprint(want.LoopbackFirst))
	add("network.ports", fmtPorts(havePorts), fmtPorts(wantPorts))
	return out
}

// Blocking returns change actions, which cannot be applied in place yet.
func (p Plan) Blocking() []Action {
	var b []Action
	for _, a := range p.Actions {
		if a.Kind == KindChange {
			b = append(b, a)
		}
	}
	return b
}

func (p Plan) Empty() bool { return len(p.Actions) == 0 }

func describe(rel string, c *network.Config) string {
	if c == nil {
		return rel + ", no network"
	}
	s := fmt.Sprintf("%s, %s %s", rel, c.Mode, c.IP)
	if c.NAT {
		s += ", nat"
	}
	if len(c.Ports) > 0 {
		var pp [][2]int
		for _, x := range c.Ports {
			pp = append(pp, [2]int{x.Host, x.Jail})
		}
		s += ", ports " + fmtPorts(pp)
	}
	return s
}

func provisionNote(install, enable []string) string {
	var parts []string
	if len(install) > 0 {
		parts = append(parts, "install "+strings.Join(install, ", "))
	}
	if len(enable) > 0 {
		parts = append(parts, "enable "+strings.Join(enable, ", "))
	}
	return strings.Join(parts, "; ")
}

// workNote describes everything a create or provision action will do.
func workNote(a Action) string {
	parts := []string{}
	if n := provisionNote(a.Install, a.Enable); n != "" {
		parts = append(parts, n)
	}
	if len(a.Files) > 0 {
		dests := make([]string, len(a.Files))
		for i, c := range a.Files {
			dests[i] = c.Dest
		}
		parts = append(parts, "copy "+strings.Join(dests, ", "))
	}
	if len(a.Steps) > 0 {
		names := make([]string, len(a.Steps))
		for i, s := range a.Steps {
			names[i] = s.Name
		}
		parts = append(parts, "run "+strings.Join(names, ", "))
	}
	if len(a.Restart) > 0 {
		parts = append(parts, "restart "+strings.Join(a.Restart, ", "))
	}
	return strings.Join(parts, "; ")
}

func (p Plan) Render(w io.Writer) {
	count := map[Kind]int{}
	for _, a := range p.Actions {
		count[a.Kind]++
		switch a.Kind {
		case KindCreate:
			fmt.Fprintf(w, "+ create %s (%s), then start\n", a.Jail, describe(a.Release, a.Config))
			if len(a.Params) > 0 {
				fmt.Fprintf(w, "    params: %s\n", strings.Join(a.Params, " "))
			}
			if note := workNote(a); note != "" {
				fmt.Fprintf(w, "    provision: %s\n", note)
			}
		case KindProvision:
			fmt.Fprintf(w, "* provision %s: %s\n", a.Jail, workNote(a))
		case KindStart:
			fmt.Fprintf(w, "> start %s\n", a.Jail)
		case KindDestroy:
			fmt.Fprintf(w, "- destroy %s\n", a.Jail)
		case KindChange:
			fmt.Fprintf(w, "~ change %s (cannot be applied in place; destroy and recreate it)\n", a.Jail)
			for _, c := range a.Changes {
				fmt.Fprintf(w, "    %s: %q -> %q\n", c.Field, c.From, c.To)
			}
		}
	}
	if len(p.Unmanaged) > 0 {
		fmt.Fprintf(w, "Not in spec, left untouched: %s (use --prune to destroy)\n", strings.Join(p.Unmanaged, ", "))
	}
	if p.Empty() {
		fmt.Fprintln(w, "No changes. Jails match the spec.")
		return
	}
	fmt.Fprintf(w, "Plan: %d to create, %d to change, %d to provision, %d to start, %d to destroy.\n",
		count[KindCreate], count[KindChange], count[KindProvision], count[KindStart], count[KindDestroy])
}
