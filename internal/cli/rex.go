package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/mirror"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/rexkitty"
)

func (a *app) rexCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rex",
		Short: "Run kspaces on the Rex terminal",
		Long: `Run kspaces on the Rex terminal, which kspaces drives as it does kitty; see docs/rex/port.md.

kspaces runs on Rex in a Rex terminal (REX_BLOCK set), or with KSPACES_TERMINAL=rex, as from an init.lua
action. docs/rex/init.lua starts the daemon and binds the picker and forms.`,
	}
	cmd.AddCommand(a.rexDaemonCommand(), a.rexToggleCommand(), a.rexFocusCommand(), a.rexRunCommand())
	return cmd
}

// rexDaemon is the daemon, docking the sidebar unless noDock, in every session with all.
func rexDaemon(noDock, all bool) (rexkitty.Daemon, error) {
	exe, err := os.Executable()
	if err != nil {
		return rexkitty.Daemon{}, err
	}
	d := rexkitty.Daemon{Client: rex.Client{}, All: all, Exe: exe}
	if noDock {
		return d, nil
	}
	width := config.DefaultSidebarWidth
	if cfg, err := config.Load(); err == nil {
		width = cfg.Sidebar.Width
	}
	command := []string{exe, "sidebar"}
	if env := rexkitty.PassEnv(); len(env) > 0 {
		command = append(append([]string{"/usr/bin/env"}, env...), command...)
	}
	d.Dock = &rex.Dock{Label: rexkitty.SidebarLabel, Command: command, Columns: width, Ratio: 0.18}
	return d, nil
}

func (a *app) rexDaemonCommand() *cobra.Command {
	var noDock, all bool
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "Dock the sidebar in Rex sessions and record focus, until interrupted",
		Long: `Dock the sidebar on the left of each tab of each Rex session, as kitty docks it in each OS
window, and record which block has focus when, as kitty does. Only in the sessions kspaces opened, unless
--all. One runs at a time: another exits at once. Once kspaces is installed again, it closes the sidebars,
which run the old one, and runs the new one in its place, which docks new ones.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, err := rexDaemon(noDock, all)
			if err != nil {
				return err
			}
			// The machine you work from serves its sidebar to the other hosts' sessions, see docs/rex/mirror.md.
			d.Also = func(ctx context.Context) { serveMirror(ctx, d.Exe) }
			switch err := d.Run(cmd.Context()); {
			case errors.Is(err, rexkitty.ErrReplaced):
				// The kspaces installed in its place runs on, as this daemon, with what it was started with.
				return syscall.Exec(d.Exe, os.Args, os.Environ())
			case errors.Is(err, rexkitty.ErrRunning):
				return nil
			default:
				return err
			}
		},
	}
	cmd.Flags().BoolVar(&noDock, "no-dock", false, "record focus, but dock no sidebar")
	cmd.Flags().BoolVar(&all, "all", false, "dock the sidebar in every session, not only those kspaces opened")
	return cmd
}

func (a *app) rexToggleCommand() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "toggle",
		Short: "Hide the sidebar in every Rex session, or show it again",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d, err := rexDaemon(false, all)
			if err != nil {
				return err
			}
			return d.Toggle(cmd.Context())
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "show it in every session, as the daemon's --all")
	return cmd
}

func (a *app) rexFocusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "focus BLOCK",
		Short: "Focus the sidebar of BLOCK's tab, or from the sidebar the pane focused last",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return rexkitty.FocusSidebar(cmd.Context(), rex.Client{}, args[0])
		},
	}
}

func (a *app) rexRunCommand() *cobra.Command {
	var from string
	cmd := &cobra.Command{
		Use:   "run [--from BLOCK] -- COMMAND [ARGS...]",
		Short: "Run a kspaces command for a Rex block, as kitty's mappings run one for a window",
		Long: `Run the kspaces command COMMAND, as kitty.conf's mappings do with --from @active-kitty-window-id: with
--from, for the Rex block BLOCK, which an init.lua action has as ctx.block_id, passed on to a command that
takes --from, and with BLOCK's session as the one the app shows, which Rex does not say.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// A key pressed in a session the machine you work from mirrors its sidebar to does there what it
			// does in one of its own, see docs/rex/mirror.md.
			if mirror.MayAttach() {
				if path := mirror.Available(); path != "" {
					argv := append([]string{"rex", "run", "--from", from, "--"}, args...)
					return mirror.Run(path, mirror.Hello{Host: mirror.Name(), Argv: argv}, a.stderr)
				}
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			// Only to a command that takes --from, as kitty.conf's mappings pass it: next, prev and recent
			// act on the focused session, which FocusEnv says.
			if sub, _, err := cmd.Root().Find(args); from != "" && err == nil && sub.Flags().Lookup("from") != nil {
				// Before any -- of the command's own, which ends its options.
				at := slices.Index(args, "--")
				if at < 0 {
					at = len(args)
				}
				args = slices.Insert(args, at, "--from", from)
			}
			// The block an action runs for is the one the app shows now, which Rex does not say.
			if err := rexkitty.Touch(from); err != nil {
				return err
			}
			run := exec.Command(exe, args...)
			run.Stdout, run.Stderr = a.stdout, a.stderr
			run.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "REX_BLOCK=") })
			run.Env = append(run.Env, config.TerminalEnv+"="+config.TerminalRex, rexkitty.FocusEnv+"="+from)
			return run.Run()
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "the Rex `BLOCK` to run it for")
	return cmd
}
