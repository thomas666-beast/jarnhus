package jail

import (
	"context"
	"strings"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

func (m *Manager) op(id string, readOnly bool, argv ...string) executor.Operation {
	return executor.Operation{
		ID: id, Kind: executor.KindCmdRun, Origin: "provision", ReadOnly: readOnly, Argv: argv,
	}
}

func rcVar(service string) string {
	return strings.ReplaceAll(service, "-", "_") + "_enable"
}

// Installed returns the package names installed in the jail's root, which
// works whether or not the jail is running. A failing query means pkg is not
// initialised there yet, so nothing is installed.
func (m *Manager) Installed(ctx context.Context, name string) (map[string]bool, error) {
	res, err := m.Exec.Capture(ctx, m.op("pkg-query-"+name, true,
		"pkg", "-N", "-c", m.Storage.Path(name), "query", "%n"))
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	if res.ExitCode != 0 {
		return out, nil
	}
	for _, p := range strings.Fields(res.Stdout) {
		out[p] = true
	}
	return out, nil
}

// ServiceEnabled reports whether <service>_enable=YES is already set in the jail.
func (m *Manager) ServiceEnabled(ctx context.Context, name, service string) (bool, error) {
	res, err := m.Exec.Capture(ctx, m.op("sysrc-check-"+service+"-"+name, true,
		"sysrc", "-R", m.Storage.Path(name), "-c", rcVar(service)+"=YES"))
	if err != nil {
		return false, err
	}
	return res.ExitCode == 0, nil
}

// Provision installs packages and enables services inside the jail root. If
// the jail is running, newly enabled services are also started.
func (m *Manager) Provision(ctx context.Context, name string, install, enable []string) error {
	root := m.Storage.Path(name)
	if len(install) > 0 {
		argv := append([]string{"env", "ASSUME_ALWAYS_YES=yes", "pkg", "-c", root, "install", "-y"}, install...)
		if err := m.Exec.Do(ctx, m.op("pkg-install-"+name, false, argv...)); err != nil {
			return err
		}
	}
	for _, svc := range enable {
		if err := m.Exec.Do(ctx, m.op("sysrc-enable-"+svc+"-"+name, false,
			"sysrc", "-R", root, rcVar(svc)+"=YES")); err != nil {
			return err
		}
	}
	if len(enable) == 0 {
		return nil
	}
	up, err := m.Running(ctx, name)
	if err != nil || !up {
		return err
	}
	for _, svc := range enable {
		if err := m.Exec.Do(ctx, m.op("service-start-"+svc+"-"+name, false,
			"jexec", name, "service", svc, "start")); err != nil {
			return err
		}
	}
	return nil
}
