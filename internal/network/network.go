package network

import (
	"fmt"
	"net"

	"github.com/thomas666-beast/jarnhus/internal/executor"
)

type Mode string

const (
	Shared Mode = "shared"
	Vnet   Mode = "vnet"
)

type Port struct{ Host, Jail int }

type Config struct {
	Mode          Mode
	Bridge        string
	Interface     string
	IP            string
	Gateway       string
	NAT           bool
	LoopbackFirst bool
	Ports         []Port
}

// Used lists resources held by other jails, as resource -> jail name.
type Used struct {
	IPs       map[string]string
	Loopbacks map[string]string
	Epairs    map[string]string
	HostPorts map[int]string
}

type HostFile struct {
	Path    string
	Content string
}

type Plan struct {
	ConfLines []string             // jail.conf parameters, without trailing semicolons
	PreStart  []string             // exec.prestart (host)
	Start     []string             // exec.start before /etc/rc (inside jail)
	PostStart []string             // exec.poststart (host)
	PostStop  []string             // exec.poststop (host)
	Pre       []executor.Operation // host operations run once, at create
	Files     []HostFile
	Loopback  string
	Epair     string
	NeedsPF   bool
	Warnings  []string
}

type Options struct {
	PFDir string
}

type Backend interface {
	Prepare(jail string, cfg Config, used Used) (Plan, error)
	Teardown(jail string, cfg Config) ([]executor.Operation, error)
}

func ForMode(m Mode, o Options) (Backend, error) {
	switch m {
	case Shared:
		return sharedBackend{}, nil
	case Vnet:
		return vnetBackend{opts: o}, nil
	}
	return nil, fmt.Errorf("unknown network mode %q (use shared or vnet)", m)
}

func parseV4Net(cidr string) (net.IP, *net.IPNet, error) {
	ip, n, err := net.ParseCIDR(cidr)
	if err != nil || ip.To4() == nil {
		return nil, nil, fmt.Errorf("invalid IPv4 address %q (use CIDR form, e.g. 10.0.0.10/24)", cidr)
	}
	return ip, n, nil
}

func parseV4(cidr string) (string, error) {
	ip, _, err := parseV4Net(cidr)
	if err != nil {
		return "", err
	}
	return ip.String(), nil
}

// HostIP returns the bare address of a CIDR string, or "" if it is invalid.
func HostIP(cidr string) string {
	ip, err := parseV4(cidr)
	if err != nil {
		return ""
	}
	return ip
}
