package tui

import (
	"reflect"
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
	newConfig(t, groupsConfig)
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
