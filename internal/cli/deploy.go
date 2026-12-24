package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/jail"
	"github.com/thomas666-beast/jarnhus/internal/plan"
	"github.com/thomas666-beast/jarnhus/internal/spec"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

var deployOpts struct {
	file       string
	prune      bool
	noSnapshot bool
}

// streamOutput shows package installs and run steps live instead of after they finish.
func streamOutput(m *jail.Manager) {
	m.Exec.Runner = executor.StreamRunner{
		Next: m.Exec.Runner, Out: m.Out, Prefixes: []string{"pkg-", "run-"},
	}
}

func loadSpec(path string) (*spec.File, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	f, err := spec.Parse(fh)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	f.ResolveSources(filepath.Dir(path))
	if err := f.ExpandDirs(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

func checkSources(f *spec.File) error {
	for _, name := range f.Names() {
		for _, c := range f.Jails[name].Files {
			info, err := os.Stat(c.Src)
			if err != nil {
				return fmt.Errorf("jail %q: files: %w", name, err)
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("jail %q: files: %s is not a regular file", name, c.Src)
			}
		}
	}
	return nil
}

func buildPlan(ctx context.Context, m *jail.Manager, f *spec.File) (plan.Plan, error) {
	if err := checkSources(f); err != nil {
		return plan.Plan{}, err
	}
	var names []string
	if err := m.State.View(func(st *state.State) error {
		for n := range st.Jails {
			names = append(names, n)
		}
		return nil
	}); err != nil {
		return plan.Plan{}, err
	}
	running := make(map[string]bool, len(names))
	inState := make(map[string]bool, len(names))
	for _, n := range names {
		up, err := m.Running(ctx, n)
		if err != nil {
			return plan.Plan{}, err
		}
		running[n], inState[n] = up, true
	}
	probes := map[string]plan.Probe{}
	for name, j := range f.Jails {
		files, services := j.AllFiles(), j.AllServices()
		if !inState[name] || len(j.Packages)+len(services)+len(files)+len(j.Run)+len(j.Params) == 0 {
			continue
		}
		pr := plan.Probe{
			Packages: map[string]bool{}, Services: map[string]bool{},
			Files: map[string]bool{}, Steps: map[string]bool{},
		}
		if len(j.Params) > 0 {
			ok, err := m.ParamsCurrent(name, j.ParamLines())
			if err != nil {
				return plan.Plan{}, fmt.Errorf("jail %q: %w", name, err)
			}
			pr.ParamsOK = ok
		}
		if len(j.Packages) > 0 {
			installed, err := m.Installed(ctx, name)
			if err != nil {
				return plan.Plan{}, err
			}
			pr.Packages = installed
		}
		for _, s := range services {
			on, err := m.ServiceEnabled(ctx, name, s)
			if err != nil {
				return plan.Plan{}, err
			}
			pr.Services[s] = on
		}
		for _, c := range files {
			ok, err := m.FileCurrent(name, c)
			if err != nil {
				return plan.Plan{}, fmt.Errorf("jail %q: %w", name, err)
			}
			pr.Files[c.Dest] = ok
		}
		if len(j.Run) > 0 {
			cur, err := m.Get(name)
			if err != nil {
				return plan.Plan{}, err
			}
			for _, s := range j.Run {
				pr.Steps[s.Name] = cur.AppliedSteps[s.Key()] == s.Hash()
			}
		}
		probes[name] = pr
	}
	var p plan.Plan
	err := m.State.View(func(st *state.State) error {
		var err error
		p, err = plan.Diff(f, st, plan.Options{Prune: deployOpts.prune, Running: running, Probes: probes})
		return err
	})
	return p, err
}

func planForSpec(cmd *cobra.Command) (*jail.Manager, plan.Plan, error) {
	f, err := loadSpec(deployOpts.file)
	if err != nil {
		return nil, plan.Plan{}, err
	}
	m, err := newJailManager()
	if err != nil {
		return nil, plan.Plan{}, err
	}
	p, err := buildPlan(cmd.Context(), m, f)
	return m, p, err
}

var planCmd = &cobra.Command{
	Use: "plan", Args: cobra.NoArgs,
	Short: "Show what 'jarnhus up' would do for the spec file",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := preflight(); err != nil {
			return err
		}
		_, p, err := planForSpec(cmd)
		if err != nil {
			return err
		}
		p.Render(cmd.OutOrStdout())
		return nil
	},
}

var diffCmd = &cobra.Command{
	Use: "diff", Args: cobra.NoArgs,
	Short: "Show where existing jails differ from the spec file",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := preflight(); err != nil {
			return err
		}
		_, p, err := planForSpec(cmd)
		if err != nil {
			return err
		}
		d := plan.Plan{Actions: p.Blocking(), Unmanaged: p.Unmanaged}
		if len(d.Actions) == 0 && len(d.Unmanaged) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No drift. Existing jails match the spec.")
			return nil
		}
		d.Render(cmd.OutOrStdout())
		return nil
	},
}

func startAfterCreate(ctx context.Context, m *jail.Manager, name string, out io.Writer) error {
	if opts.dryRun {
		fmt.Fprintf(out, "[dry-run] start %s\n", name)
		return nil
	}
	return m.Start(ctx, name)
}

// snapshotBefore takes a pre-up snapshot of an existing jail. It returns the
// snapshot name, or "" when none was taken (skipped, or the jail is not on ZFS).
func snapshotBefore(ctx context.Context, m *jail.Manager, name string, out io.Writer) (string, error) {
	if deployOpts.noSnapshot {
		return "", nil
	}
	snap, err := m.Snapshot(ctx, name, "pre-up")
	switch {
	case errors.Is(err, jail.ErrNoSnapshots):
		fmt.Fprintf(out, "warning: %s is not on ZFS; changing it without a snapshot\n", name)
		return "", nil
	case err != nil:
		return "", fmt.Errorf("snapshot %s: %w", name, err)
	}
	fmt.Fprintf(out, "snapshot %s@%s\n", name, snap)
	return snap, nil
}

// provisionJail installs packages, copies files, then enables services, so a
// service's rc script exists before it is enabled. It does not need the jail
// to be running. When the action has run steps, services are left for
// finishJail so they start only after the steps have set up their data.
func provisionJail(ctx context.Context, m *jail.Manager, a plan.Action, out io.Writer) error {
	enable := a.Enable
	if len(a.Steps) > 0 {
		enable = nil
	}
	if len(a.Install) > 0 {
		fmt.Fprintf(out, "provisioning %s (package downloads can take a while)\n", a.Jail)
		if err := m.Provision(ctx, a.Jail, a.Install, nil); err != nil {
			return err
		}
	}
	if len(a.Files) > 0 {
		if err := m.CopyFiles(ctx, a.Jail, a.Files); err != nil {
			return err
		}
	}
	if len(enable) > 0 {
		fmt.Fprintf(out, "enabling services in %s: %v\n", a.Jail, enable)
		return m.Provision(ctx, a.Jail, nil, enable)
	}
	return nil
}

// finishJail runs the steps in the running jail, enables and starts the
// services that provisionJail held back, and restarts services whose files
// changed.
func finishJail(ctx context.Context, m *jail.Manager, a plan.Action, out io.Writer) error {
	if len(a.Steps) > 0 {
		if err := m.RunSteps(ctx, a.Jail, a.Steps); err != nil {
			return err
		}
		if len(a.Enable) > 0 {
			fmt.Fprintf(out, "enabling and starting services in %s: %v\n", a.Jail, a.Enable)
			if err := m.EnableServices(ctx, a.Jail, a.Enable); err != nil {
				return err
			}
		}
	}
	if len(a.Restart) > 0 {
		return m.RestartServices(ctx, a.Jail, a.Restart)
	}
	return nil
}

func applyPlan(ctx context.Context, m *jail.Manager, p plan.Plan, out io.Writer) error {
	for _, a := range p.Actions {
		switch a.Kind {
		case plan.KindCreate:
			fmt.Fprintf(out, "creating %s\n", a.Jail)
			if err := m.Create(ctx, a.Jail, a.Release, a.Config); err != nil {
				return fmt.Errorf("create %s: %w", a.Jail, err)
			}
			if err := m.SetParams(a.Jail, a.Params); err != nil {
				return fmt.Errorf("params %s: %w", a.Jail, err)
			}
			if err := provisionJail(ctx, m, a, out); err != nil {
				return fmt.Errorf("provision %s: %w", a.Jail, err)
			}
			if err := startAfterCreate(ctx, m, a.Jail, out); err != nil {
				return fmt.Errorf("start %s: %w", a.Jail, err)
			}
			if err := finishJail(ctx, m, a, out); err != nil {
				return fmt.Errorf("run %s: %w", a.Jail, err)
			}
		case plan.KindProvision:
			snap, err := snapshotBefore(ctx, m, a.Jail, out)
			if err != nil {
				return err
			}
			err = provisionJail(ctx, m, a, out)
			if err == nil && (len(a.Steps) > 0 || len(a.Restart) > 0) {
				if len(a.Steps) > 0 {
					err = startAfterCreate(ctx, m, a.Jail, out)
				}
				if err == nil {
					err = finishJail(ctx, m, a, out)
				}
			}
			if err != nil {
				if snap != "" {
					fmt.Fprintf(out, "provisioning failed; to undo it run:\n  sudo jarnhus stop %s\n  sudo jarnhus rollback %s %s\n",
						a.Jail, a.Jail, snap)
				}
				return fmt.Errorf("provision %s: %w", a.Jail, err)
			}
		case plan.KindStart:
			fmt.Fprintf(out, "starting %s\n", a.Jail)
			if err := m.Start(ctx, a.Jail); err != nil {
				return fmt.Errorf("start %s: %w", a.Jail, err)
			}
		case plan.KindDestroy:
			err := m.Destroy(ctx, a.Jail, func() bool {
				return askYes(fmt.Sprintf("destroy jail %s and ALL its data?", a.Jail))
			})
			if errors.Is(err, jail.ErrAborted) {
				fmt.Fprintf(out, "skipped destroy of %s\n", a.Jail)
				continue
			}
			if err != nil {
				return fmt.Errorf("destroy %s: %w", a.Jail, err)
			}
			fmt.Fprintf(out, "destroyed %s\n", a.Jail)
		default:
			return fmt.Errorf("action %q for %s cannot be applied", a.Kind, a.Jail)
		}
	}
	return nil
}

var upCmd = &cobra.Command{
	Use: "up", Args: cobra.NoArgs,
	Short: "Create, start and (with --prune) remove jails to match the spec file",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		m, p, err := planForSpec(cmd)
		if err != nil {
			return err
		}
		streamOutput(m)
		out := cmd.OutOrStdout()
		p.Render(out)
		if b := p.Blocking(); len(b) > 0 {
			return fmt.Errorf("%d jail(s) differ from the spec in ways that cannot be applied in place; nothing was changed. "+
				"Destroy and recreate them, or fix the spec", len(b))
		}
		if p.Empty() {
			return nil
		}
		if !opts.dryRun && !askYes("apply this plan?") {
			fmt.Fprintln(out, "aborted")
			return nil
		}
		if err := applyPlan(cmd.Context(), m, p, out); err != nil {
			return err
		}
		if !opts.dryRun {
			fmt.Fprintln(out, "done")
		}
		return nil
	},
}

func init() {
	for _, c := range []*cobra.Command{planCmd, diffCmd, upCmd} {
		c.Flags().StringVarP(&deployOpts.file, "file", "f", "jarnhus.yaml", "spec file")
	}
	planCmd.Flags().BoolVar(&deployOpts.prune, "prune", false, "plan to destroy jails that are not in the spec")
	upCmd.Flags().BoolVar(&deployOpts.prune, "prune", false, "destroy jails that are not in the spec")
	upCmd.Flags().BoolVar(&deployOpts.noSnapshot, "no-snapshot", false, "do not snapshot existing jails before changing them")
}
