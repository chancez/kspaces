package tui

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chancez/kspaces/internal/tui/interact"
)

// With a menu host, a right click sends the menu to it, as wide as its longest label, at the click, and
// draws nothing over the rows; the host's answer runs the item chosen, as a click on it in the sidebar would.
// An answer to a menu since replaced does nothing.
func TestFloatMenu(t *testing.T) {
	e := newOrderEnv(t)
	sidebarEnd, hostEnd := net.Pipe()
	t.Cleanup(func() { sidebarEnd.Close(); hostEnd.Close() })
	e.m.floatMenus = &floatMenus{conn: sidebarEnd, enc: json.NewEncoder(sidebarEnd)}
	reqs := make(chan menuRequest, 1)
	go func() {
		dec := json.NewDecoder(hostEnd)
		for {
			var r menuRequest
			if dec.Decode(&r) != nil {
				return
			}
			reqs <- r
		}
	}()

	e.click(sortZone, tea.MouseRight)
	req := <-reqs
	if e.m.menu != nil {
		t.Errorf("menu drawn over the rows too")
	}
	rule := func(head string) string {
		if head == "" {
			return strings.Repeat("\u2500", 26)
		}
		return "\u2500 " + head + " " + strings.Repeat("\u2500", 26-3-len(head))
	}
	item := func(text string, i int, key string) menuRow {
		return menuRow{Plain: text, Selected: text, Item: i, Key: key}
	}
	strip := func(s string) string { return strings.TrimRight(ansi.Strip(s), " ") }
	for i := range req.Rows {
		req.Rows[i].Plain, req.Rows[i].Selected = strip(req.Rows[i].Plain), strip(req.Rows[i].Selected)
	}
	req.Clicked = 0
	x, y := e.zone(sortZone)
	want := menuRequest{Seq: 1, X: x + 1, Y: y + 1, Width: 26, Rows: []menuRow{
		{Plain: rule("Sort"), Item: -1}, item("\uf00c Manual", 0, ""), item("  Activity", 1, ""), item("  Status", 2, ""),
		{Plain: rule("Filter"), Item: -1}, item("  Only what is not idle", 3, ""), item("  Only open sessions", 4, ""),
		item("  Hide suspended sessions", 5, ""),
		{Plain: rule("Rows"), Item: -1}, item("  Select", 6, ""),
		{Plain: rule("Space"), Item: -1}, item("  New space"+strings.Repeat(" ", 13)+"a", 7, "a"),
		{Plain: rule("Groups"), Item: -1}, item("  New group", 8, ""),
	}}
	if !reflect.DeepEqual(req, want) {
		t.Errorf("sent\n%#v\nwant\n%#v", req, want)
	}

	e.m.Update(floatChoiceMsg{menuReply{Seq: 0, Chosen: 2}})
	if got := savedSort(); got == "status" {
		t.Errorf("an answer to an older menu chose")
	}
	e.m.Update(floatChoiceMsg{menuReply{Seq: 1, Chosen: 2}})
	if got := savedSort(); got != "status" {
		t.Errorf("saved %q, want status", got)
	}
	if e.m.floating != nil || e.m.menu != nil {
		t.Errorf("menu left open after its answer")
	}
}

// A menu of one section has no rule above its items, as it names no section, nor below them: the float's
// border is both.
func TestFloatRowsOneSection(t *testing.T) {
	e := newSidebarEnv(t)
	menu := &contextMenu[*sidebar]{
		items: []interact.Bound[*sidebar]{{Title: "Open"}, {Title: "Reply"}},
		keys:  []string{"", "t"},
		rules: map[int]string{0: ""},
	}
	got := menu.floatRows(e.m.th, 16)
	for i := range got {
		got[i].Plain, got[i].Selected = strings.TrimRight(ansi.Strip(got[i].Plain), " "), strings.TrimRight(ansi.Strip(got[i].Selected), " ")
	}
	want := []menuRow{
		{Plain: " Open", Selected: " Open", Item: 0},
		{Plain: " Reply" + strings.Repeat(" ", 8) + "t", Selected: " Reply" + strings.Repeat(" ", 8) + "t", Item: 1, Key: "t"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("floatRows() =\n%#v\nwant\n%#v", got, want)
	}
}

// A click or esc in the float with no menu in it, as kitty has been seen to leave it shown, hides it,
// showing it first so kitty does not ignore the hide; other keys do nothing.
func TestMenuHostRehides(t *testing.T) {
	calls := fakeKittenCalls(t)
	t.Setenv("KITTY_LISTEN_ON", "")
	m := &menuHost{self: "7"}
	for _, msg := range []tea.Msg{
		tea.KeyPressMsg{Code: 'x', Text: "x"},
		tea.MouseClickMsg{Button: tea.MouseLeft},
		tea.KeyPressMsg{Code: tea.KeyEscape},
	} {
		if _, cmd := m.Update(msg); cmd != nil {
			cmd()
		}
	}
	cycle := [][]string{
		{"@", "set-float-spec", "--match", "id:7", "hidden=no"},
		{"@", "set-float-spec", "--match", "id:7", "hidden=yes"},
	}
	if got, want := calls(), append(cycle, cycle...); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// After hiding the float, the host asks kitty whether it did, and hides it once more when not.
func TestMenuHostChecksHidden(t *testing.T) {
	for _, hidden := range []bool{true, false} {
		dir := t.TempDir()
		log := filepath.Join(dir, "calls")
		ls := "exit 0"
		if !hidden {
			ls = "echo 'Error: No matching windows for expression: id:7 and state:hidden' >&2; exit 1"
		}
		script := "#!/bin/sh\necho \"$*\" >> " + log + "\n[ \"$2\" = ls ] && { " + ls + "; }\nexit 0\n"
		if err := os.WriteFile(filepath.Join(dir, "kitten"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		t.Setenv("KITTY_INSTALLATION_DIR", "")
		t.Setenv("KITTY_LISTEN_ON", "")
		checkHidden("7")()
		data, _ := os.ReadFile(log)
		want := "@ ls --match id:7 and state:hidden\n"
		if !hidden {
			want += "@ set-float-spec --match id:7 hidden=yes\n"
		}
		if got := string(data); got != want {
			t.Errorf("hidden %v: kitten ran\n%s\nwant\n%s", hidden, got, want)
		}
	}
}
