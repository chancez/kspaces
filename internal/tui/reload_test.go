package tui

import (
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Once kspaces' binary is replaced, the last line says so at the next tick, and a click on it quits the
// sidebar to reload; until then it says nothing of it.
func TestReloadLine(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(fixture(time.Now()))
	replaced := false
	e.m.exeChanged = func() bool { return replaced }
	last := func() string { s := e.screen(); return s[len(s)-1] }
	e.m.Update(tickMsg{})
	before := last()
	replaced = true
	e.m.Update(tickMsg{})
	after := last()
	cmd := e.click(reloadZone, tea.MouseLeft)
	var quit bool
	if cmd != nil {
		_, quit = cmd().(tea.QuitMsg)
	}
	got := []any{before, after, quit, e.m.reloading}
	if want := []any{"", "Updated: click to reload", true, true}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
