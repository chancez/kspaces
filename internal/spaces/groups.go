package spaces

import (
	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/state"
)

// EditOn has host's server, "" for this machine's, do e to the spaces and groups it keeps, see SpaceEdit.
// A group renamed keeps being folded or hidden here under its new name. Another host's is asked over a
// connection of its own, for the commands and the forms, which run apart from the sidebar: the sidebar
// asks its edits of another host through its poller, see Poller.EditRemote, so they land in order.
func EditOn(cfg config.Config, host string, e SpaceEdit) error {
	h, hangUp := ThisHost(), func() {}
	if host != "" {
		var err error
		if h, hangUp, err = HostOf(cfg, host); err != nil {
			return err
		}
	}
	defer hangUp()
	if err := h.EditSpaces(e); err != nil {
		return err
	}
	if e.Op == EditRenameGroup {
		// Folded on that host alone, and hidden, which this machine's groups alone are, here alone.
		return state.Update(func(s *state.State) {
			for i, k := range s.Sidebar.Folded {
				if k == FoldKey(host, GroupKey(e.Group)) {
					s.Sidebar.Folded[i] = FoldKey(host, GroupKey(e.Name))
				}
			}
			for i, g := range s.Sidebar.Hidden {
				if g == e.Group && host == "" {
					s.Sidebar.Hidden[i] = e.Name
				}
			}
		})
	}
	return nil
}

// AskNewGroup opens the form that makes a group on host, "" for this machine, in a popup as
// NewWorktree's.
func AskNewGroup(cfg config.Config, st kitty.State, host string) error {
	return launchForm(cfg, st, formPanel, append([]string{"group", "new"}, hostFlag(host)...)...)
}

// AskRenameGroup opens the form that renames host's group, in a popup as NewWorktree's.
func AskRenameGroup(cfg config.Config, st kitty.State, host, group string) error {
	return launchForm(cfg, st, formPanel, append(append([]string{"group", "rename"}, hostFlag(host)...), "--", group)...)
}

// hostFlag is the --host of a command for host, none for this machine.
func hostFlag(host string) []string {
	if host == "" {
		return nil
	}
	return []string{"--host", host}
}
