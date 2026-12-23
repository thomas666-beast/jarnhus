package cli

import (
	"os"

	"github.com/spf13/cobra"
)

var opts struct {
	stateDir string
	logDir   string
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
	f.BoolVar(&opts.dryRun, "dry-run", false, "print commands without running them")
	f.BoolVarP(&opts.yes, "yes", "y", false, "assume yes for confirmations")
	rootCmd.AddCommand(versionCmd, releaseCmd)
}
