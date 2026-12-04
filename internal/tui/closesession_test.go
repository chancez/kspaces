package tui

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/look"
)

// With a provider that can end its sessions, closing says how many of them it ends, and left and right
// choose to suspend them, kept to open again, or keep them running, the form's words following.
func TestCloseFormSessions(t *testing.T) {
	f := &closeSessionForm{th: look.New(true), cfg: config.Config{Provider: []string{"prov"}}, mode: spaces.KeepClosed,
		sessions: []string{"gr@dev"}, windows: []int{2},
		closing: map[string][]spaces.ProviderSession{"gr@dev": {{ID: "a", Name: "build", State: "running", Busy: true, Command: "make"}}},
		fate:    fateChoice{fates: []spaces.Fate{spaces.FateEnd, spaces.FateShelve, spaces.FateLeave}}}
	f.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	screen := func(does, choice, says string) []string {
		return append(append([]string{"", "  Close session gr@dev", "", "  sessions   < " + choice + " >  left/right change", "             " + says, ""},
			strings.Split("  "+does, "\n")...), "", "   Close y    Cancel n", "")
	}
	var got [][]string
	for range 3 {
		got = append(got, formScreen(f))
		f.Update(keyMsg("right"))
	}
	want := [][]string{
		screen("Closes its 2 windows, and what runs in them. Opening it again restores its layout, with fresh\n  programs.", "end         ", "Ends 1 session: build running make"),
		screen("Stops what runs in its 2 windows and closes them. Opening it again brings them back as they\n  were.", "suspend     ", "Shelves 1 session, to bring back later: build running make"),
		screen("Closes 2 windows, leaving what runs in them running.", "keep running", "Leaves 1 session running"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("form:\n%q\nwant\n%q", got, want)
	}
}

// A click on the choice's arrows goes to the fate before or after, as left and right do.
func TestCloseFormFateClick(t *testing.T) {
	f := &closeSessionForm{th: look.New(true), cfg: config.Config{Provider: []string{"prov"}}, mode: spaces.KeepClosed,
		sessions: []string{"gr@dev"}, windows: []int{1},
		fate: fateChoice{fates: []spaces.Fate{spaces.FateEnd, spaces.FateShelve, spaces.FateLeave}}}
	f.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	click := func(zone string) spaces.Fate {
		f.View()
		z := f.zones[zone][0]
		f.Update(tea.MouseClickMsg{X: z.X, Y: z.Y, Button: tea.MouseLeft})
		return f.fate.chosen()
	}
	got := []spaces.Fate{click(fateNextZone), click(fateNextZone), click(fatePrevZone), click(fatePrevZone), click(fatePrevZone)}
	want := []spaces.Fate{spaces.FateShelve, spaces.FateLeave, spaces.FateShelve, spaces.FateEnd, spaces.FateLeave}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// The choice's arrows sit in the same cells whichever fate is chosen, for one session and for several, so
// a click on an arrow leaves the mouse on it: the words that change go below the choice, and each name is
// padded to the widest.
func TestCloseFormFateStill(t *testing.T) {
	one := &closeSessionForm{th: look.New(true), cfg: config.Config{Provider: []string{"prov"}}, mode: spaces.KeepClosed,
		sessions: []string{"gr@dev"}, windows: []int{2},
		closing: map[string][]spaces.ProviderSession{"gr@dev": {{ID: "a", Name: "build", State: "running", Busy: true, Command: "make"}}},
		fate:    fateChoice{fates: []spaces.Fate{spaces.FateEnd, spaces.FateShelve, spaces.FateLeave}}}
	several := &closeSessionForm{th: look.New(true), cfg: config.Config{Provider: []string{"prov"}}, mode: spaces.KeepClosed,
		sessions: []string{"gr@dev", "gr@fix"}, windows: []int{2, 1},
		closing: map[string][]spaces.ProviderSession{"gr@dev": {{ID: "a", Name: "build", State: "running", Busy: true, Command: "make"}}},
		fate:    fateChoice{fates: []spaces.Fate{spaces.FateEnd, spaces.FateShelve, spaces.FateLeave}}}
	for _, f := range []*closeSessionForm{one, several} {
		f.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
		var got [][]look.Zone
		for range 3 {
			f.View()
			got = append(got, []look.Zone{f.zones[fatePrevZone][0], f.zones[fateNextZone][0]})
			f.Update(keyMsg("right"))
		}
		if want := [][]look.Zone{got[0], got[0], got[0]}; !reflect.DeepEqual(got, want) {
			t.Errorf("%v: arrows moved: %v", f.sessions, got)
		}
	}
}

// A fate alone is said as it is, with no arrows to change it, and no key does.
func TestFateAlone(t *testing.T) {
	c := fateChoice{fates: []spaces.Fate{spaces.FateEnd}}
	got := c.lines(look.New(true), 80, []spaces.ProviderSession{{Name: "a", State: "exited"}})
	for i := range got {
		got[i] = strings.TrimRight(ansi.Strip(got[i]), " ")
	}
	if want := []string{"sessions   end", "           Ends 1 session"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if c.cycle(1); c.chosen() != "" || c.at != 0 {
		t.Errorf("a fate alone changed: %v", c)
	}
}

// endingHost is a host whose provider can end its sessions but not shelve them, the one of each kitty
// session asked a build, recording what it is asked to end.
type endingHost struct {
	spaces.Host
	ended *[]string
}

func (h endingHost) Closing(session string) (spaces.Closing, error) {
	return spaces.Closing{Caps: spaces.Capabilities{spaces.CapList: true, spaces.CapKill: true}, Fates: []spaces.Fate{spaces.FateEnd},
		Sessions: map[string][]spaces.ProviderSession{session: {{ID: "@" + session, Name: "build", State: "running"}}}}, nil
}

func (h endingHost) EndSessions(session string, fate spaces.Fate) error {
	*h.ended = append(*h.ended, session+" "+string(fate))
	return nil
}

// Another host's copy with no window here is closed by its host ending what runs of it there, only as
// that host and this machine's provider, for the sessions with windows here, both allow; a copy with
// windows here is closed here.
func TestCloseCopyWithNoWindows(t *testing.T) {
	ended := new([]string)
	spaces.UseRemotes(func(string, config.HostSettings) spaces.Host { return endingHost{ended: ended} })
	t.Cleanup(func() { spaces.UseRemotes(nil) })
	hosts := copyHosts{cfg: config.Config{Hosts: map[string]config.HostSettings{"white": {}}}, open: map[string]spaces.Host{}}
	defer hosts.hangUp()
	c := spaces.Closing{Fates: []spaces.Fate{spaces.FateEnd, spaces.FateShelve, spaces.FateLeave},
		Sessions: map[string][]spaces.ProviderSession{"gr@dev": {{ID: "a", Name: "make", State: "running"}}}}
	ends, err := hosts.closing(&c, []string{"gr@dev", "white:homelab@dns", "white:homelab@dhcp"}, map[string]int{"gr@dev": 1, "white:homelab@dhcp": 2})
	if err != nil {
		t.Fatal(err)
	}
	f := &closeSessionForm{th: look.New(true), sessions: []string{"white:homelab@dns"}, windows: []int{0}, closing: c.Sessions,
		fate: fateChoice{fates: c.Fates}, ends: ends}
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	screen := formScreen(f)
	_, cmd := f.Update(keyMsg("y"))
	type result struct {
		Closing spaces.Closing
		Ends    []string
		Screen  []string
		Msg     tea.Msg
		Ended   []string
	}
	got := result{c, slices.Sorted(maps.Keys(ends)), screen, cmd(), *ended}
	want := result{
		Closing: spaces.Closing{Fates: []spaces.Fate{spaces.FateEnd}, Sessions: map[string][]spaces.ProviderSession{
			"gr@dev":            {{ID: "a", Name: "make", State: "running"}},
			"white:homelab@dns": {{ID: "@homelab@dns", Name: "build", State: "running"}},
		}},
		Ends: []string{"white:homelab@dns"},
		Screen: []string{
			"", "  Close session white:homelab@dns", "",
			"  sessions   end", "             Ends 1 session", "",
			"  It has no windows open: closing it is what becomes of what runs in it.", "",
			"   Close y    Cancel n", "",
		},
		Msg:   closedMsg{},
		Ended: []string{"homelab@dns end"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// Close session applies to another host's copy whose sessions run with no window here, as to this
// machine's, and not to one folded away or with nothing running.
func TestCloseSessionAppliesToCopy(t *testing.T) {
	row := func(state string, folded bool) spaces.Row {
		return spaces.Row{Worktree: &spaces.Worktree{Path: "/home/me/homelab/.worktrees/dns", Session: "white:homelab@dns", Host: "white"},
			Sessions: []spaces.ProviderSession{{State: state}}, Folded: folded}
	}
	var got []bool
	for _, r := range []spaces.Row{row("running", false), row("running", true), row("shelved", false)} {
		got = append(got, rowCloseSession.applies(spaces.Snapshot{}, r))
	}
	if want := []bool{true, false, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func formScreen(f interface{ render() string }) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(f.render()), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

// The close form draws before the provider answers, saying it is asking. Closing asked for before the
// answer waits for it, then closes with the fate wanted.
func TestCloseFormAsksProviderAfterDrawing(t *testing.T) {
	closing := spaces.Closing{
		Sessions: map[string][]spaces.ProviderSession{"gr@dev": {{ID: "a", Name: "build", State: "running"}}},
		Fates:    []spaces.Fate{spaces.FateEnd, spaces.FateShelve, spaces.FateLeave},
	}
	var closed []spaces.Fate
	f := &closeSessionForm{th: look.New(true), cfg: config.Config{Provider: []string{"prov"}}, mode: spaces.KeepClosed,
		sessions: []string{"gr@dev"}, windows: []int{1}, want: spaces.FateShelve,
		ask:  func() spaces.Closing { return closing },
		ends: map[string]func(spaces.Fate) error{"gr@dev": func(fate spaces.Fate) error { closed = append(closed, fate); return nil }}}
	f.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	answer := f.Init()()
	got := []any{formScreen(f)}
	_, cmd := f.Update(keyMsg("y"))
	got = append(got, cmd == nil, formScreen(f))
	_, cmd = f.Update(answer)
	cmd()
	got = append(got, closed)
	head := []string{"", "  Close session gr@dev", "", "  sessions   asking the session provider...", "",
		"  Closes its window, keeping what runs in it. Opening it again brings it back.", ""}
	want := []any{
		append(slices.Clone(head), "   Close y    Cancel n", ""),
		true,
		append(slices.Clone(head), "  Closing...", "", "", ""),
		[]spaces.Fate{spaces.FateShelve},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
