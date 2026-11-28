package tui

import (
	"context"
	"slices"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
)

// RunNewGroup runs the form that makes a group on host, "" for this machine, meant for a kitty popup.
func RunNewGroup(ctx context.Context, cfg config.Config, host string) error {
	return runNameForm(ctx, newGroupForm(host, groupsOn(cfg, host), func(e spaces.SpaceEdit) error { return spaces.EditOn(cfg, host, e) }))
}

// RunRenameGroup runs the form that renames host's group, meant for a kitty popup.
func RunRenameGroup(ctx context.Context, cfg config.Config, host, group string) error {
	return runNameForm(ctx, renameGroupForm(host, group, groupsOn(cfg, host), func(e spaces.SpaceEdit) error { return spaces.EditOn(cfg, host, e) }))
}

// newGroupForm asks for a new group's name, not one of taken, the groups host has, and has edit make it.
func newGroupForm(host string, taken []string, edit func(spaces.SpaceEdit) error) *nameForm {
	return newNameForm("New group on "+hostName(host), "name", "Make", "",
		func(name string) error { return groupNameProblem(name, taken) },
		func(name string) error { return edit(spaces.SpaceEdit{Op: spaces.EditNewGroup, Group: name}) },
		func(name string) string {
			return "Makes the group " + name + ", with no spaces yet: drag spaces into it"
		})
}

// renameGroupForm asks for group's new name, not another of taken, and has edit rename it.
func renameGroupForm(host, group string, taken []string, edit func(spaces.SpaceEdit) error) *nameForm {
	taken = slices.DeleteFunc(slices.Clone(taken), func(g string) bool { return g == group })
	return newNameForm("Rename group "+group+" on "+hostName(host), "name", "Rename", group,
		func(name string) error { return groupNameProblem(name, taken) },
		func(name string) error {
			return edit(spaces.SpaceEdit{Op: spaces.EditRenameGroup, Group: group, Name: name})
		},
		func(name string) string { return "Renames " + group + " to " + name + ", its spaces with it" })
}

// groupNameProblem is what is wrong with name as a new group's, among taken.
func groupNameProblem(name string, taken []string) error {
	if err := spaces.CheckGroupName(name); err != nil {
		return err
	}
	if slices.Contains(taken, name) {
		return errGroupExists(name)
	}
	return nil
}

type errGroupExists string

func (e errGroupExists) Error() string { return "there is a group " + string(e) }

// groupsOn are host's groups, as it keeps them and its config names them, none when it cannot be asked.
func groupsOn(cfg config.Config, host string) []string {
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
	out := slices.Clone(hd.Groups)
	if hd.Config != nil {
		for _, g := range hd.Config.Groups {
			if !slices.Contains(out, g) {
				out = append(out, g)
			}
		}
		for _, s := range hd.Config.Space {
			if s.Group != "" && !slices.Contains(out, s.Group) {
				out = append(out, s.Group)
			}
		}
	}
	return out
}
