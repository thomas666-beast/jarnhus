package cli

import (
	"os"

	"github.com/spf13/cobra"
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

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var rootCmd = &cobra.Command{
	Use:          "jarnhus",
	Short:        "Járnhús: FreeBSD jail manager with declarative deployment",
	SilenceUsage: true,
}

func Execute() error { return rootCmd.Execute() }

func init() {
	f := rootCmd.PersistentFlags()
	f.StringVar(&opts.stateDir, "state-dir", envOr("JARNHUS_STATE_DIR", "/var/db/jarnhus"), "state directory")
	f.StringVar(&opts.logDir, "log-dir", envOr("JARNHUS_LOG_DIR", "/var/log/jarnhus"), "log directory")
	f.StringVar(&opts.pool, "pool", envOr("JARNHUS_POOL", "zroot/jails"), "parent ZFS dataset for jails")
	f.StringVar(&opts.jailsDir, "jails-dir", envOr("JARNHUS_JAILS_DIR", "/usr/local/jails"), "directory where jail roots live")
	f.StringVar(&opts.confDir, "conf-dir", envOr("JARNHUS_CONF_DIR", "/etc/jail.conf.d"), "jail.conf.d directory")
	f.BoolVar(&opts.dryRun, "dry-run", false, "print commands without running them")
	f.BoolVarP(&opts.yes, "yes", "y", false, "assume yes for confirmations")
	rootCmd.AddCommand(versionCmd, releaseCmd, createCmd, startCmd, stopCmd,
		destroyCmd, execCmd, enterCmd, statusCmd)
}
