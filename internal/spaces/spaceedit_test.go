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
// space placed in a group goes before the one named, else last; a group renamed takes its spaces along;
// one with spaces is not removed; a space renamed keeps its place, a repository's linked worktrees going
// with it; a space's directory in a repository makes it that repository's space, any other an ad hoc one.
func TestSpaceEdits(t *testing.T) {
	gr := KeptSpace{Name: "gr", Root: "/src/gr", Group: "work"}
	start := spacesFile{Spaces: []KeptSpace{{Name: "notes"}, {Name: "scratch", Group: "home"}, gr}, Groups: []string{"home", "work"}}
	with := func(spaces ...KeptSpace) []KeptSpace { return spaces }
	type step struct {
		edit SpaceEdit
		want spacesFile
		err  string
	}
	for _, s := range []step{
		{SpaceEdit{Op: EditPlace, Key: "scratch", Before: "notes"}, spacesFile{Spaces: with(KeptSpace{Name: "scratch"}, KeptSpace{Name: "notes"}, gr), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditPlace, Key: "notes", Group: "new"}, spacesFile{Spaces: with(KeptSpace{Name: "scratch", Group: "home"}, gr, KeptSpace{Name: "notes", Group: "new"}), Groups: []string{"home", "work", "new"}}, ""},
		{SpaceEdit{Op: EditPlace, Key: "/src/gr", Group: "home", Before: "scratch"}, spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "gr", Root: "/src/gr", Group: "home"}, KeptSpace{Name: "scratch", Group: "home"}), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditPlace, Key: "nope"}, start, "nope: no such space"},
		{SpaceEdit{Op: EditNewGroup, Group: "play"}, spacesFile{Spaces: start.Spaces, Groups: []string{"home", "work", "play"}}, ""},
		{SpaceEdit{Op: EditNewGroup, Group: "work"}, start, "there is a group work"},
		{SpaceEdit{Op: EditNewGroup, Group: " "}, start, `" ": a group's name is one line, up to 64 characters`},
		{SpaceEdit{Op: EditRenameGroup, Group: "home", Name: "house"}, spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "scratch", Group: "house"}, gr), Groups: []string{"house", "work"}}, ""},
		{SpaceEdit{Op: EditRenameGroup, Group: "work", Name: "job"}, spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "scratch", Group: "home"}, KeptSpace{Name: "gr", Root: "/src/gr", Group: "job"}), Groups: []string{"home", "job"}}, ""},
		{SpaceEdit{Op: EditRenameGroup, Group: "home", Name: "work"}, start, "there is a group work"},
		{SpaceEdit{Op: EditRemoveGroup, Group: "home"}, start, "the group home holds spaces: move them out first"},
		{SpaceEdit{Op: EditRemoveGroup, Group: "work"}, start, "the group work holds spaces: move them out first"},
		{SpaceEdit{Op: EditRename, Key: "notes", Name: "journal"}, spacesFile{Spaces: with(KeptSpace{Name: "journal"}, KeptSpace{Name: "scratch", Group: "home"}, gr), Groups: start.Groups,
			Gone: []SpaceGone{{Name: "notes", To: "journal"}}}, ""},
		{SpaceEdit{Op: EditRename, Key: "notes", Name: "scratch"}, start, "scratch: there is a space of that name"},
		{SpaceEdit{Op: EditRename, Key: "notes", Name: "notes"}, start, ""},
		{SpaceEdit{Op: EditRename, Key: "/src/gr", Name: "gg", linked: []string{"dev"}}, spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "scratch", Group: "home"}, KeptSpace{Name: "gg", Root: "/src/gr", Group: "work"}), Groups: start.Groups,
			Gone: []SpaceGone{{Name: "gr", To: "gg", Linked: []string{"dev"}}}}, ""},
		{SpaceEdit{Op: EditArrange, Keys: []string{"/src/gr", "scratch"}, Groups: map[string]string{"/src/gr": "play", "scratch": "play"}},
			spacesFile{Spaces: with(KeptSpace{Name: "gr", Root: "/src/gr", Group: "play"}, KeptSpace{Name: "scratch", Group: "play"}, KeptSpace{Name: "notes"}), Groups: []string{"home", "work", "play"}}, ""},
		{SpaceEdit{Op: EditArrange, Keys: []string{"/src/kitty"}}, start, "/src/kitty: no such space"},
		{SpaceEdit{Op: EditForget, Key: "/src/gr"}, spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "scratch", Group: "home"}), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditForget, Key: "nope"}, start, "nope: no such space"},
		{SpaceEdit{Op: EditSetDir, Key: "notes", Dir: "/srv/notes"}, spacesFile{Spaces: with(KeptSpace{Name: "notes", Dir: "/srv/notes"}, KeptSpace{Name: "scratch", Group: "home"}, gr), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditSetDir, Key: "/src/gr", Dir: "/srv"}, spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "scratch", Group: "home"}, KeptSpace{Name: "gr", Dir: "/srv", Group: "work"}), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditSetDir, Key: "notes", Dir: "/src/api/sub", root: "/src/api"}, spacesFile{Spaces: with(KeptSpace{Name: "notes", Root: "/src/api"}, KeptSpace{Name: "scratch", Group: "home"}, gr), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditSetDir, Key: "notes", Dir: "/src/gr", root: "/src/gr"}, start, "/src/gr: there is a space of that name"},
		{SpaceEdit{Op: EditSetDir, Key: "/src/gr", Dir: "/src/gr/sub", root: "/src/gr"}, start, ""},
		{SpaceEdit{Op: EditHide, Key: "/src/gr", Hidden: true}, spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "scratch", Group: "home"}, KeptSpace{Name: "gr", Root: "/src/gr", Group: "work", Hidden: true}), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditHide, Key: "nope", Hidden: true}, start, "nope: no such space"},
		{SpaceEdit{Op: EditHide, Key: "/src/gr", Worktree: "dev", Hidden: true},
			spacesFile{Spaces: with(KeptSpace{Name: "notes"}, KeptSpace{Name: "scratch", Group: "home"}, KeptSpace{Name: "gr", Root: "/src/gr", Group: "work", HiddenWorktrees: []string{"dev"}}), Groups: start.Groups}, ""},
		{SpaceEdit{Op: EditHide, Key: "/src/gr", Worktree: "dev"}, start, ""},
		{SpaceEdit{Op: EditOrderGroups, Names: []string{"work", "home"}}, spacesFile{Spaces: start.Spaces, Groups: []string{"work", "home"}}, ""},
	} {
		k := spacesFile{Spaces: append([]KeptSpace(nil), start.Spaces...), Groups: append([]string(nil), start.Groups...)}
		s0 := k
		err := s.edit.apply(&k)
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
	if want := []any{[]KeptSpace{{Name: "scratch", Dir: "/tmp/s"}, {Name: "notes"}}, []string(nil)}; !reflect.DeepEqual(got, want) {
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

// Two servers keeping one host's spaces and layouts, as for two environments of one state directory, each
// see what the other changed, and neither's change undoes the other's.
func TestStoresShareTheirFiles(t *testing.T) {
	dir := t.TempDir()
	a, b := NewLocalHost("", dir), NewLocalHost("", dir)
	if err := a.adHoc.add(KeptSpace{Name: "scratch"}); err != nil {
		t.Fatal(err)
	}
	b.adHoc.list()
	if err := a.adHoc.add(KeptSpace{Name: "notes"}); err != nil {
		t.Fatal(err)
	}
	if err := b.adHoc.add(KeptSpace{Name: "mail"}); err != nil {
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
	want := []any{[]KeptSpace{{ID: "id:scratch", Name: "scratch"}, {ID: "id:notes", Name: "notes"}, {ID: "id:mail", Name: "mail"}}, []string{"scratch", "notes", "mail"}}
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
		func() error { return s.add(KeptSpace{Name: "scratch"}) },
		func() error { _, err := s.remove("scratch"); return err },
		func() error { return s.add(KeptSpace{Name: "notes"}) },
		func() error {
			return s.edit(func(k *spacesFile) error {
				return SpaceEdit{Op: EditRename, Key: "notes", Name: "journal"}.apply(k)
			})
		},
		func() error { return s.add(KeptSpace{Name: "scratch"}) },
		func() error {
			return s.edit(func(k *spacesFile) error {
				return SpaceEdit{Op: EditRename, Key: "journal", Name: "notes"}.apply(k)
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

// A space hidden by its name, as `kspaces hide` names it, is the repository kept of that name, by its
// root, or the ad hoc space of that name.
func TestHideByName(t *testing.T) {
	k := spacesFile{Spaces: []KeptSpace{{Name: "kitty", Root: "/src/kitty"}, {Name: "notes"}}}
	var got []SpaceEdit
	for _, key := range []string{"kitty", "notes", "/src/kitty", "nope"} {
		got = append(got, SpaceEdit{Op: EditHide, Key: key, Hidden: true}.byName(&k))
	}
	want := []SpaceEdit{
		{Op: EditHide, Key: "/src/kitty", Hidden: true},
		{Op: EditHide, Key: "notes", Hidden: true},
		{Op: EditHide, Key: "/src/kitty", Hidden: true},
		{Op: EditHide, Key: "nope", Hidden: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
