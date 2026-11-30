package spaces

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/state"
)

// The spaces a host keeps, see AdHocSpace, are first class: repositories added to it are spaces as the
// config's are, to every command, see config.KeptRoots, and every space, configured or kept, is listed
// in the order and the groups the host keeps, see arrangeSpaces.

func init() {
	config.KeptRoots = keptRoots
}

// keptRoots are the repositories this machine's spaces file holds, see NewLocalHost, read as it is now.
func keptRoots() []string {
	dir, err := state.Dir()
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "spaces.json"))
	if err != nil {
		return nil
	}
	var f spacesFile
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	var out []string
	for _, a := range f.Spaces {
		if a.Root != "" && !a.Config {
			out = append(out, a.Root)
		}
	}
	return out
}

// arrangeSpaces is loaded, the repositories a host lists with their worktrees, configured or kept, and its
// ad hoc spaces, in the order and the groups kept says, see AdHocSpace: first the configured spaces kept
// has no place for, in the config's order, each in the config's group, groupOf says; then each kept, a
// repository where its root is, an ad hoc space as a space of its one session, starting in its directory,
// named after host for another host's, see CopyName. An ad hoc space of a repository's name is left out:
// its one session is that repository's main worktree's, so the two would be one session listed twice, and
// the repository is what it is.
func arrangeSpaces(loaded []Space, kept []AdHocSpace, host string, groupOf func(name string) string) []Space {
	placed := map[string]AdHocSpace{}
	for _, a := range kept {
		if a.Root != "" {
			placed[a.Root] = a
		}
	}
	repos := map[string]bool{}
	for _, s := range loaded {
		repos[s.Name] = true
	}
	var out []Space
	for _, s := range loaded {
		if _, ok := placed[s.Root]; !ok {
			s.Group = groupOf(s.Name)
			out = append(out, s)
		}
	}
	for _, a := range kept {
		if a.Root == "" && repos[a.Name] {
			logs.Debug("an ad hoc space of a repository's name", "space", a.Name, "host", host)
			continue
		}
		if a.Root == "" {
			out = append(out, Space{Name: a.Name, Group: a.Group, Hidden: a.Hidden, Worktrees: []Worktree{{Session: copyOf(host, a.Name), Host: host, Path: a.Dir}}})
			continue
		}
		if i := slices.IndexFunc(loaded, func(s Space) bool { return s.Root == a.Root }); i >= 0 {
			s := loaded[i]
			s.Group, s.Hidden, s.HiddenWorktrees = a.Group, a.Hidden, a.HiddenWorktrees
			out = append(out, s)
		}
	}
	return out
}

// groupOrder is the order of the groups: those kept, see SpaceEdit, then the config's it does not.
func groupOrder(kept, configured []string) []string {
	out := slices.Clone(kept)
	for _, g := range configured {
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}
