package network

import (
	"fmt"
	"net"
	"regexp"
	"strings"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

var ifaceRe = regexp.MustCompile(`^[a-z]+[0-9]+(\.[0-9]+)?$`)

type sharedBackend struct{}

func allocLoopback(used Used) (string, error) {
	for n := 1; n <= 254; n++ {
		addr := fmt.Sprintf("127.0.1.%d", n)
		if _, taken := used.Loopbacks[addr]; !taken {
			return addr, nil
		}
	}
	return "", fmt.Errorf("no free loopback address left in 127.0.1.0/24")
}

func loopbackOps() []executor.Operation {
	op := func(id string, argv ...string) executor.Operation {
		return executor.Operation{ID: id, Kind: executor.KindCmdRun, Origin: "network", Argv: argv}
	}
	return []executor.Operation{
		op("net-lo1-create", "sh", "-c",
			"ifconfig lo1 >/dev/null 2>&1 || ifconfig lo1 create && ifconfig lo1 up"),
		op("net-lo1-persist", "sysrc", "cloned_interfaces+=lo1"),
	}
}

func (sharedBackend) Prepare(jail string, cfg Config, used Used) (Plan, error) {
	var p Plan
	if !ifaceRe.MatchString(cfg.Interface) {
		return p, fmt.Errorf("shared mode needs a valid --interface (e.g. em0), got %q", cfg.Interface)
	}
	ip, err := parseV4(cfg.IP)
	if err != nil {
		return p, err
	}
	if owner, ok := used.IPs[ip]; ok && owner != jail {
		return p, fmt.Errorf("IP %s is already used by jail %q", ip, owner)
	}
	if cfg.NAT || len(cfg.Ports) > 0 {
		return p, fmt.Errorf("nat and ports are only for vnet mode; a shared jail has its own LAN address")
	}
	if cfg.Gateway != "" {
		if g := net.ParseIP(cfg.Gateway); g == nil || g.To4() == nil {
			return p, fmt.Errorf("invalid gateway %q", cfg.Gateway)
		}
		p.Warnings = append(p.Warnings, "gateway is ignored in shared mode: the jail uses the host's routing table")
	}

	var addrs []string
	if cfg.LoopbackFirst {
		lo, err := allocLoopback(used)
		if err != nil {
			return p, err
		}
		p.Loopback = lo
		p.Pre = loopbackOps()
		addrs = append(addrs, fmt.Sprintf("%q", "lo1|"+lo+"/32"))
	}
	addrs = append(addrs, fmt.Sprintf("%q", cfg.Interface+"|"+cfg.IP))
	p.ConfLines = []string{"ip4.addr = " + strings.Join(addrs, ", "), "ip6 = disable"}
	return p, nil
}

// The jail removes its own aliases on stop, and lo1 may be shared, so there is nothing to undo.
func (sharedBackend) Teardown(string, Config) ([]executor.Operation, error) {
	return nil, nil
}
