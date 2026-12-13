package spaces

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"sync"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gitstate"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/mirror"
)

// Other hosts are the machines the config's [hosts] names, whose copies of their spaces the hosts tab
// lists from their own servers' host data, see docs/server.md.

var (
	dialMu sync.Mutex
	// dialHost reaches another host's server, nil for no other host.
	dialHost func(name string, h config.HostSettings) Host
)

// UseRemotes has the sidebar reach the other hosts with dial, as the command line does with ssh.
func UseRemotes(dial func(name string, h config.HostSettings) Host) {
	dialMu.Lock()
	defer dialMu.Unlock()
	dialHost = dial
}

func remoteDialer() func(name string, h config.HostSettings) Host {
	dialMu.Lock()
	defer dialMu.Unlock()
	return dialHost
}

// reachable are the hosts of hosts this host reaches: none that mirrors its sidebar here, which reaches
// this host and not the other way, see mirror.Fronts.
func reachable(hosts map[string]config.HostSettings) map[string]config.HostSettings {
	fronts := mirror.Fronts()
	if len(fronts) == 0 {
		return hosts
	}
	out := map[string]config.HostSettings{}
	for name, h := range hosts {
		if !fronts[name] {
			out[name] = h
		}
	}
	return out
}

// RemoteHost is what is known of another host: its host data as it last loaded, nil before it has, and
// why it could not load since, empty when it could.
type RemoteHost struct {
	Data *HostData `json:"data,omitempty"`
	Err  string    `json:"err,omitempty"`
	// Outdated is whether Err is that the host runs another kspaces, see VersionError: it answers, but
	// one of them is to update.
	Outdated bool `json:"outdated,omitempty"`
}

// VersionError is another host's server running a kspaces of another protocol than this one, or one
// without a method this one asks for: what runs on one of them is to update.
type VersionError struct{ Msg string }

func (e VersionError) Error() string { return e.Msg }

// How often another host is asked for what it has, which it pushes as it changes, see remotes.load, and the
// longest wait between tries at one that fails, each failure in a row doubling it from remoteEvery.
const (
	remoteCheck = 30 * time.Second
	remoteEvery = 2 * time.Second
	remoteRetry = time.Minute
)

// remotes loads the other hosts in the background, each on its own, so one slow or gone never holds up a
// poll.
type remotes struct {
	dial func(name string, h config.HostSettings) Host
	// changed is called when what is known of a host changes, nil for nothing to call.
	changed func()

	mu    sync.Mutex
	hosts map[string]*remote
}

// remote is one other host, loading until stop is closed.
type remote struct {
	settings config.HostSettings
	host     Host
	stop     chan struct{}
	known    RemoteHost
	// edits are the edits asked of it, done one at a time in the order asked, see remotes.edit.
	edits chan remoteEdit
}

// remoteEdit is an edit asked of another host, and where what it came to goes.
type remoteEdit struct {
	edit SpaceEdit
	done chan error
}

func newRemotes(dial func(name string, h config.HostSettings) Host) *remotes {
	return &remotes{dial: dial, hosts: map[string]*remote{}}
}

// update loads the hosts the config names from now on, and no other, and is what is known of each.
func (r *remotes) update(hosts map[string]config.HostSettings) map[string]RemoteHost {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, h := range r.hosts {
		if s, ok := hosts[name]; !ok || s != h.settings {
			r.drop(name, h)
		}
	}
	for name, s := range hosts {
		if _, ok := r.hosts[name]; ok {
			continue
		}
		h := &remote{settings: s, host: r.dial(name, s), stop: make(chan struct{}), edits: make(chan remoteEdit, 64)}
		r.hosts[name] = h
		go r.load(name, h)
		go r.edit(name, h)
	}
	return r.knownLocked()
}

// host is the server of the host named name, nil while it has not loaded or does not answer, which the
// background loads ask again, less and less often, rather than every caller.
func (r *remotes) host(name string) Host {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.hosts[name]
	if !ok || h.known.Data == nil || h.known.Err != "" {
		return nil
	}
	return h.host
}

// known is what is known of each host now.
func (r *remotes) known() map[string]RemoteHost {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.knownLocked()
}

func (r *remotes) knownLocked() map[string]RemoteHost {
	if len(r.hosts) == 0 {
		return nil
	}
	out := make(map[string]RemoteHost, len(r.hosts))
	for name, h := range r.hosts {
		out[name] = h.known
	}
	return out
}

// drop stops loading host. r.mu is held, so it hangs up on the host in the background: closing waits for
// a connection being made, as over an ssh link that takes its time, which would hold up every poll.
func (r *remotes) drop(name string, h *remote) {
	close(h.stop)
	if c, ok := h.host.(io.Closer); ok {
		go c.Close()
	}
	delete(r.hosts, name)
}

// stopAll stops loading every host.
func (r *remotes) stopAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, h := range r.hosts {
		r.drop(name, h)
	}
}

// load has h's server push its host data as it changes, which the server loads for its subscribers, and
// asks it for what it has every remoteCheck, which reconnects to one that was lost; after a failure it asks
// again sooner, waiting longer each time, from remoteEvery up to remoteRetry. A failure keeps the host data
// it had, with the error.
func (r *remotes) load(name string, h *remote) {
	stop := h.host.Subscribe(func(hd HostData) { r.loaded(name, h, hd, nil) })
	defer stop()
	wait := remoteEvery
	for {
		hd, err := h.host.Load(false)
		if !r.loaded(name, h, hd, err) {
			return
		}
		if err != nil {
			wait = min(wait*2, remoteRetry)
		} else {
			wait = remoteEvery
		}
		next := remoteCheck
		if err != nil {
			next = wait
		}
		select {
		case <-h.stop:
			return
		case <-time.After(next):
		}
	}
}

// loaded keeps what h's load came to, hd or why it failed, keeping the host data it had then, and says so
// when that changed; false when h was dropped.
func (r *remotes) loaded(name string, h *remote, hd HostData, err error) bool {
	r.mu.Lock()
	if r.hosts[name] != h {
		r.mu.Unlock()
		return false
	}
	was := h.known
	if err != nil {
		h.known.Err, h.known.Outdated = err.Error(), errors.As(err, new(VersionError))
	} else {
		h.known = RemoteHost{Data: &hd}
	}
	changed := !reflect.DeepEqual(was, h.known)
	r.mu.Unlock()
	if err != nil && was.Err != err.Error() {
		logs.Error("loading host "+name, err)
	}
	if changed && r.changed != nil {
		r.changed()
	}
	return true
}

// refresh has each host that answers ask git and gh again, and loads it afresh after, each in the
// background, so a slow one holds up no poll.
func (r *remotes) refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name, h := range r.hosts {
		if h.known.Data == nil || h.known.Err != "" {
			continue
		}
		go func() {
			if err := h.host.Refresh(); err != nil {
				logs.Error("refreshing host "+name, err)
				return
			}
			hd, err := h.host.Load(true)
			r.loaded(name, h, hd, err)
		}()
	}
}

// ask has the host named name do e, after every edit asked of it before, and loads it afresh after, so
// what is known of it has e at once: what it came to arrives on the channel. A host not loading, as one
// the config does not name, refuses.
func (r *remotes) ask(name string, e SpaceEdit) <-chan error {
	done := make(chan error, 1)
	// Queued under the lock, so a host dropped, under it too, has every edit it will get queued already.
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.hosts[name]
	if !ok {
		done <- fmt.Errorf("%s: %w", name, ErrNoHost)
		return done
	}
	select {
	case h.edits <- remoteEdit{edit: e, done: done}:
	default:
		done <- fmt.Errorf("%s has too many edits waiting", name)
	}
	return done
}

// edit does the edits asked of h, one at a time, each followed by a load, until h stops, and then fails
// those left, rather than do them on a host dropped.
func (r *remotes) edit(name string, h *remote) {
	stopped := fmt.Errorf("%s stopped loading before the edit was done", name)
	for {
		select {
		case <-h.stop:
			for {
				select {
				case e := <-h.edits:
					e.done <- stopped
				default:
					return
				}
			}
		case e := <-h.edits:
			select {
			case <-h.stop:
				e.done <- stopped
				continue
			default:
			}
			err := h.host.EditSpaces(e.edit)
			if hd, lerr := h.host.Load(true); lerr == nil {
				r.mu.Lock()
				changed := r.hosts[name] == h
				if changed {
					h.known = RemoteHost{Data: &hd}
				}
				r.mu.Unlock()
				if changed && r.changed != nil {
					r.changed()
				}
			}
			e.done <- err
		}
	}
}

// RemoteView is another host as the hosts tab shows it: its spaces, which are its copies, and why it could
// not load, if it could not.
type RemoteView struct {
	Spaces []Space
	// AdHoc are the spaces it keeps, see KeptSpace, which Spaces lists among its own, and Groups the order
	// of its groups.
	AdHoc  []KeptSpace
	Groups []string
	// Pending are its worktrees being created or removed, by GitKey, see MarkPending: for every machine
	// that shows them, as for the host itself.
	Pending map[string]PendingOp
	// Loaded is whether it has loaded at all, so its spaces are what it has.
	Loaded bool
	Err    string
	// Outdated is whether Err is another kspaces running there, see RemoteHost.Outdated.
	Outdated bool
	// ConfigErr is why its config did not load there, which leaves it no repositories' spaces.
	ConfigErr string
	// Layouts are the tabs of the layouts it keeps of its copies, by the copy's session there, see
	// HostData.Layouts.
	Layouts map[string][]KeptTab
}

// RemoteViewsOf are the other hosts' views, and git's states of their worktrees, by GitKey.
func RemoteViewsOf(hosts map[string]RemoteHost) (map[string]RemoteView, map[string]gitstate.State) {
	if len(hosts) == 0 {
		return nil, nil
	}
	views := make(map[string]RemoteView, len(hosts))
	git := map[string]gitstate.State{}
	for name, rh := range hosts {
		v := RemoteView{Err: rh.Err, Outdated: rh.Outdated}
		if hd := rh.Data; hd != nil {
			v.Loaded, v.AdHoc, v.Layouts, v.ConfigErr = true, hd.AdHoc, hd.Layouts, hd.Err
			hostSpaceIDs(name, hd.AdHoc)
			for _, s := range hd.Spaces {
				v.Spaces = append(v.Spaces, remoteSpace(name, hd, s))
			}
			v.Spaces, v.Groups = arrangeSpaces(v.Spaces, hd.AdHoc, name), hd.Groups
			// A worktree being created is listed already, as on the host.
			for path, op := range placePending(v.Spaces, hd.Pending) {
				if v.Pending == nil {
					v.Pending = map[string]PendingOp{}
				}
				v.Pending[GitKey(Worktree{Host: name, Path: path})] = op
			}
			// The worktree listed for one being created, named as the host's copies are.
			for i := range v.Spaces {
				for j, wt := range v.Spaces[i].Worktrees {
					if wt.Host == "" {
						v.Spaces[i].Worktrees[j].Host, v.Spaces[i].Worktrees[j].Session = name, CopyName(name, wt.Session)
					}
				}
			}
			for path, st := range hd.Git {
				git[GitKey(Worktree{Host: name, Path: path})] = st
			}
		}
		views[name] = v
	}
	return views, git
}

// remoteSpace is s, a space host has, as a copy of it there: its worktrees' sessions named after the host.
func remoteSpace(host string, hd *HostData, s sharedSpace) Space {
	// Its config is the host's, its own file merged in when it has one in use, see Space.Config.
	out := Space{Name: s.Name, Root: s.Root, Config: cmp.Or(s.Config, hd.Config), Untrusted: s.Untrusted}
	if s.Err != "" {
		out.Err = errors.New(s.Err)
	}
	for _, wt := range s.Worktrees {
		wt.Host, wt.Session = host, CopyName(host, wt.Session)
		out.Worktrees = append(out.Worktrees, wt)
	}
	return out
}

// GitKey is what git's states of wt are kept by: its path, and another host's copy's by its host too, as
// two hosts can have a worktree at the same path.
func GitKey(wt Worktree) string {
	if wt.Host == "" {
		return wt.Path
	}
	return wt.Host + ":" + wt.Path
}

// withRemoteGit is git's states with the other hosts', by GitKey, a copy, as the poll's is shared.
func withRemoteGit(local, remote map[string]gitstate.State) map[string]gitstate.State {
	if len(remote) == 0 {
		return local
	}
	out := maps.Clone(local)
	if out == nil {
		out = map[string]gitstate.State{}
	}
	maps.Copy(out, remote)
	return out
}

// remoteLoadWait is the longest LoadRemotes waits for a host.
const remoteLoadWait = 5 * time.Second

// LoadRemotes loads the hosts cfg names, each at once, as the sidebar knows them, for what runs too briefly
// to keep them loaded, as the picker: their views, a host that did not load in remoteLoadWait saying why,
// and their worktrees' git states, see RemoteViewsOf. A host's load that it no longer waits for goes on in
// the background, and hangs up when it ends: with the late answer, or at the client's call timeout.
func LoadRemotes(cfg config.Config) (map[string]RemoteView, map[string]gitstate.State) {
	cfg.Hosts = reachable(cfg.Hosts)
	if len(cfg.Hosts) == 0 || remoteDialer() == nil {
		return nil, nil
	}
	var mu sync.Mutex
	hosts := map[string]RemoteHost{}
	var wg sync.WaitGroup
	for name := range cfg.Hosts {
		wg.Go(func() {
			known := RemoteHost{Err: "did not answer in " + remoteLoadWait.String()}
			done := make(chan RemoteHost, 1)
			go func() {
				h, hangUp, err := HostOf(cfg, name)
				if err != nil {
					done <- RemoteHost{Err: err.Error()}
					return
				}
				defer hangUp()
				hd, err := h.Load(false)
				if err != nil {
					done <- RemoteHost{Err: err.Error()}
					return
				}
				done <- RemoteHost{Data: &hd}
			}()
			select {
			case known = <-done:
			case <-time.After(remoteLoadWait):
			}
			mu.Lock()
			hosts[name] = known
			mu.Unlock()
		})
	}
	wg.Wait()
	return RemoteViewsOf(hosts)
}
