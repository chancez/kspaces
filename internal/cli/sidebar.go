package cli

import (
	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) sidebarCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "sidebar",
		Short: "Show the spaces sidebar (the default), meant to run in a kitty dock",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return tui.RunSidebar(cmd.Context()) },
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
