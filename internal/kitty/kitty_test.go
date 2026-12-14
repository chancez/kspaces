package kitty

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/status"
	"github.com/chancez/kspaces/internal/term"
)

func TestStateFrom(t *testing.T) {
	dock := map[string]string{term.DockVar: "1"}
	data := []OSWindow{{Tabs: []Tab{
		{ID: 1, Windows: []Window{
			{ID: 10, SessionName: "gr", LastFocusedAt: 5, Cwd: "/src/gr/docs"},
			{ID: 11, SessionName: "gr", LastFocusedAt: 9, Cwd: "/src/gr"},
			{ID: 12, UserVars: dock, Cwd: "/"},
			// The menu float follows the active tab but keeps the session it started in.
			{ID: 13, SessionName: "kitty@docks", LastFocusedAt: 99, UserVars: map[string]string{MenuVar: "1"}},
		}},
		{ID: 2, Windows: []Window{
			{ID: 20, SessionName: "gr", LastFocusedAt: 7},
			{ID: 21, SessionName: "kitty@docks", LastFocusedAt: 1},
			// A dock never counts as a session's window, even if it was saved with one.
			{ID: 22, SessionName: "kitty@docks", LastFocusedAt: 99, UserVars: dock},
		}},
		{ID: 3, Windows: []Window{{ID: 30, Cwd: "/tmp"}}},
	}}}

	got := stateFrom(data, "12", "")
	// Home is the tab's most recently focused window that is not a dock, and HomeDir its directory.
	// Windows counts each session's windows, docks left out, and Focused is when one was last focused.
	want := term.State{
		Sessions: map[string]term.ID{"gr": "11", "kitty@docks": "21"}, Windows: map[string]int{"gr": 3, "kitty@docks": 1},
		Focused: map[string]float64{"gr": 9, "kitty@docks": 1},
		Current: "gr", Home: "11", HomeDir: "/src/gr",
		Screens: map[string]term.ID{"gr": "11", "kitty@docks": "21"}, Own: map[term.ID]bool{"12": true, "13": true, "22": true},
		// Each tab of a session, as the window kitty would focus in it shows it, else its first.
		Tabs: map[string][]term.SessionTab{"gr": {{ID: "1", Window: "10", Cwd: "/src/gr/docs"}, {ID: "2", Window: "20"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}

	// A sidebar in a tab with no session highlights nothing.
	got = stateFrom(data, "30", "")
	want.Current, want.Home, want.HomeDir = "", "30", "/tmp"
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

// In a panel, which is in no session, the state is the tab's of the window the panel was opened from,
// and that window is still a screen to show, as kspaces does not run in it.
func TestStateInPanel(t *testing.T) {
	data := []OSWindow{
		{Tabs: []Tab{{ID: 1, IsActive: true, Windows: []Window{
			{ID: 10, SessionName: "gr", LastFocusedAt: 5, Cwd: "/src/gr/docs"},
			{ID: 11, SessionName: "gr", LastFocusedAt: 9, Cwd: "/src/gr", IsActive: true},
			{ID: 12, SessionName: "gr", UserVars: map[string]string{term.DockVar: "1"}, Cwd: "/"},
		}}}},
		{IsFocused: true, LastFocused: true, Tabs: []Tab{{ID: 2, IsActive: true, Windows: []Window{
			{ID: 20, LastFocusedAt: 50, IsActive: true, UserVars: map[string]string{"kspaces_form": "1"}},
		}}}},
	}
	inPanel := term.State{
		Sessions: map[string]term.ID{"gr": "11"}, Windows: map[string]int{"gr": 2}, Focused: map[string]float64{"gr": 9},
		Current: "gr", Home: "11", HomeDir: "/src/gr",
		Screens: map[string]term.ID{"gr": "11"}, Own: map[term.ID]bool{"12": true, "20": true},
		Tabs: map[string][]term.SessionTab{"gr": {{ID: "1", Window: "11", Cwd: "/src/gr"}}},
	}
	t.Setenv(term.FromEnv, "11")
	for _, self := range []term.ID{"20", term.FocusedPane} {
		if got := StateOf(data, self); !reflect.DeepEqual(got, inPanel) {
			t.Errorf("from 11 in %s: got %#v\nwant %#v", self, got, inPanel)
		}
	}

	// Without it, the panel's own tab, in no session.
	t.Setenv(term.FromEnv, "")
	alone := inPanel
	alone.Current, alone.Home, alone.HomeDir = "", "20", ""
	if got := StateOf(data, "20"); !reflect.DeepEqual(got, alone) {
		t.Errorf("alone: got %#v\nwant %#v", got, alone)
	}
}

// A session's screen is its most recently focused window, as goto_session picks it, leaving out the
// picker and kspaces' docks and forms; without focus times, the active window of its active tab.
func TestScreens(t *testing.T) {
	picker := map[string]string{"kspaces_picker": "1"}
	data := []OSWindow{{Tabs: []Tab{
		{ID: 1, IsActive: true, Windows: []Window{
			{ID: 10, SessionName: "gr", LastFocusedAt: 5},
			{ID: 11, SessionName: "gr", LastFocusedAt: 9},
			{ID: 12, SessionName: "gr", LastFocusedAt: 20, UserVars: map[string]string{term.DockVar: "1"}},
			{ID: 13, SessionName: "gr", LastFocusedAt: 30, UserVars: map[string]string{"kspaces_form": "1"}},
			// The picker's overlay, which has focus.
			{ID: 14, SessionName: "gr", LastFocusedAt: 40, IsActive: true, UserVars: picker},
		}},
		// An older kitty gives no times.
		{ID: 2, Windows: []Window{{ID: 20, SessionName: "kitty"}, {ID: 21, SessionName: "kitty", IsActive: true}}},
		{ID: 3, IsActive: true, Windows: []Window{{ID: 30, SessionName: "kitty"}, {ID: 31, SessionName: "kitty", IsActive: true}}},
		{ID: 4, Windows: []Window{{ID: 40, SessionName: "docs"}, {ID: 41, SessionName: "docs"}}},
		// Only the picker: nothing to show.
		{ID: 5, IsActive: true, Windows: []Window{{ID: 50, SessionName: "notes", LastFocusedAt: 3, IsActive: true}}},
	}}}

	got := stateFrom(data, "50", "")
	want := term.State{
		Sessions: map[string]term.ID{"gr": "14", "kitty": "20", "docs": "40", "notes": "50"},
		Windows:  map[string]int{"gr": 4, "kitty": 4, "docs": 2, "notes": 1},
		// The picker's focus counts: it is over the session's tab.
		Focused: map[string]float64{"gr": 40, "kitty": 0, "docs": 0, "notes": 3},
		Current: "notes", Home: "50",
		Screens: map[string]term.ID{"gr": "11", "kitty": "31", "docs": "40"},
		Own:     map[term.ID]bool{"12": true, "13": true, "14": true},
		// The picker's tab shows the window under it; the sidebar's, its own, shows none.
		Tabs: map[string][]term.SessionTab{"gr": {{ID: "1", Window: "10"}}, "kitty": {{ID: "2", Window: "21"}, {ID: "3", Window: "31"}}, "docs": {{ID: "4", Window: "40"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

// A tab is named by the window kitty would focus in it: its title, what runs in its foreground, else what it
// was started with, and its directory.
func TestSessionTabs(t *testing.T) {
	data := []OSWindow{{Tabs: []Tab{
		{ID: 1, Windows: []Window{
			{ID: 10, SessionName: "gr", Title: "zsh", Cmdline: []string{"/bin/zsh"}},
			{ID: 11, SessionName: "gr", Title: "nvim main.go", IsActive: true, Cmdline: []string{"-zsh"}, Cwd: "/src/gr",
				ForegroundProcesses: []Process{{Cmdline: []string{"/bin/zsh"}}, {Cmdline: []string{"/usr/bin/nvim", "main.go"}}}},
		}},
		{ID: 2, Windows: []Window{{ID: 20, SessionName: "gr", Title: "~/src/gr", IsActive: true, Cmdline: []string{"-zsh"}}}},
	}}}
	got := stateFrom(data, "99", "").Tabs
	want := map[string][]term.SessionTab{"gr": {
		{ID: "1", Window: "11", Title: "nvim main.go", Program: "nvim", Cwd: "/src/gr"},
		{ID: "2", Window: "20", Title: "~/src/gr", Program: "zsh"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestStatuses(t *testing.T) {
	at := func(sec int64) time.Time { return time.Unix(sec, 0) }
	data := []OSWindow{{Tabs: []Tab{
		{ID: 1, Windows: []Window{
			// Several records: the most urgent one stands for the window. A noted time counts only for the
			// state it was noted for: build has changed to working since.
			{
				ID: 10, SessionName: "gr",
				UserVars: map[string]string{status.AtVar: `{"pid": 1, "records": {"deploy": ["blocked", 100], "build": ["blocked", 50]}}`},
				ProgramStatus: []status.Record{
					{ID: "build", State: "working"},
					{ID: "deploy", State: "blocked", App: "claude", Title: "approve"},
				},
			},
			// Idle is listed: the program is waiting for its next task.
			{ID: 11, SessionName: "gr", ProgramStatus: []status.Record{{State: "idle", App: "claude"}}},
			// A broken var only loses the times.
			{ID: 12, SessionName: "gr", UserVars: map[string]string{status.AtVar: "{"}, ProgramStatus: []status.Record{{State: "done", App: "go"}}},
		}},
		{ID: 2, Windows: []Window{
			{ID: 20, SessionName: "kitty", UserVars: map[string]string{status.AtVar: `{"records": {"": ["done", 300]}}`}, ProgramStatus: []status.Record{{State: "done", App: "make"}}},
			{ID: 21, Title: "scratch", ProgramStatus: []status.Record{{State: "error", Msg: "exit 1"}}},
			{ID: 22, SessionName: "kitty", UserVars: map[string]string{term.DockVar: "1"}, ProgramStatus: []status.Record{{State: "blocked"}}},
		}},
	}}}

	got := stateFrom(data, "", "").Statuses
	// Grouped by state, most urgent first, and within a state the most recent change first: the done
	// record noted at 300 comes before the one with no time.
	want := []status.Status{
		{
			Window: "10", Session: "gr",
			Record: status.Record{ID: "deploy", State: "blocked", App: "claude", Title: "approve", Since: at(100)},
			Others: []status.Record{{ID: "build", State: "working"}},
		},
		{Window: "21", WindowTitle: "scratch", Record: status.Record{State: "error", Msg: "exit 1"}},
		{Window: "20", Session: "kitty", Record: status.Record{State: "done", App: "make", Since: at(300)}},
		{Window: "12", Session: "gr", Record: status.Record{State: "done", App: "go"}},
		{Window: "11", Session: "gr", Record: status.Record{State: "idle", App: "claude"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}

	gotStates := []string{status.OfSession(got, "gr"), status.OfSession(got, "kitty"), status.OfSession(got, "docs")}
	if wantStates := []string{"blocked", "done", ""}; !reflect.DeepEqual(gotStates, wantStates) {
		t.Fatalf("session states: got %q, want %q", gotStates, wantStates)
	}
}

func TestKeyboardWindow(t *testing.T) {
	tabs := func(active int) []Tab {
		return []Tab{
			{ID: 1, IsActive: active == 1, Windows: []Window{{ID: 10, IsActive: true}, {ID: 11}}},
			{ID: 2, IsActive: active == 2, Windows: []Window{{ID: 20}, {ID: 21, IsActive: true}}},
		}
	}
	unfocused := []OSWindow{{Tabs: tabs(1)}, {LastFocused: true, Tabs: tabs(2)}}
	focused := []OSWindow{{IsFocused: true, Tabs: tabs(1)}, {LastFocused: true, Tabs: tabs(2)}}
	got := []term.ID{keyboardWindow(unfocused), keyboardWindow(focused), keyboardWindow(nil)}
	// Without a focused OS window, the one focused last stands in.
	if want := []term.ID{"21", "10", ""}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// The sidebar docks' widths come from `kitten @ ls`'s groups: an os-window dock listed in its active tab,
// one width per OS window, and neither a dock of another window nor one sized as a percentage.
func TestSidebarWidths(t *testing.T) {
	ls := `[
  {"is_focused": true, "tabs": [
    {"id": 1, "is_active": true,
     "windows": [{"id": 2, "session_name": "gr"}, {"id": 4, "user_vars": {"kspaces": "1"}}, {"id": 5}],
     "groups": [
       {"id": 2, "windows": [2]},
       {"dock": {"edge": "left", "focusable": true, "scope": "os-window", "size": "34"}, "id": 4, "windows": [4]},
       {"dock": {"edge": "bottom", "focusable": true, "scope": "tab", "size": "10"}, "id": 5, "windows": [5]}
     ]},
    {"id": 3, "is_active": false, "windows": [{"id": 6}], "groups": [{"id": 6, "windows": [6]}]}
  ]},
  {"tabs": [
    {"id": 7, "is_active": true,
     "windows": [{"id": 8}, {"id": 9, "user_vars": {"kspaces": "1"}}],
     "groups": [
       {"id": 8, "windows": [8]},
       {"dock": {"edge": "left", "focusable": true, "scope": "os-window", "size": "30"}, "id": 9, "windows": [9]}
     ]}
  ]},
  {"tabs": [
    {"id": 10, "is_active": true,
     "windows": [{"id": 11, "user_vars": {"kspaces": "1"}}],
     "groups": [{"dock": {"edge": "left", "focusable": true, "scope": "os-window", "size": "25%"}, "id": 11, "windows": [11]}]}
  ]}
]`
	var data []OSWindow
	if err := json.Unmarshal([]byte(ls), &data); err != nil {
		t.Fatal(err)
	}
	if got, want := SidebarWidths(data), []int{34, 30}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// kspaces' own windows carry a kspaces* variable; the launch variables every window kspaces opens in a
// session carries do not make it one.
func TestOwnWindow(t *testing.T) {
	var got []bool
	for _, vars := range []map[string]string{
		{"kspaces": "1"}, {"kspaces_form": "1"}, {"kspaces_picker": "1", "kspaces_popup": "1"},
		{"kspaces_space": "gr", "kspaces_worktree": "fix"}, {"kspaces_space": "gr", "kspaces_form": "1"}, {"mux": "s1"}, nil,
	} {
		got = append(got, Own(Window{UserVars: vars}))
	}
	if want := []bool{true, true, true, false, true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A tab of `kitten @ ls` is a term.Tab with its title, its layout, its splits tree and window groups, the
// biases a maximized window's splits had, and its windows' commands.
func TestSnapshotOfTab(t *testing.T) {
	const data = `[{"is_focused": true, "tabs": [{
	  "id": 1, "is_active": true, "title": "edit", "title_overridden": true, "layout": "splits",
	  "layout_state": {
	    "pairs": {"bias": 0.3, "one": 2, "two": 3},
	    "maximized": [{"saved_biases": [{"path": ["one"], "bias": 0.4}]}],
	    "all_windows": {"active_group_idx": 1, "window_groups": [{"id": 2, "window_ids": [2]}, {"id": 3, "window_ids": [3, 4]}]}
	  },
	  "windows": [
	    {"id": 2, "session_name": "gr", "cmdline": ["/bin/zsh"], "foreground_processes": [{"cmdline": ["make"]}],
	     "last_reported_cmdline": "make", "is_active": true},
	    {"id": 3, "session_name": "gr", "at_prompt": true},
	    {"id": 4, "session_name": "gr", "user_vars": {"kspaces_form": "1"}}
	  ]
	}]}]`
	var osws []OSWindow
	if err := json.Unmarshal([]byte(data), &osws); err != nil {
		t.Fatal(err)
	}
	got := SnapshotOf(osws).Tabs()
	want := []term.Tab{{
		ID: "1", Active: true, Title: "edit", TitleSet: true, Layout: "splits",
		Tree:        &term.Split{Horizontal: true, Bias: 0.3, One: &term.Split{Group: "2"}, Two: &term.Split{Group: "3"}},
		Groups:      []term.Group{{ID: "2", Panes: []term.ID{"2"}}, {ID: "3", Panes: []term.ID{"3", "4"}}},
		ActiveGroup: 1,
		Maximized:   [][]term.Restore{{{Path: []string{"one"}, Bias: 0.4}}},
		Panes: []term.Pane{
			{ID: "2", Session: "gr", Program: []string{"/bin/zsh"}, Foreground: [][]string{{"make"}}, LastCommand: "make", Active: true},
			{ID: "3", Session: "gr", AtPrompt: true},
			{ID: "4", Session: "gr", Vars: map[string]string{"kspaces_form": "1"}, Own: true},
		},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%#v\nwant\n%#v", got, want)
	}
}
