package spaces

import (
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/term"
)

// Every window but kspaces' own, the most recently focused first, with what runs in it: for a provider's
// client, what the provider says.
func TestPanesOf(t *testing.T) {
	tabs := []term.Tab{
		{Title: "edit", Panes: []term.Pane{
			{ID: "1", Title: "nvim", Session: "gr", Cwd: "/src/gr", FocusedAt: 5, LastCommand: "nvim main.go"},
			{ID: "2", Session: "gr", Cwd: "/src/gr", FocusedAt: 9, Program: []string{"mux", "attach", "busy"}},
			{ID: "3", Session: "gr", FocusedAt: 10, Vars: map[string]string{"kspaces_picker": "1"}, Own: true},
		}},
		{Title: "zsh", Panes: []term.Pane{
			{ID: "4", Title: "~", Cwd: "/home", FocusedAt: 7, AtPrompt: true},
		}},
	}
	shows := map[term.ID]ProviderSession{"2": {Name: "busy", Command: "gr --watch", Cwd: "/src/gr/web"}}
	got := panesOf(tabs, shows)
	want := []Pane{
		{Window: "2", Session: "gr", Tab: "edit", Program: "gr --watch", Cwd: "/src/gr/web", FocusedAt: 9},
		{Window: "4", Title: "~", Tab: "zsh", Cwd: "/home", FocusedAt: 7},
		{Window: "1", Session: "gr", Title: "nvim", Tab: "edit", Program: "nvim main.go", Cwd: "/src/gr", FocusedAt: 5},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
