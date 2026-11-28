package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) renameSpaceCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rename-space [HOST:]NAME [NEW]",
		Short: "Rename an ad hoc space, with its sessions and its layout; without NEW, in a form",
		Long: `Rename an ad hoc space, this machine's or with HOST: one of [hosts]': its host renames it, moves the
session provider's sessions in it and the layout it keeps of it, and its saved kitty session here follows.
A space with windows open here is refused, as kitty cannot rename a session: close it first.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			host, name := spaces.SplitCopy(args[0])
			if name == "" {
				return errors.New("name the space to rename")
			}
			if len(args) == 1 {
				return tui.RunRenameSpace(cmd.Context(), cfg, host, name)
			}
			return spaces.RenameSpace(cfg, host, name, args[1])
		},
	}
}
