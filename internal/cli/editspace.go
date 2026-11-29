package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) editSpaceCommand() *cobra.Command {
	var name, dir string
	cmd := &cobra.Command{
		Use:     "edit-space [HOST:]NAME [NEW] [--name NEW] [--dir DIR]",
		Aliases: []string{"rename-space"},
		Short:   "Change an ad hoc space's name, with its sessions and layout, or its directory; without either, in a form",
		Long: `Change an ad hoc space, this machine's or with HOST: one of [hosts]': --dir the directory its windows
start in, which its host checks, ~/ for its home, and --name its name: its host renames it, moves the
session provider's sessions in it and the layout it keeps of it, and every machine showing it follows. A
space with windows open here is not renamed, as kitty cannot rename a session: close it first. Without
--name or --dir it opens a form.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			host, old := spaces.SplitCopy(args[0])
			if old == "" {
				return errors.New("name the space to change")
			}
			// As rename-space took it: the new name after the old.
			if len(args) == 2 {
				name = args[1]
			}
			if name == "" && dir == "" {
				return tui.RunEditSpace(cmd.Context(), cfg, host, old)
			}
			if dir != "" {
				if err := spaces.EditOn(cfg, host, spaces.SpaceEdit{Op: spaces.EditSetDir, Key: old, Dir: dir}); err != nil {
					return err
				}
			}
			if name != "" {
				return spaces.RenameSpace(cfg, host, old, name)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "rename it to `NEW`")
	cmd.Flags().StringVar(&dir, "dir", "", "start its windows in `DIR`, the host's")
	return cmd
}
