package spaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gittest"
)

// Removing a configured space ends the provider's sessions in it, closes its kitty sessions and forgets
// their files, takes it out of kspaces.toml, its repository kept, and has the provider remove its space.
func TestRemoveConfiguredSpace(t *testing.T) {
	r := gittest.New(t)
	r.Commit("first")
	name := filepath.Base(r.Dir)
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	cfgPath := filepath.Join(home, "kspaces", "kspaces.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("spaces = [\n  \""+r.Dir+"\",\n  \"/src/kitty\",\n]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sessions := t.TempDir()
	if err := os.WriteFile(filepath.Join(sessions, name+"@old.kitty-session"), []byte("launch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, provider := fakeProvider(t, map[string]string{
		"capabilities": `{"capabilities": ["list", "kill", "remove", "remove-space"]}`,
		"list": `{"spaces": ["` + name + `"], "sessions": [{"id": "a", "space": "` + name + `", "state": "running", "windows": [10]},
			{"id": "b", "space": "` + name + `", "state": "shelved"}, {"id": "c", "space": "other", "state": "running"}]}`,
	}, nil)
	kitten := fakeKittenLs(t, dir, `[{"tabs": [{"windows": [{"id": 10, "session_name": "`+name+`"}]}]}]`)
	cfg := config.Config{Spaces: []string{r.Dir, "/src/kitty"}, Provider: []string{"prov"}, SessionsDir: sessions}
	plan, err := PlanSpaceRemoval(cfg, name)
	if err != nil {
		t.Fatal(err)
	}
	want := SpaceRemoval{Ref: name, Name: name, Root: r.Dir, Sessions: []string{name, name + "@old"},
		Provider: []ProviderSession{{ID: "a", Space: name, State: "running", Windows: []int{10}}, {ID: "b", Space: name, State: "shelved"}},
		Caps:     Capabilities{CapList: true, CapKill: true, CapRemove: true, CapRemoveSpace: true},
		Fates:    []Fate{FateEnd, FateLeave}}
	if !reflect.DeepEqual(plan, want) {
		t.Errorf("plan %#v\nwant %#v", plan, want)
	}
	provider()
	kitten()
	if err := RemoveSpace(cfg, name, FateEnd); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(cfgPath)
	if got, want := string(data), "spaces = [\n  \"/src/kitty\",\n]\n"; got != want {
		t.Errorf("kspaces.toml %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(sessions, name+"@old.kitty-session")); !os.IsNotExist(err) {
		t.Errorf("the saved session is still there: %v", err)
	}
	if _, err := os.Stat(r.Dir); err != nil {
		t.Errorf("the repository went: %v", err)
	}
	if got, want := sent(t, dir, "remove-space"), map[string]any{"space": name}; !reflect.DeepEqual(got, want) {
		t.Errorf("remove-space sent %v, want %v", got, want)
	}
}

// A topic space goes only with its sessions ended, as the provider removes an empty space alone; default
// is never one to remove.
func TestRemoveTopicSpace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, _ := fakeProvider(t, map[string]string{
		"capabilities": `{"capabilities": ["list", "remove", "remove-space"]}`,
		"list":         `{"spaces": ["notes", "default"], "sessions": [{"id": "n", "space": "notes", "state": "exited"}]}`,
	}, map[string]string{})
	fakeKittenLs(t, dir, `[]`)
	cfg := config.Config{Provider: []string{"prov"}}
	plan, err := PlanSpaceRemoval(cfg, "notes")
	if want := []Fate{FateEnd}; err != nil || !reflect.DeepEqual(plan.Fates, want) {
		t.Errorf("fates %v, %v, want %v", plan.Fates, err, want)
	}
	if err := RemoveSpace(cfg, "notes", FateShelve); err == nil {
		t.Error("shelving a topic space's sessions removed it")
	}
	if err := RemoveSpace(cfg, "notes", FateEnd); err != nil {
		t.Fatal(err)
	}
	if got, want := []any{sent(t, dir, "remove"), sent(t, dir, "remove-space")}, []any{map[string]any{"session": "n"}, map[string]any{"space": "notes"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
	if _, err := PlanSpaceRemoval(cfg, "default"); err == nil {
		t.Error("default could be removed")
	}
}

// Removing a repository this machine's server keeps forgets it there, the config and the repository left
// as they are.
func TestRemoveKeptSpace(t *testing.T) {
	r := gittest.New(t)
	r.Commit("first")
	name := filepath.Base(r.Dir)
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	UseHost(nil)
	defer UseHost(nil)
	cfgPath := filepath.Join(home, "kspaces", "kspaces.toml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("spaces = [\"/src/kitty\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ThisHost().NewSpace(AdHocSpace{Root: r.Dir, Group: "work"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	fakeKittenLs(t, dir, `[]`)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanSpaceRemoval(cfg, name)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.Kept || plan.Root != r.Dir {
		t.Errorf("plan %+v, want %s kept", plan, r.Dir)
	}
	if err := RemoveSpace(cfg, name, FateEnd); err != nil {
		t.Fatal(err)
	}
	hd, _ := ThisHost().Load(false)
	data, _ := os.ReadFile(cfgPath)
	got := []any{hd.AdHoc, string(data)}
	if want := []any{[]AdHocSpace{}, "spaces = [\"/src/kitty\"]\n"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A host asked to remove a space of its sessions in no space that is a repository's there refuses before
// it ends any session; a host that cannot be asked says why.
func TestRemoveRemoteSpaceRefused(t *testing.T) {
	r := gittest.New(t)
	r.Commit("first")
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), []byte("provider = [\"prov\"]\nspaces = [\""+r.Dir+"\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, calls := fakeProvider(t, map[string]string{"capabilities": `{"capabilities": ["list", "kill"]}`, "list": `{"sessions": []}`}, nil)
	name := filepath.Base(r.Dir)
	err := NewLocalHost("", t.TempDir()).RemoveSpace(name)
	got := []any{fmt.Sprint(err), calls()}
	UseRemotes(func(string, config.HostSettings) Host {
		return &fakeHost{err: errors.New("ssh: connect to host white: Connection refused")}
	})
	defer UseRemotes(nil)
	_, err = PlanSpaceRemoval(config.Config{Hosts: map[string]config.HostSettings{"white": {}}}, "white:scratch")
	got = append(got, fmt.Sprint(err))
	want := []any{name + " is a repository's space here, removed where it is kept, not as a space of its sessions", []string(nil),
		"asking white: ssh: connect to host white: Connection refused"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// configHost is an editingHost that records the repositories it is asked to take out of its config.
type configHost struct {
	editingHost
	removed []string
}

func (h *configHost) RemoveConfigSpace(root string) error {
	h.removed = append(h.removed, root)
	return nil
}

// Removing a repository another host keeps closes its copies here and forgets their files, and has the
// host forget it, its sessions and repository there left as they are; one its config lists the host takes
// out of its config.
func TestRemoveKeptRemoteSpace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	white := &configHost{editingHost: editingHost{fakeHost: fakeHost{data: HostData{Config: &config.Config{},
		Spaces: []sharedSpace{{Name: "gr", Root: "/home/me/gr"}, {Name: "lab", Root: "/home/me/lab"}},
		AdHoc:  []AdHocSpace{{Root: "/home/me/gr"}, {Root: "/home/me/lab", Config: true}}}}}}
	UseRemotes(func(string, config.HostSettings) Host { return white })
	defer UseRemotes(nil)
	sessions := t.TempDir()
	if err := os.WriteFile(filepath.Join(sessions, "white:gr@old.kitty-session"), []byte("launch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+":/bin:/usr/bin")
	fakeKittenLs(t, dir, `[{"tabs": [{"windows": [{"id": 10, "session_name": "white:gr@dev"}, {"id": 11, "session_name": "gr@dev"}]}]}]`)
	cfg := config.Config{Hosts: map[string]config.HostSettings{"white": {}}, SessionsDir: sessions}
	plan, err := PlanSpaceRemoval(cfg, "white:gr")
	if err != nil {
		t.Fatal(err)
	}
	want := SpaceRemoval{Ref: "white:gr", Name: "gr", Host: "white", Root: "/home/me/gr", Kept: true, Sessions: []string{"white:gr@dev", "white:gr@old"}}
	if !reflect.DeepEqual(plan, want) {
		t.Errorf("plan %#v\nwant %#v", plan, want)
	}
	if err := RemoveSpace(cfg, "white:gr", ""); err != nil {
		t.Fatal(err)
	}
	if want := []SpaceEdit{{Op: EditForget, Key: "/home/me/gr"}}; !reflect.DeepEqual(white.edits, want) {
		t.Errorf("edits %+v, want %+v", white.edits, want)
	}
	if _, err := os.Stat(filepath.Join(sessions, "white:gr@old.kitty-session")); !os.IsNotExist(err) {
		t.Errorf("the saved session is still there: %v", err)
	}
	lab, err := PlanSpaceRemoval(cfg, "white:lab")
	if err != nil {
		t.Fatal(err)
	}
	if err := RemoveSpace(cfg, "white:lab", ""); err != nil {
		t.Fatal(err)
	}
	type result struct {
		Plan    SpaceRemoval
		Edits   []SpaceEdit
		Removed []string
	}
	got := result{lab, white.edits, white.removed}
	wantLab := result{SpaceRemoval{Ref: "white:lab", Name: "lab", Host: "white", Root: "/home/me/lab"}, []SpaceEdit{{Op: EditForget, Key: "/home/me/gr"}}, []string{"/home/me/lab"}}
	if !reflect.DeepEqual(got, wantLab) {
		t.Errorf("a configured space: got %+v, want %+v", got, wantLab)
	}
}

// A host takes a repository its config lists out of it for another machine, and forgets the place kept
// for it; the repository stays.
func TestRemoveConfigSpaceOnHost(t *testing.T) {
	r := gittest.New(t)
	r.Commit("first")
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(cfgDir, "kspaces", "kspaces.toml")
	if err := os.WriteFile(file, []byte("# mine\nspaces = [\""+r.Dir+"\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// No git states, so gh is never asked.
	h := &LocalHost{load: loadHost}
	h.adHoc.path = filepath.Join(t.TempDir(), "spaces.json")
	h.Load(true)
	if err := h.EditSpaces(SpaceEdit{Op: EditPlace, Key: r.Dir, Config: true, Group: "work"}); err != nil {
		t.Fatal(err)
	}
	before, _ := h.Load(false)
	err := h.RemoveConfigSpace(r.Dir)
	data, _ := os.ReadFile(file)
	after, _ := h.Load(false)
	_, statErr := os.Stat(r.Dir)
	type result struct {
		Err    error
		Config string
		Before []AdHocSpace
		After  []AdHocSpace
		Repo   bool
	}
	got := result{err, string(data), before.AdHoc, after.AdHoc, statErr == nil}
	want := result{nil, "# mine\nspaces = []\n", []AdHocSpace{{Root: r.Dir, Config: true, Group: "work"}}, []AdHocSpace{}, true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
