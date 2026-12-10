package tui

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
)

// tabsFixture is fixture with gr@dev, the sidebar's own session, in two tabs, its own the first, and
// default in one.
func tabsFixture() spaces.Snapshot {
	snap := fixture(time.Now())
	snap.Kitty.Tabs = map[string][]kitty.SessionTab{
		"gr@dev":  {{ID: "1", Window: "11", Title: "nvim main.go", Program: "nvim"}, {ID: "2", Window: "25", Title: "~/src/gr", Program: "zsh"}},
		"default": {{ID: "3", Window: "12", Title: "make", Program: "make"}},
	}
	return snap
}

// A session of two tabs or more lists them under its worktree's row, each by its icon, for what runs in it,
// and its title, the sidebar's own marked, one of one tab too. T folds them away, for good, and
// lists them again; a tab's row has no box to tick and no popup, and offers opening it, closing it and
// folding them. A click on one focuses its window, t opens a shell tab in its session, and c closes it.
func TestSessionTabs(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	e.m.Update(tabsFixture())
	e.m.render()
	dev := e.row("gr@dev")
	listed := []string{here + blocked + "dev pr/me/dev", here + "  \ue62b  nvim main.go", "    \uf120  ~/src/gr"}
	lines := func() []string { return e.spacesScreen()[headerRows+dev : headerRows+dev+3] }
	def := e.row("default")
	one := []string{"  " + termIcon + "default", "    \uf489  make"}
	if got := []any{lines(), e.spacesScreen()[headerRows+def : headerRows+def+2]}; !reflect.DeepEqual(got, []any{listed, one}) {
		t.Errorf("tabs:\n%q\nwant\n%q", got, []any{listed, one})
	}

	// Focus puts the cursor on the session's row, not on one of its tabs'.
	e.m.Update(tea.FocusMsg{})
	if got := e.highlighted(); !reflect.DeepEqual(got, listed[:1]) {
		t.Errorf("focused, the cursor is on %q", got)
	}
	e.press("T")
	folded := []string{here + blocked + "dev pr/me/dev", "  " + branchIcon + "fix fix"}
	if got := []any{lines()[:2], e.folded()}; !reflect.DeepEqual(got, []any{folded, []string{"/src/docs", spaces.TabsKey("gr@dev")}}) {
		t.Errorf("T on gr@dev: %q", got)
	}
	e.press("T")
	if got := []any{lines(), e.folded()}; !reflect.DeepEqual(got, []any{listed, []string{"/src/docs"}}) {
		t.Errorf("T again: %q", got)
	}

	tab := slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.Tab != nil && r.Tab.ID == "2" })
	e.click(fmt.Sprintf(entryZone, tab), tea.MouseRight)
	var titles []string
	for _, it := range e.m.menu.items {
		titles = append(titles, it.Title)
	}
	e.press("esc")
	e.hover(fmt.Sprintf(entryZone, tab))
	e.tick()
	popup, _ := e.m.rowPopup()
	e.press("v")
	_, ticks := e.m.tick(tab)
	e.press("esc")
	if got := []any{titles, popup == nil, ticks}; !reflect.DeepEqual(got, []any{[]string{"Open", "New tab", "Close tab", "Fold tabs", "New space"}, true, false}) {
		t.Errorf("a tab's row: menu, no popup, no box: %q", got)
	}

	if cmd := e.clickRow(tab); cmd != nil {
		cmd()
	}
	if got := calls(); !slices.ContainsFunc(got, func(c []string) bool { return slices.Contains(c, "focus-window") && slices.Contains(c, "id:25") }) {
		t.Errorf("a click on the zsh tab ran %q", got)
	}

	e.m.cursor = tab
	if cmd := e.press("t"); cmd != nil {
		cmd()
	}
	if got := calls(); !slices.ContainsFunc(got, func(c []string) bool {
		return slices.Contains(c, "--type=tab") && slices.Contains(c, "--add-to-session=gr@dev")
	}) {
		t.Errorf("t on the zsh tab ran %q", got)
	}
	if cmd := e.press("c"); cmd != nil {
		cmd()
	}
	if got := calls(); !slices.ContainsFunc(got, func(c []string) bool { return slices.Contains(c, "close-tab") && slices.Contains(c, "id:2") }) {
		t.Errorf("c on the zsh tab ran %q", got)
	}
}

// Every way of going over the list goes over a tab's row, as it is a row of its worktree's session that is
// no worktree of its own: the cursor, menus, the keys' help, hovering, the select mode, the filters, moves
// and a drag, which moves nothing onto it.
func TestSessionTabsEverywhere(t *testing.T) {
	e := newSidebarEnv(t)
	fakeKittenCalls(t)
	snap := tabsFixture()
	snap.Kitty.Tabs["gr"] = []kitty.SessionTab{{ID: "4", Window: "10", Program: "claude"}, {ID: "5", Window: "26"}}
	e.m.Update(snap)
	e.m.render()
	e.m.Update(tea.FocusMsg{})
	before := e.spacesScreen()
	for i := range e.m.rows {
		if e.m.rows[i].Blank() {
			continue
		}
		e.m.cursor = i
		e.press("?")
		e.press("esc")
		e.click(fmt.Sprintf(entryZone, i), tea.MouseRight)
		e.press("esc")
		e.hover(fmt.Sprintf(entryZone, i))
		e.tick()
		e.press("v", "space")
		e.bar()
		e.press("esc")
		if e.m.rows[i].Tab != nil {
			e.press("K", "J")
		}
	}
	e.press("/", "d", "e", "v")
	e.press("esc")
	e.press("f")
	e.press("f")
	tab := slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.Tab != nil && r.Tab.ID == "5" })
	e.pressOn("kitty", headerRows+tab)
	e.letGo(headerRows + tab)
	if got := e.spacesScreen(); !reflect.DeepEqual(got, before) {
		t.Errorf("after going over every row:\n%q\nwant\n%q", got, before)
	}
}

// Another host's copy with no windows here lists the tabs its host keeps of it, faint, while its sessions
// run there; a click on one opens the copy, all of its tabs.
func TestKeptTabRows(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.Layouts = map[string][]spaces.KeptTab{"homelab": {{Title: "logs", Sessions: []string{"@a"}}, {Sessions: []string{"@b"}}}}
	snap.Remotes["white"] = rv
	snap.Sessions = []spaces.ProviderSession{
		{ID: "white:@a", Host: "white", Space: "homelab", State: "running", Command: "tail -f x"},
		{ID: "white:@b", Host: "white", Space: "homelab", State: "running", Command: "nvim main.go"},
	}
	e.m.Update(snap)
	e.m.render()
	row := e.hostRow("white", "white:homelab")
	got := e.spacesScreen()[headerRows+row : headerRows+row+3]
	want := []string{"\u25bc " + repoIcon + "homelab main", "    \uf489  logs", "    \ue62b  nvim main.go"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("white's homelab:\n%q\nwant\n%q", got, want)
	}
	if !e.m.rows[row+1].Kept {
		t.Error("the tab row is not white's kept tab")
	}
	if cmd := e.clickRow(row + 2); cmd != nil {
		cmd()
	}
	if got := calls(); !slices.ContainsFunc(got, func(c []string) bool { return slices.Contains(c, "--add-to-session=white:homelab") }) {
		t.Errorf("a click on a kept tab ran %q", got)
	}
}

// New tab on another host's copy, from its row or one of its tabs', opens a shell on that host, in the
// worktree, as opening the copy afresh does.
func TestRemoteNewTab(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	snap := remoteFixture()
	snap.Kitty.Windows["white:homelab@dns"] = 1
	snap.Kitty.Sessions["white:homelab@dns"] = "40"
	snap.Kitty.Tabs = map[string][]kitty.SessionTab{"white:homelab@dns": {{ID: "7", Window: "40", Title: "zsh", Program: "zsh"}}}
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.render()
	row := e.hostRow("white", "white:homelab@dns")
	var ran []bool
	for _, i := range []int{row, row + 1} {
		e.m.cursor = i
		if cmd := e.press("t"); cmd != nil {
			cmd()
		}
		ran = append(ran, slices.ContainsFunc(calls(), func(c []string) bool {
			return slices.Contains(c, "--add-to-session=white:homelab@dns") && slices.Contains(c, "ssh") &&
				slices.Contains(c, "cwd=/home/me/homelab/.worktrees/dns") && slices.Contains(c, "white")
		}))
		e.press("esc")
	}
	if want := []bool{true, true}; !reflect.DeepEqual(ran, want) {
		t.Errorf("t on white's dns and its tab opened a shell there: %v, ran %q", ran, calls())
	}
}
