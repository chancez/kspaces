package rexkitty

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/term"
)

// Against the Rex server this runs under, with KSPACES_LIVE_REX set: panes open, are marked, typed into,
// read, moved between tabs and sessions, and closed, in sessions of their own, kspaces-probe and
// kspaces-probe2, which it closes. A pane moved is looked up where it went, not where it was.
func TestLiveRex(t *testing.T) {
	if os.Getenv("KSPACES_LIVE_REX") == "" {
		t.Skip("set KSPACES_LIVE_REX to run against the Rex server")
	}
	t.Setenv("KSPACES_REX_NOSHOW", "1")
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	rt := New(rex.Client{}, "")
	step := func(name string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("%s ok", name)
	}
	defer rt.CloseSession("kspaces-probe")
	first, err := rt.Launch(term.Launch{Place: term.PlaceTab, Session: "kspaces-probe", Argv: []string{"/bin/cat"}, Vars: []string{"kspaces_space=probe"}, KeepFocus: true})
	step("launch tab", err)
	second, err := rt.Launch(term.Launch{Place: term.PlaceSplit, Anchor: first, Side: term.SideRight, Argv: []string{"/bin/cat"}, KeepFocus: true})
	step("launch split", err)
	step("mark", rt.MarkPane(second, "kspaces_x=1"))
	step("mark session", rt.MarkSession("kspaces-probe", "kspaces_y", "2"))
	time.Sleep(500 * time.Millisecond)
	step("send", rt.SendText(first, "hello", true))
	time.Sleep(500 * time.Millisecond)
	text, err := rt.ScreenText(first)
	step("screen", err)
	if !strings.Contains(text, "hello") {
		t.Errorf("screen %q has no hello", text)
	}
	c, l, err := rt.ScreenSize(first)
	t.Logf("size %dx%d err %v", c, l, err)
	snap, err := rt.Snapshot()
	step("snapshot", err)
	var panes []term.Pane
	for _, d := range snap.Displays {
		for _, tab := range d.Tabs {
			for _, p := range tab.Panes {
				if p.Session == "kspaces-probe" && !p.Aside {
					panes = append(panes, p)
				}
			}
		}
	}
	if len(panes) != 2 {
		t.Fatalf("probe panes %d", len(panes))
	}
	for _, p := range panes {
		t.Logf("pane %d vars %v", p.ID, p.Vars)
	}
	step("detach", rt.DetachPane(second, true))
	step("move pane", rt.MovePane(second, "kspaces-probe2"))
	defer rt.CloseSession("kspaces-probe2")
	step("close pane", rt.ClosePane(first))
	step("close session", rt.CloseSession("kspaces-probe2"))
}
