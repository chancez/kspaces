package spaces

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// An ad hoc space is one made as it is needed, with a name and a directory to start in, and no repository
// or config behind it: `scratch`, `incident-123`. Its host's server keeps it, see docs/server.md, so every
// machine sees it, and its one kitty session, named after it, is opened and shared as a worktree's is. The
// provider's sessions in it are filed in its space of the same name, as kspaces_space says; a space the
// provider has that no repository's or ad hoc space is named after is listed as an ad hoc space too.

// KeptSpace is a space its host's server keeps, in the order the sidebar lists them: its name, and an ad
// hoc space's directory its windows start in, empty for the home directory, or a repository's root; and
// the group it is in, empty for none. A repository's name is its directory's unless it was renamed.
type KeptSpace struct {
	// ID is the space's for as long as the host keeps it, see NewSpaceID.
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Root  string `json:"root,omitempty"`
	Dir   string `json:"dir,omitempty"`
	Group string `json:"group,omitempty"`
	// Hidden is listed apart, under the hidden spaces' header, see BuildRows, and keeps its group and its
	// place for when it is shown again.
	Hidden bool `json:"hidden,omitempty"`
	// HiddenWorktrees are a repository's linked worktrees, by directory name, listed folded at the end of
	// its worktrees, see BuildRows.
	HiddenWorktrees []string `json:"hidden_worktrees,omitempty"`
}

// Key names a, as SpaceEdit does: a repository's root, else its name.
func (a KeptSpace) Key() string { return cmp.Or(a.Root, a.Name) }

// adHocJSON is how a space is written, in a spaces file and to other machines: its name and its
// directory, which with Repo is the top of a repository, the space being that repository, as it was found
// when the space was made, and else is where an ad hoc space starts. A repository's name missing, as before
// it could be renamed, is its directory's. Root is how a repository was written before.
type adHocJSON struct {
	ID              string   `json:"id,omitempty"`
	Name            string   `json:"name,omitempty"`
	Dir             string   `json:"dir,omitempty"`
	Repo            bool     `json:"repo,omitempty"`
	Root            string   `json:"root,omitempty"`
	Group           string   `json:"group,omitempty"`
	Hidden          bool     `json:"hidden,omitempty"`
	HiddenWorktrees []string `json:"hidden_worktrees,omitempty"`
}

// MarshalJSON writes a as one kind of entry, see adHocJSON.
func (a KeptSpace) MarshalJSON() ([]byte, error) {
	j := adHocJSON{ID: a.ID, Name: a.Name, Dir: a.Dir, Group: a.Group, Hidden: a.Hidden, HiddenWorktrees: a.HiddenWorktrees}
	if a.Root != "" {
		j.Dir, j.Repo = a.Root, true
		// Its directory's, as it reads back.
		if a.Name == filepath.Base(a.Root) {
			j.Name = ""
		}
	}
	return json.Marshal(j)
}

// UnmarshalJSON reads a as MarshalJSON writes it, or with the root a repository had before.
func (a *KeptSpace) UnmarshalJSON(b []byte) error {
	var j adHocJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	*a = KeptSpace{ID: j.ID, Name: j.Name, Dir: j.Dir, Root: j.Root, Group: j.Group, Hidden: j.Hidden, HiddenWorktrees: j.HiddenWorktrees}
	if j.Repo && j.Root == "" {
		a.Root, a.Dir = j.Dir, ""
	}
	if a.Root != "" {
		a.Name = cmp.Or(a.Name, filepath.Base(a.Root))
	}
	return nil
}

// adHocName is what an ad hoc space can be called: as cm takes a space's name, letters, digits, `.`, `_`
// and `-`, not `.` or `..`, so its sessions can be filed under it.
var adHocName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// CheckSpaceName says what is wrong with name as a space's: one cm would refuse, default, which every host
// has, or, here, the name of a repository's space this machine keeps.
func CheckSpaceName(name string, here bool) error {
	switch {
	case !adHocName.MatchString(name) || name == "." || name == "..":
		return fmt.Errorf("%q: a space's name is letters, digits, '.', '_' and '-'", name)
	case name == defaultSpace:
		return fmt.Errorf("%s is every host's own", name)
	}
	if here && slices.Contains(repoNames(), name) {
		return fmt.Errorf("%s is a repository's space", name)
	}
	return nil
}

// CheckGroupName says what is wrong with name as a group's: empty, or more than a line.
func CheckGroupName(name string) error {
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\n\r\t") || len(name) > 64 {
		return fmt.Errorf("%q: a group's name is one line, up to 64 characters", name)
	}
	return nil
}

// spacesFile is what a host's spaces file holds: its spaces, in order, and its groups, in order. A file
// from before groups is the spaces alone.
type spacesFile struct {
	Spaces []KeptSpace `json:"spaces"`
	Groups []string    `json:"groups,omitempty"`
	// Gone are the ad hoc spaces renamed or removed lately, see SpaceGone.
	Gone []SpaceGone `json:"gone,omitempty"`
}

// SpaceGone is an ad hoc space a host renamed, to To, or removed, To empty, so every machine showing it,
// the host too, follows, see followGone. Kept until a space takes the name again, the last goneKept of
// them.
type SpaceGone struct {
	Name string    `json:"name"`
	To   string    `json:"to,omitempty"`
	At   time.Time `json:"at"`
	// Linked are a renamed repository's linked worktrees, by directory name, whose sessions, NAME@DIR,
	// follow it too.
	Linked []string `json:"linked,omitempty"`
}

// goneKept is how many renamed or removed spaces a host keeps saying so of.
const goneKept = 64

// gone records that the space name went, renamed to to or removed, and that to, a name a space has now,
// is not gone.
func (k *spacesFile) gone(name, to string, at time.Time) {
	k.Gone = slices.DeleteFunc(k.Gone, func(g SpaceGone) bool { return g.Name == name || to != "" && g.Name == to })
	k.Gone = append(k.Gone, SpaceGone{Name: name, To: to, At: at})
	if len(k.Gone) > goneKept {
		k.Gone = k.Gone[len(k.Gone)-goneKept:]
	}
}

// adHocStore is the spaces and groups a host keeps, in a file, "" for none, as in tests.
type adHocStore struct {
	mu   sync.Mutex
	path string
	kept spacesFile
	read bool
	// stamp is the file's when it was read, see stamp.
	stamp stamp
}

// load reads the file, the first time and whenever it changed since.
func (s *adHocStore) load() {
	if s.path == "" {
		s.read = true
		return
	}
	now := fileStamp(s.path)
	if s.read && now == s.stamp {
		return
	}
	s.read, s.stamp, s.kept = true, now, spacesFile{}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	if json.Unmarshal(b, &s.kept) != nil {
		s.kept = spacesFile{}
		_ = json.Unmarshal(b, &s.kept.Spaces)
	}
}

// migrate rewrites the file as write writes it, when it was written another way: a repository by its
// root, the spaces alone, as before groups, or a space with no ID, as before IDs. A file it cannot read
// is left as it is.
func (s *adHocStore) migrate() error {
	if s.path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := lockFile(s.path)
	if err != nil {
		return err
	}
	defer unlock()
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var k spacesFile
	if json.Unmarshal(b, &k) != nil {
		k = spacesFile{}
		if err := json.Unmarshal(b, &k.Spaces); err != nil {
			return fmt.Errorf("%s: %w", s.path, err)
		}
	}
	giveIDs(k.Spaces)
	if now, err := json.Marshal(k); err != nil || bytes.Equal(now, b) {
		return err
	}
	if err := s.write(k); err != nil {
		return err
	}
	s.read = false
	return nil
}

// list is the spaces kept, in order.
func (s *adHocStore) list() []KeptSpace {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return slices.Clone(s.kept.Spaces)
}

// groups is the groups kept, in order.
// goneList is the spaces gone lately, see SpaceGone.
func (s *adHocStore) goneList() []SpaceGone {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return slices.Clone(s.kept.Gone)
}

func (s *adHocStore) groups() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return slices.Clone(s.kept.Groups)
}

// ErrSpaceExists is an ad hoc space made again.
var ErrSpaceExists = errors.New("there is a space of that name")

// add keeps a, last, refusing one of a key or a name already kept.
func (s *adHocStore) add(a KeptSpace) error {
	return s.edit(func(k *spacesFile) error {
		if slices.ContainsFunc(k.Spaces, func(o KeptSpace) bool { return o.Key() == a.Key() || o.Name == a.Name }) {
			return fmt.Errorf("%s: %w", a.Name, ErrSpaceExists)
		}
		k.Spaces = append(k.Spaces, a)
		// A space of a name gone before is not that one.
		k.Gone = slices.DeleteFunc(k.Gone, func(g SpaceGone) bool {
			return g.Name == a.Name
		})
		if a.Group != "" && !slices.Contains(k.Groups, a.Group) {
			k.Groups = append(k.Groups, a.Group)
		}
		return nil
	})
}

// remove forgets the space name, and says whether it was kept.
func (s *adHocStore) remove(name string) (bool, error) {
	var had bool
	err := s.edit(func(k *spacesFile) error {
		n := len(k.Spaces)
		k.Spaces = slices.DeleteFunc(k.Spaces, func(o KeptSpace) bool { return o.Root == "" && o.Name == name })
		if had = len(k.Spaces) < n; had {
			k.gone(name, "", time.Now())
		}
		return nil
	})
	return had, err
}

// edit has f change what is kept, as the file has it now, and writes it, by a rename, unless f fails; under
// the file's lock, so another process changing it waits. A space f adds is given an ID.
func (s *adHocStore) edit(f func(k *spacesFile) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		unlock, err := lockFile(s.path)
		if err != nil {
			return err
		}
		defer unlock()
	}
	s.load()
	k := spacesFile{Spaces: slices.Clone(s.kept.Spaces), Groups: slices.Clone(s.kept.Groups), Gone: slices.Clone(s.kept.Gone)}
	if err := f(&k); err != nil {
		return err
	}
	giveIDs(k.Spaces)
	if err := s.write(k); err != nil {
		return err
	}
	s.kept = k
	if s.path != "" {
		s.stamp = fileStamp(s.path)
	}
	return nil
}

// write replaces the file with k, by a rename.
func (s *adHocStore) write(k spacesFile) error {
	if s.path == "" {
		return nil
	}
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", s.path, os.Getpid())
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// moveSpaceOnHost moves the provider's sessions in the space old, on the host it runs on, to new, which
// the provider makes, and has it remove old: a space renamed takes its sessions along.
func moveSpaceOnHost(cfg config.Config, old, new string) error {
	caps := ProviderCapabilities(cfg.Provider)
	if !caps[CapList] || !caps[CapMove] {
		return nil
	}
	st, err := listSessions(cfg.Provider, nil)
	if err != nil {
		return err
	}
	var in []ProviderSession
	for _, s := range st.Sessions {
		if s.Host == "" && s.SpaceName() == old {
			in = append(in, s)
		}
	}
	if err := MoveSessions(cfg.Provider, new, in...); err != nil {
		return err
	}
	if caps[CapRemoveSpace] && slices.Contains(st.Spaces, old) {
		return RemoveProviderSpace(cfg.Provider, old)
	}
	return nil
}

// endSpaceOnHost ends the provider's sessions in the space name, on the host it runs on, and has the
// provider remove the space, as removing an ad hoc space does there: no window here shows them.
func endSpaceOnHost(cfg config.Config, name string) error {
	if len(cfg.Provider) == 0 {
		return nil
	}
	caps := ProviderCapabilities(cfg.Provider)
	var errs []error
	// Only a space the provider has: removing this machine's ends its sessions and the space before.
	has := true
	if caps[CapList] {
		st, err := listSessions(cfg.Provider, nil)
		if err != nil {
			return err
		}
		var in []ProviderSession
		for _, s := range st.Sessions {
			if s.Host == "" && s.SpaceName() == name {
				in = append(in, s)
			}
		}
		errs = append(errs, ApplyFate(cfg.Provider, caps, FateEnd, in))
		has = slices.Contains(st.Spaces, name)
	}
	if caps[CapRemoveSpace] && has {
		errs = append(errs, RemoveProviderSpace(cfg.Provider, name))
	}
	return errors.Join(errs...)
}

// AdHocDir is dir, as typed, as this machine's ad hoc space starts in it: absolute, ~/ expanded, and a
// directory; empty stays empty, for the home directory.
func AdHocDir(dir string) (string, error) {
	if dir = strings.TrimSpace(dir); dir == "" {
		return "", nil
	}
	abs, err := filepath.Abs(expandHome(dir))
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return abs, nil
}

// AskNewSpace opens the form that makes an ad hoc space on host, empty for this machine, in group, empty
// for none, in a popup as NewWorktree's.
func AskNewSpace(cfg config.Config, st kitty.State, host, group string) error {
	args := []string{"new-space"}
	if group != "" {
		args = append(args, "--group", group)
	}
	if host != "" {
		args = append(args, host+":")
	}
	return launchForm(cfg, st, formPanel, args...)
}

// MadeWorktree is the worktree to open of made, a space host, "" for this machine, just kept for a
// directory, dir: for a repository the worktree holding dir, else its main one, for an ad hoc space its
// one session, starting in its directory. Another host's as its server has it now.
func MadeWorktree(cfg config.Config, host string, made KeptSpace, dir string) (Worktree, error) {
	if host != "" {
		return FindCopy(cfg, host, made.Name)
	}
	if made.Root == "" {
		return AdHocWorktree("", made.Name, made.Dir), nil
	}
	// Found among the repositories kept, which have it now, see Repos.
	if dir != "" {
		if _, wt, err := FindWorktree(cfg, expandHome(dir)); err == nil {
			return wt, nil
		}
	}
	_, wt, err := FindWorktree(cfg, made.Root)
	return wt, err
}

// RepoOf is the main worktree of the repository dir, as typed, is in, ok false for none.
func RepoOf(dir string) (string, bool) {
	abs, err := filepath.Abs(expandHome(strings.TrimSpace(dir)))
	if err != nil {
		return "", false
	}
	top, err := repoRoot(abs)
	return top, err == nil
}

// AdHocWorktree is the one worktree of host's ad hoc space name, starting in dir, as OpenWorktree opens it.
func AdHocWorktree(host, name, dir string) Worktree {
	return Worktree{Session: copyOf(host, name), Host: host, Path: dir}
}

// OpenAdHoc switches to wt's kitty session from where kspaces runs, opening it if need be, as
// OpenWorktree does: an ad hoc space's, this machine's or another host's.
func OpenAdHoc(cfg config.Config, wt Worktree) error {
	st, err := term.LoadState(term.Current().Self())
	if err != nil {
		return err
	}
	return OpenWorktree(cfg, st, wt, OpenOptions{})
}
