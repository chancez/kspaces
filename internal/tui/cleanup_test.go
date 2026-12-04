package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/cells"
	"github.com/chancez/kspaces/internal/tui/look"
)

// cleanupFixture is gr with three linked worktrees that look done with: dev's PR merged, fix's upstream
// gone with two files not committed, and old merged but locked.
func cleanupFixture() (*spaces.Space, []spaces.Cleanup) {
	space := &spaces.Space{Name: "gr", Root: "/src/gr", Worktrees: []spaces.Worktree{
		{Path: "/src/gr", Branch: "main", Session: "gr"},
		{Path: "/src/gr/.worktrees/dev", Branch: "pr/me/dev", Session: "gr@dev"},
		{Path: "/src/gr/.worktrees/fix", Branch: "fix", Session: "gr@fix"},
		{Path: "/src/gr/.worktrees/old", Branch: "old", Session: "gr@old", Locked: true},
	}}
	return space, []spaces.Cleanup{
		{Space: "gr", Worktree: space.Worktrees[1], Reasons: []string{"PR #12 merged"}},
		{Space: "gr", Worktree: space.Worktrees[2], Reasons: []string{"upstream gone"}, Changes: 2},
		{Space: "gr", Worktree: space.Worktrees[3], Reasons: []string{"merged into main"}, Refused: errors.New("locked")},
	}
}

func cleanupScreen(f *cleanupForm) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(f.render()), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

// The clean up form ticks the worktrees that lose nothing; space ticks the cursor's, saying what is lost,
// but not one git would refuse. y removes the ticked ones in one background process, forcing git for those
// with changes.
func TestCleanupForm(t *testing.T) {
	launched := fakeKitten(t)
	space, items := cleanupFixture()
	f := newCleanupForm(space, items, false)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	want := []string{
		"",
		"  Clean up worktrees of gr",
		"",
		"  \u2611 dev  PR #12 merged",
		"  \u2610 fix  upstream gone; 2 files not committed",
		"  \u2610 old  merged into main; locked",
		"",
		"  Each closes its session and is removed; its branch is kept.",
		"",
		"   Remove 1 worktree y    Cancel n",
		"",
	}
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("form:\n%q\nwant\n%q", got, want)
	}
	press := func(keys ...string) {
		for _, k := range keys {
			f.Update(keyMsg(k))
		}
	}
	press("j", "space", "j", "space")
	want[4] = "  \u2611 fix  upstream gone; 2 files not committed, lost"
	want[9] = "   Remove 2 worktrees y    Cancel n"
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("after ticking fix and old:\n%q\nwant\n%q", got, want)
	}
	// The cursor's bar is on old, the last.
	if f.cursor != 2 {
		t.Errorf("cursor %d", f.cursor)
	}

	_, cmd := f.Update(keyMsg("y"))
	if cmd == nil || !f.busy {
		t.Fatalf("y: cmd %v, busy %v", cmd != nil, f.busy)
	}
	if msg := cmd(); msg != (cleanedMsg{}) {
		t.Errorf("removing said %v", msg)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"@", "launch", "--type=background", "--allow-remote-control", exe, "remove", "--yes",
		"--force-path", "/src/gr/.worktrees/fix", "--", "/src/gr/.worktrees/dev", "/src/gr/.worktrees/fix"}
	if got := launched(); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("launched %q, want %q", got, wantArgs)
	}
}

// cleanupBranchesFixture is cleanupFixture with branches: dev's PR merged after a squash, fix's commits not
// merged, and two more worktrees, done merged and trunk on the default branch.
func cleanupBranchesFixture() (*spaces.Space, []spaces.Cleanup) {
	space, items := cleanupFixture()
	items[0].Branch = spaces.Branch{Name: "pr/me/dev", Merge: git.Merge{Unmerged: 3}, PR: 12}
	items[1].Branch = spaces.Branch{Name: "fix", Merge: git.Merge{Unmerged: 2}}
	done := spaces.Worktree{Path: "/src/gr/.worktrees/done", Branch: "done", Session: "gr@done"}
	trunk := spaces.Worktree{Path: "/src/gr/.worktrees/trunk", Branch: "trunk", Session: "gr@trunk"}
	return space, append(items,
		spaces.Cleanup{Space: "gr", Worktree: done, Reasons: []string{"merged into main"}, Branch: spaces.Branch{Name: "done", Merge: git.Merge{Into: "main"}}},
		spaces.Cleanup{Space: "gr", Worktree: trunk, Reasons: []string{"upstream gone"}, Branch: spaces.Branch{Name: "trunk", Kept: "it is the default branch"}})
}

// Also delete their branches, off at first, puts each worktree's branch on a line of its own: merged, its PR
// merged, kept, or its commits not merged, said lost once the worktree is ticked. y deletes those that can
// go, forcing git for the commits not merged, which the form said are lost or merged by the PR.
func TestCleanupFormBranches(t *testing.T) {
	launched := fakeKitten(t)
	space, items := cleanupBranchesFixture()
	f := newCleanupForm(space, items, false)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	want := []string{
		"",
		"  Clean up worktrees of gr",
		"",
		"  \u2611 dev    PR #12 merged",
		"  \u2610 fix    upstream gone; 2 files not committed",
		"  \u2610 old    merged into main; locked",
		"  \u2611 done   merged into main",
		"  \u2611 trunk  upstream gone",
		"",
		"  \u2610 Also delete their branches d",
		"  Each closes its session and is removed; its branch is kept.",
		"",
		"   Remove 3 worktrees y    Cancel n",
		"",
	}
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("off:\n%q\nwant\n%q", got, want)
	}
	f.Update(keyMsg("d"))
	want = []string{
		"",
		"  Clean up worktrees of gr",
		"",
		"  \u2611 dev    PR #12 merged",
		"    branch: merged by PR #12, nothing lost",
		"  \u2610 fix    upstream gone; 2 files not committed",
		"    branch: 2 commits not merged",
		"  \u2610 old    merged into main; locked",
		"  \u2611 done   merged into main",
		"    branch: merged into main, nothing lost",
		"  \u2611 trunk  upstream gone",
		"    branch: kept, as it is the default branch",
		"",
		"  \u2611 Also delete their branches d",
		"  Each closes its session and is removed, and its branch deleted.",
		"",
		"   Remove 3 worktrees y    Cancel n",
		"",
	}
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("on:\n%q\nwant\n%q", got, want)
	}
	// A click on fix's branch line ticks fix, as one on its row does.
	f.View()
	clickOn(t, f, "2 commits not merged")
	want[5] = "  \u2611 fix    upstream gone; 2 files not committed, lost"
	want[6] = "    branch: 2 commits not merged, lost"
	want[16] = "   Remove 4 worktrees y    Cancel n"
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("fix ticked:\n%q\nwant\n%q", got, want)
	}

	_, cmd := f.Update(keyMsg("y"))
	if msg := cmd(); msg != (cleanedMsg{}) {
		t.Errorf("removing said %v", msg)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"@", "launch", "--type=background", "--allow-remote-control", exe, "remove", "--yes",
		"--delete-branch-path", "/src/gr/.worktrees/dev", "--force-branch-path", "/src/gr/.worktrees/dev",
		"--force-path", "/src/gr/.worktrees/fix", "--delete-branch-path", "/src/gr/.worktrees/fix", "--force-branch-path", "/src/gr/.worktrees/fix",
		"--delete-branch-path", "/src/gr/.worktrees/done",
		"--", "/src/gr/.worktrees/dev", "/src/gr/.worktrees/fix", "/src/gr/.worktrees/done", "/src/gr/.worktrees/trunk"}
	if got := launched(); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("launched\n%q\nwant\n%q", got, wantArgs)
	}

	// Off again, nothing but the worktrees goes.
	f = newCleanupForm(space, items, false)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	f.Update(keyMsg("d"))
	f.View()
	clickOn(t, f, "Also delete their branches")
	if _, cmd := f.Update(keyMsg("y")); cmd() != (cleanedMsg{}) {
		t.Error("removing failed")
	}
	wantArgs = []string{"@", "launch", "--type=background", "--allow-remote-control", exe, "remove", "--yes",
		"--", "/src/gr/.worktrees/dev", "/src/gr/.worktrees/done", "/src/gr/.worktrees/trunk"}
	if got := launched(); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("launched with the box clicked off\n%q\nwant\n%q", got, wantArgs)
	}
}

// Started with Also delete their branches ticked, as worktrees.delete_branch has it, the form leaves
// unticked a worktree whose branch would lose commits, wip here, so only the branches that lose nothing go
// unless one is ticked; d unticks the box as before.
func TestCleanupFormDeleteBranchesFirst(t *testing.T) {
	launched := fakeKitten(t)
	space, items := cleanupBranchesFixture()
	wip := spaces.Worktree{Path: "/src/gr/.worktrees/wip", Branch: "wip", Session: "gr@wip"}
	items = append(items, spaces.Cleanup{Space: "gr", Worktree: wip, Reasons: []string{"upstream gone"}, Branch: spaces.Branch{Name: "wip", Merge: git.Merge{Unmerged: 1}}})
	f := newCleanupForm(space, items, true)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	want := []string{
		"",
		"  Clean up worktrees of gr",
		"",
		"  \u2611 dev    PR #12 merged",
		"    branch: merged by PR #12, nothing lost",
		"  \u2610 fix    upstream gone; 2 files not committed",
		"    branch: 2 commits not merged",
		"  \u2610 old    merged into main; locked",
		"  \u2611 done   merged into main",
		"    branch: merged into main, nothing lost",
		"  \u2611 trunk  upstream gone",
		"    branch: kept, as it is the default branch",
		"  \u2610 wip    upstream gone",
		"    branch: 1 commit not merged",
		"",
		"  \u2611 Also delete their branches d",
		"  Each closes its session and is removed, and its branch deleted.",
		"",
		"   Remove 3 worktrees y    Cancel n",
		"",
	}
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("at first:\n%q\nwant\n%q", got, want)
	}
	_, cmd := f.Update(keyMsg("y"))
	if msg := cmd(); msg != (cleanedMsg{}) {
		t.Errorf("removing said %v", msg)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"@", "launch", "--type=background", "--allow-remote-control", exe, "remove", "--yes",
		"--delete-branch-path", "/src/gr/.worktrees/dev", "--force-branch-path", "/src/gr/.worktrees/dev",
		"--delete-branch-path", "/src/gr/.worktrees/done",
		"--", "/src/gr/.worktrees/dev", "/src/gr/.worktrees/done", "/src/gr/.worktrees/trunk"}
	if got := launched(); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("launched\n%q\nwant\n%q", got, wantArgs)
	}

	f = newCleanupForm(space, items, true)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	f.Update(keyMsg("d"))
	if got := cleanupScreen(f)[9:12]; !reflect.DeepEqual(got, []string{"", "  \u2610 Also delete their branches d", "  Each closes its session and is removed; its branch is kept."}) {
		t.Errorf("d: %q", got)
	}
}

// The form starts with deleting branches ticked when every space with a branch that can go says
// worktrees.delete_branch, its own file in place of the global config, another host's space told from
// this machine's by its host.
func TestDeleteBranchesFirst(t *testing.T) {
	on, off := config.Config{Worktrees: config.Worktrees{DeleteBranch: true}}, config.Config{}
	gr, kitty := spaces.Space{Name: "gr"}, spaces.Space{Name: "kitty"}
	grOff, kittyOn := gr, kitty
	grOff.Config, kittyOn.Config = &off, &on
	branch := func(space string) spaces.Cleanup {
		return spaces.Cleanup{Space: space, Branch: spaces.Branch{Name: "dev"}}
	}
	kept := spaces.Cleanup{Space: "gr", Branch: spaces.Branch{Name: "main", Kept: "it is the default branch"}}
	// white's gr, its own config on, beside this machine's, off.
	whiteGr := spaces.Space{Name: "gr", Config: &on, Worktrees: []spaces.Worktree{{Session: "white:gr", Host: "white"}}}
	whiteBranch := spaces.Cleanup{Space: "gr", Worktree: spaces.Worktree{Host: "white"}, Branch: spaces.Branch{Name: "dev"}}
	for _, c := range []struct {
		name   string
		cfg    config.Config
		spaces []spaces.Space
		items  []spaces.Cleanup
		want   bool
	}{
		{"global on", on, []spaces.Space{gr}, []spaces.Cleanup{branch("gr"), kept}, true},
		{"global off", off, []spaces.Space{gr}, []spaces.Cleanup{branch("gr")}, false},
		{"space file off", on, []spaces.Space{grOff}, []spaces.Cleanup{branch("gr")}, false},
		{"space file on", off, []spaces.Space{kittyOn}, []spaces.Cleanup{branch("kitty")}, true},
		{"one space of two off", off, []spaces.Space{gr, kittyOn}, []spaces.Cleanup{branch("kitty"), branch("gr")}, false},
		{"the other space has no branch to delete", off, []spaces.Space{gr, kittyOn}, []spaces.Cleanup{branch("kitty"), kept}, true},
		{"no branch to delete", on, []spaces.Space{gr}, []spaces.Cleanup{kept}, false},
		{"in no space", on, []spaces.Space{gr}, []spaces.Cleanup{branch("")}, false},
		{"another host's space by its host", off, []spaces.Space{grOff, whiteGr}, []spaces.Cleanup{whiteBranch}, true},
		{"this machine's space by its host", off, []spaces.Space{whiteGr, grOff}, []spaces.Cleanup{branch("gr")}, false},
	} {
		if got := deleteBranchesFirst(c.cfg, c.spaces, c.items); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// With nothing ticked there is nothing to remove, and with nothing that looks done with the form says so.
func TestCleanupFormEmpty(t *testing.T) {
	space, items := cleanupFixture()
	f := newCleanupForm(space, items[:1], false)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	f.Update(keyMsg("space"))
	if _, cmd := f.Update(keyMsg("y")); cmd != nil || f.busy {
		t.Errorf("y with nothing ticked: cmd %v, busy %v", cmd != nil, f.busy)
	}
	if got := cleanupScreen(f)[7]; got != "   Remove 0 worktrees    Cancel n" {
		t.Errorf("buttons %q", got)
	}

	f = newCleanupForm(space, nil, false)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	want := []string{
		"",
		"  Clean up worktrees of gr",
		"",
		"  No linked worktree has its PR merged, its upstream gone or its",
		"  branch merged into main.",
		"",
		"   Remove 0 worktrees    Cancel n",
		"",
	}
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("empty form:\n%q\nwant\n%q", got, want)
	}
}

// The form's boxes take what the sidebar's select mode takes: a press ticks or unticks a row, and dragging
// gives every row passed what it changed to, a locked one left as it is; A ticks every row that can be.
func TestCleanupFormPaint(t *testing.T) {
	space, items := cleanupFixture()
	items = append(items, spaces.Cleanup{Space: "gr", Worktree: spaces.Worktree{Path: "/src/gr/.worktrees/done", Branch: "done", Session: "gr@done"}, Reasons: []string{"merged into main"}})
	f := newCleanupForm(space, items, false)
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	f.View()
	row := func(i int) int { return f.zones[fmt.Sprintf(cleanupZone, i)][0].Y }
	drag := func(from, to int) {
		f.Update(tea.MouseClickMsg{X: 4, Y: row(from), Button: tea.MouseLeft})
		f.Update(tea.MouseMotionMsg{X: 4, Y: row(to), Button: tea.MouseLeft})
		f.Update(tea.MouseReleaseMsg{X: 4, Y: row(to), Button: tea.MouseLeft})
		f.View()
	}
	lines := func(dev, fix, done string) []string {
		return []string{
			"",
			"  Clean up worktrees of gr",
			"",
			"  " + dev + "dev   PR #12 merged",
			"  " + fix + "fix   upstream gone; 2 files not committed" + map[bool]string{true: ", lost"}[fix == ticked],
			"  " + unticked + "old   merged into main; locked",
			"  " + done + "done  merged into main",
		}
	}
	if got, want := cleanupScreen(f)[:7], lines(ticked, unticked, ticked); !reflect.DeepEqual(got, want) {
		t.Errorf("at first:\n%q\nwant\n%q", got, want)
	}
	drag(0, 3)
	if got, want := cleanupScreen(f)[:7], lines(unticked, unticked, unticked); !reflect.DeepEqual(got, want) {
		t.Errorf("dragged from dev, ticked, to done:\n%q\nwant\n%q", got, want)
	}
	drag(3, 1)
	if got, want := cleanupScreen(f)[:7], lines(unticked, ticked, ticked); !reflect.DeepEqual(got, want) {
		t.Errorf("dragged up from done, unticked, to fix:\n%q\nwant\n%q", got, want)
	}
	f.Update(keyMsg("A"))
	if got, want := cleanupScreen(f)[:7], lines(ticked, ticked, ticked); !reflect.DeepEqual(got, want) {
		t.Errorf("A:\n%q\nwant\n%q", got, want)
	}
	// The boxes are the sidebar's select mode's, drawn the same: dev's ticked in the accent, old's greyed.
	out, _ := look.Scan(f.render())
	frame := cells.Parse(out)
	for i, want := range map[int]look.Tick{0: look.Ticked, 2: look.Unticked} {
		box := cells.Parse(f.th.Render(look.Plain, look.Box(want, items[i].Refused != nil)...))[0]
		if got := frame[row(i)][2:4]; !reflect.DeepEqual(got, box) {
			t.Errorf("row %d's box drawn %v, want %v", i, got, box)
		}
	}
}

// p on a space's row, and in its menu, open the clean up form for the space; a row of no space or a space
// without linked worktrees has neither.
func TestCleanupKey(t *testing.T) {
	e := newSidebarEnv(t)
	launched := fakeKitten(t)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.row("gr")
	cmd := e.press("p")
	if cmd == nil {
		t.Fatal("p on gr ran nothing")
	}
	if msg := cmd(); msg != nil {
		t.Errorf("p said %v", msg)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := launched(), []string{"@", "launch", "--type=overlay", "--var=kspaces_form=1", "--next-to", "id:11", exe, "cleanup", "/src/gr"}; !reflect.DeepEqual(got, want) {
		t.Errorf("p launched %q, want %q", got, want)
	}
	e.press("m")
	_, y := e.zone(fmt.Sprintf(entryZone, e.row("gr")))
	want := []string{
		menuRule("Session gr"), " Open", menuItem("New tab", "t"), " Save as layout", menuItem("Close session", "c"),
		menuRule("Space gr"), menuItem("New worktree", "n"), menuItem("New worktree from PR", "N"), menuItem("New worktree from issue", "I"), menuItem("Fold worktrees", "space"), menuItem("Clean up worktrees", "p"), " Edit space", menuItem("Hide space", "H"), menuItem("Remove space", "D"), " Select", menuItem("New space", "a"),
		menuRule(""),
	}
	if got := e.screen()[y+1 : y+18]; !reflect.DeepEqual(got, want) {
		t.Errorf("gr's menu:\n%q\nwant\n%q", got, want)
	}
	// The item's key runs it from the menu, which closes.
	if cmd := e.press("p"); cmd == nil || e.m.menu != nil {
		t.Errorf("p in the menu: cmd %v, menu still open %v", cmd != nil, e.m.menu != nil)
	} else if msg := cmd(); msg != nil {
		t.Errorf("p in the menu said %v", msg)
	}
	if got, want := launched(), []string{"@", "launch", "--type=overlay", "--var=kspaces_form=1", "--next-to", "id:11", exe, "cleanup", "/src/gr"}; !reflect.DeepEqual(got, want) {
		t.Errorf("p in the menu launched %q, want %q", got, want)
	}
	for _, session := range []string{"gr@dev", "kitty", "default"} {
		e.m.cursor = e.row(session)
		if cmd := e.press("p"); cmd != nil {
			t.Errorf("p on %s ran something", session)
		}
	}
}

// Missing worktrees follow the linked ones: one with only a saved file ticked, one with windows open not,
// ticking it saying they are closed. y ends their sessions in the same background process, after the
// worktrees.
func TestCleanupFormMissing(t *testing.T) {
	launched := fakeKitten(t)
	space, items := cleanupFixture()
	items = append(items[:1],
		spaces.Cleanup{Space: "gr", Worktree: spaces.Worktree{Session: "gr@gone"}, Reasons: []string{"directory gone"}, Missing: true},
		spaces.Cleanup{Space: "gr", Worktree: spaces.Worktree{Session: "gr@open"}, Reasons: []string{"directory gone"}, Missing: true, Windows: 2})
	f := newCleanupForm(space, items, false)
	f.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	want := []string{
		"",
		"  Clean up worktrees of gr",
		"",
		"  \u2611 dev   PR #12 merged",
		"  \u2611 gone  directory gone",
		"  \u2610 open  directory gone; 2 windows open",
		"",
		"  Each closes its session and is removed; its branch is kept.",
		"  A missing one has its windows closed and its saved file deleted.",
		"",
		"   Remove 2 worktrees y    Cancel n",
		"",
	}
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("form:\n%q\nwant\n%q", got, want)
	}
	f.Update(keyMsg("j"))
	f.Update(keyMsg("j"))
	f.Update(keyMsg("space"))
	want[5] = "  \u2611 open  directory gone; 2 windows closed"
	want[10] = "   Remove 3 worktrees y    Cancel n"
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("open ticked:\n%q\nwant\n%q", got, want)
	}
	_, cmd := f.Update(keyMsg("y"))
	if msg := cmd(); msg != (cleanedMsg{}) {
		t.Errorf("removing said %v", msg)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"@", "launch", "--type=background", "--allow-remote-control", exe, "remove", "--yes",
		"--forget-session", "gr@gone", "--forget-session", "gr@open", "--", "/src/gr/.worktrees/dev"}
	if got := launched(); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("launched\n%q\nwant\n%q", got, wantArgs)
	}

	// With only the missing one with no windows ticked, the note says what goes of it.
	f = newCleanupForm(space, items[1:2], false)
	f.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	if got, want := cleanupScreen(f)[5:7], []string{"  Each closes its session and is removed; its branch is kept.", "  A missing one has its windows closed and its saved file deleted."}; !reflect.DeepEqual(got, want) {
		t.Errorf("notes %q, want %q", got, want)
	}
}

// Sessions given are listed by their sessions when they span spaces: a linked worktree that does not look
// done with has no reason, and a main worktree and a session in no space are refused. Remove worktrees
// offers deleting the branches as Clean up does.
func TestCleanupFormSessions(t *testing.T) {
	launched := fakeKitten(t)
	items := []spaces.Cleanup{
		{Space: "gr", Worktree: spaces.Worktree{Path: "/src/gr/.worktrees/dev", Branch: "dev", Session: "gr@dev"},
			Branch: spaces.Branch{Name: "dev", Merge: git.Merge{Unmerged: 1}}},
		{Space: "kspaces", Worktree: spaces.Worktree{Path: "/src/kspaces/.worktrees/fix", Branch: "fix", Session: "kspaces@fix"},
			Reasons: []string{"upstream gone"}, Changes: 1, Branch: spaces.Branch{Name: "fix", Merge: git.Merge{Into: "main"}}},
		{Space: "kspaces", Worktree: spaces.Worktree{Session: "kspaces@gone"}, Reasons: []string{"directory gone"}, Missing: true},
		{Space: "gr", Worktree: spaces.Worktree{Path: "/src/gr", Branch: "main", Session: "gr"},
			Refused: errors.New("/src/gr is the main worktree of gr, which cannot be removed")},
		{Worktree: spaces.Worktree{Session: "kitty"}, Refused: errors.New("in no space, not a worktree")},
	}
	f := newCleanupForm(nil, items, false)
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	f.Update(keyMsg("d"))
	want := []string{
		"",
		"  Remove worktrees",
		"",
		"  \u2611 gr@dev",
		"    branch: 1 commit not merged, lost",
		"  \u2610 kspaces@fix   upstream gone; 1 file not committed",
		"    branch: merged into main, nothing lost",
		"  \u2611 kspaces@gone  directory gone",
		"  \u2610 gr            /src/gr is the main worktree of gr, which cannot be removed",
		"  \u2610 kitty         in no space, not a worktree",
		"",
		"  \u2611 Also delete their branches d",
		"  Each closes its session and is removed, and its branch deleted.",
		"  A missing one has its windows closed and its saved file deleted.",
		"",
		"   Remove 2 worktrees y    Cancel n",
		"",
	}
	if got := cleanupScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("form:\n%q\nwant\n%q", got, want)
	}
	_, cmd := f.Update(keyMsg("y"))
	if msg := cmd(); msg != (cleanedMsg{}) {
		t.Errorf("removing said %v", msg)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"@", "launch", "--type=background", "--allow-remote-control", exe, "remove", "--yes",
		"--forget-session", "kspaces@gone", "--delete-branch-path", "/src/gr/.worktrees/dev", "--force-branch-path", "/src/gr/.worktrees/dev",
		"--", "/src/gr/.worktrees/dev"}
	if got := launched(); !reflect.DeepEqual(got, wantArgs) {
		t.Errorf("launched\n%q\nwant\n%q", got, wantArgs)
	}
}

// With a provider that can end them, the clean up form says it ends the ticked worktrees' sessions, with
// nothing to choose, and the removal in the background is told nothing else.
func TestCleanupFormFate(t *testing.T) {
	calls := fakeKittenCalls(t)
	space, items := cleanupFixture()
	f := newCleanupForm(space, items[:1], false)
	f.sessions = map[string][]spaces.ProviderSession{items[0].Worktree.Session: {{ID: "a", Name: "build", State: "running"}}}
	f.fate = endsOnly([]spaces.Fate{spaces.FateEnd, spaces.FateLeave})
	f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
	var got []string
	for _, l := range cleanupScreen(f) {
		if strings.HasPrefix(l, "  sessions") || strings.HasPrefix(l, strings.Repeat(" ", 13)) {
			got = append(got, l)
		}
	}
	want := []string{"  sessions   end", "             Ends 1 session"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	f.Update(keyMsg("left"))
	_, remove := f.Update(keyMsg("y"))
	remove()
	all := calls()
	if c := all[len(all)-1]; slices.Contains(c, "--sessions") {
		t.Errorf("background ran %q, want no --sessions", c)
	}
}

// cleaningHost is a host whose loads are data, and whose cleanups of the sessions asked are dns's, done
// with, and the main worktree's, refused, failing with err when not nil.
type cleaningHost struct {
	loadedHost
	err error
}

func (h cleaningHost) Cleanups(root string, sessions []string) ([]spaces.Cleanup, error) {
	if h.err != nil {
		return nil, h.err
	}
	var out []spaces.Cleanup
	for _, s := range sessions {
		switch s {
		case "homelab@dns":
			out = append(out, spaces.Cleanup{Space: "homelab", Worktree: spaces.Worktree{Path: "/home/me/homelab/.worktrees/dns", Branch: "dns", Session: s},
				Reasons: []string{"upstream gone"}, Branch: spaces.Branch{Name: "dns", Merge: git.Merge{Into: "main"}}})
		default:
			out = append(out, spaces.Cleanup{Space: "homelab", Worktree: spaces.Worktree{Path: "/home/me/homelab", Session: s}, Refused: errors.New("the main worktree")})
		}
	}
	return out, nil
}

// Sessions given span this machine's and other hosts', each host asked for its own, in the order given,
// named as this machine names their copies; a host that cannot say refuses its copies, saying why.
func TestCleanupSessionsOnHosts(t *testing.T) {
	data := spaces.HostData{Config: &config.Config{}, Spaces: nil}
	if err := json.Unmarshal([]byte(`{"config": {}, "spaces": [{"name": "homelab", "root": "/home/me/homelab", "worktrees": [
		{"Path": "/home/me/homelab", "Branch": "main", "Session": "homelab"}]}]}`), &data); err != nil {
		t.Fatal(err)
	}
	spaces.UseRemotes(func(name string, _ config.HostSettings) spaces.Host {
		if name == "nas" {
			return cleaningHost{loadedHost{data: data}, errors.New("no git")}
		}
		return cleaningHost{loadedHost: loadedHost{data: data}}
	})
	t.Cleanup(func() { spaces.UseRemotes(nil) })
	hosts := copyHosts{cfg: config.Config{Hosts: map[string]config.HostSettings{"white": {}, "nas": {}}}, open: map[string]spaces.Host{}}
	defer hosts.hangUp()
	items, of := hosts.sessionCleanups(spaces.Snapshot{}, []string{"white:homelab@dns", "kitty", "nas:homelab@dns", "white:homelab"}, nil)
	var names []string
	for _, s := range of {
		names = append(names, s.Name+" "+s.Worktrees[0].Session)
	}
	type result struct {
		Items  []spaces.Cleanup
		Spaces []string
	}
	got := result{items, names}
	want := result{
		Items: []spaces.Cleanup{
			{Space: "homelab", Worktree: spaces.Worktree{Path: "/home/me/homelab/.worktrees/dns", Branch: "dns", Session: "white:homelab@dns", Host: "white"},
				Reasons: []string{"upstream gone"}, Branch: spaces.Branch{Name: "dns", Merge: git.Merge{Into: "main"}}},
			{Worktree: spaces.Worktree{Session: "kitty"}, Refused: errors.New("in no space, not a worktree")},
			{Worktree: spaces.Worktree{Session: "nas:homelab@dns", Host: "nas"}, Refused: fmt.Errorf("asking nas: %w", errors.New("no git"))},
			{Space: "homelab", Worktree: spaces.Worktree{Path: "/home/me/homelab", Session: "white:homelab", Host: "white"}, Refused: errors.New("the main worktree")},
		},
		Spaces: []string{"homelab white:homelab"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// Another host's worktrees ticked are removed by their host, after their kitty sessions here, the form
// waiting; this machine's go to the background process as ever, and none is started for copies alone.
func TestCleanupFormCopies(t *testing.T) {
	launched := fakeKitten(t)
	local := spaces.Worktree{Path: "/src/gr/.worktrees/dev", Branch: "dev", Session: "gr@dev"}
	dns := spaces.Worktree{Path: "/home/me/gr/.worktrees/dns", Branch: "dns", Session: "white:gr@dns", Host: "white"}
	form := func(items ...spaces.Cleanup) (*cleanupForm, *[]string) {
		removed := new([]string)
		f := newCleanupForm(nil, items, false)
		f.removeCopy = func(wt spaces.Worktree, opts spaces.RemoveOptions) error {
			*removed = append(*removed, fmt.Sprintf("%s %s %+v", wt.Host, wt.Path, opts))
			if wt.Branch == "taken" {
				return errors.New("git refused")
			}
			return nil
		}
		f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
		return f, removed
	}
	f, removed := form(spaces.Cleanup{Space: "gr", Worktree: local}, spaces.Cleanup{Space: "gr", Worktree: dns, Changes: 1})
	f.tickAll()
	_, cmd := f.Update(keyMsg("y"))
	both := cmd()
	bothLaunched := launched()
	launched = fakeKitten(t)
	taken := dns
	taken.Branch = "taken"
	f, alone := form(spaces.Cleanup{Space: "gr", Worktree: dns}, spaces.Cleanup{Space: "gr", Worktree: taken})
	_, cmd = f.Update(keyMsg("y"))
	failed := cmd()
	type result struct {
		Both     tea.Msg
		Removed  []string
		Launched []string
		Failed   string
		Alone    []string
		Started  []string
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got := result{both, *removed, bothLaunched, failed.(cleanedMsg).err.Error(), *alone, launched()}
	want := result{
		Both:     cleanedMsg{},
		Removed:  []string{"white /home/me/gr/.worktrees/dns {Force:true DeleteBranch:false ForceBranch:false}"},
		Launched: []string{"@", "launch", "--type=background", "--allow-remote-control", exe, "remove", "--yes", "--", "/src/gr/.worktrees/dev"},
		Failed:   "white:gr@dns: git refused",
		Alone: []string{"white /home/me/gr/.worktrees/dns {Force:false DeleteBranch:false ForceBranch:false}",
			"white /home/me/gr/.worktrees/dns {Force:false DeleteBranch:false ForceBranch:false}"},
		Started: nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}
