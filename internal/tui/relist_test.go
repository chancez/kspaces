package tui

import (
	"slices"
	"testing"
	"time"
)

// kitty's changes heard while a list of its windows is under way list once more after it, not once each,
// so a burst of them is a list or two.
func TestRelistCoalesces(t *testing.T) {
	e := newSidebarEnv(t)
	var got []bool
	for range 3 {
		_, cmd := e.m.Update(kittyFocusMsg{})
		got = append(got, cmd != nil)
	}
	_, again := e.m.Update(relistedMsg{fixture(time.Now())})
	_, done := e.m.Update(relistedMsg{fixture(time.Now())})
	got = append(got, again != nil, done != nil && e.m.relisting)
	if want := []bool{true, false, false, true, false}; !slices.Equal(got, want) {
		t.Errorf("lists asked %v, want %v", got, want)
	}
}
