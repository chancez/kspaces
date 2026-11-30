package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) removeCommand() *cobra.Command {
	var yes, force, deleteBranch, forceBranch bool
	var forcePaths, deletePaths, forceBranchPaths, forgetSessions []string
	var window int
	var host string
	cmd := &cobra.Command{
		Use:   "remove [PATH... | HOST:SESSION]",
		Short: "Close the session of the linked worktree at PATH and remove the worktree, after confirming in a form",
		Long: `Close the session of the linked worktree at PATH and remove the worktree, after confirming in a form.

HOST:SESSION, such as white:gr@dev, or --host HOST with the worktree's PATH or SESSION there, removes another
host's worktree, closing its copy here first. HOST is one of [hosts] in the config.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case host != "" && len(args) != 1:
				return fmt.Errorf("--host removes one worktree, at the PATH or by the SESSION it has there")
			case host != "":
				cfg, err := config.Load()
				if err != nil {
					return err
				}
				return removeCopy(cmd.Context(), cfg, host, args[0], yes, spaces.RemoveOptions{Force: force, DeleteBranch: deleteBranch, ForceBranch: forceBranch})
			case window != 0 && len(args) > 0:
				return fmt.Errorf("--from removes the window's worktree; give no PATH")
			case window != 0:
				return a.popupFor(window, func(cfg config.Config, st kitty.State) error {
					if h, session, ok := spaces.HostCopy(cfg, st.Current); ok {
						return spaces.AskRemoveCopyWorktree(cfg, st, h, session)
					}
					s, wt, err := spaces.Current(cfg, st)
					if err != nil {
						return err
					}
					if wt.Path == s.Worktrees[0].Path {
						return fmt.Errorf("%s is the main worktree of %s, which cannot be removed", config.Tilde(wt.Path), s.Name)
					}
					return spaces.AskRemoveWorktree(cfg, st, wt.Path)
				})
			case len(forgetSessions) > 0 && !yes:
				return fmt.Errorf("--forget-session needs --yes")
			case len(args) == 0 && len(forgetSessions) == 0:
				return fmt.Errorf("give the PATH of a worktree to remove")
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if len(args) == 1 && len(forgetSessions) == 0 {
				if h, session := spaces.SplitCopy(args[0]); h != "" {
					if _, ok := cfg.Hosts[h]; ok {
						return removeCopy(cmd.Context(), cfg, h, session, yes, spaces.RemoveOptions{Force: force, DeleteBranch: deleteBranch, ForceBranch: forceBranch})
					}
				}
			}
			if yes {
				opts := removeOptions(args, force, deleteBranch, forceBranch, forcePaths, deletePaths, forceBranchPaths)
				return tui.RemoveWorktrees(cfg, args, opts, forgetSessions)
			}
			if len(args) > 1 {
				return fmt.Errorf("the form removes one worktree; give --yes to remove several")
			}
			return tui.RunRemoveWorktree(cmd.Context(), cfg, args[0], deleteBranch)
		},
	}
	cmd.Flags().StringArrayVar(&forgetSessions, "forget-session", nil, "with --yes, after the worktrees, close this session's windows, wait for kitty to have, and delete its saved file, as for a missing worktree; repeatable")
	cmd.Flags().BoolVar(&yes, "yes", false, "remove without asking, as the form does once confirmed, one after another; errors are also shown in kitty")
	cmd.Flags().BoolVar(&force, "force", false, "with --yes, remove the worktrees even with changes that are not committed, losing them")
	cmd.Flags().StringArrayVar(&forcePaths, "force-path", nil, "with --yes, remove the worktree at this path even with changes that are not committed; repeatable")
	cmd.Flags().BoolVar(&deleteBranch, "delete-branch", false, "delete each worktree's local branch after removing it; with --yes refusing one with commits not merged and keeping its worktree, without it ticking the form's box")
	cmd.Flags().StringArrayVar(&deletePaths, "delete-branch-path", nil, "with --yes, delete the branch of the worktree at this path, as --delete-branch does; repeatable")
	cmd.Flags().BoolVar(&forceBranch, "force-branch", false, "with --yes and --delete-branch, delete the branches even with commits not merged, losing them")
	cmd.Flags().StringArrayVar(&forceBranchPaths, "force-branch-path", nil, "with --yes, delete the branch of the worktree at this path even with commits not merged, as --force-branch does; repeatable")
	cmd.Flags().StringVar(&host, "host", "", "remove this host's worktree at PATH or whose SESSION is given, one of [hosts], in a form; with --yes as --force, --delete-branch and --force-branch say")
	a.fromFlag(cmd, &window, "the worktree of its session")
	for _, f := range []string{"from", "force-path", "delete-branch-path", "force-branch-path", "forget-session"} {
		cmd.MarkFlagsMutuallyExclusive("host", f)
	}
	cmd.MarkFlagsMutuallyExclusive("from", "yes")
	cmd.MarkFlagsMutuallyExclusive("from", "delete-branch")
	return cmd
}

// removeCopy removes host's worktree query names, its path or session there, in the form, or with yes as
// opts says without it.
func removeCopy(ctx context.Context, cfg config.Config, host, query string, yes bool, opts spaces.RemoveOptions) error {
	if yes {
		return tui.RemoveCopyWorktreeNow(cfg, host, query, opts)
	}
	if opts != (spaces.RemoveOptions{}) {
		return fmt.Errorf("--force, --delete-branch and --force-branch on another host need --yes; the form asks")
	}
	return tui.RunRemoveCopyWorktree(ctx, cfg, host, query)
}

// removeOptions are how to remove each of paths, from the remove command's flags: the ones for all of them,
// then the ones for one path each.
func removeOptions(paths []string, force, deleteBranch, forceBranch bool, forcePaths, deletePaths, forceBranchPaths []string) map[string]spaces.RemoveOptions {
	opts := map[string]spaces.RemoveOptions{}
	for _, p := range paths {
		opts[p] = spaces.RemoveOptions{Force: force, DeleteBranch: deleteBranch, ForceBranch: forceBranch}
	}
	set := func(ps []string, on func(*spaces.RemoveOptions)) {
		for _, p := range ps {
			o := opts[p]
			on(&o)
			opts[p] = o
		}
	}
	set(forcePaths, func(o *spaces.RemoveOptions) { o.Force = true })
	set(deletePaths, func(o *spaces.RemoveOptions) { o.DeleteBranch = true })
	set(forceBranchPaths, func(o *spaces.RemoveOptions) { o.ForceBranch = true })
	return opts
}

func (a *app) closeCommand() *cobra.Command {
	var yes bool
	var window int
	var sessions string
	cmd := &cobra.Command{
		Use:   "close [SESSION...]",
		Short: "Close every window of the sessions, the current one by default, after confirming in a form; with the session saver, opening one again brings its windows back",
		RunE: func(cmd *cobra.Command, args []string) error {
			if window != 0 {
				return a.popupForSession(window, args, spaces.AskCloseSession)
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			fate, err := spaces.ParseFate(sessions)
			if err != nil {
				return fmt.Errorf("--sessions: %w", err)
			}
			if sessions == "" {
				fate = ""
			}
			return tui.RunCloseSession(cmd.Context(), cfg, args, yes, false, fate)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "close without asking")
	cmd.Flags().StringVar(&sessions, "sessions", "", "what becomes of the session provider's sessions the windows show, chosen first in the form: end, shelve or leave; the first the provider allows by default")
	a.fromFlag(cmd, &window, "its session by default")
	cmd.MarkFlagsMutuallyExclusive("from", "yes")
	return cmd
}

func (a *app) suspendCommand() *cobra.Command {
	var yes bool
	var window int
	cmd := &cobra.Command{
		Use:   "suspend [SESSION...]",
		Short: "Stop what runs in the sessions, the current one by default, and close their windows, keeping them to resume, after confirming in a form",
		Long: "Stop what runs in the sessions, the current one by default, and close their windows, after confirming in a form.\n\n" +
			"The session saver keeps each session's file, and the configured keeper keeps what runs in its windows, " +
			"such as their multiplexer sessions, until the session is opened again or forgotten. " +
			"Opening it again brings them back. Needs [kitty] save_sessions.",
		RunE: func(cmd *cobra.Command, args []string) error {
			if window != 0 {
				return a.popupForSession(window, args, spaces.AskSuspendSession)
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			return tui.RunCloseSession(cmd.Context(), cfg, args, yes, true, "")
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "suspend without asking")
	a.fromFlag(cmd, &window, "its session by default")
	cmd.MarkFlagsMutuallyExclusive("from", "yes")
	return cmd
}

func (a *app) forgetCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "forget SESSION...",
		Short: "Delete the saved files of sessions with no windows open, such as missing worktrees', after confirming in a form",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			return tui.RunForgetSession(cmd.Context(), cfg, args, yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "delete without asking")
	return cmd
}

func (a *app) resumeCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "resume SESSION",
		Short: "Open a suspended session again, restoring its windows and what was kept running in them, after confirming in a form",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			return tui.RunResumeSession(cmd.Context(), cfg, args[0], yes)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "resume without asking")
	return cmd
}

func (a *app) removeSpaceCommand() *cobra.Command {
	var yes bool
	var sessions string
	cmd := &cobra.Command{
		Use:   "remove-space [HOST:]NAME",
		Short: "Remove a space, after confirming in a form: a configured one from the config, its repository kept, a topic space from the session provider; its kitty sessions close and are forgotten",
		Long: `Remove a space, after confirming in a form: a configured one from the config, its repository kept, a topic
space from the session provider; its kitty sessions close and are forgotten.

HOST:NAME is another host's space, HOST one of [hosts] in the config: an ad hoc space, which the host
removes, ending its sessions there, or a repository it keeps, which it forgets, leaving the repository and
its sessions there. One listed in kspaces.toml on that host is removed there.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			var fate spaces.Fate
			if sessions != "" {
				if fate, err = spaces.ParseFate(sessions); err != nil {
					return fmt.Errorf("--sessions: %w", err)
				}
			}
			err = tui.RunRemoveSpace(cmd.Context(), cfg, args[0], yes, fate)
			if err != nil && yes {
				_ = kitty.ShowError("Could not remove the space", err.Error())
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "remove without asking, as the form does once confirmed; errors are also shown in kitty")
	cmd.Flags().StringVar(&sessions, "sessions", "", "with --yes, what becomes of the session provider's sessions in a configured space: end (the default), shelve or leave; a topic space's are ended")
	return cmd
}
