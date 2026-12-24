package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/thomas666-beast/jarnhus/internal/config"
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Manage the jarnhus config file",
}

var configInitCmd = &cobra.Command{
	Use: "init", Args: cobra.NoArgs,
	Short: "Write a commented sample config to " + config.SystemPath,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := requireRoot(); err != nil {
			return err
		}
		path := config.SystemPath
		if opts.dryRun {
			fmt.Fprintf(cmd.OutOrStdout(), "[dry-run] write %s:\n%s", path, config.Sample)
			return nil
		}
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists; not overwriting it", path)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(config.Sample), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "wrote %s; edit it with: sudo $EDITOR %s\n", path, path)
		return nil
	},
}

func init() { configCmd.AddCommand(configInitCmd) }
