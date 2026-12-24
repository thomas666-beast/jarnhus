package cli

import (
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/thomas666-beast/jarnhus/internal/jail"
)

var snapshotCmd = &cobra.Command{
	Use: "snapshot <name> [label]", Args: cobra.RangeArgs(1, 2),
	Short: "Take a ZFS snapshot of a jail (label defaults to 'manual')",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		if err := preflight(); err != nil {
			return err
		}
		label := "manual"
		if len(args) == 2 {
			label = args[1]
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		snap, err := m.Snapshot(cmd.Context(), args[0], label)
		if err == nil && !opts.dryRun {
			fmt.Fprintf(cmd.OutOrStdout(), "snapshot %s@%s taken\n", args[0], snap)
		}
		return err
	},
}

var snapshotsCmd = &cobra.Command{
	Use: "snapshots <name>", Args: cobra.ExactArgs(1),
	Short: "List a jail's ZFS snapshots, oldest first",
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := preflight(); err != nil {
			return err
		}
		m, err := newJailManager()
		if err != nil {
			return err
		}
		snaps, err := m.Snapshots(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "SNAPSHOT\tCREATED")
		for _, s := range snaps {
			fmt.Fprintf(tw, "%s\t%s\n", s.Name, s.Created.Local().Format("2006-01-02 15:04:05"))
		}
		return tw.Flush()
	},
}

var rollbackCmd = &cobra.Command{
	Use: "rollback <name> <snapshot>", Args: cobra.ExactArgs(2),
	Short: "Roll a stopped jail back to a snapshot (destroys newer snapshots)",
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
		err = m.Rollback(cmd.Context(), args[0], args[1], func(newer []string) bool {
			q := fmt.Sprintf("roll back %s to %s? Data written since then is lost", args[0], args[1])
			if len(newer) > 0 {
				q = fmt.Sprintf("roll back %s to %s and destroy %d newer snapshot(s) (%s)? Data written since then is lost",
					args[0], args[1], len(newer), strings.Join(newer, ", "))
			}
			return askYes(q)
		})
		if errors.Is(err, jail.ErrAborted) {
			fmt.Fprintln(cmd.OutOrStdout(), "aborted")
			return nil
		}
		if err == nil && !opts.dryRun {
			fmt.Fprintf(cmd.OutOrStdout(), "jail %s rolled back to %s; start it with: jarnhus start %s\n", args[0], args[1], args[0])
		}
		return err
	},
}
