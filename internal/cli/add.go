package cli

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/term"
)

// addCommand is new-space for a directory, as it was before new-space told a repository from a directory.
func (a *app) addCommand() *cobra.Command {
	var yes, stay bool
	var group, host string
	var window term.ID
	cmd := &cobra.Command{
		Use:   "add [PATH]",
		Short: "Make a space of the directory PATH, a repository's when it is in one, as new-space --dir does",
		Long: `Make a space of the directory PATH, on this machine or with --host another host's, PATH being a path
there: the space of the repository PATH is in, or else an ad hoc space starting in PATH, named after it.
Without --yes it opens the new space form with PATH filled in, with --from that window's directory. The same
as new-space --dir PATH.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := ""
			if len(args) > 0 {
				path = args[0]
			}
			if window != "" && path != "" {
				return errors.New("--from makes the space of the window's directory; give no PATH")
			}
			if window != "" {
				return a.popupFor(window, func(cfg config.Config, st kitty.State) error { return spaces.AskAdd(cfg, st, group, host) })
			}
			return makeSpace(cmd.Context(), host, "", path, group, stay, !yes || path == "")
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "make it without asking")
	cmd.Flags().BoolVar(&stay, "background", false, "make it without switching to it")
	cmd.Flags().StringVar(&group, "group", "", "put the space in this group")
	cmd.Flags().StringVar(&host, "host", "", "make it on this host, one of [hosts], PATH being a path there, absolute or ~/")
	a.fromFlag(cmd, &window, "its directory")
	cmd.MarkFlagsMutuallyExclusive("from", "yes")
	return cmd
}
