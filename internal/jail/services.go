package jail

import (
	"context"
	"fmt"
)

// EnableServices sets <service>_enable=YES in the jail's rc.conf and starts
// each service in the running jail unless it is already running. Use it after
// run steps, when the services' data and config are in place.
func (m *Manager) EnableServices(ctx context.Context, name string, services []string) error {
	root := m.Storage.Path(name)
	for _, svc := range services {
		if err := m.Exec.Do(ctx, m.op("sysrc-enable-"+svc+"-"+name, false,
			"sysrc", "-R", root, rcVar(svc)+"=YES")); err != nil {
			return err
		}
	}
	for _, svc := range services {
		res, err := m.Exec.Capture(ctx, m.op("service-status-"+svc+"-"+name, true,
			"jexec", name, "service", svc, "onestatus"))
		if err != nil {
			return err
		}
		if res.ExitCode == 0 {
			fmt.Fprintf(m.Out, "%s is already running in %s\n", svc, name)
			continue
		}
		if err := m.Exec.Do(ctx, m.op("service-start-"+svc+"-"+name, false,
			"jexec", name, "service", svc, "start")); err != nil {
			return err
		}
	}
	return nil
}

// RestartServices restarts each service in the jail. It does nothing when the
// jail is not running, because the services start with the jail.
func (m *Manager) RestartServices(ctx context.Context, name string, services []string) error {
	up, err := m.Running(ctx, name)
	if err != nil || !up {
		return err
	}
	for _, svc := range services {
		fmt.Fprintf(m.Out, "restarting %s in %s\n", svc, name)
		if err := m.Exec.Do(ctx, m.op("service-restart-"+svc+"-"+name, false,
			"jexec", name, "service", svc, "restart")); err != nil {
			return err
		}
	}
	return nil
}
