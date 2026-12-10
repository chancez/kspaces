package spaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gittest"
	"github.com/chancez/kspaces/internal/spacestest"
)

// An ad hoc space is named as cm names a space, and is not default nor a repository's space.
func TestCheckSpaceName(t *testing.T) {
	spacestest.Keep(t, "/src/gr")
	got := map[string]bool{}
	for _, name := range []string{"scratch", "incident-123", ".dotfiles", "a.b_c", "", ".", "..", "has space", "a/b", "default", "gr", string(make([]byte, 65))} {
		got[name] = CheckSpaceName(name, true) == nil
	}
	want := map[string]bool{"scratch": true, "incident-123": true, ".dotfiles": true, "a.b_c": true, "": false, ".": false, "..": false,
		"has space": false, "a/b": false, "default": false, "gr": false, string(make([]byte, 65)): false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("valid %v, want %v", got, want)
	}
}

// A host keeps its ad hoc spaces in a file, in the order they were made, so a server started again has
// them; a second of one name is refused, and one removed is gone. Each load carries them.
func TestAdHocSpaces(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "state")
	h := NewLocalHost("", dir)
	h.load = func() HostData { return HostData{Config: &config.Config{}} }
	for _, s := range []KeptSpace{{Name: "scratch"}, {Name: "incident", Dir: "/tmp/incident"}} {
		if err := h.adHoc.add(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.adHoc.add(KeptSpace{Name: "scratch"}); !errors.Is(err, ErrSpaceExists) {
		t.Errorf("a second scratch: %v", err)
	}
	again := NewLocalHost("", dir)
	again.load = h.load
	hd, _ := again.Load(true)
	if want := []KeptSpace{{ID: "id:scratch", Name: "scratch"}, {ID: "id:incident", Name: "incident", Dir: "/tmp/incident"}}; !reflect.DeepEqual(hd.AdHoc, want) {
		t.Errorf("kept %+v, want %+v", hd.AdHoc, want)
	}
	if err := again.RemoveSpace("scratch"); err != nil {
		t.Fatal(err)
	}
	hd, _ = again.Load(true)
	if want := []KeptSpace{{ID: "id:incident", Name: "incident", Dir: "/tmp/incident"}}; !reflect.DeepEqual(hd.AdHoc, want) {
		t.Errorf("after removing scratch %+v, want %+v", hd.AdHoc, want)
	}
}

// This machine's spaces are listed in the order and the groups it keeps, each it keeps a repository where
// its root is, in its group, hidden as it is kept, an ad hoc space as a space of its one session starting
// in its directory; a repository loaded with no place kept, as one kept a moment before, comes first.
func TestKeptSpacesListed(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	sh := Shared{Config: &config.Config{},
		Spaces: []sharedSpace{{Name: "gr", Root: "/src/gr"}, {Name: "docs", Root: "/src/docs"}},
		AdHoc:  []KeptSpace{{Name: "scratch", Dir: "/tmp/scratch", Group: "home"}, {Root: "/src/gr", Group: "work", Hidden: true, HiddenWorktrees: []string{"old"}}, {Name: "notes", Hidden: true}},
		Groups: []string{"home", "work"},
	}
	snap := sh.View("")
	got := []any{snap.Spaces, snap.Others, snap.Order.Groups}
	want := []any{[]Space{
		{Name: "docs", Root: "/src/docs"},
		{Name: "scratch", Group: "home", Worktrees: []Worktree{{Session: "scratch", Path: "/tmp/scratch"}}},
		{Name: "gr", Root: "/src/gr", Group: "work", Hidden: true, HiddenWorktrees: []string{"old"}},
		{Name: "notes", Hidden: true, Worktrees: []Worktree{{Session: "notes"}}},
	}, []Space(nil), []string{"home", "work"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Another host's spaces are arranged as this machine's, its ad hoc spaces among them, each a copy of its
// one kitty session in its directory there; the provider's space of the host's sessions that is no space
// of its is one of its sessions in no space, in its home directory, after its default, its shell.
func TestHostViewsAdHoc(t *testing.T) {
	sessions := []ProviderSession{
		{ID: "w:a", Space: "media", Host: "white"},
		{ID: "w:b", Space: "scratch", Host: "white"},
		{ID: "w:c", Host: "white"},
	}
	hd := HostData{Config: &config.Config{}, AdHoc: []KeptSpace{{Name: "scratch", Dir: "/srv/scratch", Group: "lab"}, {Name: "empty"}}, Groups: []string{"lab"}}
	remotes, _ := RemoteViewsOf(map[string]RemoteHost{"white": {Data: &hd}})
	v := HostViews(nil, nil, sessions, nil, remotes)[1]
	got := []any{v.Spaces, v.Others, v.Groups}
	want := []any{[]Space{
		{Name: "scratch", Group: "lab", Worktrees: []Worktree{{Session: "white:scratch", Host: "white", Path: "/srv/scratch"}}},
		{Name: "empty", Worktrees: []Worktree{{Session: "white:empty", Host: "white"}}},
	}, []Space{{Name: "default", Worktrees: []Worktree{{Session: "white:default", Host: "white"}}},
		{Name: "media", Worktrees: []Worktree{{Session: "white:media", Host: "white"}}}}, []string{"lab"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("white\n%+v\nwant\n%+v", got, want)
	}
}

// removingHost is a Host with ad hoc spaces, which records the spaces it removes.
type removingHost struct {
	fakeHost
	removed []string
}

func (h *removingHost) RemoveSpace(name string) error {
	h.removed = append(h.removed, name)
	return nil
}

// Removing another host's ad hoc space closes its copy's kitty session here and has its host remove it,
// ending its sessions there; removing this machine's, with no provider, closes its kitty session and has
// this machine's server forget it.
func TestRemoveAdHocSpace(t *testing.T) {
	path := os.Getenv("PATH")
	white := &removingHost{fakeHost: fakeHost{data: HostData{AdHoc: []KeptSpace{{Name: "scratch"}}}}}
	UseRemotes(func(string, config.HostSettings) Host { return white })
	t.Cleanup(func() { UseRemotes(nil) })
	here := &removingHost{fakeHost: fakeHost{data: HostData{AdHoc: []KeptSpace{{Name: "notes"}}}}}
	UseHost(here)
	t.Cleanup(func() { UseHost(nil) })
	cfg := config.Config{Hosts: map[string]config.HostSettings{"white": {}}}

	plans := map[string]SpaceRemoval{}
	var closed []string
	for _, ref := range []string{"white:scratch", "notes"} {
		// A kitty of the space's one window, which closing it empties.
		dir := t.TempDir()
		calls := fakeKittenLs(t, dir, `[{"tabs": [{"windows": [{"id": 10, "session_name": "`+ref+`"}]}]}]`)
		t.Setenv("PATH", dir+string(os.PathListSeparator)+path)
		defer func() {
			for _, c := range calls() {
				if strings.Contains(c, "close-window") {
					closed = append(closed, c)
				}
			}
		}()
		plan, err := PlanSpaceRemoval(cfg, ref)
		if err != nil {
			t.Fatal(err)
		}
		plans[ref] = plan
		if err := RemoveSpace(cfg, ref, FateEnd); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]SpaceRemoval{
		"white:scratch": {Ref: "white:scratch", Name: "scratch", Host: "white", AdHoc: true, Sessions: []string{"white:scratch"}, Fates: []Fate{FateEnd}},
		"notes":         {Ref: "notes", Name: "notes", AdHoc: true, Sessions: []string{"notes"}, Fates: []Fate{FateEnd}},
	}
	if !reflect.DeepEqual(plans, want) {
		t.Errorf("plans\n%+v\nwant\n%+v", plans, want)
	}
	if got := [][]string{white.removed, here.removed}; !reflect.DeepEqual(got, [][]string{{"scratch"}, {"notes"}}) {
		t.Errorf("removed %q", got)
	}
	t.Cleanup(func() {
		want := []string{"@ close-window --ignore-no-match --match session:^notes$", "@ close-window --ignore-no-match --match session:^white:scratch$"}
		if !reflect.DeepEqual(closed, want) {
			t.Errorf("closed %q, want %q", closed, want)
		}
	})
}

// The repositories this machine's server keeps are its repositories' spaces, in order, named as it keeps
// them, its ad hoc spaces left out.
func TestRepos(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateDir)
	h := NewLocalHost("", filepath.Join(stateDir, "kspaces"))
	for _, a := range []KeptSpace{{Name: "kitty", Root: "/src/kitty"}, {Name: "scratch"}, {Name: "api", Root: "/src/server"}} {
		if err := h.adHoc.add(a); err != nil {
			t.Fatal(err)
		}
	}
	got := []any{Repos(), SpaceName("/src/kitty"), SpaceName("/src/server"), SpaceName("/src/other")}
	if want := []any{[]string{"/src/kitty", "/src/server"}, "kitty", "api", "other"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The host checks a space made on it as its own: an ad hoc space's directory, ~/ for its home, must be
// one, kept absolute; a repository's root is the top of the repository a path is in, and one named as an
// ad hoc space there is refused.
func TestNewSpaceChecked(t *testing.T) {
	home, cfgDir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := gittest.New(t)
	r.Commit("first")
	h := NewLocalHost("", t.TempDir())
	h.load = func() HostData { return HostData{Config: &config.Config{}} }
	var got []string
	for _, a := range []KeptSpace{
		{Name: "notes", Dir: "~/notes"},
		{Name: "typo", Dir: "~/nope"},
		{Name: filepath.Base(r.Dir)},
		{Root: r.Dir},
		{Root: "relative/thing"},
	} {
		_, err := h.NewSpace(a)
		got = append(got, fmt.Sprint(err))
	}
	got = append(got, fmt.Sprint(h.adHoc.list()))
	want := []string{
		"<nil>",
		"~/nope is not a directory",
		"<nil>",
		filepath.Base(r.Dir) + ": there is a space of that name",
		"relative/thing is not a directory",
		fmt.Sprint([]KeptSpace{{ID: "id:notes", Name: "notes", Dir: filepath.Join(home, "notes")}, {ID: "id:" + filepath.Base(r.Dir), Name: filepath.Base(r.Dir)}}),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A space made for a directory in a repository is that repository's, a space already when it is one; for
// any other directory it is an ad hoc space starting there, named after it but for a name given.
func TestNewSpaceDetectsRepository(t *testing.T) {
	home, cfgDir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"notes", "mail"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r := gittest.New(t)
	r.Commit("first")
	if err := os.MkdirAll(filepath.Join(r.Dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	UseHost(nil)
	defer UseHost(nil)
	var got []KeptSpace
	for _, a := range []KeptSpace{
		{Dir: filepath.Join(r.Dir, "sub"), Group: "work"},
		{Dir: r.Dir},
		{Dir: "~/notes"},
		{Name: "inbox", Dir: "~/mail"},
	} {
		made, err := ThisHost().NewSpace(a)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, made)
	}
	want := []KeptSpace{
		{Name: filepath.Base(r.Dir), Root: r.Dir, Group: "work"},
		{Name: filepath.Base(r.Dir), Root: r.Dir},
		{Name: "notes", Dir: filepath.Join(home, "notes")},
		{Name: "inbox", Dir: filepath.Join(home, "mail")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("made %+v\nwant %+v", got, want)
	}
}

// A host given a new directory for one of its ad hoc spaces checks it as its own, ~/ its home, and keeps it
// absolute.
func TestSetDirChecked(t *testing.T) {
	home, cfgDir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	UseHost(nil)
	defer UseHost(nil)
	if _, err := ThisHost().NewSpace(KeptSpace{Name: "scratch"}); err != nil {
		t.Fatal(err)
	}
	refused := ThisHost().EditSpaces(SpaceEdit{Op: EditSetDir, Key: "scratch", Dir: "~/nope"})
	if err := ThisHost().EditSpaces(SpaceEdit{Op: EditSetDir, Key: "scratch", Dir: "~/notes"}); err != nil {
		t.Fatal(err)
	}
	hd, _ := ThisHost().Load(false)
	got := []any{fmt.Sprint(refused), hd.AdHoc}
	if want := []any{"~/nope is not a directory", []KeptSpace{{ID: "id:scratch", Name: "scratch", Dir: filepath.Join(home, "notes")}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// An ad hoc space of a repository's name is left out of the list, the repository kept: its one session is
// the repository's main worktree's, which would be listed twice.
func TestKeptAdHocOfRepositoryName(t *testing.T) {
	loaded := []Space{{Name: "kspaces", Root: "/src/kspaces", Worktrees: []Worktree{{Session: "kspaces", Path: "/src/kspaces"}}}}
	kept := []KeptSpace{{ID: "a", Name: "kspaces", Dir: "/src/kspaces"}, {ID: "b", Root: "/src/kspaces", Group: "tools"}, {ID: "c", Name: "notes"}}
	got := arrangeSpaces(loaded, kept, "")
	want := []Space{
		{ID: "b", Name: "kspaces", Root: "/src/kspaces", Group: "tools", Worktrees: []Worktree{{Session: "kspaces", Path: "/src/kspaces"}}},
		{ID: "c", Name: "notes", Worktrees: []Worktree{{Session: "notes"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// A space is written as one kind of entry, its directory, a repository's marked so, and its name but for
// a repository named after its directory, and read back as it was; one written before, a repository by
// its root, reads the same.
func TestAdHocSpaceJSON(t *testing.T) {
	spaces := []KeptSpace{{ID: "x7k2", Name: "notes", Dir: "/tmp/notes", Group: "home"}, {Name: "gr", Root: "/src/gr", Group: "work", Hidden: true, HiddenWorktrees: []string{"old"}}, {Name: "api", Root: "/src/server"}}
	b, err := json.Marshal(spaces)
	if err != nil {
		t.Fatal(err)
	}
	var back, old []KeptSpace
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`[{"id":"x7k2","name":"notes","dir":"/tmp/notes","group":"home"},{"root":"/src/gr","group":"work","hidden":true,"hidden_worktrees":["old"]},{"name":"api","dir":"/src/server","repo":true}]`), &old); err != nil {
		t.Fatal(err)
	}
	got := []any{string(b), back, old}
	want := []any{`[{"id":"x7k2","name":"notes","dir":"/tmp/notes","group":"home"},{"dir":"/src/gr","repo":true,"group":"work","hidden":true,"hidden_worktrees":["old"]},{"name":"api","dir":"/src/server","repo":true}]`, spaces, spaces}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// A host starting rewrites its spaces file as it writes it now: a repository by its root, or marked as
// the config's, as a repository's directory, spaces alone, from before groups, with their groups, and a
// space with no ID given one. One written so already, and one it cannot read, are left as they are.
func TestMigrateSpacesFile(t *testing.T) {
	var got []string
	for _, old := range []string{
		`{"spaces":[{"root":"/src/gr","group":"work","config":true},{"name":"notes","dir":"/tmp/notes"},{"name":"api","root":"/src/server"}],"groups":["work"]}`,
		`[{"root":"/src/gr"}]`,
		`{"spaces":[{"dir":"/src/gr","repo":true}]}`,
		`{"spaces":[{"id":"kept","dir":"/src/gr","repo":true}]}`,
		`not json`,
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "spaces.json")
		if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		NewLocalHost("", dir)
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(b))
	}
	want := []string{
		`{"spaces":[{"id":"id:/src/gr","dir":"/src/gr","repo":true,"group":"work"},{"id":"id:notes","name":"notes","dir":"/tmp/notes"},{"id":"id:/src/server","name":"api","dir":"/src/server","repo":true}],"groups":["work"]}`,
		`{"spaces":[{"id":"id:/src/gr","dir":"/src/gr","repo":true}]}`,
		`{"spaces":[{"id":"id:/src/gr","dir":"/src/gr","repo":true}]}`,
		`{"spaces":[{"id":"kept","dir":"/src/gr","repo":true}]}`,
		`not json`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
