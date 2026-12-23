package jail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"time"

	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/jailconf"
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
	Out      io.Writer
}

type Row struct {
	Name    string
	Release string
	Storage string
	Running bool
	Created time.Time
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

func (m *Manager) Create(ctx context.Context, name, rel string) error {
	if !release.ValidVersion(rel) {
		return fmt.Errorf("invalid release %q (expected e.g. 15.1-RELEASE)", rel)
	}
	if !m.Releases.Cached(rel) {
		return fmt.Errorf("release %s is not cached; run: jarnhus release fetch %s", rel, rel)
	}
	typ := m.Storage.Detect(ctx)
	spec := jailconf.Spec{Name: name, Path: m.Storage.Path(name)}
	content, err := jailconf.Render(spec)
	if err != nil {
		return err
	}
	if found, err := m.exists(name); err != nil {
		return err
	} else if found {
		return fmt.Errorf("jail %q already exists", name)
	}

	if !m.Exec.DryRun {
		dataset := ""
		if typ == storage.ZFS {
			dataset = m.Storage.DatasetFor(name)
		}
		err := m.State.Update(func(st *state.State) error {
			if _, ok := st.Jails[name]; ok {
				return fmt.Errorf("jail %q already exists", name)
			}
			st.Jails[name] = &state.Jail{
				Name: name, Release: rel, Dataset: dataset, Storage: string(typ),
				Network: state.Network{Mode: "none"}, Created: time.Now().UTC(),
			}
			return nil
		})
		if err != nil {
			return err
		}
	}

	if err := m.Storage.Create(ctx, name); err != nil {
		return err
	}
	if err := m.Storage.Populate(ctx, m.Releases.Dir(rel), name); err != nil {
		return err
	}
	if m.Exec.DryRun {
		fmt.Fprintf(m.Out, "[dry-run] write %s:\n%s", filepath.Join(m.ConfDir, name+".conf"), content)
		return nil
	}
	_, err = jailconf.Write(m.ConfDir, spec)
	return err
}

func (m *Manager) Start(ctx context.Context, name string) error {
	if _, err := m.Get(name); err != nil {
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
	err = m.Exec.Do(ctx, executor.Operation{
		ID: "jail-start-" + name, Kind: executor.KindServiceStart, Origin: "jail",
		Argv: []string{"service", "jail", "onestart", name},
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
		ID: "jail-stop-" + name, Kind: executor.KindServiceStart, Origin: "jail",
		Argv: []string{"service", "jail", "onestop", name},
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
	if m.Exec.DryRun {
		fmt.Fprintf(m.Out, "[dry-run] remove %s\n", filepath.Join(m.ConfDir, name+".conf"))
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
