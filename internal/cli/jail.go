package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/jail"
	"github.com/thomas666-beast/jarnhus/internal/network"
	"github.com/thomas666-beast/jarnhus/internal/state"
	"github.com/thomas666-beast/jarnhus/internal/storage"
)

var netOpts struct {
	iface         string
	ip            string
	gateway       string
	bridge        string
	nat           bool
	ports         []string
	loopbackFirst bool
}

func requireRoot() error {
	if os.Geteuid() != 0 && !opts.dryRun {
		return errors.New("this command must run as root (use sudo, or --dry-run)")
	}
	return nil
}

func preflight() error {
	if opts.dryRun {
		return nil
	}
	var missing []string
	for _, c := range []string{"jail", "jls", "jexec"} {
		if _, err := exec.LookPath(c); err != nil {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing on this host: %s (on GhostBSD try: sudo pkg install GhostBSD-jail)",
			strings.Join(missing, ", "))
	}
	return nil
}

func askYes(prompt string) bool {
	if opts.yes {
		return true
	}
	fmt.Fprintf(os.Stdout, "%s [y/N] ", prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y")
}

func newJailManager() (*jail.Manager, error) {
	rm, err := newReleaseManager()
	if err != nil {
		return nil, err
	}
	return &jail.Manager{
		Exec:     rm.Exec,
		Storage:  &storage.Manager{Exec: rm.Exec, Dataset: opts.pool, JailsDir: opts.jailsDir},
		Releases: rm,
		State:    state.Open(filepath.Join(opts.stateDir, "state.json")),
		ConfDir:  opts.confDir,
		PFDir:    filepath.Join(opts.stateDir, "pf"),
		Out:      os.Stdout,
	}, nil
}

func replaceProcess(m *jail.Manager, argv []string) error {
	if opts.dryRun {
		fmt.Println("[dry-run] " + strings.Join(argv, " "))
		return nil
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	if m.Exec.Logger != nil {
		_ = m.Exec.Logger.Write(executor.LogEntry{
			Time: time.Now().UTC(), OpID: "exec-" + argv[1], Kind: executor.KindCmdRun,
			Origin: "cli", Argv: argv, Status: "exec-replaced", Duration: "0s",
		})
	}
	return syscall.Exec(path, argv, os.Environ())
}

// commandAfterName returns the command to run, dropping an optional leading "--".
func commandAfterName(args []string) []string {
	rest := args[1:]
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	}
	return rest
}

func parsePorts(specs []string) ([]network.Port, error) {
	var out []network.Port
	for _, s := range specs {
		h, j, ok := strings.Cut(s, ":")
		hp, e1 := strconv.Atoi(h)
		jp, e2 := strconv.Atoi(j)
		if !ok || e1 != nil || e2 != nil {
			return nil, fmt.Errorf("invalid --port %q (use host:jail, e.g. 8000:8000)", s)
		}
		out = append(out, network.Port{Host: hp, Jail: jp})
	}
	return out, nil
}

func netConfigFromArgs(args []string) (*network.Config, error) {
	if len(args) < 3 || args[2] == "none" {
		if netOpts.ip != "" || netOpts.iface != "" {
			return nil, errors.New("network flags need a mode: jarnhus create <name> <release> shared|vnet ...")
		}
		return nil, nil
	}
	mode := network.Mode(args[2])
	if mode != network.Shared && mode != network.Vnet {
		return nil, fmt.Errorf("unknown network mode %q (use shared, vnet or none)", args[2])
	}
	ports, err := parsePorts(netOpts.ports)
	if err != nil {
		return nil, err
	}
	return &network.Config{
		Mode: mode, Interface: netOpts.iface, IP: netOpts.ip, Gateway: netOpts.gateway,
		Bridge: netOpts.bridge, NAT: netOpts.nat, Ports: ports, LoopbackFirst: netOpts.loopbackFirst,
	}, nil
}

var createCmd = &cobra.Command{
	Use: "create <name> <release> [shared|vnet|none]", Args: cobra.RangeArgs(2, 3),
	Short: "Create a jail from a cached release (does not start it)",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		cfg, err := netConfigFromArgs(args)
		if err != nil {
			return err
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		if err := m.Create(cmd.Context(), args[0], args[1], cfg); err != nil {
			return err
		}
		if !opts.dryRun {
			fmt.Fprintf(cmd.OutOrStdout(), "jail %s created (not started)\n", args[0])
		}
		return nil
	},
}

var startCmd = &cobra.Command{
	Use: "start <name>", Args: cobra.ExactArgs(1), Short: "Start a jail",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		return m.Start(cmd.Context(), args[0])
	},
}

var stopCmd = &cobra.Command{
	Use: "stop <name>", Args: cobra.ExactArgs(1), Short: "Stop a jail",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		return m.Stop(cmd.Context(), args[0])
	},
}

var destroyCmd = &cobra.Command{
	Use: "destroy <name>", Args: cobra.ExactArgs(1),
	Short: "Stop a jail and delete its storage, config and state",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		err = m.Destroy(cmd.Context(), args[0], func() bool {
			return askYes(fmt.Sprintf("destroy jail %s and ALL its data?", args[0]))
		})
		if errors.Is(err, jail.ErrAborted) {
			fmt.Fprintln(cmd.OutOrStdout(), "aborted")
			return nil
		}
		if err == nil && !opts.dryRun {
			fmt.Fprintf(cmd.OutOrStdout(), "jail %s destroyed\n", args[0])
		}
		return err
	},
}

var execCmd = &cobra.Command{
	Use: "exec <name> -- <command> [args...]", Args: cobra.MinimumNArgs(2),
	Short: "Run a command inside a running jail (jexec)",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		command := commandAfterName(args)
		if len(command) == 0 {
			return errors.New("no command given; usage: jarnhus exec <name> -- <command> [args...]")
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		argv, err := m.JexecArgv(cmd.Context(), args[0], command)
		if err != nil {
			return err
		}
		return replaceProcess(m, argv)
	},
}

var enterCmd = &cobra.Command{
	Use: "enter <name>", Args: cobra.ExactArgs(1), Short: "Open a shell inside a running jail",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		argv, err := m.JexecArgv(cmd.Context(), args[0], []string{"/bin/sh"})
		if err != nil {
			return err
		}
		j, err := m.Get(args[0])
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "jarnhus: entering jail %s (%s, %s storage); exit to leave\n",
			j.Name, j.Release, j.Storage)
		return replaceProcess(m, argv)
	},
}

var statusCmd = &cobra.Command{
	Use: "status [name]", Aliases: []string{"list"}, Args: cobra.MaximumNArgs(1),
	Short: "Show jails and whether they are running",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := preflight(); err != nil {
			return err
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		only := ""
		if len(args) == 1 {
			only = args[0]
		}
		rows, err := m.Status(cmd.Context(), only)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tRELEASE\tSTORAGE\tSTATE\tCREATED")
		for _, r := range rows {
			st := "stopped"
			if r.Running {
				st = "running"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Name, r.Release, r.Storage, st,
				r.Created.Local().Format("2006-01-02 15:04"))
		}
		return tw.Flush()
	},
}

func init() {
	execCmd.Flags().SetInterspersed(false)

	f := createCmd.Flags()
	f.StringVar(&netOpts.iface, "interface", "", "host interface (shared mode) or uplink for NAT (vnet mode)")
	f.StringVar(&netOpts.ip, "ip", "", "jail address in CIDR form (e.g. 10.10.0.10/24)")
	f.StringVar(&netOpts.gateway, "gateway", "", "gateway (vnet; ignored in shared mode)")
	f.BoolVar(&netOpts.loopbackFirst, "loopback-first", false, "put a dedicated 127.0.1.x loopback first (shared mode)")
	f.StringVar(&netOpts.bridge, "bridge", "bridge0", "host bridge for vnet mode")
	f.BoolVar(&netOpts.nat, "nat", false, "vnet: NAT the jail out through --interface via pf")
	f.StringSliceVar(&netOpts.ports, "port", nil, "vnet: forward host:jail TCP port (repeatable)")
}
