package spaces

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gittest"
)

// renameEnv is a config naming the provider prov, a fake answering verbs with out, in the test's own
// config and state directories, and this process's host fresh, keeping the ad hoc space scratch.
func renameEnv(t *testing.T, out map[string]string) (dir string, calls func() []string, sessions string) {
	t.Helper()
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	sessions = t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), []byte("provider = [\"prov\"]\nsessions = \""+sessions+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, calls = fakeProvider(t, out, nil)
	UseHost(nil)
	t.Cleanup(func() { UseHost(nil) })
	if _, err := ThisHost().NewSpace(KeptSpace{Name: "scratch", Group: "home"}); err != nil {
		t.Fatal(err)
	}
	return dir, calls, sessions
}

// Renaming an ad hoc space renames it on its host, in its place and group, moves the provider's sessions
// in it to the new name and has the provider remove the old, and takes the layout kept of it along; its
// saved session here follows, the space in it renamed, with what the session saver kept of it.
func TestRenameSpace(t *testing.T) {
	dir, calls, sessions := renameEnv(t, map[string]string{
		"capabilities": `{"capabilities": ["list", "move", "remove-space"]}`,
		"list":         `{"spaces": ["scratch"], "sessions": [{"id": "a", "space": "scratch", "state": "running"}, {"id": "b", "space": "other", "state": "running"}]}`,
	})
	fakeKittenLs(t, dir, `[]`)
	h := ThisHost().(*LocalHost)
	if _, err := h.SaveLayout("scratch", 0, SharedLayout{Writer: "me"}); err != nil {
		t.Fatal(err)
	}
	file := "launch --var=kspaces_space=scratch --var=cm_session=x sh\nlaunch --var=kspaces_space=scratchy sh\n"
	if err := os.WriteFile(filepath.Join(sessions, "scratch.kitty-session"), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := saveKept(sessions, map[string]Kept{"scratch": {Mode: KeepSuspended, Handles: []string{"@a"}}}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := RenameSpace(cfg, "", "scratch", "notes"); err != nil {
		t.Fatal(err)
	}
	hd, _ := h.Load(false)
	renamed, _ := os.ReadFile(filepath.Join(sessions, "notes.kitty-session"))
	_, gone := os.Stat(filepath.Join(sessions, "scratch.kitty-session"))
	var verbs []string
	for _, v := range calls() {
		if v == "move" || v == "remove-space" {
			verbs = append(verbs, v)
		}
	}
	got := []any{hd.AdHoc, h.layouts.changed([]CopyLayout{{Key: "scratch"}, {Key: "notes"}}), string(renamed), os.IsNotExist(gone),
		LoadKept(sessions), verbs, sent(t, dir, "move"), sent(t, dir, "remove-space")}
	want := []any{
		[]KeptSpace{{ID: "id:scratch", Name: "notes", Group: "home"}},
		[]CopyLayout{{Key: "notes", Revision: 1, Layout: &SharedLayout{Writer: "me"}}},
		strings.Replace(file, "kspaces_space=scratch ", "kspaces_space=notes ", 1), true,
		map[string]Kept{"notes": {Mode: KeepSuspended, Handles: []string{"@a"}}},
		[]string{"move", "remove-space"},
		map[string]any{"session": "a", "space": "notes"}, map[string]any{"space": "scratch"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// A space with windows open here is not renamed, as kitty cannot rename its session; nor is one to a
// name taken or none.
func TestRenameSpaceRefused(t *testing.T) {
	dir, _, _ := renameEnv(t, map[string]string{"capabilities": `{"capabilities": []}`})
	if _, err := ThisHost().NewSpace(KeptSpace{Name: "notes"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	fakeKittenLs(t, dir, `[{"tabs": [{"windows": [{"id": 1, "session_name": "scratch"}]}]}]`)
	got = append(got, RenameSpace(cfg, "", "scratch", "work").Error())
	fakeKittenLs(t, dir, `[]`)
	got = append(got, RenameSpace(cfg, "", "scratch", "notes").Error(), RenameSpace(cfg, "", "scratch", "a b").Error())
	want := []string{
		"close scratch first: kitty cannot rename a session with windows open",
		"notes: there is a space of that name",
		`"a b": a space's name is letters, digits, '.', '_' and '-'`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// editingHost is a Host that records the edits asked of it.
type editingHost struct {
	fakeHost
	edits []SpaceEdit
}

func (h *editingHost) EditSpaces(e SpaceEdit) error {
	h.edits = append(h.edits, e)
	return nil
}

// Another host's ad hoc space is renamed by its server, and the copy's saved session here follows; one
// with windows open here is refused.
func TestRenameRemoteSpace(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	white := &editingHost{}
	UseRemotes(func(string, config.HostSettings) Host { return white })
	defer UseRemotes(nil)
	sessions := t.TempDir()
	if err := os.WriteFile(filepath.Join(sessions, "white:scratch.kitty-session"), []byte("launch --var=kspaces_space=scratch sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{SessionsDir: sessions, Hosts: map[string]config.HostSettings{"white": {}}}
	dir := t.TempDir()
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	fakeKittenLs(t, dir, `[{"tabs": [{"windows": [{"id": 1, "session_name": "white:scratch"}]}]}]`)
	refused := RenameSpace(cfg, "white", "scratch", "notes")
	fakeKittenLs(t, dir, `[]`)
	if err := RenameSpace(cfg, "white", "scratch", "notes"); err != nil {
		t.Fatal(err)
	}
	renamed, _ := os.ReadFile(filepath.Join(sessions, "white:notes.kitty-session"))
	got := []any{refused.Error(), white.edits, string(renamed)}
	want := []any{"close white:scratch first: kitty cannot rename a session with windows open",
		[]SpaceEdit{{Op: EditRename, Key: "scratch", Name: "notes"}}, "launch --var=kspaces_space=notes sh\n"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// slowHost is a Host whose edits take a while, recording them, and whose loads say how many edits it has.
type slowHost struct {
	fakeHost
	mu    sync.Mutex
	edits []string
}

func (h *slowHost) EditSpaces(e SpaceEdit) error {
	time.Sleep(10 * time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.edits = append(h.edits, e.Group)
	return nil
}

func (h *slowHost) Load(bool) (HostData, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return HostData{Groups: slices.Clone(h.edits)}, nil
}

// Edits asked of another host are done in the order asked, however long each takes, and what is known of
// the host has each once it is done.
func TestRemoteEditsInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		white := &slowHost{}
		r := newRemotes(func(string, config.HostSettings) Host { return white })
		r.update(map[string]config.HostSettings{"white": {}})
		defer r.stopAll()
		var done []<-chan error
		for _, g := range []string{"a", "b", "c"} {
			done = append(done, r.ask("white", SpaceEdit{Op: EditNewGroup, Group: g}))
		}
		for _, d := range done {
			if err := <-d; err != nil {
				t.Fatal(err)
			}
		}
		got := []any{white.edits, r.known()["white"].Data.Groups, fmt.Sprint(<-r.ask("nas", SpaceEdit{}))}
		want := []any{[]string{"a", "b", "c"}, []string{"a", "b", "c"}, "nas: no such host in [hosts]"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

// The host renaming one of its spaces for another machine renames its own kitty session's file of it too.
func TestHostRenamesItsSavedSession(t *testing.T) {
	_, _, sessions := renameEnv(t, map[string]string{"capabilities": `{"capabilities": []}`})
	if err := os.WriteFile(filepath.Join(sessions, "scratch.kitty-session"), []byte("launch --var=kspaces_space=scratch sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ThisHost().EditSpaces(SpaceEdit{Op: EditRename, Key: "scratch", Name: "notes"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(sessions, "notes.kitty-session"))
	if err != nil || string(got) != "launch --var=kspaces_space=notes sh\n" {
		t.Errorf("notes.kitty-session %q, %v", got, err)
	}
}

// Renaming a repository's space renames it on its host and takes its linked worktrees' sessions along:
// their names, their saved files, the space in them renamed, and the layouts kept of them; the host says
// so for other machines to follow, its linked worktrees with it.
func TestRenameRepositorySpace(t *testing.T) {
	dir, _, sessions := renameEnv(t, map[string]string{"capabilities": `{"capabilities": []}`})
	fakeKittenLs(t, dir, `[]`)
	r := gittest.New(t)
	r.Commit("first")
	r.Worktree("dev", ".worktrees/dev")
	h := ThisHost().(*LocalHost)
	made, err := h.NewSpace(KeptSpace{Dir: r.Dir})
	if err != nil {
		t.Fatal(err)
	}
	old := made.Name
	for _, s := range []string{old, old + "@dev"} {
		if err := os.WriteFile(filepath.Join(sessions, s+".kitty-session"), []byte("launch --var=kspaces_space="+old+" sh\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.SaveLayout(old+"@dev", 0, SharedLayout{Writer: "me"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := RenameSpace(cfg, "", old, "proj"); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	hd, _ := h.Load(false)
	var named []string
	for _, wt := range LoadSpace(made.Root).Worktrees {
		named = append(named, wt.Session)
	}
	files := map[string]string{}
	entries, _ := os.ReadDir(sessions)
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(sessions, e.Name()))
		files[e.Name()] = string(b)
	}
	for i := range hd.Gone {
		hd.Gone[i].At = time.Time{}
	}
	got := []any{hd.AdHoc, named, files, h.layouts.changed([]CopyLayout{{Key: old + "@dev"}, {Key: "proj@dev"}}), hd.Gone}
	want := []any{
		[]KeptSpace{{ID: "id:scratch", Name: "scratch", Group: "home"}, {ID: "id:" + made.Root, Name: "proj", Root: made.Root}},
		[]string{"proj", "proj@dev"},
		map[string]string{"proj.kitty-session": "launch --var=kspaces_space=proj sh\n", "proj@dev.kitty-session": "launch --var=kspaces_space=proj sh\n"},
		[]CopyLayout{{Key: "proj@dev", Revision: 1, Layout: &SharedLayout{Writer: "me"}}},
		[]SpaceGone{{Name: old, To: "proj", Linked: []string{"dev"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// A space's directory set to one in a repository makes it that repository's space, and one in none an ad
// hoc space starting there, its name kept either way.
func TestSetDirFindsRepository(t *testing.T) {
	renameEnv(t, map[string]string{"capabilities": `{"capabilities": []}`})
	r := gittest.New(t)
	r.Commit("first")
	plain := t.TempDir()
	if err := os.MkdirAll(filepath.Join(r.Dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	h := ThisHost().(*LocalHost)
	var got []any
	for _, dir := range []string{filepath.Join(r.Dir, "sub"), plain} {
		if err := h.EditSpaces(SpaceEdit{Op: EditSetDir, Key: "scratch", Dir: dir}); err != nil {
			t.Fatal(err)
		}
		got = append(got, h.adHoc.list())
	}
	root, _ := repoRoot(r.Dir)
	want := []any{
		[]KeptSpace{{ID: "id:scratch", Name: "scratch", Root: root, Group: "home"}},
		[]KeptSpace{{ID: "id:scratch", Name: "scratch", Dir: plain, Group: "home"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
