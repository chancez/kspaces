package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
)

// The edit space form starts from the space as it is, which it does not save unchanged; it refuses
// another space's name, says what a new name or directory does, and saves both.
func TestEditSpaceForm(t *testing.T) {
	var saved []string
	f := newEditSpaceForm(config.Config{}, "white", "scratch", "~/scratch", []string{"scratch", "notes"})
	f.apply = func(name, dir string) error { saved = append(saved, name+" "+dir); return nil }
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	text := func() string { return strings.Join(formScreen(f), "\n") }
	got := []bool{f.ready(), strings.Contains(text(), "Change its name or the directory it starts in")}
	f.Update(keyMsg("ctrl+u"))
	typeInto(f, "notes")
	got = append(got, strings.Contains(text(), "there is a space notes"))
	f.Update(keyMsg("ctrl+u"))
	typeInto(f, "journal")
	f.Update(keyMsg("tab"))
	f.Update(keyMsg("ctrl+u"))
	typeInto(f, "/srv/journal")
	got = append(got, strings.Contains(text(), "Renames scratch to journal"), strings.Contains(text(), "Starts its new windows in /srv/journal"))
	if _, cmd := f.Update(keyMsg("enter")); cmd != nil {
		f.Update(cmd())
	}
	if want := []bool{false, true, true, true, true}; !reflect.DeepEqual(got, want) || !reflect.DeepEqual(saved, []string{"journal /srv/journal"}) {
		t.Errorf("said %v, saved %q; the form:\n%s", got, saved, text())
	}
}

// A space's row offers Edit space, an ad hoc space's or a repository's, and a linked worktree's or a
// session's in no space does not.
func TestEditSpaceRow(t *testing.T) {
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
	if got, want := []bool{offers("scratch"), offers("gr"), offers("gr@dev"), offers("default")}, []bool{true, true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("Edit space offered on scratch, gr, gr@dev, default: %v, want %v", got, want)
	}
}
