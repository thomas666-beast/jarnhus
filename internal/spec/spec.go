package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/thomas666-beast/jarnhus/internal/network"
	"github.com/thomas666-beast/jarnhus/internal/release"
)

const (
	WhenOnce   = "once"
	WhenAlways = "always"
)

type File struct {
	Version int             `yaml:"version"`
	Jails   map[string]Jail `yaml:"jails"`
}

type Jail struct {
	Release   string            `yaml:"release"`
	DependsOn []string          `yaml:"depends_on"`
	Network   *Network          `yaml:"network"`
	Packages  []string          `yaml:"packages"`
	Services  []string          `yaml:"services"`
	Files     []Copy            `yaml:"files"`
	Run       []Step            `yaml:"run"`
	Params    map[string]string `yaml:"params"`
	Process   *Process          `yaml:"process"`
}

// Copy puts a host file into the jail.
type Copy struct {
	Src     string `yaml:"src"`
	Dest    string `yaml:"dest"`
	Mode    string `yaml:"mode"`
	Notify  string `yaml:"notify"`
	Content string `yaml:"-"`
}

// Step is a command run inside the jail with jexec.
type Step struct {
	Name    string   `yaml:"name"`
	Command []string `yaml:"command"`
	When    string   `yaml:"when"`
}

type Network struct {
	Mode          string   `yaml:"mode"`
	Bridge        string   `yaml:"bridge"`
	Interface     string   `yaml:"interface"`
	IP            string   `yaml:"ip"`
	Gateway       string   `yaml:"gateway"`
	NAT           bool     `yaml:"nat"`
	LoopbackFirst bool     `yaml:"loopback_first"`
	Ports         []string `yaml:"ports"`
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	pkgRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	svcRe  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	modeRe = regexp.MustCompile(`^0?[0-7]{3}$`)
)

// FileMode returns the permission bits for the copy; the default is 0644.
func (c Copy) FileMode() (os.FileMode, error) {
	if c.Mode == "" {
		return 0o644, nil
	}
	if !modeRe.MatchString(c.Mode) {
		return 0, fmt.Errorf("invalid mode %q for %s (use e.g. 0644)", c.Mode, c.Dest)
	}
	v, err := strconv.ParseUint(c.Mode, 8, 32)
	if err != nil {
		return 0, err
	}
	return os.FileMode(v), nil
}

// Once reports whether the step runs only until it has succeeded once.
func (s Step) Once() bool { return s.When != WhenAlways }

// Key is the name under which the step is recorded in state.
func (s Step) Key() string { return "run:" + s.Name }

// Hash identifies the step's command; a different command runs again.
func (s Step) Hash() string {
	sum := sha256.Sum256([]byte(strings.Join(s.Command, "\x00")))
	return hex.EncodeToString(sum[:])
}

// Parse reads one YAML document, rejects unknown keys, and validates it.
func Parse(r io.Reader) (*File, error) {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("spec is empty")
		}
		return nil, fmt.Errorf("parse spec: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("spec must contain exactly one YAML document")
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

// ResolveSources makes relative files[].src paths absolute, relative to dir
// (the directory of the spec file).
func (f *File) ResolveSources(dir string) {
	for name, j := range f.Jails {
		for i := range j.Files {
			if !filepath.IsAbs(j.Files[i].Src) {
				j.Files[i].Src = filepath.Join(dir, j.Files[i].Src)
			}
		}
		f.Jails[name] = j
	}
}

// Names returns jail names in stable order.
func (f *File) Names() []string {
	names := make([]string, 0, len(f.Jails))
	for n := range f.Jails {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Order returns jail names so that every jail comes after the jails it
// depends on. Ties are broken alphabetically, so a spec without depends_on
// keeps the plain alphabetical order. Unknown and self dependencies are
// ignored here; Validate reports them.
func (f *File) Order() ([]string, error) {
	indeg := map[string]int{}
	dependents := map[string][]string{}
	for _, n := range f.Names() {
		indeg[n] += 0
		for _, d := range f.Jails[n].DependsOn {
			if _, ok := f.Jails[d]; !ok || d == n {
				continue
			}
			indeg[n]++
			dependents[d] = append(dependents[d], n)
		}
	}
	var ready, out []string
	for _, n := range f.Names() {
		if indeg[n] == 0 {
			ready = append(ready, n)
		}
	}
	for len(ready) > 0 {
		sort.Strings(ready)
		n := ready[0]
		ready = ready[1:]
		out = append(out, n)
		for _, m := range dependents[n] {
			indeg[m]--
			if indeg[m] == 0 {
				ready = append(ready, m)
			}
		}
	}
	if len(out) != len(f.Jails) {
		done := map[string]bool{}
		for _, n := range out {
			done[n] = true
		}
		var stuck []string
		for _, n := range f.Names() {
			if !done[n] {
				stuck = append(stuck, n)
			}
		}
		return nil, fmt.Errorf("depends_on forms a cycle among: %s", strings.Join(stuck, ", "))
	}
	return out, nil
}

func parsePort(s string) (network.Port, error) {
	h, j, found := strings.Cut(strings.TrimSpace(s), ":")
	if !found {
		j = h
	}
	hp, err1 := strconv.Atoi(h)
	jp, err2 := strconv.Atoi(j)
	if err1 != nil || err2 != nil || hp < 1 || hp > 65535 || jp < 1 || jp > 65535 {
		return network.Port{}, fmt.Errorf("invalid port %q (use HOST:JAIL, e.g. 8000:8000)", s)
	}
	return network.Port{Host: hp, Jail: jp}, nil
}

// Config converts the jail's network section; nil means no networking.
func (j Jail) Config() (*network.Config, error) {
	n := j.Network
	if n == nil {
		return nil, nil
	}
	mode := network.Mode(n.Mode)
	if mode == "" {
		mode = network.Vnet
	}
	if mode != network.Vnet && mode != network.Shared {
		return nil, fmt.Errorf("network.mode %q is invalid (use shared or vnet)", n.Mode)
	}
	if network.HostIP(n.IP) == "" {
		return nil, fmt.Errorf("network.ip %q is invalid (use CIDR form, e.g. 10.10.0.10/24)", n.IP)
	}
	bridge := n.Bridge
	if bridge == "" && mode == network.Vnet {
		bridge = "bridge0"
	}
	cfg := &network.Config{
		Mode: mode, Bridge: bridge, Interface: n.Interface, IP: n.IP,
		Gateway: n.Gateway, NAT: n.NAT, LoopbackFirst: n.LoopbackFirst,
	}
	for _, s := range n.Ports {
		p, err := parsePort(s)
		if err != nil {
			return nil, err
		}
		cfg.Ports = append(cfg.Ports, p)
	}
	return cfg, nil
}

func checkList(add func(string, ...any), jail, kind string, items []string, re *regexp.Regexp) {
	seen := map[string]bool{}
	for _, it := range items {
		if !re.MatchString(it) {
			add("jail %q: invalid %s name %q", jail, kind, it)
		}
		if seen[it] {
			add("jail %q: %s %q is listed twice", jail, kind, it)
		}
		seen[it] = true
	}
}

func checkFiles(add func(string, ...any), jail string, files []Copy) {
	seen := map[string]bool{}
	for _, c := range files {
		if c.Src == "" {
			add("jail %q: files: src is required", jail)
		}
		if !path.IsAbs(c.Dest) || path.Clean(c.Dest) != c.Dest || c.Dest == "/" {
			add("jail %q: files: dest %q must be a clean absolute path inside the jail", jail, c.Dest)
		}
		if _, err := c.FileMode(); err != nil {
			add("jail %q: files: %v", jail, err)
		}
		if seen[c.Dest] {
			add("jail %q: files: dest %q is listed twice", jail, c.Dest)
		}
		seen[c.Dest] = true
	}
}

func checkSteps(add func(string, ...any), jail string, steps []Step) {
	seen := map[string]bool{}
	for _, s := range steps {
		if !svcRe.MatchString(s.Name) {
			add("jail %q: run: invalid step name %q", jail, s.Name)
		}
		if seen[s.Name] {
			add("jail %q: run: step %q is listed twice", jail, s.Name)
		}
		seen[s.Name] = true
		if len(s.Command) == 0 || s.Command[0] == "" {
			add("jail %q: run %q: command is required", jail, s.Name)
		}
		if s.When != "" && s.When != WhenOnce && s.When != WhenAlways {
			add("jail %q: run %q: when must be once or always, got %q", jail, s.Name, s.When)
		}
	}
}

func (f *File) checkDepends(add func(string, ...any)) {
	for _, name := range f.Names() {
		seen := map[string]bool{}
		for _, d := range f.Jails[name].DependsOn {
			switch {
			case d == name:
				add("jail %q: depends_on cannot list itself", name)
			case seen[d]:
				add("jail %q: depends_on %q is listed twice", name, d)
			}
			if _, ok := f.Jails[d]; !ok {
				add("jail %q: depends_on %q is not a jail in this spec", name, d)
			}
			seen[d] = true
		}
	}
}

// Validate checks syntax and cross-jail conflicts, and reports every problem.
// Host-dependent checks (bridge exists, address in use) stay in network.Prepare.
func (f *File) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if f.Version != 1 {
		add("version: must be 1, got %d", f.Version)
	}
	if len(f.Jails) == 0 {
		add("jails: at least one jail is required")
	}
	ips := map[string]string{}
	hostPorts := map[int]string{}
	for _, name := range f.Names() {
		j := f.Jails[name]
		if !nameRe.MatchString(name) {
			add("jail %q: name may contain only letters, digits, '_' and '-'", name)
		}
		if !release.ValidVersion(j.Release) {
			add("jail %q: invalid release %q (expected e.g. 15.1-RELEASE)", name, j.Release)
		}
		checkList(add, name, "package", j.Packages, pkgRe)
		checkList(add, name, "service", j.Services, svcRe)
		checkFiles(add, name, j.Files)
		checkSteps(add, name, j.Run)
		checkParams(add, name, j.Params)
		checkProcess(add, name, j)
		cfg, err := j.Config()
		if err != nil {
			add("jail %q: %v", name, err)
			continue
		}
		if cfg == nil {
			continue
		}
		if ip := network.HostIP(cfg.IP); ip != "" {
			if other, ok := ips[ip]; ok {
				add("jail %q: ip %s is already used by jail %q", name, ip, other)
			}
			ips[ip] = name
		}
		for _, p := range cfg.Ports {
			if other, ok := hostPorts[p.Host]; ok {
				add("jail %q: host port %d is already used by jail %q", name, p.Host, other)
			}
			hostPorts[p.Host] = name
		}
	}
	f.checkDepends(add)
	if _, err := f.Order(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
