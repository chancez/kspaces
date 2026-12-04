package spaces

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/state"
)

// The spaces a host keeps, see KeptSpace, are the only spaces: the repositories among them are what every
// command finds a space or a worktree in, see Repos, and every space is listed in the order and the groups
// the host keeps, see arrangeSpaces.

// kept is this machine's spaces file as last read, see keptRepos.
var kept struct {
	mu    sync.Mutex
	path  string
	stamp stamp
	roots []string
	names map[string]string
	// ids are every space's ID, by its name.
	ids map[string]string
}

// keptRepos are the roots of the repositories this machine's spaces file holds, see NewLocalHost, and
// their names, by root, read again when the file changed.
func keptRepos() ([]string, map[string]string) {
	roots, names, _ := keptSpaces()
	return roots, names
}

// keptSpaces is keptRepos, and the IDs of every space the file holds, by name.
func keptSpaces() ([]string, map[string]string, map[string]string) {
	dir, err := state.Dir()
	if err != nil {
		return nil, nil, nil
	}
	path := filepath.Join(dir, "spaces.json")
	now := fileStamp(path)
	kept.mu.Lock()
	defer kept.mu.Unlock()
	if kept.path == path && kept.stamp == now && now != (stamp{}) {
		return kept.roots, kept.names, kept.ids
	}
	kept.path, kept.stamp, kept.roots, kept.names, kept.ids = path, now, nil, map[string]string{}, map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil
	}
	var f spacesFile
	if json.Unmarshal(b, &f) != nil {
		return nil, nil, nil
	}
	for _, a := range f.Spaces {
		if a.ID != "" {
			kept.ids[a.Name] = a.ID
		}
		if a.Root != "" {
			kept.roots = append(kept.roots, a.Root)
			kept.names[a.Root] = a.Name
		}
	}
	return kept.roots, kept.names, kept.ids
}

// Repos are the roots of the repositories this machine keeps as spaces, in order.
func Repos() []string {
	roots, _ := keptRepos()
	return slices.Clone(roots)
}

// SpaceName is the name of this machine's space at root: the one it keeps, else its directory's.
func SpaceName(root string) string {
	_, names := keptRepos()
	return cmp.Or(names[root], filepath.Base(root))
}

// repoNames are the names of the repositories' spaces this machine keeps.
func repoNames() []string {
	var out []string
	for _, root := range Repos() {
		out = append(out, SpaceName(root))
	}
	return out
}

// arrangeSpaces is loaded, the repositories a host lists with their worktrees, and its ad hoc spaces, in
// the order and the groups kept says, see KeptSpace: a repository where its root is, an ad hoc space as a
// space of its one session, starting in its directory, named after host for another host's, see CopyName;
// a repository loaded that kept has no place for, as one kept a moment before, first, in no group. An ad hoc space of a repository's name is left out:
// its one session is that repository's main worktree's, so the two would be one session listed twice, and
// the repository is what it is.
func arrangeSpaces(loaded []Space, kept []KeptSpace, host string) []Space {
	placed := map[string]KeptSpace{}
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
			out = append(out, s)
		}
	}
	for _, a := range kept {
		if a.Root == "" && repos[a.Name] {
			logs.Debug("an ad hoc space of a repository's name", "space", a.Name, "host", host)
			continue
		}
		if a.Root == "" {
			out = append(out, Space{ID: a.ID, Name: a.Name, Group: a.Group, Hidden: a.Hidden, Worktrees: []Worktree{{Session: copyOf(host, a.Name), Host: host, Path: a.Dir}}})
			continue
		}
		if i := slices.IndexFunc(loaded, func(s Space) bool { return s.Root == a.Root }); i >= 0 {
			s := loaded[i]
			s.ID, s.Group, s.Hidden, s.HiddenWorktrees = a.ID, a.Group, a.Hidden, a.HiddenWorktrees
			out = append(out, s)
		}
	}
	return out
}
