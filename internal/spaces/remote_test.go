package spaces

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/gitstate"
	"github.com/chancez/kspaces/internal/mirror"
)

// Another host's data is seen as its copies: its spaces, their worktrees' sessions named after the host,
// in the groups its config puts them in and with its config, and git's states of them kept by host and
// path.
func TestRemoteViews(t *testing.T) {
	cfg := config.Config{}
	state := gitstate.State{Status: &gitstate.Status{Changes: 3}, PR: &gh.PR{Number: 9}}
	hosts := map[string]RemoteHost{
		"white": {Data: &HostData{Config: &cfg, Spaces: []sharedSpace{
			{Name: "homelab", Root: "/home/me/homelab", Worktrees: []Worktree{
				{Path: "/home/me/homelab", Branch: "main", Session: "homelab"},
				{Path: "/home/me/homelab/.worktrees/dns", Branch: "dns", Session: "homelab@dns"},
			}},
			{Name: "broken", Root: "/home/me/broken", Err: "not a git repository"},
		}, Git: map[string]gitstate.State{"/home/me/homelab": state},
			AdHoc: []KeptSpace{{Root: "/home/me/homelab", Group: "home"}, {Root: "/home/me/broken"}}, Groups: []string{"home"}}, Err: "lost it a moment ago"},
		"nas": {Err: "unreachable"},
	}
	views, git := RemoteViewsOf(hosts)
	wantViews := map[string]RemoteView{
		"white": {Loaded: true, Err: "lost it a moment ago", AdHoc: hosts["white"].Data.AdHoc, Groups: []string{"home"}, Spaces: []Space{
			{Name: "homelab", Root: "/home/me/homelab", Group: "home", Config: &cfg, Worktrees: []Worktree{
				{Path: "/home/me/homelab", Branch: "main", Session: "white:homelab", Host: "white"},
				{Path: "/home/me/homelab/.worktrees/dns", Branch: "dns", Session: "white:homelab@dns", Host: "white"},
			}},
			{Name: "broken", Root: "/home/me/broken", Config: &cfg, Err: errors.New("not a git repository")},
		}},
		"nas": {Err: "unreachable"},
	}
	if !reflect.DeepEqual(views, wantViews) {
		t.Errorf("views:\n%#v\nwant\n%#v", views, wantViews)
	}
	if want := map[string]gitstate.State{"white:/home/me/homelab": state}; !reflect.DeepEqual(git, want) {
		t.Errorf("git %#v, want %#v", git, want)
	}
}

// scriptedHost is a Host whose loads answer from answers in turn, the last again once they run out.
type scriptedHost struct {
	// Host is nil: what the tests do not ask of a host is not there.
	Host
	mu      sync.Mutex
	answers []error
	loads   int
	closed  bool
	// When each refresh was, since start.
	refreshed []time.Duration
	// When each load was, since start.
	start time.Time
	at    []time.Duration
	// sub is what it pushes its host data to, once subscribed.
	sub func(HostData)
}

func (h *scriptedHost) Load(bool) (HostData, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	err := h.answers[min(h.loads, len(h.answers)-1)]
	h.loads++
	h.at = append(h.at, time.Since(h.start))
	return HostData{Spaces: []sharedSpace{{Name: "homelab"}}}, err
}

func (h *scriptedHost) NewWorktree(string, string, string) (Worktree, error)  { return Worktree{}, nil }
func (h *scriptedHost) RemoveWorktree(string, RemoveOptions) error            { return nil }
func (h *scriptedHost) LoadLayouts([]CopyLayout) ([]CopyLayout, error)        { return nil, nil }
func (h *scriptedHost) SaveLayout(string, int64, SharedLayout) (int64, error) { return 0, nil }
func (h *scriptedHost) NewSpace(a KeptSpace) (KeptSpace, error)               { return a, nil }
func (h *scriptedHost) RemoveSpace(string) error                              { return nil }
func (h *scriptedHost) CompleteDir(string) ([]string, error)                  { return nil, nil }
func (h *scriptedHost) EditSpaces(SpaceEdit) error                            { return nil }
func (h *scriptedHost) Refresh() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refreshed = append(h.refreshed, time.Since(h.start))
	return nil
}
func (h *scriptedHost) Subscribe(f func(HostData)) (stop func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sub = f
	return func() {}
}
func (h *scriptedHost) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	return nil
}

// The other hosts push their host data as it changes, and are asked for it in the background every
// remoteCheck, and after failures sooner, less and less often; a failure keeps the host data loaded
// before. A host the config no longer names stops loading.
func TestRemotesLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		down := errors.New("connection refused")
		white := &scriptedHost{answers: []error{nil, down, down, down, nil}}
		white.start = time.Now()
		r := newRemotes(func(name string, h config.HostSettings) Host { return white })
		var seen []RemoteHost
		r.changed = func() { seen = append(seen, r.known()["white"]) }
		hosts := map[string]config.HostSettings{"white": {}}
		if got := r.update(hosts); !reflect.DeepEqual(got, map[string]RemoteHost{"white": {}}) {
			t.Errorf("before loading: %+v", got)
		}
		data := &HostData{Spaces: []sharedSpace{{Name: "homelab"}}}
		time.Sleep(time.Second)
		synctest.Wait()
		pushed := &HostData{Spaces: []sharedSpace{{Name: "pushed"}}}
		white.mu.Lock()
		sub := white.sub
		white.mu.Unlock()
		sub(*pushed)
		time.Sleep(58 * time.Second)
		synctest.Wait()
		// Loading, pushed to, failing, and loading again.
		want := []RemoteHost{{Data: data}, {Data: pushed}, {Data: pushed, Err: "connection refused"}, {Data: data}}
		if !reflect.DeepEqual(seen, want) {
			t.Errorf("seen\n%+v\nwant\n%+v", seen, want)
		}
		// Asked at 0, then remoteCheck on, then 4s, 8s and 16s after each failure.
		if want := []time.Duration{0, 30 * time.Second, 34 * time.Second, 42 * time.Second, 58 * time.Second}; !reflect.DeepEqual(white.at, want) {
			t.Errorf("loaded at %v, want %v", white.at, want)
		}
		got := r.update(nil)
		synctest.Wait()
		if got != nil || !white.closed {
			t.Errorf("after dropping it: %+v, closed %v", got, white.closed)
		}
		loads := white.loads
		time.Sleep(time.Minute)
		if white.loads != loads {
			t.Errorf("loaded %d more times after dropping it", white.loads-loads)
		}
	})
}

// slowCloseHost is a scriptedHost whose Close waits for release, as a client's does for a connection being
// made.
type slowCloseHost struct {
	scriptedHost
	release chan struct{}
}

func (h *slowCloseHost) Close() error {
	<-h.release
	return h.scriptedHost.Close()
}

// Dropping a host does not wait for it to hang up, which holds up no poll meanwhile.
func TestRemotesDropDoesNotWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		white := &slowCloseHost{scriptedHost: scriptedHost{answers: []error{nil}}, release: make(chan struct{})}
		defer close(white.release)
		r := newRemotes(func(string, config.HostSettings) Host { return white })
		r.update(map[string]config.HostSettings{"white": {}})
		synctest.Wait()
		dropped := make(chan map[string]RemoteHost, 1)
		go func() { dropped <- r.update(nil) }()
		synctest.Wait()
		select {
		case got := <-dropped:
			if got != nil {
				t.Errorf("after dropping it: %+v", got)
			}
		default:
			t.Fatal("dropping a host waited for it to hang up")
		}
	})
}

// slowEditHost is a scriptedHost whose edits wait for release.
type slowEditHost struct {
	scriptedHost
	release chan struct{}
}

func (h *slowEditHost) EditSpaces(SpaceEdit) error {
	<-h.release
	return nil
}

// A host dropped with edits waiting fails them, rather than leave their callers waiting, and finishes the
// one it was doing.
func TestRemotesDropFailsEdits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		white := &slowEditHost{scriptedHost: scriptedHost{answers: []error{nil}}, release: make(chan struct{})}
		r := newRemotes(func(string, config.HostSettings) Host { return white })
		r.update(map[string]config.HostSettings{"white": {}})
		synctest.Wait()
		doing := r.ask("white", SpaceEdit{Op: EditNewGroup, Group: "work"})
		synctest.Wait()
		waiting := r.ask("white", SpaceEdit{Op: EditNewGroup, Group: "home"})
		r.update(nil)
		close(white.release)
		synctest.Wait()
		var got []error
		for _, done := range []<-chan error{doing, waiting} {
			select {
			case err := <-done:
				got = append(got, err)
			default:
				t.Fatal("an edit left waiting")
			}
		}
		want := []error{nil, errors.New("white stopped loading before the edit was done")}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("edits came to %v, want %v", got, want)
		}
	})
}

// A refresh has each other host that answers ask git and gh again, and loads it at once after, rather
// than at its next load; one that does not answer is left to its loads.
func TestPollerRefreshesRemotes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		white := &scriptedHost{answers: []error{nil}, start: time.Now()}
		gone := &scriptedHost{answers: []error{errors.New("connection refused")}, start: time.Now()}
		p := newPoller(func(*HostData) Shared {
			return Shared{Config: &config.Config{Hosts: map[string]config.HostSettings{"white": {}, "gone": {}}}}
		})
		p.remotes = newRemotes(func(name string, _ config.HostSettings) Host {
			if name == "gone" {
				return gone
			}
			return white
		})
		defer p.Close()
		p.Poll()
		synctest.Wait()
		time.Sleep(time.Second)
		p.Refresh()
		synctest.Wait()
		white.mu.Lock()
		gone.mu.Lock()
		got := [][]time.Duration{white.refreshed, white.at, gone.refreshed}
		gone.mu.Unlock()
		white.mu.Unlock()
		want := [][]time.Duration{{time.Second}, {0, time.Second}, nil}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("refreshed, loaded and the other refreshed at %v, want %v", got, want)
		}
	})
}

// A host that answers that it runs another kspaces is outdated, one that does not answer only failed.
func TestRemotesOutdated(t *testing.T) {
	r := newRemotes(nil)
	h := &remote{}
	r.hosts = map[string]*remote{"white": h, "nas": {}}
	r.loaded("white", h, HostData{}, fmt.Errorf("the kspaces server hung up: %w", VersionError{Msg: "white runs an older kspaces"}))
	r.loaded("nas", r.hosts["nas"], HostData{}, errors.New("connection refused"))
	got := r.known()
	want := map[string]RemoteHost{
		"white": {Err: "the kspaces server hung up: white runs an older kspaces", Outdated: true},
		"nas":   {Err: "connection refused"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// A host whose config does not load there is loaded still, saying why.
func TestRemoteConfigErr(t *testing.T) {
	views, _ := RemoteViewsOf(map[string]RemoteHost{"white": {Data: &HostData{Err: "kspaces.toml: unknown keys: spaces"}}})
	want := map[string]RemoteView{"white": {Loaded: true, ConfigErr: "kspaces.toml: unknown keys: spaces"}}
	if !reflect.DeepEqual(views, want) {
		t.Errorf("got %+v\nwant %+v", views, want)
	}
}

// A host does not reach a host that mirrors its sidebar to it, which reaches it.
func TestReachable(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	hosts := map[string]config.HostSettings{"dune": {}, "nas": {SSH: "nas.lan"}}
	if got := reachable(hosts); !reflect.DeepEqual(got, hosts) {
		t.Errorf("with no front ends, reachable = %v", got)
	}
	if _, err := mirror.Prepare("dune"); err != nil {
		t.Fatal(err)
	}
	if got, want := reachable(hosts), map[string]config.HostSettings{"nas": {SSH: "nas.lan"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("reachable = %v, want %v", got, want)
	}
}
