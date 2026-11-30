package spaces

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// SpaceEdit is a change to the spaces and groups a host keeps, see Host.EditSpaces, as Op says:
//
//   - EditPlace puts the space Key, see AdHocSpace.Key, in Group, before the space Before, or last when
//     Before is empty or not kept.
//   - EditNewGroup makes the group Group, last, with no spaces yet.
//   - EditRenameGroup renames Group to Name, its spaces with it.
//   - EditRemoveGroup forgets Group, which must hold no space.
//   - EditRename renames the space Key to Name, a repository's linked worktrees' sessions with it.
//   - EditForget forgets the space Key, its sessions and its repository, if any, left as they are.
//   - EditHide hides the space Key, see AdHocSpace.Hidden, or with Hidden false shows it again; with
//     Worktree, its linked worktree of that directory name alone, see AdHocSpace.HiddenWorktrees.
//   - EditSetDir has the space Key start in Dir, which the host checks, ~/ for its home: a directory in a
//     repository makes it that repository's space, any other an ad hoc space starting there.
//   - EditOrderGroups puts the groups in the order Names, those it does not name after.
//   - EditArrange puts the spaces Keys in that order, each in its group in Groups, as a drag leaves them,
//     before those it does not name.
type SpaceEdit struct {
	Op       string            `json:"op"`
	Key      string            `json:"key,omitempty"`
	Group    string            `json:"group,omitempty"`
	Before   string            `json:"before,omitempty"`
	Name     string            `json:"name,omitempty"`
	Dir      string            `json:"dir,omitempty"`
	Hidden   bool              `json:"hidden,omitempty"`
	Worktree string            `json:"worktree,omitempty"`
	Keys     []string          `json:"keys,omitempty"`
	Groups   map[string]string `json:"groups,omitempty"`
	Names    []string          `json:"names,omitempty"`
	// root is the repository Dir is in, linked the directory names of the linked worktrees of the space
	// renamed, as the host found them.
	root   string
	linked []string
}

// The SpaceEdit ops.
const (
	EditPlace       = "place"
	EditNewGroup    = "new-group"
	EditRenameGroup = "rename-group"
	EditRemoveGroup = "remove-group"
	EditRename      = "rename"
	EditArrange     = "arrange"
	EditForget      = "forget"
	EditOrderGroups = "order-groups"
	EditSetDir      = "set-dir"
	EditHide        = "hide"
)

// byName is e with its Key a space's name made the space's key, as a command or a form names it: a
// repository's root. A key k keeps, or one no space is named, is left as it is.
func (e SpaceEdit) byName(k *spacesFile) SpaceEdit {
	if slices.ContainsFunc(k.Spaces, func(a AdHocSpace) bool { return a.Key() == e.Key }) {
		return e
	}
	if i := slices.IndexFunc(k.Spaces, func(a AdHocSpace) bool { return a.Name == e.Key }); i >= 0 {
		e.Key = k.Spaces[i].Root
	}
	return e
}

// ErrNoSuchSpace is an edit of a space the host does not keep.
var ErrNoSuchSpace = errors.New("no such space")

// apply does e to k.
func (e SpaceEdit) apply(k *spacesFile) error {
	find := func(key string) int {
		return slices.IndexFunc(k.Spaces, func(a AdHocSpace) bool { return a.Key() == key })
	}
	addGroup := func(g string) {
		if g != "" && !slices.Contains(k.Groups, g) {
			k.Groups = append(k.Groups, g)
		}
	}
	switch e.Op {
	case EditPlace:
		i := find(e.Key)
		if i < 0 {
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
		a := k.Spaces[i]
		k.Spaces = slices.Delete(k.Spaces, i, i+1)
		a.Group = e.Group
		at := len(k.Spaces)
		if j := find(e.Before); e.Before != "" && j >= 0 {
			at = j
		}
		k.Spaces = slices.Insert(k.Spaces, at, a)
		addGroup(e.Group)
	case EditNewGroup:
		if err := CheckGroupName(e.Group); err != nil {
			return err
		}
		if slices.Contains(k.Groups, e.Group) {
			return fmt.Errorf("there is a group %s", e.Group)
		}
		k.Groups = append(k.Groups, e.Group)
	case EditRenameGroup:
		if err := CheckGroupName(e.Name); err != nil {
			return err
		}
		if e.Name != e.Group && slices.Contains(k.Groups, e.Name) {
			return fmt.Errorf("there is a group %s", e.Name)
		}
		for i := range k.Spaces {
			if k.Spaces[i].Group == e.Group {
				k.Spaces[i].Group = e.Name
			}
		}
		if i := slices.Index(k.Groups, e.Group); i >= 0 {
			k.Groups[i] = e.Name
		} else {
			addGroup(e.Name)
		}
	case EditRemoveGroup:
		if slices.ContainsFunc(k.Spaces, func(a AdHocSpace) bool { return a.Group == e.Group }) {
			return fmt.Errorf("the group %s holds spaces: move them out first", e.Group)
		}
		k.Groups = slices.DeleteFunc(k.Groups, func(g string) bool { return g == e.Group })
	case EditRename:
		i := find(e.Key)
		if i < 0 {
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
		old := k.Spaces[i].Name
		if e.Name == old {
			return nil
		}
		if slices.ContainsFunc(k.Spaces, func(a AdHocSpace) bool { return a.Name == e.Name }) {
			return fmt.Errorf("%s: %w", e.Name, ErrSpaceExists)
		}
		k.Spaces[i].Name = e.Name
		k.gone(old, e.Name, time.Now())
		k.Gone[len(k.Gone)-1].Linked = e.linked
	case EditSetDir:
		i := find(e.Key)
		if i < 0 {
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
		a := &k.Spaces[i]
		switch {
		case e.root == a.Root && e.root != "":
		case e.root != "":
			if find(e.root) >= 0 {
				return fmt.Errorf("%s: %w", e.root, ErrSpaceExists)
			}
			a.Root, a.Dir, a.HiddenWorktrees = e.root, "", nil
		default:
			a.Root, a.Dir, a.HiddenWorktrees = "", e.Dir, nil
		}
	case EditHide:
		i := find(e.Key)
		if i < 0 {
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
		a := &k.Spaces[i]
		switch {
		case e.Worktree == "":
			a.Hidden = e.Hidden
		case e.Hidden && !slices.Contains(a.HiddenWorktrees, e.Worktree):
			a.HiddenWorktrees = append(a.HiddenWorktrees, e.Worktree)
		case !e.Hidden:
			a.HiddenWorktrees = slices.DeleteFunc(a.HiddenWorktrees, func(w string) bool { return w == e.Worktree })
			if len(a.HiddenWorktrees) == 0 {
				a.HiddenWorktrees = nil
			}
		}
	case EditOrderGroups:
		out := slices.Clone(e.Names)
		for _, g := range k.Groups {
			if !slices.Contains(out, g) {
				out = append(out, g)
			}
		}
		k.Groups = out
	case EditForget:
		i := find(e.Key)
		if i < 0 {
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
		k.Spaces = slices.Delete(k.Spaces, i, i+1)
	case EditArrange:
		var out []AdHocSpace
		for _, key := range e.Keys {
			i := find(key)
			if i < 0 {
				return fmt.Errorf("%s: %w", key, ErrNoSuchSpace)
			}
			a := k.Spaces[i]
			a.Group = e.Groups[key]
			addGroup(a.Group)
			out = append(out, a)
		}
		for _, a := range k.Spaces {
			if !slices.Contains(e.Keys, a.Key()) {
				out = append(out, a)
			}
		}
		k.Spaces = out
	default:
		return fmt.Errorf("no edit %q", e.Op)
	}
	return nil
}
