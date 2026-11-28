package tui

import (
	"reflect"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
)

// The rename form starts from the space's name, refuses another space's and one that is no name, and
// renames it to the one typed. An ad hoc space's row offers it, a repository's does not.
func TestRenameSpaceForm(t *testing.T) {
	var renamed []string
	f := renameSpaceForm(config.Config{}, "", "scratch", []string{"scratch", "notes"}, func(name string) error {
		renamed = append(renamed, name)
		return nil
	})
	f.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	var says []string
	for _, name := range []string{"notes", "a b", "journal"} {
		f.Update(keyMsg("ctrl+u"))
		typeInto(f, name)
		says = append(says, formScreen(f)[5])
	}
	if _, cmd := f.Update(keyMsg("enter")); cmd != nil {
		f.Update(cmd())
	}
	want := []string{
		"  there is a space notes",
		`  "a b": a space's name is letters, digits, '.', '_' and '-'`,
		"  Renames scratch to journal, with its sessions and its layout",
	}
	if !reflect.DeepEqual(says, want) || !reflect.DeepEqual(renamed, []string{"journal"}) {
		t.Errorf("said %q, renamed %q\nwant %q, journal", says, renamed, want)
	}

	e := newSidebarEnv(t)
	snap := fixture(time.Now())
	snap.Spaces = append(snap.Spaces, spaces.Space{Name: "scratch", Worktrees: []spaces.Worktree{{Session: "scratch"}}})
	e.m.Update(snap)
	offers := func(session string) bool {
		tg, _ := e.m.entryTarget(e.row(session))
		return slices.ContainsFunc(tg.Groups(e.m), func(g interact.Group[*sidebar]) bool {
			return slices.ContainsFunc(g.Actions, func(b interact.Bound[*sidebar]) bool { return b.Is(actRenameSpaceRow) })
		})
	}
	if got := []bool{offers("scratch"), offers("gr")}; !reflect.DeepEqual(got, []bool{true, false}) {
		t.Errorf("Rename space offered on scratch, gr: %v, want true, false", got)
	}
}
