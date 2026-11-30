package spaces

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/chancez/kspaces/internal/config"
)

// SpaceEdit is a change to the spaces and groups a host keeps, see Host.EditSpaces, as Op says:
//
//   - EditPlace puts the space Key, see AdHocSpace.Key, in Group, before the space Before, or last when
//     Before is empty or not kept; with Config, Key is a configured space's root, placed here the first
//     time.
//   - EditNewGroup makes the group Group, last, with no spaces yet.
//   - EditRenameGroup renames Group to Name, its spaces with it.
//   - EditRemoveGroup forgets Group, which must hold no space.
//   - EditRename renames the space Key to Name.
//   - EditForget forgets the space Key, a repository the host keeps or a configured space's place, its
//     sessions and the repository left as they are.
//   - EditImport keeps the configured spaces Keys, in that order, as repositories of the host's own, each
//     in its group in Groups, or where the host has a place for it already, there; with the groups Names,
//     the config's order of them, after the host's: so the config need no longer list them. An ad hoc
//     space of one's name is forgotten, its sessions left, as they are the repository's.
//   - EditHide hides the space Key, see AdHocSpace.Hidden, or with Hidden false shows it again; with
//     Worktree, its linked worktree of that directory name alone, see AdHocSpace.HiddenWorktrees. With
//     Config, Key is a configured space's root, placed here, last, in Group, the first time.
//   - EditSetDir has the ad hoc space Key start in Dir, which the host checks, ~/ for its home.
//   - EditOrderGroups puts the groups in the order Names, those it does not name after.
//   - EditArrange puts the spaces Keys in that order, each in its group in Groups, as a drag leaves them,
//     before those it does not name; the configured spaces among them, Configs, are placed here.
type SpaceEdit struct {
	Op       string            `json:"op"`
	Key      string            `json:"key,omitempty"`
	Config   bool              `json:"config,omitempty"`
	Group    string            `json:"group,omitempty"`
	Before   string            `json:"before,omitempty"`
	Name     string            `json:"name,omitempty"`
	Dir      string            `json:"dir,omitempty"`
	Hidden   bool              `json:"hidden,omitempty"`
	Worktree string            `json:"worktree,omitempty"`
	Keys     []string          `json:"keys,omitempty"`
	Configs  []string          `json:"configs,omitempty"`
	Groups   map[string]string `json:"groups,omitempty"`
	Names    []string          `json:"names,omitempty"`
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
	EditImport      = "import"
	EditOrderGroups = "order-groups"
	EditSetDir      = "set-dir"
	EditHide        = "hide"
)

// byName is e, a hide edit, with its Key a space's name made the space's key, as `kspaces hide` names
// it: a repository's root, kept in k or configured in cfg, placed with the config's group. A key k
// keeps, or one no space is named, is left as it is.
func (e SpaceEdit) byName(k *spacesFile, cfg config.Config) SpaceEdit {
	if slices.ContainsFunc(k.Spaces, func(a AdHocSpace) bool { return a.Key() == e.Key }) {
		return e
	}
	if i := slices.IndexFunc(k.Spaces, func(a AdHocSpace) bool { return a.Root != "" && filepath.Base(a.Root) == e.Key }); i >= 0 {
		e.Key = k.Spaces[i].Root
		return e
	}
	if i := slices.IndexFunc(cfg.Spaces, func(root string) bool { return filepath.Base(root) == e.Key }); i >= 0 {
		e.Key, e.Config, e.Group = cfg.Spaces[i], true, cfg.Space[e.Key].Group
	}
	return e
}

// ErrNoSuchSpace is an edit of a space the host does not keep.
var ErrNoSuchSpace = errors.New("no such space")

// apply does e to k. configured are the roots of the configured spaces in each group, as the config puts
// them: renaming a group places each here, so it goes with the group, and a group one is in is not empty.
func (e SpaceEdit) apply(k *spacesFile, configured map[string][]string) error {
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
		var a AdHocSpace
		switch {
		case i >= 0:
			a = k.Spaces[i]
			k.Spaces = slices.Delete(k.Spaces, i, i+1)
		case e.Config:
			a = AdHocSpace{Root: e.Key, Config: true}
		default:
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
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
		if slices.Contains(k.Groups, e.Group) || len(configured[e.Group]) > 0 {
			return fmt.Errorf("there is a group %s", e.Group)
		}
		k.Groups = append(k.Groups, e.Group)
	case EditRenameGroup:
		if err := CheckGroupName(e.Name); err != nil {
			return err
		}
		if e.Name != e.Group && (slices.Contains(k.Groups, e.Name) || len(configured[e.Name]) > 0) {
			return fmt.Errorf("there is a group %s", e.Name)
		}
		for _, root := range configured[e.Group] {
			if find(root) < 0 {
				k.Spaces = append(k.Spaces, AdHocSpace{Root: root, Config: true, Group: e.Group})
			}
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
		held := slices.ContainsFunc(k.Spaces, func(a AdHocSpace) bool { return a.Group == e.Group })
		for _, root := range configured[e.Group] {
			if i := find(root); i < 0 || k.Spaces[i].Group == e.Group {
				held = true
			}
		}
		if held {
			return fmt.Errorf("the group %s holds spaces: move them out first", e.Group)
		}
		k.Groups = slices.DeleteFunc(k.Groups, func(g string) bool { return g == e.Group })
	case EditRename:
		i := find(e.Key)
		if i < 0 || k.Spaces[i].Config {
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
		if e.Name == e.Key {
			return nil
		}
		if slices.ContainsFunc(k.Spaces, func(a AdHocSpace) bool { return a.Name == e.Name && !a.Config }) {
			return fmt.Errorf("%s: %w", e.Name, ErrSpaceExists)
		}
		k.Spaces[i].Name = e.Name
		k.gone(e.Key, e.Name, time.Now())
	case EditImport:
		// An ad hoc space of a repository's name would be one session with it: the repository is kept, and
		// the ad hoc space's place forgotten, its sessions left as they are, as they are the repository's.
		k.Spaces = slices.DeleteFunc(k.Spaces, func(a AdHocSpace) bool {
			return a.Root == "" && slices.ContainsFunc(e.Keys, func(root string) bool { return filepath.Base(root) == a.Name })
		})
		// The ones with no place yet are listed first, as before, in the config's order.
		var first []AdHocSpace
		for _, root := range e.Keys {
			if i := find(root); i >= 0 {
				k.Spaces[i].Config = false
				continue
			}
			first = append(first, AdHocSpace{Root: root, Group: e.Groups[root]})
			addGroup(e.Groups[root])
		}
		k.Spaces = append(first, k.Spaces...)
		for _, g := range e.Names {
			addGroup(g)
		}
	case EditSetDir:
		i := find(e.Key)
		if i < 0 || k.Spaces[i].Config || k.Spaces[i].Root != "" {
			return fmt.Errorf("%s: %w", e.Key, ErrNoSuchSpace)
		}
		k.Spaces[i].Dir = e.Dir
	case EditHide:
		i := find(e.Key)
		switch {
		case i < 0 && e.Config:
			k.Spaces = append(k.Spaces, AdHocSpace{Root: e.Key, Config: true, Group: e.Group})
			i = len(k.Spaces) - 1
			addGroup(e.Group)
		case i < 0:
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
			a := AdHocSpace{Root: key, Config: true}
			if i := find(key); i >= 0 {
				a = k.Spaces[i]
			} else if !slices.Contains(e.Configs, key) {
				return fmt.Errorf("%s: %w", key, ErrNoSuchSpace)
			}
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
