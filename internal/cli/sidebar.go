package cli

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/mirror"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) sidebarCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "sidebar",
		Short: "Show the spaces sidebar (the default), meant to run in a kitty dock",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// A terminal that restores its panes, as Rex does, starts the sidebar again in its own. One a front
			// end serves is relayed to a pane on another host, whose own sidebar has said so.
			if exe, err := os.Executable(); err == nil && os.Getenv(mirror.MirroredEnv) == "" {
				if err := rex.ReportResume(os.Stdout, []string{exe, "sidebar"}); err != nil {
					logs.Error("reporting how to resume the sidebar", err)
				}
			}
			return runSidebar(cmd.Context())
		},
	}
}

func (a *app) menuHostCommand() *cobra.Command {
	var socket string
	cmd := &cobra.Command{
		Use:    "menu-host",
		Short:  "Show a sidebar's menus in the kitty window floating over its OS window, see [sidebar] menu",
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE:   func(cmd *cobra.Command, _ []string) error { return tui.RunMenuHost(cmd.Context(), socket) },
	}
	cmd.Flags().StringVar(&socket, "socket", "", "the sidebar's `SOCKET`")
	return cmd
}
