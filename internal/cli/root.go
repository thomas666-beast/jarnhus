package cli

import (
	"os"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/thomas666-beast/jarnhus/internal/config"
)

var opts struct {
	stateDir string
	logDir   string
	pool     string
	jailsDir string
	confDir  string
	dryRun   bool
	yes      bool
}

var configPath string

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// applyConfig fills flags that were not given on the command line and have no
// environment variable set. Priority: flag, environment, config file, default.
func applyConfig(cmd *cobra.Command) error {
	if cmd.Name() == "version" {
		return nil
	}
	explicit := configPath
	if explicit == "" {
		explicit = os.Getenv("JARNHUS_CONFIG")
	}
	cfg, _, err := config.Load(explicit)
	if err != nil {
		return err
	}
	set := func(flag, env, value string) error {
		if value == "" {
			return nil
		}
		f := cmd.Flags().Lookup(flag)
		if f == nil || f.Changed {
			return nil
		}
		if env != "" && os.Getenv(env) != "" {
			return nil
		}
		return f.Value.Set(value)
	}
	nat := ""
	if cfg.Network.NAT != nil {
		nat = strconv.FormatBool(*cfg.Network.NAT)
	}
	for _, o := range []struct{ flag, env, value string }{
		{"state-dir", "JARNHUS_STATE_DIR", cfg.StateDir},
		{"log-dir", "JARNHUS_LOG_DIR", cfg.LogDir},
		{"pool", "JARNHUS_POOL", cfg.Pool},
		{"jails-dir", "JARNHUS_JAILS_DIR", cfg.JailsDir},
		{"conf-dir", "JARNHUS_CONF_DIR", cfg.ConfDir},
		{"file", "", cfg.Spec},
		{"bridge", "", cfg.Network.Bridge},
		{"interface", "", cfg.Network.Interface},
		{"gateway", "", cfg.Network.Gateway},
		{"nat", "", nat},
	} {
		if err := set(o.flag, o.env, o.value); err != nil {
			return err
		}
	}
	return nil
}

var rootCmd = &cobra.Command{
	Use:          "jarnhus",
	Short:        "Járnhús: FreeBSD jail manager with declarative deployment",
	SilenceUsage: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		return applyConfig(cmd)
	},
}

func Execute() error { return rootCmd.Execute() }

func init() {
	f := rootCmd.PersistentFlags()
	f.StringVar(&configPath, "config", "", "config file (default /usr/local/etc/jarnhus/config.yaml, then ~/.config/jarnhus/config.yaml)")
	f.StringVar(&opts.stateDir, "state-dir", envOr("JARNHUS_STATE_DIR", "/var/db/jarnhus"), "state directory")
	f.StringVar(&opts.logDir, "log-dir", envOr("JARNHUS_LOG_DIR", "/var/log/jarnhus"), "log directory")
	f.StringVar(&opts.pool, "pool", envOr("JARNHUS_POOL", "zroot/jails"), "parent ZFS dataset for jails")
	f.StringVar(&opts.jailsDir, "jails-dir", envOr("JARNHUS_JAILS_DIR", "/usr/local/jails"), "directory where jail roots live")
	f.StringVar(&opts.confDir, "conf-dir", envOr("JARNHUS_CONF_DIR", "/etc/jail.conf.d"), "jail.conf.d directory")
	f.BoolVar(&opts.dryRun, "dry-run", false, "print commands without running them")
	f.BoolVarP(&opts.yes, "yes", "y", false, "assume yes for confirmations")
	rootCmd.AddCommand(versionCmd, releaseCmd, createCmd, startCmd, stopCmd,
		destroyCmd, execCmd, enterCmd, statusCmd, planCmd, diffCmd, upCmd,
		snapshotCmd, snapshotsCmd, rollbackCmd, configCmd)
}
