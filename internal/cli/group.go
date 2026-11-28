package cli

import (
	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) groupCommand() *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:   "group",
		Short: "Make, rename and remove the groups a host keeps, which the sidebar lists spaces under",
		Long: `Make, rename and remove the groups a host's kspaces server keeps: this machine's, or with --host one
of [hosts]. A space goes into a group by dragging it there in the sidebar.`,
	}
	cmd.PersistentFlags().StringVar(&host, "host", "", "the host whose groups to change, one of [hosts]")
	edit := func(e spaces.SpaceEdit) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return spaces.EditOn(cfg, host, e)
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "new [NAME]",
		Short: "Make a group, with no spaces yet; without NAME, in a form that asks for it",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				cfg, err := config.Load()
				if err != nil {
					return err
				}
				return tui.RunNewGroup(cmd.Context(), cfg, host)
			}
			return edit(spaces.SpaceEdit{Op: spaces.EditNewGroup, Group: args[0]})
		},
	}, &cobra.Command{
		Use:   "rename GROUP [NEW]",
		Short: "Rename a group, its spaces with it; without NEW, in a form that asks for it",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				cfg, err := config.Load()
				if err != nil {
					return err
				}
				return tui.RunRenameGroup(cmd.Context(), cfg, host, args[0])
			}
			return edit(spaces.SpaceEdit{Op: spaces.EditRenameGroup, Group: args[0], Name: args[1]})
		},
	}, &cobra.Command{
		Use:   "remove GROUP",
		Short: "Remove a group that holds no space",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return edit(spaces.SpaceEdit{Op: spaces.EditRemoveGroup, Group: args[0]})
		},
	})
	return cmd
}
