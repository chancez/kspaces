package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/term"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) layoutCommand() *cobra.Command {
	var (
		yes    bool
		inputs []string
		window term.ID
	)
	cmd := &cobra.Command{
		Use:   "layout NAME [PATH]",
		Short: "Open the configured layout NAME's tabs in the session of the worktree at PATH, the current directory's by default, after filling in its inputs in a form",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if window != "" && len(args) > 1 {
				return errors.New("--from opens the layout in the window's worktree; give no PATH")
			}
			if window != "" {
				return a.popupForWorktree(window, func(cfg config.Config, st kitty.State, s spaces.Space, wt spaces.Worktree) error {
					if _, ok := s.ConfigOf(cfg).Layout(args[0]); !ok {
						return fmt.Errorf("no layout %s in the config", args[0])
					}
					return spaces.AskOpenLayout(cfg, st, args[0], wt.Path)
				})
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			dir := "."
			if len(args) > 1 {
				dir = args[1]
			}
			values, err := parseInputs(inputs)
			if err != nil {
				return err
			}
			if yes {
				return tui.OpenLayoutNow(cfg, dir, args[0], values)
			}
			return tui.OpenLayoutForm(cmd.Context(), cfg, dir, args[0], values)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "open without the form; a required input not given is an error")
	cmd.Flags().StringArrayVar(&inputs, "input", nil, "an input's value, as NAME=VALUE; repeat for more")
	a.fromFlag(cmd, &window, "the worktree of its session")
	cmd.MarkFlagsMutuallyExclusive("from", "yes")
	cmd.MarkFlagsMutuallyExclusive("from", "input")
	cmd.AddCommand(a.layoutSaveCommand())
	return cmd
}

func (a *app) layoutSaveCommand() *cobra.Command {
	var tab bool
	var window term.ID
	var host string
	cmd := &cobra.Command{
		Use:   "save [NAME] [PATH]",
		Short: "Save the tabs of the session of the worktree at PATH, the current directory's by default, as the layout NAME in the config, after choosing what each pane runs in a form",
		Args:  cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if window != "" && len(args) > 0 {
				return errors.New("--from saves the session of the window's worktree, named in the form; give no NAME or PATH")
			}
			if window != "" {
				return a.popupFor(window, func(cfg config.Config, st kitty.State) error {
					if h, session, ok := spaces.HostCopy(cfg, st.Current); ok {
						return spaces.AskSaveLayoutCopy(cfg, st, h, session)
					}
					_, wt, err := spaces.Current(cfg, st)
					if err != nil {
						return err
					}
					return spaces.AskSaveLayout(cfg, st, wt.Path)
				})
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			name, dir := "", "."
			if len(args) > 0 {
				name = args[0]
			}
			if len(args) > 1 {
				dir = args[1]
			}
			if host != "" {
				if len(args) < 2 {
					return errors.New("--host needs the worktree on that host, its path or session there")
				}
				return tui.SaveCopyLayoutForm(cmd.Context(), cfg, host, dir, name, tab)
			}
			return tui.SaveLayoutForm(cmd.Context(), cfg, dir, name, tab)
		},
	}
	cmd.Flags().BoolVar(&tab, "tab", false, "save this tab alone: the one kspaces runs in, if the session's, else the session's most recently focused")
	a.fromFlag(cmd, &window, "the worktree of its session")
	cmd.Flags().StringVar(&host, "host", "", "save the session of this host's copy of the worktree at PATH there, or whose session there PATH is, to its space's own file there, one of [hosts]")
	cmd.MarkFlagsMutuallyExclusive("from", "tab")
	cmd.MarkFlagsMutuallyExclusive("from", "host")
	return cmd
}
