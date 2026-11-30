package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/state"
	"github.com/chancez/kspaces/internal/tui/look"
)

// orderFixture is fixture with focus times, gr@fix focused last, then kitty, docs@notes, gr@dev and
// default, gr and broken never, and the sort mode saved, as spaces.Shared.View reads it.
func orderFixture() spaces.Snapshot {
	snap := fixture(time.Now())
	snap.Order = spaces.Order{
		Mode:     spaces.LoadSort(),
		Focused:  map[string]float64{"gr@fix": 50, "kitty": 30, "docs@notes": 20, "gr@dev": 10, "default": 5},
		Statuses: snap.Kitty.Statuses,
	}
	return snap
}

// newOrderEnv is newSidebarEnv showing orderFixture.
func newOrderEnv(t *testing.T) *sidebarEnv {
	t.Helper()
	e := newSidebarEnv(t)
	e.m.Update(orderFixture())
	e.m.render()
	return e
}

// keptOrder is the order of the spaces this machine's server keeps, by key, each after its group and a
// colon when it is in one.
func keptOrder(t *testing.T) []string {
	t.Helper()
	hd, err := spaces.ThisHost().Load(true)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range hd.AdHoc {
		if a.Group != "" {
			out = append(out, a.Group+":"+a.Key())
		} else {
			out = append(out, a.Key())
		}
	}
	return out
}

// savedSort is the sort mode saved.
func savedSort() string {
	return state.Load().Sidebar.Sort
}

// The spaces list in each sort mode, its button on the title showing the mode.
var (
	manualScreen = []string{
		spacesTitle,
		"",
		"  " + termIcon + "default",
		"",
		"\u25bc " + repoIcon + "gr main",
		here + blocked + "dev pr/me/dev",
		"  " + branchIcon + "fix fix",
		"",
		"  " + repoIcon + "kitty master",
		"",
		"\u25b6 \uf110  docs main",
		"",
		"  \uf00d  broken",
	}
	// gr by fix, the most recent, then kitty and docs; broken never focused.
	activityScreen = []string{
		"SPACES                 \uf002 \uf0b0 \uf017 \uf067",
		"",
		"  " + termIcon + "default",
		"",
		"\u25bc " + repoIcon + "gr main",
		"  " + branchIcon + "fix fix",
		here + blocked + "dev pr/me/dev",
		"",
		"  " + repoIcon + "kitty master",
		"",
		"\u25b6 \uf110  docs main",
		"",
		"  \uf00d  broken",
	}
	// gr by dev, blocked, then docs by notes, working; kitty and broken have none, kitty focused later.
	statusScreen = []string{
		"SPACES                 \uf002 \uf0b0 \uf071 \uf067",
		"",
		"  " + termIcon + "default",
		"",
		"\u25bc " + repoIcon + "gr main",
		here + blocked + "dev pr/me/dev",
		"  " + branchIcon + "fix fix",
		"",
		"\u25b6 \uf110  docs main",
		"",
		"  " + repoIcon + "kitty master",
		"",
		"  \uf00d  broken",
	}
)

// A click on the sort button, or s, goes on to the next mode, in every sidebar: the rows reorder and the
// cursor stays on its row. The button is lit while the mouse is on it.
func TestSortButton(t *testing.T) {
	e := newOrderEnv(t)
	e.m.Update(tea.FocusMsg{})
	if got := e.spacesScreen(); !reflect.DeepEqual(got, manualScreen) {
		t.Fatalf("manual:\n%q\nwant\n%q", got, manualScreen)
	}
	lit := e.m.th.Render(look.Plain, look.SortButton(spaces.SortManual, true))
	e.hover(sortZone)
	if got := strings.Split(e.m.render(), "\n")[0]; !strings.Contains(got, lit) {
		t.Errorf("button under the mouse not lit: %q", got)
	}
	e.m.Update(mouseLeftMsg{})
	if got := strings.Split(e.m.render(), "\n")[0]; strings.Contains(got, lit) {
		t.Errorf("button lit with the mouse gone: %q", got)
	}

	for _, step := range []struct {
		name   string
		cycle  func()
		screen []string
		saved  string
	}{
		{"click", func() { e.click(sortZone, tea.MouseLeft) }, activityScreen, "activity"},
		{"s", func() { e.press("s") }, statusScreen, "status"},
		{"click", func() { e.click(sortZone, tea.MouseLeft) }, manualScreen, "manual"},
	} {
		step.cycle()
		if got := e.spacesScreen(); !reflect.DeepEqual(got, step.screen) {
			t.Errorf("after a %s:\n%q\nwant\n%q", step.name, got, step.screen)
		}
		if got := savedSort(); got != step.saved {
			t.Errorf("after a %s saved %q, want %q", step.name, got, step.saved)
		}
		if got := e.highlighted(); !reflect.DeepEqual(got, []string{here + blocked + "dev pr/me/dev"}) {
			t.Errorf("after a %s the cursor is on %q", step.name, got)
		}
	}

	// A refresh keeps the mode and the cursor's row as it reorders.
	e.press("s")
	e.m.Update(orderFixture())
	if got := e.spacesScreen(); !reflect.DeepEqual(got[4:7], activityScreen[4:7]) {
		t.Errorf("refreshed:\n%q", got)
	}
	if got := e.highlighted(); !reflect.DeepEqual(got, []string{here + blocked + "dev pr/me/dev"}) {
		t.Errorf("refreshed, the cursor is on %q", got)
	}
}

// A right click on the sort button opens a menu of the modes under it, the one chosen now marked and
// selected, and the attention filter in a section of its own; choosing a mode sorts by it.
func TestSortMenu(t *testing.T) {
	e := newOrderEnv(t)
	e.click(sortZone, tea.MouseRight)
	want := []string{
		menuRule("Sort"), "\uf00c Manual", "  Activity", "  Status",
		menuRule("Filter"), "  Only what is not idle", "  Only open sessions", "  Hide suspended sessions",
		menuRule("Rows"), "  Select", menuRule("Space"), "  New space                 a", menuRule("Groups"), "  New group", menuRule(""),
	}
	if got := e.screen()[1:16]; !reflect.DeepEqual(got, want) {
		t.Errorf("menu:\n%q\nwant\n%q", got, want)
	}
	if got := e.highlighted(); !reflect.DeepEqual(got, []string{"\uf00c Manual"}) {
		t.Errorf("highlighted %q", got)
	}
	e.click(fmt.Sprintf(menuZone, 2), tea.MouseLeft)
	if got := e.spacesScreen(); e.m.menu != nil || !reflect.DeepEqual(got, statusScreen) {
		t.Errorf("Status chose, menu open %v:\n%q\nwant\n%q", e.m.menu != nil, got, statusScreen)
	}
	if got := savedSort(); got != "status" {
		t.Errorf("saved %q", got)
	}
	e.click(sortZone, tea.MouseRight)
	want = []string{
		menuRule("Sort"), "  Manual", "  Activity", "\uf00c Status",
		menuRule("Filter"), "  Only what is not idle", "  Only open sessions", "  Hide suspended sessions",
		menuRule("Rows"), "  Select", menuRule("Space"), "  New space                 a", menuRule("Groups"), "  New group", menuRule(""),
	}
	if got := e.screen()[1:16]; !reflect.DeepEqual(got, want) {
		t.Errorf("menu again:\n%q\nwant\n%q", got, want)
	}
}

// orderConfig is a kspaces.toml listing the fixture's spaces with comments, in a config directory of the
// test's own.
const orderConfig = "# Mine.\nspaces = [\n  \"/src/gr\", # work\n  # the terminal\n  \"/src/kitty\",\n  \"/src/docs\",\n  \"/src/broken\",\n]\n"

// newConfig writes text as the config, and returns a function that reads it back. The spaces it lists,
// which kspaces no longer reads, this machine's server keeps, in their groups, as a host that had them in
// its config now does.
func newConfig(t *testing.T, text string) func() string {
	t.Helper()
	keepListed(t, text)
	path := filepath.Join(t.TempDir(), "kspaces", "kspaces.toml")
	t.Setenv("XDG_CONFIG_HOME", filepath.Dir(filepath.Dir(path)))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return func() string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

// savedOrder is the worktrees' order saved.
func savedOrder() map[string][]string {
	return state.Load().Sidebar.Order
}

// K and J move the cursor's row up and down, sent from another window too: a linked worktree within its
// space, saved in the state directory, and a space, in kspaces.toml with its comments. Moving in an
// automatic mode switches to manual, from the order shown.
func TestMoveKeys(t *testing.T) {
	e := newOrderEnv(t)
	cfg := newConfig(t, orderConfig)
	type state struct {
		Screen       []string
		Cursor       []string
		Config, Sort string
		Kept         []string
		Order        map[string][]string
	}
	now := func() state {
		return state{Screen: e.spacesScreen(), Cursor: e.highlighted(), Config: cfg(), Kept: keptOrder(t), Order: savedOrder(), Sort: savedSort()}
	}
	gr := []string{"\u25bc " + repoIcon + "gr main", here + blocked + "dev pr/me/dev", "  " + branchIcon + "fix fix"}
	dev, fix := gr[1], gr[2]
	kitty, docs, broken := "  "+repoIcon+"kitty master", "\u25b6 \uf110  docs main", "  \uf00d  broken"
	screen := func(title string, rows ...string) []string {
		return append([]string{title, "", "  " + termIcon + "default"}, rows...)
	}

	// Without focus, as kitty's send-key sends them, starting on the sidebar's own session.
	e.press("J")
	want := state{
		Screen: screen(spacesTitle, "", gr[0], fix, dev, "", kitty, "", docs, "", broken),
		Cursor: []string{dev}, Config: orderConfig, Kept: []string{"/src/gr", "/src/kitty", "/src/docs", "/src/broken"}, Order: map[string][]string{"/src/gr": {"fix", "dev"}},
	}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("J on dev:\n%#v\nwant\n%#v", got, want)
	}
	// The last stays last.
	e.press("J")
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("J on the last:\n%#v\nwant\n%#v", got, want)
	}

	e.press("k", "k", "J")
	want.Screen = screen(spacesTitle, "", kitty, "", gr[0], fix, dev, "", docs, "", broken)
	want.Cursor = []string{gr[0]}
	want.Kept = []string{"/src/kitty", "/src/gr", "/src/docs", "/src/broken"}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("J on gr:\n%#v\nwant\n%#v", got, want)
	}

	// By activity gr comes first again, dev after fix, which K moves above it: manual, as shown.
	e.press("s", "j", "j", "K")
	want = state{
		Screen: screen(spacesTitle, "", gr[0], dev, fix, "", kitty, "", docs, "", broken),
		Cursor: []string{dev}, Config: orderConfig, Kept: []string{"/src/gr", "/src/kitty", "/src/docs", "/src/broken"},
		Order: map[string][]string{"/src/docs": {"notes"}, "/src/gr": {"dev", "fix"}}, Sort: "manual",
	}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("K in activity:\n%#v\nwant\n%#v", got, want)
	}

	// A session in no space does not move.
	e.press("g", "K", "J")
	want.Cursor = []string{"  " + termIcon + "default"}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("K and J on default:\n%#v\nwant\n%#v", got, want)
	}
}

// While a menu is open the rows keep their order, so what it was opened on stays by it; the next refresh
// after it closes reorders them.
func TestHoldWhileMenuOpen(t *testing.T) {
	e := newOrderEnv(t)
	e.press("s")
	e.m.Update(tea.BlurMsg{})
	busy := orderFixture()
	busy.Order.Focused["docs@notes"] = 100
	e.click(fmt.Sprintf(entryZone, e.row("kitty")), tea.MouseRight)
	e.m.Update(busy)
	e.m.render()
	keys := func() []string {
		var out []string
		for _, r := range e.m.rows {
			out = append(out, rowKey(r))
		}
		return out
	}
	if got, want := keys(), []string{"default", "", "gr", "gr@fix", "gr@dev", "", "kitty", "", "docs", "", "/src/broken"}; !reflect.DeepEqual(got, want) {
		t.Errorf("refreshed under the menu: %q, want %q", got, want)
	}
	e.press("esc")
	e.m.Update(busy)
	want := []string{"\u25b6 \uf110  docs main", "", "\u25bc " + repoIcon + "gr main", "  " + branchIcon + "fix fix", here + blocked + "dev pr/me/dev", "", "  " + repoIcon + "kitty master", "", "  \uf00d  broken"}
	if got := e.spacesScreen()[4:13]; !reflect.DeepEqual(got, want) {
		t.Errorf("refreshed with the menu closed:\n%q\nwant\n%q", got, want)
	}
}

// pressOn presses the left button on session's row, moves with it down to each of ys, screen rows, and
// draws the screen.
func (e *sidebarEnv) pressOn(session string, ys ...int) {
	e.t.Helper()
	x, y := e.zone(fmt.Sprintf(entryZone, e.row(session)))
	e.m.Update(tea.MouseClickMsg{X: x + 4, Y: y, Button: tea.MouseLeft})
	for _, y := range ys {
		e.m.Update(tea.MouseMotionMsg{X: x + 4, Y: y, Button: tea.MouseLeft})
	}
	e.m.render()
}

// letGo releases the left button at screen row y.
func (e *sidebarEnv) letGo(y int) tea.Cmd {
	_, cmd := e.m.Update(tea.MouseReleaseMsg{X: 4, Y: y, Button: tea.MouseLeft})
	e.m.render()
	return cmd
}

// Dragging a space moves it among the spaces, the rows showing where it goes as it goes with the dragged
// row lit; letting go keeps the order on this machine's server, the config left as it is. A row taller
// than the dragged one is moved past only once the mouse is past where it would land.
func TestDragSpace(t *testing.T) {
	e := newOrderEnv(t)
	cfg := newConfig(t, orderConfig)
	gr := []string{"\u25bc " + repoIcon + "gr main", here + blocked + "dev pr/me/dev", "  " + branchIcon + "fix fix"}
	kitty, docs, broken := "  "+repoIcon+"kitty master", "\u25b6 \uf110  docs main", "  \uf00d  broken"
	screen := func(rows ...string) []string {
		return append([]string{spacesTitle, "", "  " + termIcon + "default", ""}, rows...)
	}
	type state struct {
		Screen, Lit []string
		Config      string
		Kept        []string
	}
	now := func() state { return state{e.spacesScreen(), e.highlighted(), cfg(), keptOrder(t)} }

	// kitty, on screen row 8, onto docs on 10.
	e.pressOn("kitty", 9, 10)
	want := state{screen(gr[0], gr[1], gr[2], "", docs, "", kitty, "", broken), []string{kitty}, orderConfig, []string{"/src/gr", "/src/kitty", "/src/docs", "/src/broken"}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("dragging kitty onto docs:\n%#v\nwant\n%#v", got, want)
	}
	e.letGo(10)
	want = state{screen(gr[0], gr[1], gr[2], "", docs, "", kitty, "", broken), nil, orderConfig,
		[]string{"/src/gr", "/src/docs", "/src/kitty", "/src/broken"}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("dropped:\n%#v\nwant\n%#v", got, want)
	}

	// docs, on row 8, up over gr's worktrees: on fix it would land under the mouse with gr there again,
	// so it waits for gr's own row.
	e.pressOn("docs", 6)
	if got := e.spacesScreen(); !reflect.DeepEqual(got, want.Screen) {
		t.Errorf("docs on fix:\n%q\nwant\n%q", got, want.Screen)
	}
	e.m.Update(tea.MouseMotionMsg{X: 4, Y: 4, Button: tea.MouseLeft})
	e.letGo(4)
	want = state{screen(docs, "", gr[0], gr[1], gr[2], "", kitty, "", broken), nil, orderConfig,
		[]string{"/src/docs", "/src/gr", "/src/kitty", "/src/broken"}}
	if got := now(); !reflect.DeepEqual(got, want) {
		t.Errorf("docs onto gr:\n%#v\nwant\n%#v", got, want)
	}
}

// Dragging a linked worktree moves it among its space's, kept in the state directory; past the space's
// last it stays its last. esc or a right click puts it back.
func TestDragWorktree(t *testing.T) {
	e := newOrderEnv(t)
	cfg := newConfig(t, orderConfig)
	head, dev, fix := "\u25bc "+repoIcon+"gr main", here+blocked+"dev pr/me/dev", "  "+branchIcon+"fix fix"
	type state struct {
		Rows, Lit []string
		Config    string
		Order     map[string][]string
	}
	now := func() state { return state{e.spacesScreen()[4:7], e.highlighted(), cfg(), savedOrder()} }

	for _, cancel := range []func(){
		func() { e.press("esc") },
		func() { e.m.Update(tea.MouseClickMsg{X: 4, Y: 6, Button: tea.MouseRight}) },
	} {
		e.pressOn("gr@dev", 6, 12)
		if got, want := now(), (state{[]string{head, fix, dev}, []string{dev}, orderConfig, nil}); !reflect.DeepEqual(got, want) {
			t.Errorf("dragging dev past the space:\n%#v\nwant\n%#v", got, want)
		}
		cancel()
		e.letGo(12)
		if got, want := now(), (state{[]string{head, dev, fix}, nil, orderConfig, nil}); !reflect.DeepEqual(got, want) {
			t.Errorf("cancelled:\n%#v\nwant\n%#v", got, want)
		}
		if e.m.menu != nil {
			t.Error("the right click opened a menu")
		}
	}

	e.pressOn("gr@dev", 6)
	e.letGo(6)
	if got, want := now(), (state{[]string{head, fix, dev}, nil, orderConfig, map[string][]string{"/src/gr": {"fix", "dev"}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("dropped:\n%#v\nwant\n%#v", got, want)
	}
	// Let go on the row it was pressed on, it is a click, which opens it.
	e.pressOn("gr@fix")
	if cmd := e.letGo(5); cmd == nil || !reflect.DeepEqual(now().Rows, []string{head, fix, dev}) {
		t.Errorf("clicking fix: opened %v, rows %q", cmd != nil, now().Rows)
	}
}

// Dragging in an automatic mode switches to manual, from the order shown: the spaces, on this machine's
// server, and every space's worktrees as they were shown, then the move.
func TestDragSwitchesToManual(t *testing.T) {
	e := newOrderEnv(t)
	cfg := newConfig(t, orderConfig)
	e.click(sortZone, tea.MouseLeft)
	if got := e.spacesScreen(); !reflect.DeepEqual(got, activityScreen) {
		t.Fatalf("activity:\n%q\nwant\n%q", got, activityScreen)
	}
	// docs, on row 10, onto kitty on 8.
	e.pressOn("docs", 8)
	e.letGo(8)
	want := []string{
		spacesTitle, "", "  " + termIcon + "default", "",
		"\u25bc " + repoIcon + "gr main", "  " + branchIcon + "fix fix", here + blocked + "dev pr/me/dev", "",
		"\u25b6 \uf110  docs main", "", "  " + repoIcon + "kitty master", "", "  \uf00d  broken",
	}
	if got := e.spacesScreen(); !reflect.DeepEqual(got, want) {
		t.Errorf("dropped:\n%q\nwant\n%q", got, want)
	}
	type saved struct {
		Config, Sort string
		Kept         []string
		Order        map[string][]string
	}
	files := saved{cfg(), savedSort(), keptOrder(t), savedOrder()}
	wantFiles := saved{
		orderConfig,
		"manual",
		[]string{"/src/gr", "/src/docs", "/src/kitty", "/src/broken"},
		map[string][]string{"/src/docs": {"notes"}, "/src/gr": {"fix", "dev"}},
	}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Errorf("saved %#v\nwant %#v", files, wantFiles)
	}
}

// Through the pixel mouse filter, motion with the left button is a drag between a press on a row and its
// release, and otherwise the mouse leaving, which closes the hover popup. While a row is pressed a
// refresh does not move the rows.
func TestDragOrLeave(t *testing.T) {
	e := newOrderEnv(t)
	e.m.mouse = &pixelMouse{on: true, cellW: 1, cellH: 1}
	send := func(msg tea.Msg) {
		e.m.Update(e.m.mouse.filter(e.m, msg))
		e.m.render()
	}
	e.hover(fmt.Sprintf(entryZone, e.entry(20)))
	send(tea.MouseMotionMsg{X: 4, Y: 30, Button: tea.MouseLeft})
	if e.m.hovered() >= 0 {
		t.Error("the popup stayed with the mouse out of the window")
	}

	e.press("s")
	busy := orderFixture()
	busy.Order.Focused["kitty"] = 100
	send(tea.MouseClickMsg{X: 4, Y: 8, Button: tea.MouseLeft})
	e.m.Update(busy)
	send(tea.MouseMotionMsg{X: 4, Y: 10, Button: tea.MouseLeft})
	want := []string{"\u25bc " + repoIcon + "gr main", "  " + branchIcon + "fix fix", here + blocked + "dev pr/me/dev", "", "\u25b6 \uf110  docs main", "", "  " + repoIcon + "kitty master"}
	if got := e.spacesScreen()[4:11]; !reflect.DeepEqual(got, want) {
		t.Errorf("dragging kitty onto docs:\n%q\nwant\n%q", got, want)
	}
	send(tea.MouseReleaseMsg{X: 4, Y: 10, Button: tea.MouseLeft})
	send(tea.MouseMotionMsg{X: 4, Y: 10, Button: tea.MouseLeft})
	if e.m.press != nil {
		t.Error("motion after the release dragged")
	}
}

// An ad hoc space moves among the spaces as a repository does, by its name on this machine's server.
func TestMoveAdHocSpace(t *testing.T) {
	e := newSidebarEnv(t)
	newConfig(t, orderConfig)
	if _, err := spaces.ThisHost().NewSpace(spaces.AdHocSpace{Name: "scratch"}); err != nil {
		t.Fatal(err)
	}
	snap := orderFixture()
	snap.Spaces = append(snap.Spaces, spaces.Space{Name: "scratch", Worktrees: []spaces.Worktree{{Session: "scratch"}}})
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.row("scratch")
	e.press("K")
	got := []any{e.spacesScreen()[len(e.spacesScreen())-3:], keptOrder(t)}
	want := []any{[]string{"  " + termIcon + "scratch", "", "  \uf00d  broken"}, []string{"/src/gr", "/src/kitty", "/src/docs", "scratch", "/src/broken"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("K on scratch: %q, want %q", got, want)
	}
}

// Dragging an ad hoc space onto another moves it there, each by its own name, as neither has a root.
func TestDragAdHocSpace(t *testing.T) {
	e := newSidebarEnv(t)
	newConfig(t, orderConfig)
	for _, name := range []string{"scratch", "notes"} {
		if _, err := spaces.ThisHost().NewSpace(spaces.AdHocSpace{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	snap := orderFixture()
	snap.Spaces = append(snap.Spaces, spaces.Space{Name: "scratch", Worktrees: []spaces.Worktree{{Session: "scratch"}}},
		spaces.Space{Name: "notes", Worktrees: []spaces.Worktree{{Session: "notes"}}})
	e.m.Update(snap)
	e.m.render()
	_, y := e.zone(fmt.Sprintf(entryZone, e.row("scratch")))
	e.pressOn("notes", y)
	e.letGo(y)
	var names []string
	for _, r := range e.m.rows {
		if r.AdHoc {
			names = append(names, r.Space.Name)
		}
	}
	got := []any{names, keptOrder(t)}
	want := []any{[]string{"notes", "scratch"}, []string{"/src/gr", "/src/kitty", "/src/docs", "/src/broken", "notes", "scratch"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// listedSpace is an entry of a config's spaces list in a test: "/src/gr", or { path = "/src/gr", group = "work" }.
var listedSpace = regexp.MustCompile(`\{ path = "([^"]+)", group = "([^"]+)" \}|"(/src/[^"]+)"`)

// keepListed has this machine's server keep the spaces text's spaces list names, in order, each in its
// group, in the state directory the sidebar's test env gave it.
func keepListed(t *testing.T, text string) {
	t.Helper()
	var kept []spaces.AdHocSpace
	for _, m := range listedSpace.FindAllStringSubmatch(text, -1) {
		if m[1] != "" {
			kept = append(kept, spaces.AdHocSpace{Root: m[1], Group: m[2]})
		} else {
			kept = append(kept, spaces.AdHocSpace{Root: m[3]})
		}
	}
	if len(kept) == 0 {
		return
	}
	data, err := json.Marshal(map[string]any{"spaces": kept})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := state.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spaces.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}
