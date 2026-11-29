package cli

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
)

// hideCommand is hide, or with hidden false unhide.
func (a *app) hideCommand(hidden bool) *cobra.Command {
	use, short, long := "hide [HOST:]NAME[@DIR]...", "List spaces apart, under the sidebar's folded hidden spaces, or fold worktrees away, keeping them",
		`List each space, this machine's or with HOST: one of [hosts]', apart from the rest, last, under the
sidebar's hidden spaces, folded until unfolded; with @DIR, fold its linked worktree of that directory
name into its hidden worktrees. Its host keeps it hidden, for every machine showing it, its sessions and
worktrees as they are; unhide lists it as before again.`
	if !hidden {
		use, short, long = "unhide [HOST:]NAME[@DIR]...", "List hidden spaces and worktrees as before again",
			"List each hidden space, this machine's or with HOST: one of [hosts]', in its group again, or with @DIR its hidden worktree with the others."
	}
	return &cobra.Command{
		Use:   use,
		Short: short,
		Long:  long,
		Args:  cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			var errs []error
			for _, arg := range args {
				host, name := spaces.SplitCopy(arg)
				if name == "" {
					errs = append(errs, errors.New("name the space"))
					continue
				}
				e := spaces.SpaceEdit{Op: spaces.EditHide, Key: name, Hidden: hidden}
				// A space's name has no @, a worktree's session is SPACE@DIR.
				if i := strings.LastIndex(name, "@"); i > 0 {
					e.Key, e.Worktree = name[:i], name[i+1:]
				}
				errs = append(errs, spaces.EditOn(cfg, host, e))
			}
			return errors.Join(errs...)
		},
	}
}
