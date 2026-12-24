package jail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/jailconf"
	"github.com/thomas666-beast/jarnhus/internal/network"
	"github.com/thomas666-beast/jarnhus/internal/release"
	"github.com/thomas666-beast/jarnhus/internal/state"
	"github.com/thomas666-beast/jarnhus/internal/storage"
)

var ErrAborted = errors.New("aborted")

type Manager struct {
	Exec     *executor.Executor
	Storage  *storage.Manager
	Releases *release.Manager
	State    *state.Store
	ConfDir  string
	PFDir    string
	Out      io.Writer
}

type Row struct {
	Name    string
	Release string
	Storage string
	Running bool
	Created time.Time
}

func (m *Manager) confPath(name string) string {
	return filepath.Join(m.ConfDir, name+".conf")
}

func (m *Manager) netOpts() network.Options {
	return network.Options{PFDir: m.PFDir}
}

func cfgFromState(n state.Network) network.Config {
	c := network.Config{
		Mode: network.Mode(n.Mode), Bridge: n.Bridge, Interface: n.Interface, IP: n.IP,
		Gateway: n.Gateway, NAT: n.NAT, LoopbackFirst: n.LoopbackFirst,
	}
	for _, p := range n.Ports {
		c.Ports = append(c.Ports, network.Port{Host: p.Host, Jail: p.Jail})
	}
	return c
}

func usedFrom(st *state.State) network.Used {
	u := network.Used{
		IPs: map[string]string{}, Loopbacks: map[string]string{},
		Epairs: map[string]string{}, HostPorts: map[int]string{},
	}
	for n, j := range st.Jails {
		if ip := network.HostIP(j.Network.IP); ip != "" {
			u.IPs[ip] = n
		}
		if j.Network.Loopback != "" {
			u.Loopbacks[j.Network.Loopback] = n
		}
		if j.Network.Epair != "" {
			u.Epairs[j.Network.Epair] = n
		}
		for _, p := range j.Network.Ports {
			u.HostPorts[p.Host] = n
		}
	}
	return u
}

func (m *Manager) Get(name string) (state.Jail, error) {
	var j state.Jail
	err := m.State.View(func(st *state.State) error {
		p, ok := st.Jails[name]
		if !ok {
			return fmt.Errorf("jail %q not found", name)
		}
		j = *p
		return nil
	})
	return j, err
}

func (m *Manager) exists(name string) (bool, error) {
	found := false
	err := m.State.View(func(st *state.State) error {
		_, found = st.Jails[name]
		return nil
	})
	return found, err
}

func (m *Manager) Running(ctx context.Context, name string) (bool, error) {
	res, err := m.Exec.Capture(ctx, executor.Operation{
		ID: "jls-" + name, Kind: executor.KindCmdRun, Origin: "jail", ReadOnly: true,
		Argv: []string{"jls", "-j", name, "jid"},
	})
	if err != nil {
		return false, err
	}
	return res.ExitCode == 0, nil
}

func (m *Manager) checkPF(ctx context.Context) []string {
	ro := func(id string, argv ...string) (executor.Result, error) {
		return m.Exec.Capture(ctx, executor.Operation{
			ID: id, Kind: executor.KindCmdRun, Origin: "network", ReadOnly: true, Argv: argv,
		})
	}
	var w []string
	if res, err := ro("pf-info", "pfctl", "-si"); err != nil || res.ExitCode != 0 || !strings.Contains(res.Stdout, "Enabled") {
		w = append(w, "pf is not enabled; run: sudo service pf enable && sudo service pf start")
	}
	if res, err := ro("pf-nat", "pfctl", "-sn"); err != nil || !strings.Contains(res.Stdout, "jarnhus") {
		w = append(w, `/etc/pf.conf has no jarnhus anchors; add nat-anchor "jarnhus/*" and rdr-anchor "jarnhus/*" before any filter rules, then run: sudo pfctl -f /etc/pf.conf`)
	}
	return w
}

func (m *Manager) Create(ctx context.Context, name, rel string, cfg *network.Config) error {
	if !release.ValidVersion(rel) {
		return fmt.Errorf("invalid release %q (expected e.g. 15.1-RELEASE)", rel)
	}
	if !m.Releases.Cached(rel) {
		return fmt.Errorf("release %s is not cached; run: jarnhus release fetch %s", rel, rel)
	}
	typ := m.Storage.Detect(ctx)
	spec := jailconf.Spec{Name: name, Path: m.Storage.Path(name)}
	if _, err := jailconf.Render(spec); err != nil {
		return err
	}

	var be network.Backend
	if cfg != nil {
		var err error
		if be, err = network.ForMode(cfg.Mode, m.netOpts()); err != nil {
			return err
		}
	}

	var plan network.Plan
	var hostWarns []string
	prepare := func(st *state.State) error {
		if _, ok := st.Jails[name]; ok {
			return fmt.Errorf("jail %q already exists", name)
		}
		if be == nil {
			return nil
		}
		p, err := be.Prepare(name, *cfg, usedFrom(st))
		plan = p
		if err != nil {
			return err
		}
		// A failure here aborts before the jail is recorded in state.
		hostWarns, err = network.Preflight(ctx, m.Exec, plan.NeedsPF)
		return err
	}

	if m.Exec.DryRun {
		if err := m.State.View(prepare); err != nil {
			return err
		}
	} else {
		dataset := ""
		if typ == storage.ZFS {
			dataset = m.Storage.DatasetFor(name)
		}
		err := m.State.Update(func(st *state.State) error {
			if err := prepare(st); err != nil {
				return err
			}
			j := &state.Jail{
				Name: name, Release: rel, Dataset: dataset, Storage: string(typ),
				Network: state.Network{Mode: "none"}, Created: time.Now().UTC(),
			}
			if cfg != nil {
				n := state.Network{
					Mode: string(cfg.Mode), Interface: cfg.Interface, Bridge: cfg.Bridge,
					IP: cfg.IP, Gateway: cfg.Gateway, NAT: cfg.NAT,
					LoopbackFirst: cfg.LoopbackFirst, Loopback: plan.Loopback, Epair: plan.Epair,
				}
				for _, p := range cfg.Ports {
					n.Ports = append(n.Ports, state.PortFwd{Host: p.Host, Jail: p.Jail})
				}
				j.Network = n
			}
			st.Jails[name] = j
			return nil
		})
		if err != nil {
			return err
		}
	}

	warnings := append([]string{}, plan.Warnings...)
	warnings = append(warnings, hostWarns...)
	if plan.NeedsPF {
		warnings = append(warnings, m.checkPF(ctx)...)
	}
	for _, w := range warnings {
		fmt.Fprintf(m.Out, "warning: %s\n", w)
	}
	for _, op := range plan.Pre {
		if err := m.Exec.Do(ctx, op); err != nil {
			return err
		}
	}
	for _, f := range plan.Files {
		if m.Exec.DryRun {
			fmt.Fprintf(m.Out, "[dry-run] write %s:\n%s", f.Path, f.Content)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f.Path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f.Path, []byte(f.Content), 0o644); err != nil {
			return err
		}
	}

	if err := m.Storage.Create(ctx, name); err != nil {
		return err
	}
	if err := m.Storage.Populate(ctx, m.Releases.Dir(rel), name); err != nil {
		return err
	}
	if cfg != nil {
		err := m.Exec.Do(ctx, executor.Operation{
			ID: "jail-resolv-" + name, Kind: executor.KindCmdRun, Origin: "jail",
			Argv: []string{"cp", "/etc/resolv.conf", m.Storage.Path(name) + "/etc/resolv.conf"},
		})
		if err != nil {
			return err
		}
	}

	spec.Net, spec.PreStart, spec.Start = plan.ConfLines, plan.PreStart, plan.Start
	spec.PostStart, spec.PostStop = plan.PostStart, plan.PostStop
	content, err := jailconf.Render(spec)
	if err != nil {
		return err
	}
	if m.Exec.DryRun {
		fmt.Fprintf(m.Out, "[dry-run] write %s:\n%s", m.confPath(name), content)
		return nil
	}
	_, err = jailconf.Write(m.ConfDir, spec)
	return err
}

func (m *Manager) Start(ctx context.Context, name string) error {
	j, err := m.Get(name)
	if err != nil {
		return err
	}
	up, err := m.Running(ctx, name)
	if err != nil {
		return err
	}
	if up {
		fmt.Fprintf(m.Out, "jail %s is already running\n", name)
		return nil
	}
	needsPF := j.Network.NAT || len(j.Network.Ports) > 0
	warns, err := network.Preflight(ctx, m.Exec, needsPF)
	if err != nil {
		return err
	}
	for _, w := range warns {
		fmt.Fprintf(m.Out, "warning: %s\n", w)
	}
	err = m.Exec.Do(ctx, executor.Operation{
		ID: "jail-start-" + name, Kind: executor.KindCmdRun, Origin: "jail",
		Argv: []string{"jail", "-f", m.confPath(name), "-c", name},
	})
	if err != nil || m.Exec.DryRun {
		return err
	}
	if up, err := m.Running(ctx, name); err != nil {
		return err
	} else if !up {
		return fmt.Errorf("jail %q is not running after start; inspect with: jls, and the log in /var/log/jarnhus", name)
	}
	return nil
}

func (m *Manager) Stop(ctx context.Context, name string) error {
	if _, err := m.Get(name); err != nil {
		return err
	}
	up, err := m.Running(ctx, name)
	if err != nil {
		return err
	}
	if !up {
		fmt.Fprintf(m.Out, "jail %s is not running\n", name)
		return nil
	}
	return m.Exec.Do(ctx, executor.Operation{
		ID: "jail-stop-" + name, Kind: executor.KindCmdRun, Origin: "jail",
		Argv: []string{"jail", "-f", m.confPath(name), "-r", name},
	})
}

func (m *Manager) Destroy(ctx context.Context, name string, confirm func() bool) error {
	j, err := m.Get(name)
	if err != nil {
		return err
	}
	if !confirm() {
		return ErrAborted
	}
	if err := m.Stop(ctx, name); err != nil {
		return err
	}
	m.Storage.Type = storage.Type(j.Storage)
	if m.Storage.Type == "" {
		m.Storage.Type = storage.Dir
	}
	if err := m.Storage.Destroy(ctx, name); err != nil {
		return err
	}
	if mode := network.Mode(j.Network.Mode); mode == network.Vnet || mode == network.Shared {
		if be, err := network.ForMode(mode, m.netOpts()); err == nil {
			ops, _ := be.Teardown(name, cfgFromState(j.Network))
			for _, op := range ops {
				if err := m.Exec.Do(ctx, op); err != nil {
					return err
				}
			}
		}
	}
	if m.Exec.DryRun {
		fmt.Fprintf(m.Out, "[dry-run] remove %s\n", m.confPath(name))
		return nil
	}
	if err := jailconf.Remove(m.ConfDir, name); err != nil {
		return err
	}
	return m.State.Update(func(st *state.State) error {
		delete(st.Jails, name)
		return nil
	})
}

// JexecArgv returns the jexec command for a running jail.
func (m *Manager) JexecArgv(ctx context.Context, name string, cmd []string) ([]string, error) {
	if _, err := m.Get(name); err != nil {
		return nil, err
	}
	up, err := m.Running(ctx, name)
	if err != nil {
		return nil, err
	}
	if !up {
		return nil, fmt.Errorf("jail %q is not running; start it with: jarnhus start %s", name, name)
	}
	return append([]string{"jexec", name}, cmd...), nil
}

func (m *Manager) Status(ctx context.Context, only string) ([]Row, error) {
	var jails []state.Jail
	err := m.State.View(func(st *state.State) error {
		for n, j := range st.Jails {
			if only == "" || only == n {
				jails = append(jails, *j)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if only != "" && len(jails) == 0 {
		return nil, fmt.Errorf("jail %q not found", only)
	}
	sort.Slice(jails, func(i, k int) bool { return jails[i].Name < jails[k].Name })
	rows := make([]Row, 0, len(jails))
	for _, j := range jails {
		up, err := m.Running(ctx, j.Name)
		if err != nil {
			return nil, err
		}
		rows = append(rows, Row{Name: j.Name, Release: j.Release, Storage: j.Storage, Running: up, Created: j.Created})
	}
	return rows, nil
}
