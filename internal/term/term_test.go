package term

import (
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/status"
)

// Two displays: one with gr's tab, the sidebar beside it, and a form over it; one with web's two tabs,
// focused with none of their panes timed.
func fixture() Snapshot {
	return Snapshot{Displays: []Display{
		{Focused: true, Tabs: []Tab{{ID: "1", Active: true, Panes: []Pane{
			{ID: "10", Session: "gr", Title: "vim", Cwd: "/src/gr", Program: []string{"zsh"}, Foreground: [][]string{{"zsh"}, {"/usr/bin/nvim", "x"}}, Active: true, FocusedAt: 5},
			{ID: "11", Session: "gr", Title: "sh", Cwd: "/src/gr/docs", FocusedAt: 9, Statuses: []status.Record{{State: "working", App: "claude"}}},
			{ID: "12", Own: true, Aside: true, FocusedAt: 20},
			{ID: "13", Session: "gr", Own: true, FocusedAt: 1},
		}}}},
		{Tabs: []Tab{
			{ID: "2", Panes: []Pane{{ID: "20", Session: "web", Title: "logs", Program: []string{"-zsh"}}}},
			{ID: "3", Active: true, Panes: []Pane{{ID: "30", Session: "web", Title: "server", Active: true}}},
		}},
	}}
}

// wantState is fixture's State seen from the sidebar, 12.
func wantState() State {
	return State{
		Sessions: map[string]ID{"gr": "11", "web": "20"},
		Windows:  map[string]int{"gr": 3, "web": 2},
		Focused:  map[string]float64{"gr": 9, "web": 0},
		Current:  "gr",
		Home:     "11",
		HomeDir:  "/src/gr/docs",
		Statuses: []status.Status{{Window: "11", Session: "gr", WindowTitle: "sh", Record: status.Record{State: "working", App: "claude"}}},
		// gr's most recently focused; web, with no times, its active tab's active pane.
		Screens: map[string]ID{"gr": "11", "web": "30"},
		Own:     map[ID]bool{"12": true, "13": true},
		Tabs: map[string][]SessionTab{
			"gr":  {{ID: "1", Window: "10", Title: "vim", Program: "nvim", Cwd: "/src/gr"}},
			"web": {{ID: "2", Window: "20", Title: "logs", Program: "zsh"}, {ID: "3", Window: "30", Title: "server"}},
		},
	}
}

func TestStateOf(t *testing.T) {
	if got, want := StateOf(fixture(), "12", ""), wantState(); !reflect.DeepEqual(got, want) {
		t.Errorf("StateOf:\n got %+v\nwant %+v", got, want)
	}
}

// A popup's tab is the one of the pane it was opened from.
func TestStateOfFrom(t *testing.T) {
	want := wantState()
	want.Current, want.Home, want.HomeDir = "web", "30", ""
	if got := StateOf(fixture(), "99", "30"); !reflect.DeepEqual(got, want) {
		t.Errorf("StateOf from 30:\n got %+v\nwant %+v", got, want)
	}
}

// The pane with the keyboard is the focused display's active tab's active pane, else the one of the
// display focused last.
func TestKeyboardPane(t *testing.T) {
	snap := fixture()
	got := []ID{snap.KeyboardPane()}
	snap.Displays[0].Focused, snap.Displays[1].LastFocused = false, true
	got = append(got, snap.KeyboardPane())
	snap.Displays[1].LastFocused = false
	got = append(got, snap.KeyboardPane())
	if want := []ID{"10", "30", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("KeyboardPane = %v, want %v", got, want)
	}
}
