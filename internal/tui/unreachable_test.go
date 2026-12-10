package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/term"
	"github.com/chancez/kspaces/internal/tui/cells"
	"github.com/chancez/kspaces/internal/tui/look"
)

// unreachableFixture is remoteFixture with white not answering since it loaded: its copies are as it last
// said they were.
func unreachableFixture() spaces.Snapshot {
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.Err = "ssh: connect to host white: Connection refused"
	snap.Remotes["white"] = rv
	return snap
}

// menuTitles are the titles of the menu of the cursor's row.
func (e *sidebarEnv) menuTitles() []string {
	e.t.Helper()
	e.m.render()
	e.m.menuAtCursor()
	defer func() { e.m.menu = nil }()
	if e.m.menu == nil {
		e.t.Fatal("no menu at the cursor")
	}
	var out []string
	for _, it := range e.m.menu.items {
		out = append(out, it.Title)
	}
	return out
}

// A copy of a host that does not answer offers only what needs nothing of the host, and the list's own
// do not add to that host.
func TestUnreachableMenu(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(remoteFixture())
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	reachable := e.menuTitles()
	e.m.Update(unreachableFixture())
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	cut := e.menuTitles()
	e.m.cursor = e.hostHeaderRow("white")
	got := [][]string{reachable, cut, e.menuTitles()}
	want := [][]string{
		{"Open", "Remove worktree", "Hide worktree", "New worktree", "New worktree from PR", "New worktree from issue", "Fold worktrees", "New space on white"},
		{"Fold worktrees"},
		{"Fold host"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("menus\n%q\nwant\n%q", got, want)
	}
}

// A click or enter on a copy of a host that does not answer opens nothing and says why; one with windows
// here still switches to them.
func TestUnreachableOpen(t *testing.T) {
	e := newSidebarEnv(t)
	snap := unreachableFixture()
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.render()
	type result struct {
		Ran    bool
		Failed string
	}
	try := func(f func() tea.Cmd) result {
		e.m.failed = nil
		r := result{Ran: f() != nil}
		if e.m.failed != nil {
			r.Failed = e.m.failed.Error()
		}
		return r
	}
	i := e.hostRow("white", "white:homelab@dns")
	clicked := try(func() tea.Cmd { return e.clickRow(i) })
	e.m.cursor = i
	entered := try(func() tea.Cmd { return e.press("enter") })
	snap.Kitty.Sessions = map[string]term.ID{"white:homelab@dns": "40"}
	e.m.Update(snap)
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	open := try(func() tea.Cmd { return e.press("enter") })
	cut := "white is unreachable: ssh: connect to host white: Connection refused"
	got := []result{clicked, entered, open}
	want := []result{{Failed: cut}, {Failed: cut}, {Ran: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// A copy of a host that does not answer is drawn faint, its branch too, as it opens nothing.
func TestUnreachableFaint(t *testing.T) {
	e := newSidebarEnv(t)
	branch := func(snap spaces.Snapshot) cells.Cell {
		e.m.Update(snap)
		e.m.render()
		row := cells.Parse(scanned(e.m.renderRow(e.hostRow("white", "white:homelab@dns"))))[0]
		return row[slices.IndexFunc(row, func(c cells.Cell) bool { return c.R == 'd' })+4]
	}
	wt := spaces.Worktree{Branch: "dns"}
	plain := cells.Parse(e.m.th.Render(look.Plain, look.Branch(wt)))[0][0]
	faint := cells.Parse(e.m.th.Render(look.Plain, look.DimIf(true, look.Branch(wt))...))[0][0]
	got := []cells.Cell{branch(remoteFixture()), branch(unreachableFixture())}
	if want := []cells.Cell{plain, faint}; !reflect.DeepEqual(got, want) {
		t.Errorf("branch drawn %v, want %v", got, want)
	}
}

// A host that has not answered yet says so on its row, and offers nothing that needs it until it does.
func TestNotAnsweredYet(t *testing.T) {
	e := newSidebarEnv(t)
	snap := remoteFixture()
	snap.Remotes["white"] = spaces.RemoteView{}
	e.m.Update(snap)
	e.m.cursor = e.hostHeaderRow("white")
	menu := e.menuTitles()
	header := "▼ white connecting " + strings.Repeat("─", 11)
	got := []any{slices.Contains(e.spacesScreen(), header), menu}
	want := []any{true, []string{"Fold host"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
