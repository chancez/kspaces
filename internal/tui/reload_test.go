package tui

import (
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/term"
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

// otherTerminal is a terminal other than kitty, of which the test asks nothing.
type otherTerminal struct{ term.Terminal }

// On a terminal other than kitty, such as Rex, the sidebar reloads at the tick that finds kspaces replaced,
// in its own pane, rather than waiting for a click.
func TestReloadOffKitty(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(fixture(time.Now()))
	e.m.exeChanged = func() bool { return true }
	prev := term.Current()
	term.Use(otherTerminal{})
	defer term.Use(prev)
	_, cmd := e.m.Update(tickMsg{})
	var quit bool
	if cmd != nil {
		_, quit = cmd().(tea.QuitMsg)
	}
	if got, want := []bool{quit, e.m.reloading}, []bool{true, true}; !reflect.DeepEqual(got, want) {
		t.Errorf("quit, reloading = %v, want %v", got, want)
	}
}
