package tui

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
)

// The new group form refuses a group that is there and a name that is none before anything is made, and
// makes the one typed; the rename form starts from the group's name, which it may keep, and renames it.
func TestGroupForms(t *testing.T) {
	var edits []spaces.SpaceEdit
	edit := func(e spaces.SpaceEdit) error { edits = append(edits, e); return nil }
	f := newGroupForm("", []string{"work"}, edit)
	f.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	var says []string
	for _, name := range []string{"work", "play"} {
		f.Update(keyMsg("ctrl+u"))
		typeInto(f, name)
		f.Update(keyMsg("enter"))
		says = append(says, formScreen(f)[5])
	}
	if cmd := f.submit(); cmd != nil {
		f.Update(cmd())
	}
	r := renameGroupForm("white", "work", []string{"work", "home"}, edit)
	r.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	says = append(says, formScreen(r)[1], formScreen(r)[3], formScreen(r)[5])
	typeInto(r, "s")
	if _, cmd := r.Update(keyMsg("enter")); cmd != nil {
		r.Update(cmd())
	}
	want := []string{
		"  there is a group work",
		"  Makes the group play, with no spaces yet: drag spaces into it",
		"  Rename group work on white",
		"  name       work",
		"  Renames work to work, its spaces with it",
	}
	if !reflect.DeepEqual(says, want) {
		t.Errorf("said\n%q\nwant\n%q", says, want)
	}
	wantEdits := []spaces.SpaceEdit{{Op: spaces.EditNewGroup, Group: "play"}, {Op: spaces.EditRenameGroup, Group: "work", Name: "works"}}
	if !reflect.DeepEqual(edits, wantEdits) {
		t.Errorf("edits %+v, want %+v", edits, wantEdits)
	}
}

// A group the host keeps shows with no spaces yet, and its header's menu removes it; a group with spaces
// cannot be removed, and Rename group opens its form.
func TestGroupHeaderActions(t *testing.T) {
	e := newGroupsEnv(t)
	calls := fakeKittenCalls(t)
	keepFixture(t, groupsConfig)
	if err := spaces.ThisHost().EditSpaces(spaces.SpaceEdit{Op: spaces.EditNewGroup, Group: "play"}); err != nil {
		t.Fatal(err)
	}
	snap := groupsFixture()
	snap.Order.Groups = append(snap.Order.Groups, "play")
	e.m.Update(snap)
	if got, want := e.spacesScreen()[len(e.spacesScreen())-1], headerLine(false, "PLAY", 30); got != want {
		t.Errorf("last row %q, want play's header %q", got, want)
	}
	target := func(group string) interact.Target[*sidebar] {
		tg, _ := e.m.entryTarget(e.headerRow(group))
		return tg
	}
	if cmd := runFirst(e.m, target("work"), actRemoveGroup); cmd != nil {
		t.Error("removing work, which holds spaces, ran something")
	}
	cmd := runFirst(e.m, target("play"), actRemoveGroup)
	if cmd == nil {
		t.Fatal("removing play ran nothing")
	}
	cmd()
	hd, err := spaces.ThisHost().Load(false)
	if err != nil || len(hd.Groups) != 0 {
		t.Errorf("groups after removing play %q, %v", hd.Groups, err)
	}
	if cmd = runFirst(e.m, target("work"), actRenameGroup); cmd == nil {
		t.Fatal("renaming work ran nothing")
	}
	cmd()
	got := calls()
	if last := got[len(got)-1]; !reflect.DeepEqual(last[len(last)-4:], []string{"group", "rename", "--", "work"}) {
		t.Errorf("Rename group launched %q", last)
	}
}

// J on a group's header moves the group down among the groups, and dragging the header onto another's puts
// it there; the host's server keeps the order, the rows showing it at once.
func TestMoveGroups(t *testing.T) {
	e := newGroupsEnv(t)
	keepFixture(t, groupsConfig)
	e.m.Update(tea.FocusMsg{})
	headers := func() []string {
		var out []string
		for _, r := range e.m.rows {
			if r.Group != nil {
				out = append(out, r.Group.Name)
			}
		}
		return out
	}
	kept := func() []string {
		hd, err := spaces.ThisHost().Load(false)
		if err != nil {
			t.Fatal(err)
		}
		return hd.Groups
	}
	e.m.cursor = e.headerRow("work")
	if cmd := e.press("J"); cmd == nil {
		t.Fatal("J on work's header ran nothing")
	}
	got := []any{headers(), kept(), e.m.rows[e.m.cursor].Group.Name}
	if want := []any{[]string{"personal", "work"}, []string{"personal", "work"}, "work"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after J on work: %q, want %q", got, want)
	}
	if cmd := e.press("J"); cmd != nil {
		t.Error("J on the last group ran something")
	}
	e.m.render()
	_, y := e.zone(fmt.Sprintf(entryZone, e.headerRow("personal")))
	_, from := e.zone(fmt.Sprintf(entryZone, e.headerRow("work")))
	x, _ := e.zone(fmt.Sprintf(entryZone, e.headerRow("work")))
	e.m.Update(tea.MouseClickMsg{X: x + 4, Y: from, Button: tea.MouseLeft})
	e.m.Update(tea.MouseMotionMsg{X: x + 4, Y: y, Button: tea.MouseLeft})
	e.letGo(y)
	if got, want := []any{headers(), kept()}, []any{[]string{"work", "personal"}, []string{"work", "personal"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("after dragging work onto personal: %q, want %q", got, want)
	}
}

// K on another host's group's header has that host's server keep the order, in the background.
func TestMoveRemoteGroups(t *testing.T) {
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
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.Groups = []string{"lab", "media"}
	rv.Spaces = append(rv.Spaces, spaces.Space{Name: "jellyfin", Group: "media", Worktrees: []spaces.Worktree{{Session: "white:jellyfin", Host: "white"}}})
	snap.Remotes["white"] = rv
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.Group != nil && r.Group.Name == "media" && r.Host == "white" })
	cmd := e.press("K")
	if cmd == nil {
		t.Fatal("K on white's media ran nothing")
	}
	cmd()
	want := []spaces.SpaceEdit{{Op: spaces.EditOrderGroups, Names: []string{"media", "lab"}}}
	if !reflect.DeepEqual(edits, want) {
		t.Errorf("edits %+v, want %+v", edits, want)
	}
}

// On the list by host each host's group folds alone, the cursor staying on the header folded, and Select
// on a group's header ticks its spaces.
func TestByHostGroupFolds(t *testing.T) {
	e := newSidebarEnv(t)
	snap := remoteFixture()
	snap.Spaces[0].Group = "work"
	rv := snap.Remotes["white"]
	rv.Spaces[0].Group = "work"
	snap.Remotes["white"] = rv
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	header := func(host string) int {
		return slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.Group != nil && r.Group.Name == "work" && r.Host == host })
	}
	e.m.cursor = header("")
	e.press("space")
	folded := []bool{e.m.rows[header("")].Folded, e.m.rows[header("white")].Folded}
	if !reflect.DeepEqual(folded, []bool{true, false}) || e.m.cursor != header("") {
		t.Errorf("folded here, white: %v, cursor %d on %d; want only here's, the cursor on it", folded, e.m.cursor, header(""))
	}
	e.press("space")
	tg, _ := e.m.entryTarget(header(""))
	if cmd := runFirst(e.m, tg, actSelectGroup); cmd != nil {
		cmd()
	}
	if len(e.m.selected()) == 0 {
		t.Error("Select on work's header ticked nothing")
	}
}
