package network

import (
	"context"
	"strings"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

// HostProbe is the host firewall state that matters for pf-based NAT.
type HostProbe struct {
	IPFWEnabled       bool
	IPFWDefaultAccept bool
}

// IPFWConflictError means ipfw is active next to pf and may drop forwarded traffic.
type IPFWConflictError struct{}

func (*IPFWConflictError) Error() string {
	return "ipfw is enabled and its default policy is deny, which drops traffic forwarded by pf NAT.\n" +
		"Disable it now:      sysctl net.inet.ip.fw.enable=0\n" +
		"Disable it at boot:  sysrc firewall_enable=NO"
}

// CheckIPFW returns an error when ipfw would break NAT, or a warning when it is
// enabled but defaults to accept (its rules could still interfere).
func CheckIPFW(p HostProbe) (warning string, err error) {
	switch {
	case !p.IPFWEnabled:
		return "", nil
	case p.IPFWDefaultAccept:
		return "ipfw is enabled alongside pf; its rules may interfere with NAT. Prefer running pf alone.", nil
	default:
		return "", &IPFWConflictError{}
	}
}

func sysctlValue(ctx context.Context, x *executor.Executor, name string) (string, bool, error) {
	res, err := x.Capture(ctx, executor.Operation{
		ID: "preflight-" + name, Kind: executor.KindCmdRun, Origin: "network", ReadOnly: true,
		Argv: []string{"sysctl", "-n", name},
	})
	if err != nil {
		return "", false, err
	}
	if res.ExitCode != 0 { // unknown oid: ipfw is not loaded
		return "", false, nil
	}
	return strings.TrimSpace(res.Stdout), true, nil
}

func ProbeHost(ctx context.Context, x *executor.Executor) (HostProbe, error) {
	var p HostProbe
	v, ok, err := sysctlValue(ctx, x, "net.inet.ip.fw.enable")
	if err != nil {
		return p, err
	}
	p.IPFWEnabled = ok && v == "1"
	if !p.IPFWEnabled {
		return p, nil
	}
	v, ok, err = sysctlValue(ctx, x, "net.inet.ip.fw.default_to_accept")
	if err != nil {
		return p, err
	}
	p.IPFWDefaultAccept = ok && v == "1"
	return p, nil
}

// Preflight checks host conditions that would silently break pf-based NAT.
// It returns warnings, and a hard error if the host cannot work.
func Preflight(ctx context.Context, x *executor.Executor, needsPF bool) ([]string, error) {
	if !needsPF {
		return nil, nil
	}
	p, err := ProbeHost(ctx, x)
	if err != nil {
		return nil, err
	}
	w, err := CheckIPFW(p)
	if err != nil {
		return nil, err
	}
	if w != "" {
		return []string{w}, nil
	}
	return nil, nil
}
