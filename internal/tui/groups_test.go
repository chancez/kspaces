package tui

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/state"
	"github.com/chancez/kspaces/internal/tui/look"
)

// groupsFixture is fixture with gr and docs in work and kitty in personal, which groups lists in that
// order, and broken in none.
func groupsFixture() spaces.Snapshot {
	snap := fixture(time.Now())
	cfg := *snap.Config
	cfg.Spaces = []string{"/src/gr", "/src/kitty", "/src/docs", "/src/broken"}
	cfg.Space = map[string]config.SpaceSettings{"gr": {Group: "work"}, "docs": {Group: "work"}, "kitty": {Group: "personal"}}
	cfg.Groups = []string{"work", "personal"}
	snap.Config = &cfg
	for i := range snap.Spaces {
		snap.Spaces[i].Group = cfg.Space[snap.Spaces[i].Name].Group
	}
	snap.Order.Groups = cfg.Groups
	return snap
}

// newGroupsEnv is newSidebarEnv showing groupsFixture.
func newGroupsEnv(t *testing.T) *sidebarEnv {
	t.Helper()
	e := newSidebarEnv(t)
	e.m.Update(groupsFixture())
	e.m.render()
	return e
}

// savedHidden are the hidden groups saved.
func savedHidden() []string {
	return state.Load().Sidebar.Hidden
}

// The rows of groupsFixture, by what they show.
var (
	groupGr     = []string{"\u25bc " + repoIcon + "gr main", here + blocked + "dev pr/me/dev", "  " + branchIcon + "fix fix"}
	groupDocs   = "\u25b6 \uf110  docs main"
	groupKitty  = "  " + repoIcon + "kitty master"
	groupBroken = "  \uf00d  broken"
	workHeader  = headerLine(false, "WORK", 30)
	homeHeader  = headerLine(false, "PERSONAL", 30)
	workFolded  = heldHeaderLine(true, "WORK", 30)
)

// headerLine is a group's header in a list width cells wide: a rule in the caret column, its name, its
// fold icon, an open or a closed folder, and the rule on to the edge.
func headerLine(folded bool, name string, width int) string {
	icon := "\uf07c"
	if folded {
		icon = "\uf07b"
	}
	return "\u2500\u2500 " + name + " " + icon + "  " + strings.Repeat("\u2500", width-3-len(name)-4)
}

// heldHeaderLine is headerLine for a folded group holding the sidebar's own session, gr@dev: the edge of
// the session's row in place of the rule's start.
func heldHeaderLine(folded bool, name string, width int) string {
	return here + strings.TrimPrefix(headerLine(folded, name, width), "\u2500\u2500")
}

// A header is a divider: a rule, its name, its fold icon and the rule to the edge, at the default width
// and at the narrowest, where the rule after the icon goes first and then the name is cut, the icon kept,
// folded or not.
func TestGroupHeaderWidths(t *testing.T) {
	wide := func(rows ...string) []string {
		return append([]string{"SPACES               \uf002 \uf0b0 \uf0c9 \uf067", "", "  " + termIcon + "default", "", groupBroken, ""}, rows...)
	}
	narrow := func(rows ...string) []string {
		return append([]string{"SPACES \uf0b0 \uf0c9 \uf067", "", "  " + termIcon + "default", "", groupBroken, ""}, rows...)
	}
	grNarrow := []string{"\u25bc " + repoIcon + "gr main", here + blocked + "dev pr\u2026", "  " + branchIcon + "fix fix", "", "\u25b6 \uf110  docs m\u2026"}
	for _, c := range []struct {
		width  int
		folded bool
		want   []string
	}{
		{config.DefaultSidebarWidth, false, wide(headerLine(false, "WORK", 28), groupGr[0], groupGr[1], groupGr[2], "", groupDocs, "", headerLine(false, "PERSONAL", 28), groupKitty)},
		{config.DefaultSidebarWidth, true, wide(heldHeaderLine(true, "WORK", 28), "", headerLine(true, "PERSONAL", 28))},
		{config.MinSidebarWidth, false, narrow(append(append([]string{"\u2500\u2500 WORK \uf07c  \u2500"}, grNarrow...), "", "\u2500\u2500 PERS\u2026 \uf07c", "  "+repoIcon+"kitty")...)},
		{config.MinSidebarWidth, true, narrow(here+" WORK \uf07b  \u2500", "", "\u2500\u2500 PERS\u2026 \uf07b")},
	} {
		e := newGroupsEnv(t)
		e.m.Update(tea.WindowSizeMsg{Width: c.width, Height: 40})
		snap := groupsFixture()
		if c.folded {
			snap.Folded = map[string]bool{"/src/docs": true, spaces.GroupKey("work"): true, spaces.GroupKey("personal"): true}
		}
		e.m.Update(snap)
		if got := e.spacesScreen(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("width %d, folded %v:\n%q\nwant\n%q", c.width, c.folded, got, c.want)
		}
	}

	// Filtering, which ignores folds, has no icon: the rule runs on after the name. k is in broken too.
	e := newGroupsEnv(t)
	e.m.Update(tea.FocusMsg{})
	e.press("/", "k")
	want := []string{spacesTitle, filterPrompt + "k", groupBroken, "", "\u2500\u2500 PERSONAL " + strings.Repeat("\u2500", 30-12), groupKitty}
	if got := e.spacesScreen(); !reflect.DeepEqual(got, want) {
		t.Errorf("filtering:\n%q\nwant\n%q", got, want)
	}
}

// groupsScreen is the spaces list with rows after the session in no space and broken, in no group.
func groupsScreen(rows ...string) []string {
	return append([]string{spacesTitle, "", "  " + termIcon + "default", "", groupBroken}, rows...)
}

// The spaces in no group come first, then each group under a header, muted, with a caret, its spaces
// under it.
func TestGroupHeaders(t *testing.T) {
	e := newGroupsEnv(t)
	want := groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupDocs, "", homeHeader, groupKitty)
	if got := e.spacesScreen(); !reflect.DeepEqual(got, want) {
		t.Errorf("spaces list:\n%q\nwant\n%q", got, want)
	}
	line := strings.Split(e.m.render(), "\n")[headerRows+e.headerRow("work")]
	if name := e.m.th.Render(look.Plain, look.GroupHeader("work")); !strings.Contains(line, name) {
		t.Errorf("header %q has no %q", line, name)
	}
}

// headerRow is the index of the header of group.
func (e *sidebarEnv) headerRow(group string) int {
	e.t.Helper()
	for i, r := range e.m.rows {
		if r.Group != nil && r.Group.Name == group {
			return i
		}
	}
	e.t.Fatalf("no header for %s", group)
	return 0
}

// space on a group's header folds its spaces into it, in every sidebar, and again shows them.
func TestFoldGroupKey(t *testing.T) {
	e := newGroupsEnv(t)
	e.m.Update(tea.FocusMsg{})
	e.press("k", "k")
	if got := e.highlighted(); !reflect.DeepEqual(got, []string{workHeader}) {
		t.Fatalf("cursor on %q", got)
	}
	e.press("space")
	type state struct {
		Screen, Cursor []string
		Folded         []string
	}
	got := state{e.spacesScreen(), e.highlighted(), e.folded()}
	want := state{groupsScreen("", workFolded, "", homeHeader, groupKitty), []string{workFolded}, []string{"/src/docs", "group:work"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("folded:\n%#v\nwant\n%#v", got, want)
	}
	e.press("space")
	got = state{e.spacesScreen(), e.highlighted(), e.folded()}
	want = state{groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupDocs, "", homeHeader, groupKitty), []string{workHeader}, []string{"/src/docs"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unfolded:\n%#v\nwant\n%#v", got, want)
	}
}

// A click anywhere on a header folds its group or shows it again: its fold icon, its name or its rule,
// as a header has nothing to open. Its menu folds it too.
func TestFoldGroupClick(t *testing.T) {
	e := newGroupsEnv(t)
	work := e.headerRow("work")
	folded := groupsScreen("", workFolded, "", homeHeader, groupKitty)
	unfolded := groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupDocs, "", homeHeader, groupKitty)
	x, y := e.zone(fmt.Sprintf(entryZone, work))
	for _, c := range []struct {
		on     string
		click  func()
		screen []string
		saved  []string
	}{
		{"icon", func() { e.click(fmt.Sprintf(caretZone, work), tea.MouseLeft) }, folded, []string{"/src/docs", "group:work"}},
		{"name", func() { e.clickAt(x+3, y, tea.MouseLeft) }, unfolded, []string{"/src/docs"}},
		{"leading rule", func() { e.clickAt(x, y, tea.MouseLeft) }, folded, []string{"/src/docs", "group:work"}},
		{"trailing rule", func() { e.clickAt(x+20, y, tea.MouseLeft) }, unfolded, []string{"/src/docs"}},
	} {
		c.click()
		if got := e.spacesScreen(); !reflect.DeepEqual(got, c.screen) || !reflect.DeepEqual(e.folded(), c.saved) {
			t.Errorf("%s clicked, folded %q:\n%q\nwant\n%q", c.on, e.folded(), got, c.screen)
		}
	}

	e.click(fmt.Sprintf(entryZone, work), tea.MouseRight)
	want := []string{menuRule("Group"), menuItem("Fold group", "space"), " Rename group", menuRule("Space"), " Select", menuItem("New space", "a"), menuItem("Add repository", "A"),
		menuRule("Groups"), " New group", menuRule("")}
	if got := e.screen()[y+1 : y+11]; !reflect.DeepEqual(got, want) {
		t.Errorf("menu:\n%q\nwant\n%q", got, want)
	}
	e.click(fmt.Sprintf(menuZone, 0), tea.MouseLeft)
	if got := e.spacesScreen(); !reflect.DeepEqual(got, folded) {
		t.Errorf("Fold group:\n%q\nwant\n%q", got, folded)
	}
}

// The list's menu has a Groups section, each group ticked while it is shown; choosing one hides it, in
// every sidebar, header, spaces and status entries all, and choosing it again shows it. The attention
// filter shows nothing of a hidden group.
func TestGroupsMenu(t *testing.T) {
	e := newGroupsEnv(t)
	menu := func(work, personal bool) []string {
		return []string{
			menuRule("Sort"), "\uf00c Manual", "  Activity", "  Status",
			menuRule("Filter"), "  Only what is not idle", "  Only open sessions", "  Hide suspended sessions",
			menuRule("Rows"), "  Select",
			menuRule("Space"), "  New space                 a", "  Add repository            A",
			menuRule("Groups"), mark(work) + " work", mark(personal) + " personal", "  New group",
			menuRule(""),
		}
	}
	e.click(sortZone, tea.MouseRight)
	if got := e.screen()[1:19]; !reflect.DeepEqual(got, menu(true, true)) {
		t.Errorf("menu:\n%q\nwant\n%q", got, menu(true, true))
	}
	type state struct {
		Screen  []string
		Windows []int
		Hidden  []string
	}
	now := func() state {
		var windows []int
		for _, s := range e.m.kitty.Statuses {
			windows = append(windows, s.Window)
		}
		return state{e.spacesScreen(), windows, savedHidden()}
	}
	e.click(fmt.Sprintf(menuZone, 9), tea.MouseLeft)
	hidden := state{groupsScreen("", homeHeader, groupKitty), []int{21, 23}, []string{"work"}}
	if got := now(); e.m.menu != nil || !reflect.DeepEqual(got, hidden) {
		t.Errorf("work hidden, menu open %v:\n%#v\nwant\n%#v", e.m.menu != nil, got, hidden)
	}
	e.click(sortZone, tea.MouseRight)
	if got := e.screen()[1:19]; !reflect.DeepEqual(got, menu(false, true)) {
		t.Errorf("menu with work hidden:\n%q\nwant\n%q", got, menu(false, true))
	}
	e.press("esc")

	// Of what is not idle, only work's sessions and a window in no session have a status.
	e.press("f")
	nothing := []string{filteredTitle("active"), "", "Nothing needs you"}
	if got := e.spacesScreen(); !reflect.DeepEqual(got, nothing) {
		t.Errorf("attention filter:\n%q\nwant\n%q", got, nothing)
	}
	e.press("f")

	// A refresh keeps it hidden, as every sidebar reads it.
	snap := groupsFixture()
	snap.Hidden = spaces.LoadHidden()
	e.m.Update(snap)
	if got := now(); !reflect.DeepEqual(got, hidden) {
		t.Errorf("refreshed:\n%#v\nwant\n%#v", got, hidden)
	}

	e.click(sortZone, tea.MouseRight)
	e.click(fmt.Sprintf(menuZone, 9), tea.MouseLeft)
	shown := state{groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupDocs, "", homeHeader, groupKitty), []int{20, 21, 22, 23}, nil}
	if got := now(); !reflect.DeepEqual(got, shown) {
		t.Errorf("work shown:\n%#v\nwant\n%#v", got, shown)
	}
}

// mark is the mark of a menu item chosen, or the blank of one not.
func mark(chosen bool) string {
	if chosen {
		return "\uf00c"
	}
	return " "
}

// K and J move a space among its group's only: past the first or the last of them they do nothing, and a
// space alone in its group, or in none, stays put.
func TestMoveKeysInGroup(t *testing.T) {
	e := newGroupsEnv(t)
	cfg := newConfig(t, orderConfig)
	type state struct {
		Screen, Cursor []string
		Config         string
		Kept           []string
	}
	now := func() state { return state{e.spacesScreen(), e.highlighted(), cfg(), keptOrder(t)} }
	unmoved := state{groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupDocs, "", homeHeader, groupKitty), []string{groupGr[0]}, orderConfig, nil}

	e.m.Update(tea.FocusMsg{})
	e.press("k", "K")
	if got := now(); !reflect.DeepEqual(got, unmoved) {
		t.Errorf("K on gr, first in work:\n%#v\nwant\n%#v", got, unmoved)
	}
	e.press("J")
	moved := state{groupsScreen("", workHeader, groupDocs, "", groupGr[0], groupGr[1], groupGr[2], "", homeHeader, groupKitty), []string{groupGr[0]},
		orderConfig, []string{"/src/broken", "work:/src/docs", "work:/src/gr", "personal:/src/kitty"}}
	if got := now(); !reflect.DeepEqual(got, moved) {
		t.Errorf("J on gr:\n%#v\nwant\n%#v", got, moved)
	}
	e.press("J")
	if got := now(); !reflect.DeepEqual(got, moved) {
		t.Errorf("J on gr, last in work:\n%#v\nwant\n%#v", got, moved)
	}
	for _, c := range []struct {
		name string
		keys []string
		on   string
	}{
		// From gr@dev, the sidebar's own, where focus puts the cursor.
		{"kitty, alone in personal", []string{"j", "j", "j", "K", "J"}, groupKitty},
		{"broken, alone in no group", []string{"g", "j", "K", "J"}, groupBroken},
	} {
		e.m.Update(tea.FocusMsg{})
		e.press(c.keys...)
		want := moved
		want.Cursor = []string{c.on}
		if got := now(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n%#v\nwant\n%#v", c.name, got, want)
		}
	}
}

// groupsConfig is groupsFixture's spaces as kspaces.toml lists them, each with its group.
const groupsConfig = "# Mine.\nspaces = [\n  { path = \"/src/gr\", group = \"work\" }, # work\n  # the terminal\n" +
	"  { path = \"/src/kitty\", group = \"personal\" },\n  { path = \"/src/docs\", group = \"work\" },\n  \"/src/broken\",\n]\n"

// Dragging a space onto another group's space puts it in that group, where that space is, on this
// machine's server, the config left as it is; onto a session in no space, first in no group. A group left
// empty stays, until it is removed.
func TestDragAcrossGroups(t *testing.T) {
	e := newGroupsEnv(t)
	cfg := newConfig(t, groupsConfig)
	type state struct {
		Screen []string
		Config string
		Kept   []string
	}
	now := func() state { return state{e.spacesScreen(), cfg(), keptOrder(t)} }
	e.pressOn("kitty", headerRows+e.row("docs"))
	e.letGo(headerRows + e.row("docs"))
	want := state{groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupKitty, "", groupDocs, "", homeHeader),
		groupsConfig, []string{"/src/broken", "work:/src/gr", "work:/src/kitty", "work:/src/docs"}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("kitty onto docs:\n%#v\nwant\n%#v", got, want)
	}
	e.pressOn("docs", headerRows+e.row("default"))
	e.letGo(headerRows + e.row("default"))
	want = state{[]string{spacesTitle, "", "  " + termIcon + "default", "", groupDocs, "", groupBroken, "", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupKitty, "", homeHeader},
		groupsConfig, []string{"/src/docs", "/src/broken", "work:/src/gr", "work:/src/kitty"}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("docs onto default:\n%#v\nwant\n%#v", got, want)
	}
	// docs onto work's header: first in work.
	e.pressOn("docs", headerRows+e.headerRow("work"))
	e.letGo(headerRows + e.headerRow("work"))
	want = state{groupsScreen("", workHeader, groupDocs, "", groupGr[0], groupGr[1], groupGr[2], "", groupKitty, "", homeHeader),
		groupsConfig, []string{"/src/broken", "work:/src/docs", "work:/src/gr", "work:/src/kitty"}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("docs onto work's header:\n%#v\nwant\n%#v", got, want)
	}
}

// Add repository on a group's header, or on one of its spaces' rows, opens the form on that group; on a
// session in no space, on none.
func TestAddSpaceInGroup(t *testing.T) {
	e := newGroupsEnv(t)
	e.m.Update(tea.FocusMsg{})
	calls := fakeKittenCalls(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []int{e.headerRow("personal"), e.row("docs"), e.row("default")} {
		e.m.cursor = at
		if cmd := e.press("A"); cmd != nil {
			cmd()
		}
	}
	var got [][]string
	for _, call := range calls() {
		if i := slices.Index(call, exe); i >= 0 {
			got = append(got, call[i+1:])
		}
	}
	if want := [][]string{{"add", "--group", "personal"}, {"add", "--group", "work"}, {"add"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("launched %q\nwant %q", got, want)
	}
}

// The picker names a grouped space's entries after its group, so a query finds them by it.
func TestPickerGroups(t *testing.T) {
	m := newPicker(0, ScopeSpaces)
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 40})
	m.Update(groupsFixture())
	got := pickerScreen(m)[6:13]
	want := []string{
		open + "default",
		open + "work / gr  main",
		blocked + "work / gr / dev  pr/me/dev",
		"   work / gr / fix  fix",
		"   work / docs  main",
		"\uf110  work / docs / notes  notes",
		"   personal / kitty  master",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("picker:\n%q\nwant\n%q", got, want)
	}
	typeInto(m, "personal")
	if got := pickerScreen(m)[2:4]; !reflect.DeepEqual(got, []string{"   personal / kitty  master", ""}) {
		t.Errorf("after personal:\n%q", got)
	}
}

// hiddenRow is the index of the hidden spaces' header.
func (e *sidebarEnv) hiddenRow() int {
	e.t.Helper()
	for i, r := range e.m.rows {
		if r.Group != nil && r.Group.Hidden {
			return i
		}
	}
	e.t.Fatalf("no header for the hidden spaces")
	return 0
}

// keptHidden are the spaces this machine's server keeps, each with its group, and hidden ones marked.
func keptHidden(t *testing.T) []string {
	t.Helper()
	hd, err := spaces.ThisHost().Load(true)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range hd.AdHoc {
		s := a.Group + ":" + a.Key()
		if a.Hidden {
			s += " (hidden)"
		}
		if len(a.HiddenWorktrees) > 0 {
			s += " " + fmt.Sprint(a.HiddenWorktrees)
		}
		out = append(out, s)
	}
	return out
}

// Hide space on a space's row lists it apart, last, under the hidden spaces' header, folded until it is
// unfolded, on this machine's server, which keeps its group; Unhide space puts it back in its group. H
// does the same, a linked worktree's row hides its space, and a session in no space has neither.
func TestHideSpace(t *testing.T) {
	e := newGroupsEnv(t)
	newConfig(t, groupsConfig)
	type state struct {
		Screen []string
		Kept   []string
		Folded []string
	}
	now := func() state { return state{e.spacesScreen(), keptHidden(t), e.folded()} }

	e.click(fmt.Sprintf(entryZone, e.row("docs")), tea.MouseRight)
	if cmd := e.menuItem("Hide space"); cmd != nil {
		cmd()
	}
	want := state{groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", homeHeader, groupKitty, "", headerLine(true, "HIDDEN", 30)),
		[]string{"work:/src/docs (hidden)"}, nil}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("docs hidden:\n%#v\nwant\n%#v", got, want)
	}

	e.click(fmt.Sprintf(caretZone, e.hiddenRow()), tea.MouseLeft)
	want = state{groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", homeHeader, groupKitty, "", headerLine(false, "HIDDEN", 30), "  "+groupDocs),
		[]string{"work:/src/docs (hidden)"}, []string{"/src/docs", spaces.HiddenKey}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("hidden spaces unfolded:\n%#v\nwant\n%#v", got, want)
	}
	// A click on its name folds it again, as a group's header does, and another unfolds it.
	x, y := e.zone(fmt.Sprintf(entryZone, e.hiddenRow()))
	e.clickAt(x+3, y, tea.MouseLeft)
	if got := e.folded(); !reflect.DeepEqual(got, []string{"/src/docs"}) {
		t.Errorf("a click on HIDDEN: folded %q", got)
	}
	e.clickAt(x+3, y, tea.MouseLeft)

	e.click(fmt.Sprintf(entryZone, e.row("docs")), tea.MouseRight)
	if cmd := e.menuItem("Unhide space"); cmd != nil {
		cmd()
	}
	want = state{groupsScreen("", workHeader, groupGr[0], groupGr[1], groupGr[2], "", groupDocs, "", homeHeader, groupKitty),
		[]string{"work:/src/docs"}, []string{"/src/docs", spaces.HiddenKey}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("docs shown again:\n%#v\nwant\n%#v", got, want)
	}

	// H hides the cursor's space as the menu does.
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.row("kitty")
	if cmd := e.press("H"); cmd != nil {
		cmd()
	}
	if got, want := keptHidden(t), []string{"work:/src/docs", "personal:/src/kitty (hidden)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("H on kitty: kept %q, want %q", got, want)
	}
	// A linked worktree's row hides the worktree alone, into its space's hidden worktrees' row, folded.
	e.click(fmt.Sprintf(entryZone, e.row("gr@dev")), tea.MouseRight)
	if cmd := e.menuItem("Hide worktree"); cmd != nil {
		cmd()
	}
	gotWt := []any{keptHidden(t), e.spacesScreen()[7:11]}
	wantWt := []any{[]string{"work:/src/docs", "personal:/src/kitty (hidden)", "work:/src/gr [dev]"},
		[]string{"\u25bc " + repoIcon + "gr main", "  " + branchIcon + "fix fix", "  \u25b6 1 hidden", ""}}
	if !reflect.DeepEqual(gotWt, wantWt) {
		t.Errorf("Hide worktree on gr@dev:\n%q\nwant\n%q", gotWt, wantWt)
	}

	e.click(fmt.Sprintf(entryZone, e.row("default")), tea.MouseRight)
	for _, it := range e.m.menu.items {
		if it.Title == "Hide space" || it.Title == "Unhide space" {
			t.Errorf("default's menu has %q", it.Title)
		}
	}
}

// Hide space on another host's space has that host's server hide it, in the background, its rows moved
// under the hidden spaces' header, folded, here at once.
func TestHideRemoteSpace(t *testing.T) {
	e := newSidebarEnv(t)
	var edits []spaces.SpaceEdit
	was := queueEdit
	queueEdit = func(_ *spaces.Poller, host string, ed spaces.SpaceEdit) <-chan error {
		edits = append(edits, ed)
		done := make(chan error, 1)
		done <- nil
		return done
	}
	t.Cleanup(func() { queueEdit = was })
	e.m.Update(remoteFixture())
	e.m.render()
	e.click(fmt.Sprintf(entryZone, e.hostRow("white", "white:homelab")), tea.MouseRight)
	if cmd := e.menuItem("Hide space"); cmd != nil {
		cmd()
	}
	hidden := slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.Group != nil && r.Group.Hidden && r.Host == "white" })
	got := []any{edits, hidden >= 0 && e.m.rows[hidden].Folded, slices.ContainsFunc(e.m.rows, func(r spaces.Row) bool { return r.Space != nil && r.Space.Name == "homelab" })}
	want := []any{[]spaces.SpaceEdit{{Op: spaces.EditHide, Key: "/home/me/homelab", Config: true, Hidden: true}}, true, false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// A hidden space does not move, and K and J move a space past its group's shown spaces alone, a drop on
// the hidden spaces leaving it where it was.
func TestMoveWithHidden(t *testing.T) {
	e := newSidebarEnv(t)
	snap := groupsFixture()
	for i := range snap.Spaces {
		snap.Spaces[i].Hidden = snap.Spaces[i].Name == "docs"
	}
	// work last, so docs, hidden, would be next to gr were it among the shown.
	snap.Order.Groups = []string{"personal", "work"}
	snap.Folded = map[string]bool{spaces.HiddenKey: true}
	e.m.Update(snap)
	e.m.render()
	newConfig(t, groupsConfig)
	unmoved := groupsScreen("", homeHeader, groupKitty, "", workHeader, groupGr[0], groupGr[1], groupGr[2], "", headerLine(false, "HIDDEN", 30),
		"  \u25bc "+repoIcon+"docs main", "    \uf110  notes notes")
	now := func() []any { return []any{e.spacesScreen(), keptOrder(t)} }
	want := []any{unmoved, []string(nil)}

	e.m.Update(tea.FocusMsg{})
	e.press("k", "J")
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("J on gr, alone shown in work:\n%#v\nwant\n%#v", got, want)
	}
	e.m.cursor = e.row("docs")
	e.press("K")
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("K on docs, hidden:\n%#v\nwant\n%#v", got, want)
	}
	e.pressOn("kitty", headerRows+e.hiddenRow())
	e.letGo(headerRows + e.hiddenRow())
	e.pressOn("kitty", headerRows+e.row("docs"))
	e.letGo(headerRows + e.row("docs"))
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("kitty dropped on the hidden spaces:\n%#v\nwant\n%#v", got, want)
	}
	// A move kept leaves the hidden spaces as they are, hidden, in their group, after the rest.
	e.pressOn("gr", headerRows+e.row("kitty"))
	e.letGo(headerRows + e.row("kitty"))
	want = []any{groupsScreen("", homeHeader, groupGr[0], groupGr[1], groupGr[2], "", groupKitty, "", workHeader, "", headerLine(false, "HIDDEN", 30),
		"  \u25bc "+repoIcon+"docs main", "    \uf110  notes notes"), []string{"/src/broken", "personal:/src/gr", "personal:/src/kitty", "work:/src/docs"}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("gr dropped on kitty:\n%#v\nwant\n%#v", got, want)
	}
}

// A load from before a space was hidden or shown does not undo it: the rows keep it so until a load says
// its host has it so, after which the loads are as they say. A failed edit lets go of it.
func TestHideOutlivesStaleLoad(t *testing.T) {
	e := newGroupsEnv(t)
	newConfig(t, groupsConfig)
	docsHidden := func() bool {
		return slices.ContainsFunc(e.m.rows, func(r spaces.Row) bool { return r.Group != nil && r.Group.Hidden })
	}
	load := func(hidden bool) {
		snap := groupsFixture()
		for i := range snap.Spaces {
			snap.Spaces[i].Hidden = hidden && snap.Spaces[i].Name == "docs"
		}
		e.m.Update(snap)
		e.m.render()
	}
	e.click(fmt.Sprintf(entryZone, e.row("docs")), tea.MouseRight)
	e.menuItem("Hide space")
	var got []bool
	load(false)
	got = append(got, docsHidden())
	load(true)
	got = append(got, docsHidden())
	load(false)
	got = append(got, docsHidden())

	e.click(fmt.Sprintf(entryZone, e.row("docs")), tea.MouseRight)
	e.menuItem("Hide space")
	e.m.Update(failedMsg{errors.New("no edit")})
	load(false)
	got = append(got, docsHidden())
	if want := []bool{true, true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("hidden after each load %v, want %v", got, want)
	}
}

// Hide in the select mode hides the ticked worktrees, or the spaces whose own rows are ticked, and leaves the
// mode; Unhide shows once a hidden one is ticked, and shows them again.
func TestHideSelected(t *testing.T) {
	e := newGroupsEnv(t)
	newConfig(t, groupsConfig)
	var run func(cmd tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				run(c)
			}
		}
	}
	e.press("v")
	e.clickRow(e.row("gr@fix"))
	e.clickRow(e.row("gr@dev"))
	e.clickRow(e.row("kitty"))
	run(e.press("H"))
	got := []any{keptHidden(t), e.m.selecting}
	want := []any{[]string{"work:/src/gr [dev fix]", "personal:/src/kitty (hidden)"}, false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("H on gr's worktrees and kitty: %q, want %q", got, want)
	}
	e.click(fmt.Sprintf(caretZone, e.hiddenRow()), tea.MouseLeft)
	e.press("v")
	e.clickRow(e.row("docs"))
	if slices.Contains(e.buttons(), "Unhide") {
		t.Errorf("Unhide offered with no hidden space ticked: %q", e.buttons())
	}
	e.clickRow(e.row("kitty"))
	run(e.clickButton("Unhide"))
	if got, want := keptHidden(t), []string{"work:/src/gr [dev fix]", "personal:/src/kitty"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Unhide on docs and kitty: kept %q, want %q", got, want)
	}
}

// A hidden space's rows are drawn faint, an open one's too, set in, with the same text as when shown.
func TestHiddenRowsFaint(t *testing.T) {
	e := newGroupsEnv(t)
	line := func(hidden bool) string {
		snap := groupsFixture()
		for i := range snap.Spaces {
			snap.Spaces[i].Hidden = hidden && snap.Spaces[i].Name == "gr"
		}
		snap.Folded = map[string]bool{spaces.HiddenKey: true}
		e.m.Update(snap)
		return strings.Split(e.m.render(), "\n")[headerRows+e.row("gr@dev")]
	}
	shown, hidden := line(false), line(true)
	// Dim is SGR 2, alone or among others.
	dims := func(s string) int { return len(regexp.MustCompile(`\x1b\[(\d+;)*2(;\d+)*m`).FindAllString(s, -1)) }
	// Set in, too, under the hidden spaces' header.
	if "  "+strings.TrimRight(ansi.Strip(shown), " ") != strings.TrimRight(ansi.Strip(hidden), " ") || dims(shown) != 0 || dims(hidden) == 0 {
		t.Errorf("shown %q\nhidden %q", shown, hidden)
	}
}

// A space's hidden worktrees' row folds and unfolds with a click anywhere on it or space, each machine's
// own, and every way of going over the list goes over it, folded or not, as it is a row of the space with
// no worktree of its own: the cursor, menus, the keys' help, hovering, the select mode, the filters and a
// drag. Unhide worktree on one of them lists it with the others again.
func TestHiddenWorktreesRow(t *testing.T) {
	e := newGroupsEnv(t)
	newConfig(t, groupsConfig)
	snap := groupsFixture()
	for i := range snap.Spaces {
		if snap.Spaces[i].Name == "gr" {
			snap.Spaces[i].HiddenWorktrees = []string{"fix"}
		}
	}
	e.m.Update(snap)
	e.m.render()
	rowOf := func() int {
		return slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.HiddenWorktrees })
	}
	lines := func() []string { return e.spacesScreen()[7:11] }
	folded := []string{"▼ " + repoIcon + "gr main", here + blocked + "dev pr/me/dev", "  ▶ 1 hidden", ""}
	unfolded := []string{"▼ " + repoIcon + "gr main", here + blocked + "dev pr/me/dev", "  ▼ 1 hidden", "  " + branchIcon + "fix fix"}
	if got := lines(); !reflect.DeepEqual(got, folded) {
		t.Errorf("folded:\n%q\nwant\n%q", got, folded)
	}
	x, y := e.zone(fmt.Sprintf(entryZone, rowOf()))
	e.clickAt(x+8, y, tea.MouseLeft)
	if got := []any{lines(), e.folded()}; !reflect.DeepEqual(got, []any{unfolded, []string{"/src/docs", spaces.HiddenWorktreesKey("/src/gr")}}) {
		t.Errorf("clicked open: %q", got)
	}

	for _, fold := range []bool{false, true} {
		e.m.Update(tea.FocusMsg{})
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
		}
		e.press("/", "f", "i", "x")
		e.press("esc")
		e.press("f")
		e.press("f")
		e.pressOn("kitty", headerRows+rowOf())
		e.letGo(headerRows + rowOf())
		if fold {
			break
		}
		e.click(fmt.Sprintf(caretZone, rowOf()), tea.MouseLeft)
	}

	e.click(fmt.Sprintf(caretZone, rowOf()), tea.MouseLeft)
	e.click(fmt.Sprintf(entryZone, e.row("gr@fix")), tea.MouseRight)
	if cmd := e.menuItem("Unhide worktree"); cmd != nil {
		cmd()
	}
	if got, want := e.spacesScreen()[7:11], []string{"▼ " + repoIcon + "gr main", here + blocked + "dev pr/me/dev", "  " + branchIcon + "fix fix", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("fix shown again:\n%q\nwant\n%q", got, want)
	}
}
