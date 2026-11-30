package tui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/tui/look"
	"github.com/charmbracelet/x/ansi"
)

// Opening a session with no windows marks its row opening at once, and opening it again before that is
// done does nothing, so clicking it again does not make its windows twice; once done it opens again.
func TestOpenOnce(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(fixture(time.Now()))
	open := func() bool {
		tg, _ := e.m.entryTarget(e.row("kitty"))
		return runFirst(e.m, tg, actOpenWorktree) != nil
	}
	opening := strings.TrimSpace(ansi.Strip(e.m.th.Render(look.Plain, look.OpeningMarker()...)))
	marked := func() bool {
		return strings.Contains(e.screen()[headerRows+e.row("kitty")], opening)
	}
	got := []bool{marked(), open(), marked(), open()}
	e.m.Update(openedMsg{session: "kitty"})
	got = append(got, marked(), open())
	if want := []bool{false, true, true, false, false, true}; !reflect.DeepEqual(got, want) {
		t.Errorf("marked, opened, marked, opened again, then done, marked, opened: %v, want %v", got, want)
	}
}
