package spaces

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/config"
)

// Each edit changes the spaces and groups a host keeps as it says, or refuses with nothing changed: a
// space placed in a group goes before the one named, else last, a configured one held here by its root; a
// group renamed takes its spaces along, the configured ones the config puts in it too; one with spaces
// is not removed; a space renamed keeps its place.
func TestSpaceEdits(t *testing.T) {
	configured := map[string][]string{"work": {"/src/gr"}}
	start := spacesFile{Spaces: []AdHocSpace{{Name: "notes"}, {Name: "scratch", Group: "home"}}, Groups: []string{"home"}}
	type step struct {
		edit SpaceEdit
		want spacesFile
		err  string
	}
	for _, s := range []step{
		{SpaceEdit{Op: EditPlace, Key: "scratch", Before: "notes"}, spacesFile{Spaces: []AdHocSpace{{Name: "scratch"}, {Name: "notes"}}, Groups: []string{"home"}}, ""},
		{SpaceEdit{Op: EditPlace, Key: "notes", Group: "new"}, spacesFile{Spaces: []AdHocSpace{{Name: "scratch", Group: "home"}, {Name: "notes", Group: "new"}}, Groups: []string{"home", "new"}}, ""},
		{SpaceEdit{Op: EditPlace, Key: "/src/gr", Config: true, Group: "home", Before: "scratch"}, spacesFile{Spaces: []AdHocSpace{{Name: "notes"}, {Root: "/src/gr", Config: true, Group: "home"}, {Name: "scratch", Group: "home"}}, Groups: []string{"home"}}, ""},
		{SpaceEdit{Op: EditPlace, Key: "nope"}, start, "nope: no such space"},
		{SpaceEdit{Op: EditNewGroup, Group: "play"}, spacesFile{Spaces: start.Spaces, Groups: []string{"home", "play"}}, ""},
		{SpaceEdit{Op: EditNewGroup, Group: "work"}, start, "there is a group work"},
		{SpaceEdit{Op: EditNewGroup, Group: " "}, start, `" ": a group's name is one line, up to 64 characters`},
		{SpaceEdit{Op: EditRenameGroup, Group: "home", Name: "house"}, spacesFile{Spaces: []AdHocSpace{{Name: "notes"}, {Name: "scratch", Group: "house"}}, Groups: []string{"house"}}, ""},
		{SpaceEdit{Op: EditRenameGroup, Group: "work", Name: "job"}, spacesFile{Spaces: []AdHocSpace{{Name: "notes"}, {Name: "scratch", Group: "home"}, {Root: "/src/gr", Config: true, Group: "job"}}, Groups: []string{"home", "job"}}, ""},
		{SpaceEdit{Op: EditRenameGroup, Group: "home", Name: "work"}, start, "there is a group work"},
		{SpaceEdit{Op: EditRemoveGroup, Group: "home"}, start, "the group home holds spaces: move them out first"},
		{SpaceEdit{Op: EditRemoveGroup, Group: "work"}, start, "the group work holds spaces: move them out first"},
		{SpaceEdit{Op: EditRename, Key: "notes", Name: "journal"}, spacesFile{Spaces: []AdHocSpace{{Name: "journal"}, {Name: "scratch", Group: "home"}}, Groups: []string{"home"},
			Gone: []SpaceGone{{Name: "notes", To: "journal"}}}, ""},
		{SpaceEdit{Op: EditRename, Key: "notes", Name: "scratch"}, start, "scratch: there is a space of that name"},
		{SpaceEdit{Op: EditRename, Key: "notes", Name: "notes"}, start, ""},
		{SpaceEdit{Op: EditArrange, Keys: []string{"/src/gr", "scratch"}, Configs: []string{"/src/gr"}, Groups: map[string]string{"/src/gr": "work", "scratch": "play"}},
			spacesFile{Spaces: []AdHocSpace{{Root: "/src/gr", Config: true, Group: "work"}, {Name: "scratch", Group: "play"}, {Name: "notes"}}, Groups: []string{"home", "work", "play"}}, ""},
		{SpaceEdit{Op: EditArrange, Keys: []string{"/src/kitty"}}, start, "/src/kitty: no such space"},
		{SpaceEdit{Op: EditForget, Key: "notes"}, spacesFile{Spaces: []AdHocSpace{{Name: "scratch", Group: "home"}}, Groups: []string{"home"}}, ""},
		{SpaceEdit{Op: EditForget, Key: "nope"}, start, "nope: no such space"},
		{SpaceEdit{Op: EditSetDir, Key: "notes", Dir: "/srv/notes"}, spacesFile{Spaces: []AdHocSpace{{Name: "notes", Dir: "/srv/notes"}, {Name: "scratch", Group: "home"}}, Groups: []string{"home"}}, ""},
		{SpaceEdit{Op: EditSetDir, Key: "/src/gr", Dir: "/srv"}, start, "/src/gr: no such space"},
		{SpaceEdit{Op: EditHide, Key: "scratch", Hidden: true}, spacesFile{Spaces: []AdHocSpace{{Name: "notes"}, {Name: "scratch", Group: "home", Hidden: true}}, Groups: []string{"home"}}, ""},
		{SpaceEdit{Op: EditHide, Key: "/src/gr", Config: true, Group: "work", Hidden: true},
			spacesFile{Spaces: []AdHocSpace{{Name: "notes"}, {Name: "scratch", Group: "home"}, {Root: "/src/gr", Config: true, Group: "work", Hidden: true}}, Groups: []string{"home", "work"}}, ""},
		{SpaceEdit{Op: EditHide, Key: "nope", Hidden: true}, start, "nope: no such space"},
		{SpaceEdit{Op: EditHide, Key: "scratch", Worktree: "dev", Hidden: true},
			spacesFile{Spaces: []AdHocSpace{{Name: "notes"}, {Name: "scratch", Group: "home", HiddenWorktrees: []string{"dev"}}}, Groups: []string{"home"}}, ""},
		{SpaceEdit{Op: EditHide, Key: "scratch", Worktree: "dev"}, start, ""},
		{SpaceEdit{Op: EditOrderGroups, Names: []string{"work", "home"}}, spacesFile{Spaces: start.Spaces, Groups: []string{"work", "home"}}, ""},
		{SpaceEdit{Op: EditImport, Keys: []string{"/src/gr", "/src/kitty"}, Groups: map[string]string{"/src/kitty": "work"}, Names: []string{"work", "play"}},
			spacesFile{Spaces: []AdHocSpace{{Root: "/src/gr"}, {Root: "/src/kitty", Group: "work"}, {Name: "notes"}, {Name: "scratch", Group: "home"}}, Groups: []string{"home", "work", "play"}}, ""},
		// An ad hoc space of an imported repository's name is forgotten.
		{SpaceEdit{Op: EditImport, Keys: []string{"/src/notes"}},
			spacesFile{Spaces: []AdHocSpace{{Root: "/src/notes"}, {Name: "scratch", Group: "home"}}, Groups: []string{"home"}}, ""},
	} {
		k := spacesFile{Spaces: append([]AdHocSpace(nil), start.Spaces...), Groups: append([]string(nil), start.Groups...)}
		s0 := k
		err := s.edit.apply(&k, configured)
		got := ""
		if err != nil {
			got = err.Error()
			k = s0
		}
		for i := range k.Gone {
			k.Gone[i].At = time.Time{}
		}
		if got != s.err || !reflect.DeepEqual(k, s.want) {
			t.Errorf("%+v: %+v, %q\nwant %+v, %q", s.edit, k, got, s.want, s.err)
		}
	}
}

// A spaces file from before groups, the spaces alone, is read as the spaces, in no group.
func TestSpacesFileBeforeGroups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spaces.json")
	if err := os.WriteFile(path, []byte(`[{"name":"scratch","dir":"/tmp/s"},{"name":"notes"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &adHocStore{path: path}
	got := []any{s.list(), s.groups()}
	if want := []any{[]AdHocSpace{{Name: "scratch", Dir: "/tmp/s"}, {Name: "notes"}}, []string(nil)}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// A group renamed stays folded and hidden here under its new name.
func TestEditOnRenamesGroupState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	UseHost(nil)
	defer UseHost(nil)
	if err := os.MkdirAll(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kspaces", "kspaces.toml"), []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{}
	if err := EditOn(cfg, "", SpaceEdit{Op: EditNewGroup, Group: "work"}); err != nil {
		t.Fatal(err)
	}
	if err := SaveFolded(map[string]bool{GroupKey("work"): true, "/src/gr": true}); err != nil {
		t.Fatal(err)
	}
	if err := SaveHidden(map[string]bool{"work": true}); err != nil {
		t.Fatal(err)
	}
	if err := EditOn(cfg, "", SpaceEdit{Op: EditRenameGroup, Group: "work", Name: "job"}); err != nil {
		t.Fatal(err)
	}
	hd, _ := ThisHost().Load(false)
	got := []any{hd.Groups, LoadFolded(), LoadHidden()}
	want := []any{[]string{"job"}, map[string]bool{GroupKey("job"): true, "/src/gr": true}, map[string]bool{"job": true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Importing the config's spaces keeps them on this machine's server in their order and groups, so with
// the config's list gone they are spaces as before, now the server's.
func TestImportConfig(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	UseHost(nil)
	defer UseHost(nil)
	path := filepath.Join(cfgDir, "kspaces", "kspaces.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("groups = [\"work\", \"home\"]\nspaces = [\"/src/gr\", { path = \"/src/kitty\", group = \"work\" }]\n")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if n, err := ImportConfig(cfg); n != 2 || err != nil {
		t.Fatalf("imported %d, %v", n, err)
	}
	write("")
	if cfg, err = config.Load(); err != nil {
		t.Fatal(err)
	}
	hd, _ := ThisHost().Load(false)
	got := []any{cfg.Spaces, cfg.Kept, hd.AdHoc, hd.Groups}
	want := []any{[]string{"/src/gr", "/src/kitty"}, []string{"/src/gr", "/src/kitty"},
		[]AdHocSpace{{Root: "/src/gr"}, {Root: "/src/kitty", Group: "work"}}, []string{"work", "home"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Two servers keeping one host's spaces and layouts, as for two environments of one state directory, each
// see what the other changed, and neither's change undoes the other's.
func TestStoresShareTheirFiles(t *testing.T) {
	dir := t.TempDir()
	a, b := NewLocalHost("", dir), NewLocalHost("", dir)
	if err := a.adHoc.add(AdHocSpace{Name: "scratch"}); err != nil {
		t.Fatal(err)
	}
	b.adHoc.list()
	if err := a.adHoc.add(AdHocSpace{Name: "notes"}); err != nil {
		t.Fatal(err)
	}
	if err := b.adHoc.add(AdHocSpace{Name: "mail"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.layouts.save("scratch", 0, SharedLayout{Writer: "a"}); err != nil {
		t.Fatal(err)
	}
	b.layouts.changed(nil)
	if _, err := a.layouts.save("notes", 0, SharedLayout{Writer: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.layouts.save("mail", 0, SharedLayout{Writer: "b"}); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, l := range a.layouts.changed([]CopyLayout{{Key: "scratch"}, {Key: "notes"}, {Key: "mail"}}) {
		keys = append(keys, l.Key)
	}
	got := []any{a.adHoc.list(), keys}
	want := []any{[]AdHocSpace{{Name: "scratch"}, {Name: "notes"}, {Name: "mail"}}, []string{"scratch", "notes", "mail"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A host says which of its spaces were renamed or removed, until a space takes the name again.
func TestGoneRecords(t *testing.T) {
	s := &adHocStore{}
	names := func() []string {
		var out []string
		for _, g := range s.goneList() {
			out = append(out, g.Name+">"+g.To)
		}
		return out
	}
	var got [][]string
	for _, step := range []func() error{
		func() error { return s.add(AdHocSpace{Name: "scratch"}) },
		func() error { _, err := s.remove("scratch"); return err },
		func() error { return s.add(AdHocSpace{Name: "notes"}) },
		func() error {
			return s.edit(func(k *spacesFile) error {
				return SpaceEdit{Op: EditRename, Key: "notes", Name: "journal"}.apply(k, nil)
			})
		},
		func() error { return s.add(AdHocSpace{Name: "scratch"}) },
		func() error {
			return s.edit(func(k *spacesFile) error {
				return SpaceEdit{Op: EditRename, Key: "journal", Name: "notes"}.apply(k, nil)
			})
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
		got = append(got, names())
	}
	want := [][]string{nil, {"scratch>"}, {"scratch>"}, {"scratch>", "notes>journal"}, {"notes>journal"}, {"journal>notes"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A space hidden by its name, as `kspaces hide` names it, is the repository kept or configured of that
// name, by its root, a configured one placed in the config's group, or the ad hoc space of that name.
func TestHideByName(t *testing.T) {
	cfg := config.Config{Spaces: []string{"/src/gr"}, Space: map[string]config.SpaceSettings{"gr": {Group: "work"}}}
	k := spacesFile{Spaces: []AdHocSpace{{Root: "/src/kitty"}, {Name: "notes"}}}
	var got []SpaceEdit
	for _, key := range []string{"gr", "kitty", "notes", "/src/kitty", "nope"} {
		got = append(got, SpaceEdit{Op: EditHide, Key: key, Hidden: true}.byName(&k, cfg))
	}
	want := []SpaceEdit{
		{Op: EditHide, Key: "/src/gr", Config: true, Group: "work", Hidden: true},
		{Op: EditHide, Key: "/src/kitty", Hidden: true},
		{Op: EditHide, Key: "notes", Hidden: true},
		{Op: EditHide, Key: "/src/kitty", Hidden: true},
		{Op: EditHide, Key: "nope", Hidden: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
