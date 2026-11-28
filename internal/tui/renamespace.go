package tui

import (
	"context"
	"slices"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
)

// RunRenameSpace runs the form that renames host's ad hoc space old, "" for this machine's, meant for a
// kitty popup.
func RunRenameSpace(ctx context.Context, cfg config.Config, host, old string) error {
	return runNameForm(ctx, renameSpaceForm(cfg, host, old, spacesOn(cfg, host), func(name string) error {
		return spaces.RenameSpace(cfg, host, old, name)
	}))
}

// renameSpaceForm asks for old's new name, not one of taken, the names of host's spaces, and has rename
// rename it.
func renameSpaceForm(cfg config.Config, host, old string, taken []string, rename func(string) error) *nameForm {
	taken = slices.DeleteFunc(slices.Clone(taken), func(n string) bool { return n == old })
	if host != "" {
		// Another host's spaces are its to check, as this machine's config is not its.
		cfg = config.Config{}
	}
	return newNameForm("Rename space "+old+" on "+hostName(host), "name", "Rename", old,
		func(name string) error {
			if err := spaces.CheckAdHocName(cfg, name); err != nil {
				return err
			}
			if slices.Contains(taken, name) {
				return errSpaceTaken(name)
			}
			return nil
		},
		rename,
		func(name string) string {
			return "Renames " + old + " to " + name + ", with its sessions and its layout"
		})
}

type errSpaceTaken string

func (e errSpaceTaken) Error() string { return "there is a space " + string(e) }

// spacesOn are the names of the spaces host keeps, none when it cannot be asked.
func spacesOn(cfg config.Config, host string) []string {
	h, hangUp := spaces.ThisHost(), func() {}
	if host != "" {
		var err error
		if h, hangUp, err = spaces.HostOf(cfg, host); err != nil {
			return nil
		}
	}
	defer hangUp()
	hd, err := h.Load(false)
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range hd.AdHoc {
		if a.Name != "" && !a.Config {
			out = append(out, a.Name)
		}
	}
	return out
}
