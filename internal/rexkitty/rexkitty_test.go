package rexkitty

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/status"
)

// fixture is two sessions: gr@fix, which kspaces opened, with a tab of the sidebar, an editor and a shell,
// and a second tab with a form floating over it; and scratch, which it did not.
func fixture() (snapshot, store, focusTimes) {
	leaf := func(id string) *rex.Node { return &rex.Node{BlockID: id} }
	term := func(id, label string) rex.Block {
		return rex.Block{ID: id, Creator: "com.superlogical.terminal", Flavor: shellFlavor, Label: label}
	}
	snap := snapshot{
		{
			View: rex.View{
				SessionID: "session:gr", Label: "gr@fix", ActiveWindowID: "window:a",
				Windows: []rex.Window{
					{
						ID: "window:a", Label: "Window a", FocusedID: "block:vim",
						Layers: []rex.Layer{{
							ID: "layer:a", Kind: "tiled",
							Layout: &rex.Node{Split: &rex.Split{ID: "split:1", Direction: "horizontal", Ratio: 0.2, Before: leaf("block:side"), After: &rex.Node{Split: &rex.Split{ID: "split:2", Direction: "vertical", Ratio: 0.7, Before: leaf("block:vim"), After: leaf("block:sh")}}}},
							Blocks: []rex.Block{term("block:side", SidebarLabel), term("block:vim", "shell"), term("block:sh", "shell")},
						}},
					},
					{
						ID: "window:b", Label: "tests", FocusedID: "block:form",
						Layers: []rex.Layer{
							{ID: "layer:b", Kind: "tiled", Layout: leaf("block:test"), Blocks: []rex.Block{term("block:test", "shell")}},
							{ID: "layer:f", Kind: "floating", Layout: leaf("block:form"), Blocks: []rex.Block{term("block:form", "shell")}},
						},
					},
				},
			},
			Blocks: map[string]snapBlock{
				"block:vim": {
					Title: &struct {
						Title string `json:"title"`
					}{"main.go"},
					Pwd: &struct {
						Pwd string `json:"pwd"`
					}{"file://host/src/gr/.worktrees/fix"},
					Process: &struct {
						Child      *process `json:"child"`
						Foreground *process `json:"foreground"`
					}{&process{PID: 10, Name: "zsh"}, &process{PID: 11, Argv0: "nvim", Cwd: "/src/gr/.worktrees/fix"}},
				},
				"block:sh": {
					Process: &struct {
						Child      *process `json:"child"`
						Foreground *process `json:"foreground"`
					}{&process{PID: 20, Name: "login"}, &process{PID: 20, Name: "login"}},
					Status: &struct {
						Records []statusRecord `json:"records"`
					}{[]statusRecord{{ID: "", State: "working", App: "claude", Msg: "thinking", UpdatedAt: time.Unix(100, 0)}}},
				},
			},
		},
		{View: rex.View{
			SessionID: "session:scratch", Label: "scratch", ActiveWindowID: "window:c",
			Windows: []rex.Window{{ID: "window:c", Label: "Window c", FocusedID: "block:x", Layers: []rex.Layer{{ID: "layer:c", Kind: "tiled", Layout: leaf("block:x"), Blocks: []rex.Block{term("block:x", "shell")}}}}},
		}},
	}
	st := store{
		Names:    map[string]string{"session:gr": "gr@fix"},
		Vars:     map[string]map[string]string{"block:vim": {"kspaces_space": "gr"}, "block:form": {"kspaces_form": "1"}},
		Cmdlines: map[string][]string{"block:sh": {"claude", "--resume"}},
	}
	return snap, st, focusTimes{"block:vim": 50, "block:sh": 40, "block:x": 30}
}

func TestStateOfRex(t *testing.T) {
	snap, st, focus := fixture()
	l := toKitty(snap, st, focus, "block:side")
	got := kitty.StateOf(l.data, ID("block:side"))
	working := status.Status{Window: ID("block:sh"), Session: "gr@fix", WindowTitle: "claude", Record: status.Record{State: "working", App: "claude", Msg: "thinking", Since: time.Unix(100, 0)}}
	want := kitty.State{
		Sessions: map[string]int{"gr@fix": ID("block:vim"), "scratch": ID("block:x")},
		Windows:  map[string]int{"gr@fix": 4, "scratch": 1},
		Focused:  map[string]float64{"gr@fix": 50, "scratch": 30},
		Current:  "gr@fix",
		Home:     ID("block:vim"),
		HomeDir:  "/src/gr/.worktrees/fix",
		Statuses: []status.Status{working},
		Screens:  map[string]int{"gr@fix": ID("block:vim"), "scratch": ID("block:x")},
		Own:      map[int]bool{ID("block:side"): true, ID("block:form"): true},
		Tabs: map[string][]kitty.SessionTab{
			"gr@fix": {
				{ID: ID("window:a"), Window: ID("block:vim"), Title: "main.go", Program: "nvim", Cwd: "/src/gr/.worktrees/fix"},
				{ID: ID("window:b"), Window: ID("block:test"), Title: ""},
			},
			"scratch": {{ID: ID("window:c"), Window: ID("block:x")}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("StateOf:\n got %+v\nwant %+v", got, want)
	}
}

func TestListTabsRex(t *testing.T) {
	snap, st, focus := fixture()
	osws := toKitty(snap, st, focus, "").data
	// Seen from no block, the session focused last is the focused OS window.
	if !osws[0].IsFocused || osws[1].IsFocused {
		t.Errorf("focused: %v, %v; want the first", osws[0].IsFocused, osws[1].IsFocused)
	}
	tab := osws[0].Tabs[0]
	want := &kitty.Split{Horizontal: true, Bias: 0.2, One: &kitty.Split{Group: ID("block:side")}, Two: &kitty.Split{Horizontal: false, Bias: 0.7, One: &kitty.Split{Group: ID("block:vim")}, Two: &kitty.Split{Group: ID("block:sh")}}}
	if !reflect.DeepEqual(tab.LayoutState.Pairs, want) {
		t.Errorf("pairs:\n got %+v\nwant %+v", tab.LayoutState.Pairs, want)
	}
	if got := []any{tab.Layout, tab.TitleOverridden, tab.LayoutState.AllWindows.ActiveGroupIdx, len(tab.LayoutState.AllWindows.WindowGroups)}; !reflect.DeepEqual(got, []any{"splits", false, 1, 3}) {
		t.Errorf("tab = %v", got)
	}
	if !osws[0].Tabs[1].TitleOverridden || osws[0].Tabs[1].Title != "tests" {
		t.Errorf("second tab's title = %q, overridden %v", osws[0].Tabs[1].Title, osws[0].Tabs[1].TitleOverridden)
	}
}

// A session's blocks are its tabs' terminals, in order, those in floating layers too.
func TestSessionBlocks(t *testing.T) {
	snap, st, focus := fixture()
	l := toKitty(snap, st, focus, "")
	got := [][]ref{l.sessionBlocks("scratch"), l.sessionBlocks("nowhere")}
	want := [][]ref{{{Session: "session:scratch", Window: "window:c", Block: "block:x", Layer: "layer:c"}}, nil}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sessionBlocks = %+v, want %+v", got, want)
	}
}

func TestSplitWords(t *testing.T) {
	got, err := splitWords(`a "b c" 'd e' f\ g "h\"i" $$HOME`)
	want := []string{"a", "b c", "d e", "f g", `h"i`, "$HOME"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("splitWords = %q, %v; want %q", got, err, want)
	}
	if _, err := splitWords(`'open`); err == nil {
		t.Error("an unterminated quote did not fail")
	}
}

func TestDecodeSnapshotEmptyTables(t *testing.T) {
	var raw any
	if err := json.Unmarshal([]byte(`[{"view":{"session_id":"s","windows":{}},"blocks":{"b":{"status":{"records":{}},"pwd":{}}}}]`), &raw); err != nil {
		t.Fatal(err)
	}
	got, err := decodeSnapshot(raw)
	if err != nil {
		t.Fatal(err)
	}
	// {} as an empty list and an empty object alike.
	want := snapshot{{View: rex.View{SessionID: "s"}, Blocks: map[string]snapBlock{"b": {Status: &struct {
		Records []statusRecord `json:"records"`
	}{}}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("decodeSnapshot = %+v, want %+v", got, want)
	}
}

func TestSavedSession(t *testing.T) {
	snap, st, focus := fixture()
	st.Cwds = map[string]string{"block:sh": "/src/gr/.worktrees/fix"}
	st.Envs = map[string][]string{"block:sh": {"KSPACES_SESSION=gr@fix"}}
	l := toKitty(snap, st, focus, "")
	resume := func(block string) []resumeRecord {
		switch block {
		case "block:vim":
			return []resumeRecord{{Command: []string{"nvim", "-S", "it's.vim"}, Chosen: true}}
		case "block:sh":
			return []resumeRecord{{Command: []string{"claude", "--resume", "abc"}, Cwd: "/src/gr", Chosen: true, Trusted: true}, {Command: []string{"old"}}}
		}
		return nil
	}
	got := savedOf(snap[0].View, st, l, resume)
	want := savedSession{
		Windows: []savedWindow{
			// The sidebar's split goes: its other side takes its place.
			{Layout: &savedNode{Split: &savedSplit{Direction: "vertical", Ratio: 0.7,
				Before: &savedNode{Block: &savedBlock{Cwd: "/src/gr/.worktrees/fix", Input: `nvim -S 'it'\''s.vim'`, Vars: map[string]string{"kspaces_space": "gr"}}},
				After:  &savedNode{Block: &savedBlock{Cwd: "/src/gr", Env: []string{"KSPACES_SESSION=gr@fix"}, Command: []string{"claude", "--resume", "abc"}, Vars: map[string]string{}}},
			}}},
			// The form floating over the tab is left out.
			{Label: "tests", Layout: &savedNode{Block: &savedBlock{Vars: map[string]string{}}}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		gj, _ := json.Marshal(got)
		wj, _ := json.Marshal(want)
		t.Errorf("savedOf:\n got %s\nwant %s", gj, wj)
	}
}

func TestSessionFileRoundTrip(t *testing.T) {
	s := savedSession{
		Active: 1,
		Windows: []savedWindow{
			{Label: "edit", Layout: &savedNode{Split: &savedSplit{Direction: "horizontal", Ratio: 0.6,
				Before: &savedNode{Block: &savedBlock{Cwd: "/src/my repo", Command: []string{"nvim"}, Vars: map[string]string{"kspaces_space": "gr", "kspaces_worktree": "fix"}}},
				After:  &savedNode{Block: &savedBlock{Cwd: "/src/gr", Env: []string{"A=$1"}, Vars: map[string]string{"kspaces_space": "gr"}}},
			}}},
			{Layout: &savedNode{Block: &savedBlock{Input: "claude --resume x", Vars: map[string]string{}}}},
		},
	}
	path := t.TempDir() + "/gr@fix.kitty-session"
	if err := writeSessionFile(path, s); err != nil {
		t.Fatal(err)
	}
	got, ok, err := readSessionFile(path)
	if err != nil || !ok || !reflect.DeepEqual(got, s) {
		gj, _ := json.Marshal(got)
		wj, _ := json.Marshal(s)
		t.Errorf("readSessionFile = %s, %v, %v; want %s", gj, ok, err, wj)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// What kspaces reads of it, and renames a space in: its launch lines.
	wantLines := "new_tab edit\n" +
		"launch --var=kspaces_space=gr --var=kspaces_worktree=fix '--cwd=/src/my repo' nvim\n" +
		"launch --var=kspaces_space=gr --cwd=/src/gr\n" +
		"new_tab \n" +
		"launch\n"
	if lines := string(data)[strings.Index(string(data), "new_tab"):]; lines != wantLines {
		t.Errorf("launch lines:\n%s\nwant\n%s", lines, wantLines)
	}
	if _, ok, err := readSessionFile(t.TempDir() + "/none.kitty-session"); ok || err != nil {
		t.Errorf("a missing file read as %v, %v", ok, err)
	}
}

func TestUnkeep(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/.kept-sessions", []byte("suspend\tgr@fix\th1\nclose\tweb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := unkeep(dir, "gr@fix"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(dir + "/.kept-sessions")
	if string(data) != "close\tweb\n" {
		t.Errorf("kept = %q", data)
	}
	if err := unkeep(dir, "web"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir + "/.kept-sessions"); !os.IsNotExist(err) {
		t.Errorf("the emptied kept list is still there: %v", err)
	}
}

func TestSSHFromKitten(t *testing.T) {
	tests := []struct {
		argv, want []string
	}{
		{[]string{"kitten", "ssh", "--kitten", "cwd=/src/my repo", "white"}, []string{"ssh", "-t", "white", `cd '/src/my repo' && exec "$SHELL" -l`}},
		{[]string{"/Applications/kitty.app/Contents/MacOS/kitten", "ssh", "me@white"}, []string{"ssh", "-t", "me@white", `exec "$SHELL" -l`}},
		{[]string{"nvim"}, []string{"nvim"}},
	}
	for _, tt := range tests {
		if got := sshFromKitten(tt.argv); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("sshFromKitten(%q) = %q, want %q", tt.argv, got, tt.want)
		}
	}
}

// Installing kspaces again replaces its binary with a new file, renamed over it.
func TestExeChanged(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/kspaces"
	if err := os.WriteFile(path, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	changed := exeChanged(path)
	before := changed()
	if err := os.WriteFile(dir+"/new", []byte("new"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"/new", path); err != nil {
		t.Fatal(err)
	}
	if got, want := []bool{before, changed(), exeChanged("") == nil, exeChanged(dir+"/none") == nil}, []bool{false, true, true, true}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A record cleared is left out until the program reports it again.
func TestClearedStatus(t *testing.T) {
	snap, st, focus := fixture()
	st.Cleared = map[string]map[string]time.Time{"block:sh": {"": time.Unix(100, 0)}}
	got := []int{statuses(toKitty(snap, st, focus, ""))}
	snap[0].Blocks["block:sh"].Status.Records[0].UpdatedAt = time.Unix(101, 0)
	got = append(got, statuses(toKitty(snap, st, focus, "")))
	if want := []int{0, 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("records shown %v, want %v", got, want)
	}
}

// statuses is how many program status records l's windows have.
func statuses(l listing) int {
	n := 0
	for _, osw := range l.data {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				n += len(w.ProgramStatus)
			}
		}
	}
	return n
}

// A cm session is shown in the block whose cm session has its ID, by any of its names.
func TestBlockShowing(t *testing.T) {
	st := store{Vars: map[string]map[string]string{
		"block:b": {sessionVar: "kitty.2"},
		"block:a": {sessionVar: "rex.a"},
		"block:x": {"kspaces": "1"},
	}}
	live := map[string]cmSession{
		"kitty.2": {ID: "qz75"}, "work": {ID: "qz75"}, "rex.a": {ID: "qz75"},
		"kitty.3": {ID: "nb12"},
	}
	got := []string{blockShowing(st, live, "qz75"), blockShowing(st, live, "nb12"), blockShowing(st, live, "gone")}
	if want := []string{"block:a", "", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A socket is there while something listens on it, by kitty's address or Rex's URL, and gone with it.
func TestSocketExists(t *testing.T) {
	dir, err := os.MkdirTemp("", "sock")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "a b.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	got := []bool{socketExists("unix:" + path), socketExists("unix://" + strings.ReplaceAll(path, " ", "%20")), socketExists("unix:@kitty"), socketExists("tcp:localhost:1")}
	ln.Close()
	got = append(got, socketExists("unix:"+path), socketExists(""))
	if want := []bool{true, true, true, true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A sidebar Rex restored, its label kept but a shell in it, goes; one running kspaces, and any other
// block, stays.
func TestRestoredSidebars(t *testing.T) {
	v := rex.View{Windows: []rex.Window{
		{Layers: []rex.Layer{{Blocks: []rex.Block{{ID: "block:side", Label: SidebarLabel}, {ID: "block:sh", Label: "shell"}}}}},
		{Layers: []rex.Layer{{Blocks: []rex.Block{{ID: "block:live", Label: SidebarLabel}, {ID: "block:vim"}}}}},
	}}
	runs := map[string]bool{"block:live": true}
	got := restoredSidebars(v, func(b string) bool { return runs[b] })
	if want := []string{"block:side"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
