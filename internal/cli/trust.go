package cli

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/term"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) trustCommand() *cobra.Command {
	var yes, revoke bool
	var window term.ID
	var host string
	cmd := &cobra.Command{
		Use:   "trust [PATH]",
		Short: "Trust the .kspaces.toml of the space PATH is in, the current directory's by default, after seeing what it adds in a form",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if window != "" && len(args) > 0 {
				return errors.New("--from trusts the window's space; give no PATH")
			}
			if window != "" {
				return a.popupFor(window, func(cfg config.Config, st kitty.State) error {
					if h, session, ok := spaces.HostCopy(cfg, st.Current); ok {
						// The copy's space, by its name there.
						name, _, _ := strings.Cut(session, "@")
						return spaces.AskTrustCopy(cfg, st, h, name)
					}
					s, _, err := spaces.Current(cfg, st)
					if err != nil {
						return err
					}
					return spaces.AskTrust(cfg, st, s.Root)
				})
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if host != "" {
				if len(args) == 0 {
					return errors.New("--host needs the space on that host, its root or name")
				}
				return tui.RunTrustCopy(cmd.Context(), cfg, host, args[0], yes, revoke)
			}
			path := "."
			if len(args) > 0 {
				path = args[0]
			}
			return tui.RunTrust(cmd.Context(), cfg, path, yes, revoke)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "trust it as it is without asking")
	cmd.Flags().BoolVar(&revoke, "revoke", false, "forget it, so it is untrusted until trusted again")
	cmd.Flags().StringVar(&host, "host", "", "trust this host's copy of the space PATH names, its root or name there, one of [hosts]")
	a.fromFlag(cmd, &window, "the space of its session")
	cmd.MarkFlagsMutuallyExclusive("yes", "revoke")
	cmd.MarkFlagsMutuallyExclusive("from", "yes")
	cmd.MarkFlagsMutuallyExclusive("from", "revoke")
	cmd.MarkFlagsMutuallyExclusive("from", "host")
	return cmd
}
