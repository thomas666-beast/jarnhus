package cli

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/thomas666-beast/jarnhus/internal/executor"
	"github.com/thomas666-beast/jarnhus/internal/release"
	"github.com/thomas666-beast/jarnhus/internal/state"
)

func newReleaseManager() (*release.Manager, error) {
	logger, err := executor.NewLogger(opts.logDir, "jarnhus")
	if err != nil {
		return nil, err
	}
	return &release.Manager{
		Root:    filepath.Join(opts.stateDir, "releases"),
		BaseURL: "https://download.freebsd.org",
		Arch:    "amd64",
		HTTP:    &http.Client{},
		Exec: &executor.Executor{
			Runner: executor.ExecRunner{}, Logger: logger,
			DryRun: opts.dryRun, Out: os.Stdout,
		},
	}, nil
}

var releaseCmd = &cobra.Command{Use: "release", Short: "Manage cached FreeBSD releases"}

var releaseFetchCmd = &cobra.Command{
	Use: "fetch <version>", Args: cobra.ExactArgs(1), Short: "Download and verify a release",
	RunE: func(cmd *cobra.Command, args []string) error {
		m, err := newReleaseManager()
		if err != nil {
			return err
		}
		if err := m.Fetch(cmd.Context(), args[0]); err != nil {
			return err
		}
		if !opts.dryRun {
			fmt.Fprintf(cmd.OutOrStdout(), "release %s ready\n", args[0])
		}
		return nil
	},
}

var releaseListCmd = &cobra.Command{
	Use: "list", Short: "List cached releases",
	RunE: func(cmd *cobra.Command, args []string) error {
		m, err := newReleaseManager()
		if err != nil {
			return err
		}
		rels, err := m.List()
		if err != nil {
			return err
		}
		for _, r := range rels {
			fmt.Fprintf(cmd.OutOrStdout(), "%-16s %8.1f MiB  fetched %s\n",
				r.Version, float64(r.Bytes)/(1<<20), r.Fetched.Format("2006-01-02 15:04"))
		}
		return nil
	},
}

var releasePruneCmd = &cobra.Command{
	Use: "prune", Short: "Remove cached releases not used by any jail",
	RunE: func(cmd *cobra.Command, args []string) error {
		m, err := newReleaseManager()
		if err != nil {
			return err
		}
		inUse := map[string]bool{}
		err = state.Open(filepath.Join(opts.stateDir, "state.json")).View(func(st *state.State) error {
			for _, j := range st.Jails {
				inUse[j.Release] = true
			}
			return nil
		})
		if err != nil {
			return err
		}
		in := bufio.NewReader(os.Stdin)
		removed, err := m.Prune(inUse, func(r release.Info) bool {
			if opts.yes {
				return true
			}
			fmt.Fprintf(cmd.OutOrStdout(), "remove %s? [y/N] ", r.Version)
			line, _ := in.ReadString('\n')
			return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y")
		})
		for _, v := range removed {
			fmt.Fprintf(cmd.OutOrStdout(), "removed %s\n", v)
		}
		return err
	},
}

func init() {
	releaseCmd.AddCommand(releaseFetchCmd, releaseListCmd, releasePruneCmd)
}
