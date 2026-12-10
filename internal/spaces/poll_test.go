package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// Each sidebar sees the shared windows from its own: the session of its tab, the window to go back to,
// and the errors as they were.
func TestSharedView(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dock := map[string]string{"kspaces": "1"}
	cfg := config.Config{SessionsDir: "/sessions"}
	sh := Shared{
		Config: &cfg,
		// gr in work, as this machine's server keeps it.
		AdHoc:  []KeptSpace{{Root: "/src/gr", Group: "work"}, {Root: "/src/broken"}},
		Groups: []string{"work", "home"},
		Spaces: []sharedSpace{
			{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{{Path: "/src/gr", Branch: "main", Session: "gr"}, {Path: "/src/gr/dev", Branch: "dev", Session: "gr@dev"}}},
			{Name: "broken", Root: "/src/broken", Err: "not a git repository"},
		},
		Saved:   []string{"gr", "notes", "gr@gone"},
		Keeping: map[string]KeepMode{"gr@dev": KeepSuspending},
		Windows: kitty.SnapshotOf([]kitty.OSWindow{{Tabs: []kitty.Tab{
			{ID: 1, Windows: []kitty.Window{{ID: 10, SessionName: "gr", LastFocusedAt: 2, Cwd: "/src/gr"}, {ID: 11, SessionName: "gr", UserVars: dock}}},
			{ID: 2, Windows: []kitty.Window{{ID: 20, SessionName: "gr@dev", LastFocusedAt: 1, Cwd: "/src/gr/dev"}, {ID: 21, SessionName: "gr@dev", UserVars: dock}}},
		}}}),
		KittyErr: "",
	}
	view := func(self term.ID) Snapshot {
		snap := sh.View(self)
		// The spaces' worktrees are the shared ones, not copies.
		if &snap.Spaces[0].Worktrees[0] != &sh.Spaces[0].Worktrees[0] {
			t.Error("the view copied the worktrees")
		}
		return snap
	}
	spaces := []Space{
		{Name: "gr", Root: "/src/gr", Group: "work", Worktrees: sh.Spaces[0].Worktrees, Missing: []Worktree{{Session: "gr@gone"}}},
		{Name: "broken", Root: "/src/broken", Err: errors.New("not a git repository")},
	}
	common := kitty.State{
		Sessions: map[string]term.ID{"gr": "10", "gr@dev": "20"}, Windows: map[string]int{"gr": 1, "gr@dev": 1},
		Focused: map[string]float64{"gr": 2, "gr@dev": 1},
		Screens: map[string]term.ID{"gr": "10", "gr@dev": "20"}, Own: map[term.ID]bool{"11": true, "21": true},
		Tabs: map[string][]kitty.SessionTab{"gr": {{ID: "1", Window: "10", Cwd: "/src/gr"}}, "gr@dev": {{ID: "2", Window: "20", Cwd: "/src/gr/dev"}}},
	}
	want := func(current string, home term.ID, dir string) Snapshot {
		st := common
		st.Current, st.Home, st.HomeDir = current, home, dir
		return Snapshot{
			Config: &cfg, Spaces: spaces,
			Others: []Space{{Name: "notes", Worktrees: []Worktree{{Session: "notes"}}}},
			AdHoc:  sh.AdHoc,
			Folded: map[string]bool{}, Hidden: map[string]bool{}, Saved: map[string]bool{"gr": true, "notes": true, "gr@gone": true}, Suspended: map[string]bool{}, Keeping: sh.Keeping, Kitty: st,
			// Nothing saved: manual, with kitty's times, and the server's groups.
			Order: Order{Mode: SortManual, Worktrees: map[string][]string{}, Groups: []string{"work", "home"}, Focused: st.Focused},
		}
	}
	for self, w := range map[term.ID]Snapshot{"11": want("gr", "10", "/src/gr"), "21": want("gr@dev", "20", "/src/gr/dev")} {
		if got := view(self); !reflect.DeepEqual(got, w) {
			t.Errorf("from %s:\n%#v\nwant\n%#v", self, got, w)
		}
	}

	// A config that could not be read is all there is to show.
	if got, want := (Shared{Err: "kspaces.toml: unknown keys: space"}).View("11"), (Snapshot{Err: errors.New("kspaces.toml: unknown keys: space")}); !reflect.DeepEqual(got, want) {
		t.Errorf("broken config: %#v, want %#v", got, want)
	}
}

// polling is a poller whose loads are load's.
func polling(load func() Shared) *Poller {
	return newPoller(func(*HostData) Shared { return load() })
}

// A poll loads this host's data, unless a subscription pushed it, and the session files beside it.
func TestPollerHostData(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{SessionsDir: dir}
	if err := os.WriteFile(filepath.Join(dir, "gr.kitty-session"), []byte("launch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := HostData{Config: &cfg, Spaces: []sharedSpace{{Name: "gr", Root: "/src/gr"}}}
	pushed := HostData{Config: &cfg, Spaces: []sharedSpace{{Name: "kitty", Root: "/src/kitty"}}}
	h := &fakeHost{data: loaded}
	p := newPoller(func(pu *HostData) Shared { return loadShared(h, pu) })
	got := []Shared{p.Poll(), p.Pushed(pushed)}
	want := []Shared{
		{Config: &cfg, Spaces: loaded.Spaces, Saved: []string{"gr"}, Keeping: map[string]KeepMode{}},
		{Config: &cfg, Spaces: pushed.Spaces, Saved: []string{"gr"}, Keeping: map[string]KeepMode{}},
	}
	if !reflect.DeepEqual(got, want) || h.loads != 1 {
		t.Errorf("got\n%#v\nwant\n%#v\nloads %d", got, want, h.loads)
	}
	// A host that cannot be reached is the error shown.
	h.err = errors.New("kspaces server: gone")
	if got, want := p.Poll(), (Shared{Err: "kspaces server: gone"}); !reflect.DeepEqual(got, want) {
		t.Errorf("unreachable: %+v, want %+v", got, want)
	}
}

// On Rex, the server's config, and each space's, is read as for Rex: the server loads them as for kitty,
// with the provider, which Rex has no use for.
func TestPollerHostDataOnRex(t *testing.T) {
	t.Setenv(config.TerminalEnv, config.TerminalRex)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg := config.Config{Provider: []string{"kspaces-provider-cm"}, Launch: []string{"kitten", "launcher"}, Sidebar: config.Sidebar{Menu: config.MenuFloat}}
	space := cfg
	h := &fakeHost{data: HostData{Config: &cfg, Spaces: []sharedSpace{{Name: "gr", Root: "/src/gr", Config: &space}}}}
	sh := loadShared(h, nil)
	rex := cfg.ForRex()
	got := []*config.Config{sh.Config, sh.Spaces[0].Config}
	if want := []*config.Config{&rex, &rex}; !reflect.DeepEqual(got, want) {
		t.Errorf("configs:\n got %+v\nwant %+v", got, want)
	}
	if !reflect.DeepEqual(cfg.Provider, []string{"kspaces-provider-cm"}) || space.Provider == nil {
		t.Errorf("the host data's configs changed: %+v, %+v", cfg, space)
	}
}

// A sidebar starting draws what the host loaded last, rather than waiting for it to load again; then
// polls as ever. A host that cannot say loads now.
func TestPollerLatest(t *testing.T) {
	cfg := config.Config{}
	h := &fakeHost{data: HostData{Config: &cfg, Spaces: []sharedSpace{{Name: "gr", Root: "/src/gr"}}}}
	p := newPoller(func(pu *HostData) Shared { return loadShared(h, pu) })
	p.latest = func() (HostData, error) { return h.Load(false) }
	latest := p.Latest()
	p.Poll()
	if got, want := h.fresh, []bool{false, true}; !reflect.DeepEqual(got, want) {
		t.Errorf("loads asked fresh %v, want %v", got, want)
	}
	if want := (Shared{Config: &cfg, Spaces: h.data.Spaces, Keeping: map[string]KeepMode{}}); !reflect.DeepEqual(latest, want) {
		t.Errorf("Latest = %+v, want %+v", latest, want)
	}
	h.fresh = nil
	p.latest = func() (HostData, error) { return HostData{}, errors.New("no server") }
	p.Latest()
	if got, want := h.fresh, []bool{true}; !reflect.DeepEqual(got, want) {
		t.Errorf("with no latest, loads asked fresh %v, want %v", got, want)
	}
}

// fakeHost is a Host whose loads are data, or err.
type fakeHost struct {
	// Host is nil: what the tests do not ask of a host is not there.
	Host
	data  HostData
	err   error
	loads int
	// fresh is what each load asked, in turn.
	fresh []bool
}

func (h *fakeHost) Load(fresh bool) (HostData, error) {
	h.loads++
	h.fresh = append(h.fresh, fresh)
	return h.data, h.err
}

func (h *fakeHost) NewWorktree(string, string, string) (Worktree, error)  { return Worktree{}, nil }
func (h *fakeHost) RemoveWorktree(string, RemoveOptions) error            { return nil }
func (h *fakeHost) LoadLayouts([]CopyLayout) ([]CopyLayout, error)        { return nil, nil }
func (h *fakeHost) SaveLayout(string, int64, SharedLayout) (int64, error) { return 0, nil }
func (h *fakeHost) NewSpace(a KeptSpace) (KeptSpace, error)               { return a, nil }
func (h *fakeHost) RemoveSpace(string) error                              { return nil }
func (h *fakeHost) CompleteDir(p string) ([]string, error)                { return []string{p + "x/"}, nil }
func (h *fakeHost) EditSpaces(SpaceEdit) error                            { return nil }
func (h *fakeHost) Refresh() error                                        { return nil }
func (h *fakeHost) Subscribe(func(HostData)) (stop func())                { return func() {} }

// Windows lists kitty's windows again into the latest poll without loading, and polls when there is none.
func TestPollerWindows(t *testing.T) {
	loads, lists := 0, 0
	load := func() Shared {
		loads++
		return Shared{Config: &config.Config{}, Groups: []string{string(rune('0' + loads))}}
	}
	p := polling(load)
	p.list = listOf(func() ([]kitty.OSWindow, error) {
		lists++
		if lists == 3 {
			return nil, errors.New("kitty is gone")
		}
		return []kitty.OSWindow{{Tabs: []kitty.Tab{{ID: lists}}}}, nil
	})
	got := []Shared{p.Windows(), p.Windows(), p.Windows(), p.Poll(), p.Windows()}
	windows := func(tab int) []kitty.OSWindow { return []kitty.OSWindow{{Tabs: []kitty.Tab{{ID: tab}}}} }
	want := []Shared{
		{Config: &config.Config{}, Groups: []string{"1"}, Windows: kitty.SnapshotOf(windows(1))},
		{Config: &config.Config{}, Groups: []string{"1"}, Windows: kitty.SnapshotOf(windows(2))},
		{Config: &config.Config{}, Groups: []string{"1"}, KittyErr: "kitty is gone"},
		{Config: &config.Config{}, Groups: []string{"2"}, Windows: kitty.SnapshotOf(windows(4))},
		{Config: &config.Config{}, Groups: []string{"2"}, Windows: kitty.SnapshotOf(windows(5))},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// Windows reads the session files again too: a session a form started keeping shows so as kitty's event
// for it asks for the windows.
func TestPollerWindowsKeeping(t *testing.T) {
	dir := t.TempDir()
	p := polling(func() Shared { return withSessionFiles(Shared{Config: &config.Config{SessionsDir: dir}}) })
	p.list = listOf(func() ([]kitty.OSWindow, error) { return nil, nil })
	before := p.Poll().Keeping
	if err := setKept(dir, "gr@dev", &Kept{Mode: KeepClosing, Since: time.Now()}); err != nil {
		t.Fatal(err)
	}
	got := []map[string]KeepMode{before, p.Windows().Keeping}
	if want := []map[string]KeepMode{{}, {"gr@dev": KeepClosing}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A poll that finds a session listed as keeping has it settled, given the provider's list, or nil before
// the provider has listed, and kitty's windows; a poll that finds none does not.
func TestPollerSettles(t *testing.T) {
	keeping := map[string]KeepMode{"gr@dev": KeepSuspending}
	polls := 0
	p := polling(func() Shared {
		polls++
		if polls == 3 {
			return Shared{Config: &config.Config{Provider: []string{"prov"}}}
		}
		return Shared{Config: &config.Config{Provider: []string{"prov"}}, Keeping: keeping}
	})
	windows := []kitty.OSWindow{{Tabs: []kitty.Tab{{ID: 1}}}}
	p.list = listOf(func() ([]kitty.OSWindow, error) { return windows, nil })
	p.capabilities = func([]string) Capabilities { return Capabilities{CapList: true} }
	listed := &ProviderState{Sessions: []ProviderSession{{ID: "a", State: "shelved"}}}
	lists := 0
	p.listSessions = func([]string, []ProviderWindow) (*ProviderState, error) {
		if lists++; lists == 1 {
			return nil, errors.New("not yet")
		}
		return listed, nil
	}
	var got []any
	p.settle = func(cfg config.Config, st *ProviderState, data term.Snapshot) { got = append(got, st, data) }
	p.Poll()
	p.Poll()
	p.Poll()
	want := []any{(*ProviderState)(nil), kitty.SnapshotOf(windows), &ProviderState{Caps: Capabilities{CapList: true}, Sessions: listed.Sessions}, kitty.SnapshotOf(windows)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("settled with\n%v\nwant\n%v", got, want)
	}
}

// kitty's windows listed again while a poll waits on the provider's list keep the provider's last list,
// so the sidebar does not drop the detached sessions until the poll ends.
func TestPollerWindowsDuringPoll(t *testing.T) {
	p := polling(func() Shared {
		return Shared{Config: &config.Config{Provider: []string{"prov"}}}
	})
	p.list = listOf(func() ([]kitty.OSWindow, error) { return nil, nil })
	p.capabilities = func([]string) Capabilities { return Capabilities{CapList: true} }
	lists := 0
	var during []*ProviderState
	p.listSessions = func([]string, []ProviderWindow) (*ProviderState, error) {
		lists++
		during = append(during, p.Windows().Provider)
		return &ProviderState{Sessions: []ProviderSession{{ID: string(rune('0' + lists))}}}, nil
	}
	p.Poll()
	p.Poll()
	caps := Capabilities{CapList: true}
	want := []*ProviderState{nil, {Caps: caps, Sessions: []ProviderSession{{ID: "1"}}}}
	if !reflect.DeepEqual(during, want) {
		t.Errorf("provider during the polls\n%+v\nwant\n%+v", during, want)
	}
}

// Sessions polls with the host data pushed last rather than loading it, and loads before anything was
// pushed.
func TestPollerSessionsUsesPushed(t *testing.T) {
	var asked []string
	p := newPoller(func(pushed *HostData) Shared {
		if pushed == nil {
			asked = append(asked, "load")
			return Shared{}
		}
		asked = append(asked, "pushed "+pushed.Err)
		return Shared{}
	})
	p.Sessions()
	p.Pushed(HostData{Err: "a"})
	p.Sessions()
	p.Sessions()
	if want := []string{"load", "pushed a", "pushed a", "pushed a"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
}

// stubTerminal is a terminal other than kitty, kspaces running in none of its panes.
type stubTerminal struct{ term.Terminal }

func (stubTerminal) Self() term.ID { return "" }
func (stubTerminal) From() term.ID { return "" }

// On a terminal other than kitty, which always has its default session, the default session is there to
// open.
func TestViewDefaultOffKitty(t *testing.T) {
	cfg := config.Config{}
	sh := Shared{Config: &cfg}
	names := func(spaces []Space) []string {
		var out []string
		for _, s := range spaces {
			out = append(out, s.Name)
		}
		return out
	}
	got := [][]string{names(sh.View("").Others)}
	prev := term.Current()
	term.Use(stubTerminal{})
	defer term.Use(prev)
	got = append(got, names(sh.View("").Others))
	if want := [][]string{nil, {"default"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("others %q, want %q", got, want)
	}
}
