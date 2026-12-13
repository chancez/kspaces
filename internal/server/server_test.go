package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/gitstate"
	"github.com/chancez/kspaces/internal/spaces"
)

// fakeHost is a spaces.Host whose loads are data, calling its subscribers when data changed since the
// last load.
type fakeHost struct {
	mu        sync.Mutex
	data      spaces.HostData
	loads     int
	refreshes int
	last      string
	subs      map[int]func(spaces.HostData)
	next      int
	// asked are the worktrees it was asked to create and remove.
	asked []string
	// store keeps its layouts.
	store *spaces.LocalHost
}

func (h *fakeHost) set(hd spaces.HostData) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.data = hd
}

func (h *fakeHost) Load(fresh bool) (spaces.HostData, error) {
	h.mu.Lock()
	hd := h.data
	if fresh {
		h.loads++
	}
	data, _ := json.Marshal(hd)
	changed := fresh && string(data) != h.last
	if changed {
		h.last = string(data)
	}
	var subs []func(spaces.HostData)
	for _, f := range h.subs {
		subs = append(subs, f)
	}
	h.mu.Unlock()
	if changed {
		for _, f := range subs {
			f(hd)
		}
	}
	return hd, nil
}

func (h *fakeHost) NewWorktree(root, branch, base string) (spaces.Worktree, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, "new "+root+" "+branch+" "+base)
	if branch == "taken" {
		return spaces.Worktree{}, errors.New("a branch named 'taken' already exists")
	}
	return spaces.Worktree{Path: root + "/.worktrees/" + branch, Branch: branch, Session: "gr@" + branch}, nil
}

func (h *fakeHost) RemoveWorktree(path string, opts spaces.RemoveOptions) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, fmt.Sprintf("remove %s %+v", path, opts))
	return nil
}

func (h *fakeHost) NewPRWorktree(root string, pr spaces.PR) (spaces.Worktree, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, fmt.Sprintf("new-pr %s %+v", root, pr))
	return spaces.Worktree{Path: root + "/.worktrees/" + pr.Branch, Branch: pr.Branch, Session: "gr@" + pr.Branch}, nil
}

func (h *fakeHost) NewIssueWorktree(root string, issue int, branch, base string) (spaces.Worktree, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, fmt.Sprintf("new-issue %s %d %s %s", root, issue, branch, base))
	return spaces.Worktree{Path: root + "/.worktrees/" + branch, Branch: branch, Session: "gr@" + branch}, nil
}

func (h *fakeHost) Branches(root string) ([]string, error) {
	return []string{"main", "dev"}, nil
}

func (h *fakeHost) OpenPRs(root string) ([]gh.PRView, error) {
	return []gh.PRView{{Number: 7, Title: "Fix", Author: "me", HeadRef: "fix", URL: "https://github.com/o/gr/pull/7"}}, nil
}

func (h *fakeHost) OpenIssues(root string) ([]gh.IssueView, error) {
	return []gh.IssueView{{Number: 3, Title: "Crash", Author: "you", URL: "https://github.com/o/gr/issues/3"}}, nil
}

func (h *fakeHost) LookUpPR(root string, ref spaces.Ref, view *gh.PRView) (spaces.PR, error) {
	if view != nil {
		return spaces.PR{Number: view.Number, Title: view.Title, HeadRef: view.HeadRef, Remote: "origin", Branch: view.HeadRef}, nil
	}
	if ref.Number != 8 {
		return spaces.PR{}, fmt.Errorf("no PR %s", ref.Arg)
	}
	return spaces.PR{Number: 8, Title: "Feat", HeadRef: "feat", Owner: "fork", Cross: true, Remote: "origin", Branch: "feat"}, nil
}

func (h *fakeHost) LookUpIssue(root string, ref spaces.Ref) (gh.IssueView, error) {
	return gh.IssueView{Number: ref.Number, Title: "Issue " + ref.Arg}, nil
}

func (h *fakeHost) Cleanups(root string, sessions []string) ([]spaces.Cleanup, error) {
	return []spaces.Cleanup{
		{Space: "gr", Worktree: spaces.Worktree{Path: root + "/.worktrees/dev", Branch: "dev", Session: "gr@dev"}, Reasons: []string{"upstream gone"}, Changes: 2,
			Branch: spaces.Branch{Name: "dev", Merge: git.Merge{Unmerged: 1, Into: "main"}, PR: 4}},
		{Space: "gr", Worktree: spaces.Worktree{Path: root, Branch: "main", Session: "gr"}, Refused: errors.New(strings.Join(sessions, ","))},
	}, nil
}

func (h *fakeHost) SpaceFile(root string) (spaces.SpaceFile, error) {
	return spaces.SpaceFile{Path: root + "/.kspaces.toml", Exists: true, Data: []byte("layout = \"x\"\n")}, nil
}

func (h *fakeHost) Trust(root string, data []byte, revoke bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, fmt.Sprintf("trust %s %q %v", root, data, revoke))
	return nil
}

func (h *fakeHost) SaveSpaceLayout(root string, l config.Layout, replace, exclude bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, fmt.Sprintf("save-layout %s %s %d %v %v", root, l.Name, len(l.Tabs), replace, exclude))
	return nil
}

func (h *fakeHost) Closing(session string) (spaces.Closing, error) {
	return spaces.Closing{Caps: spaces.Capabilities{spaces.CapList: true, spaces.CapKill: true}, Fates: []spaces.Fate{spaces.FateEnd},
		Sessions: map[string][]spaces.ProviderSession{session: {{ID: "@1", Name: "claude", Space: "gr", State: "running"}}}}, nil
}

func (h *fakeHost) EndSessions(session string, fate spaces.Fate) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, fmt.Sprintf("end %s %s", session, fate))
	return nil
}

func (h *fakeHost) OpenSession(session, path string, opts spaces.OpenOptions) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, fmt.Sprintf("open %s %s %v", session, path, opts.NoLayout))
	return nil
}

func (h *fakeHost) RexNames() (map[string]string, error) {
	return map[string]string{"session:1": "gr@dev"}, nil
}

func (h *fakeHost) LoadLayouts(known []spaces.CopyLayout) ([]spaces.CopyLayout, error) {
	return h.store.LoadLayouts(known)
}

func (h *fakeHost) SaveLayout(key string, revision int64, l spaces.SharedLayout) (int64, error) {
	return h.store.SaveLayout(key, revision, l)
}

func (h *fakeHost) NewSpace(a spaces.KeptSpace) (spaces.KeptSpace, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, "new-space "+a.Name+" "+a.Dir)
	return a, nil
}

func (h *fakeHost) RemoveSpace(name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, "remove-space "+name)
	return nil
}

func (h *fakeHost) EditSpaces(e spaces.SpaceEdit) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, "edit-spaces "+e.Op+" "+e.Key+" "+e.Group)
	return nil
}

func (h *fakeHost) CompleteDir(prefix string) ([]string, error) {
	return []string{prefix + "src/"}, nil
}

func (h *fakeHost) Refresh() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refreshes++
	return nil
}

func (h *fakeHost) Subscribe(f func(spaces.HostData)) (stop func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[int]func(spaces.HostData){}
	}
	id := h.next
	h.next++
	h.subs[id] = f
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.subs, id)
	}
}

// pipes is a net.Listener of in-memory connections, which synctest can wait on.
type pipes struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipes() *pipes { return &pipes{conns: make(chan net.Conn), closed: make(chan struct{})} }

func (p *pipes) Accept() (net.Conn, error) {
	select {
	case c := <-p.conns:
		return c, nil
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p *pipes) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}

func (p *pipes) Addr() net.Addr { return &net.UnixAddr{Name: "pipes", Net: "unix"} }

// dial connects to the listener, or fails once it is closed.
func (p *pipes) dial() (io.ReadWriteCloser, error) {
	client, server := net.Pipe()
	select {
	case p.conns <- server:
		return client, nil
	case <-p.closed:
		return nil, errors.New("connection refused")
	}
}

var (
	grData   = spaces.HostData{Config: &config.Config{SessionsDir: "/sessions"}, Pending: []spaces.Pending{{Op: spaces.PendingCreate, Root: "/src/gr", Path: "/src/gr/new"}}}
	grStates = map[string]gitstate.State{"/src/gr": {Status: &gitstate.Status{Changes: 1}, PR: &gh.PR{Number: 7}}}
)

// A client loads from the server, and has it refresh; a subscriber hears of the loads that change the
// host data, whoever asked for them, until it stops.
func TestClientLoadsAndSubscribes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{data: grData}
		s := New(h, "v1", "laptop")
		ln := newPipes()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go s.Serve(ctx, ln)
		a, b := NewClient(ln.dial, "v1"), NewClient(ln.dial, "v1")

		var heard []spaces.HostData
		var mu sync.Mutex
		stop := a.Subscribe(func(hd spaces.HostData) {
			mu.Lock()
			defer mu.Unlock()
			heard = append(heard, hd)
		})
		synctest.Wait()
		got, err := b.Load(true)
		if err != nil || !reflect.DeepEqual(got, grData) {
			t.Fatalf("Load(true) = %+v, %v; want %+v", got, err, grData)
		}
		changed := grData
		changed.Git = grStates
		h.set(changed)
		if err := b.Refresh(); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Load(true); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		stop()
		h.set(grData)
		if _, err := b.Load(true); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		hello, err := a.Hello()
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		// What subscribing answered with, then the two loads that changed it, the last after stop unheard.
		want := []spaces.HostData{grData, grData, changed}
		if !reflect.DeepEqual(heard, want) {
			t.Errorf("heard\n%+v\nwant\n%+v", heard, want)
		}
		if got, want := hello, (Hello{Protocol: Protocol, Version: "v1", Host: "laptop"}); got != want {
			t.Errorf("hello %+v, want %+v", got, want)
		}
		if h.refreshes != 1 {
			t.Errorf("%d refreshes, want 1", h.refreshes)
		}
	})
}

// A client that loses the server connects again at its next call, to the one started in its place, and
// subscribes again there.
func TestClientReconnects(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{data: grData}
		// Loaded once already, so the load below changes nothing to push.
		h.Load(true)
		var ln *pipes
		var lnMu sync.Mutex
		serve := func(ctx context.Context) {
			lnMu.Lock()
			ln = newPipes()
			l := ln
			lnMu.Unlock()
			New(h, "v1", "laptop").Serve(ctx, l)
		}
		dial := func() (io.ReadWriteCloser, error) {
			lnMu.Lock()
			l := ln
			lnMu.Unlock()
			return l.dial()
		}
		ctx1, cancel1 := context.WithCancel(t.Context())
		go serve(ctx1)
		synctest.Wait()
		c := NewClient(dial, "v1")
		var heard int
		var mu sync.Mutex
		defer c.Subscribe(func(spaces.HostData) { mu.Lock(); heard++; mu.Unlock() })()
		synctest.Wait()
		cancel1()
		synctest.Wait()
		ctx2, cancel2 := context.WithCancel(t.Context())
		defer cancel2()
		go serve(ctx2)
		synctest.Wait()
		if _, err := c.Load(true); err != nil {
			t.Fatalf("Load after the server restarted: %v", err)
		}
		synctest.Wait()
		mu.Lock()
		defer mu.Unlock()
		// Subscribed on each server, each answering with the host data.
		if heard != 2 {
			t.Errorf("heard %d, want 2", heard)
		}
	})
}

// A server with no client exits after its idle time, and at once when a client asks it to.
func TestServerExits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New(&fakeHost{}, "v1", "laptop")
		ln := newPipes()
		done := make(chan error)
		start := time.Now()
		go func() { done <- s.Serve(t.Context(), ln) }()
		c := NewClient(ln.dial, "v1")
		if _, err := c.Load(false); err != nil {
			t.Fatal(err)
		}
		// Connected, it stays.
		time.Sleep(2 * Idle)
		select {
		case <-done:
			t.Fatal("exited with a client")
		default:
		}
		c.mu.Lock()
		cn := c.conn
		c.mu.Unlock()
		cn.close(errGone)
		if err := <-done; err != nil || time.Since(start) < 2*Idle {
			t.Errorf("exited %v after %s", err, time.Since(start))
		}

		s, ln = New(&fakeHost{}, "v1", "laptop"), newPipes()
		go func() { done <- s.Serve(t.Context(), ln) }()
		start = time.Now()
		if err := NewClient(ln.dial, "v1").Exit(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil || time.Since(start) != 0 {
			t.Errorf("exited %v after %s", err, time.Since(start))
		}
	})
}

// fakeServer answers hello with protocol, and exit, closing every connection after it.
func fakeServer(t *testing.T, ln *pipes, protocol int, exited *int) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			dec, enc := json.NewDecoder(conn), json.NewEncoder(conn)
			for {
				var msg message
				if err := dec.Decode(&msg); err != nil {
					return
				}
				switch msg.Method {
				case methodHello:
					res, _ := json.Marshal(Hello{Protocol: protocol, Version: "old"})
					enc.Encode(message{ID: msg.ID, Result: res})
				case methodExit:
					*exited++
					enc.Encode(message{ID: msg.ID, Result: json.RawMessage("{}")})
					ln.Close()
					return
				case methodEditSpaces:
					var e spaces.SpaceEdit
					json.Unmarshal(msg.Params, &e)
					enc.Encode(message{ID: msg.ID, Error: fmt.Sprintf("no edit %q", e.Op)})
				default:
					enc.Encode(message{ID: msg.ID, Error: fmt.Sprintf("no method %q", msg.Method)})
				}
			}
		}()
	}
}

// A client replaces a server of an older protocol, when it may, and refuses one of a newer.
func TestClientProtocols(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		old := newPipes()
		exited := 0
		go fakeServer(t, old, Protocol-1, &exited)
		current := newPipes()
		defer current.Close()
		go New(&fakeHost{data: grData}, "v2", "laptop").Serve(t.Context(), current)
		// The old server until it exits, then the one started in its place.
		dial := func() (io.ReadWriteCloser, error) {
			if conn, err := old.dial(); err == nil {
				return conn, nil
			}
			return current.dial()
		}
		c := NewClient(dial, "v2")
		c.replace = func(_ *Client, cn *clientConn) error {
			if err := cn.call(methodExit, struct{}{}, nil); err != nil {
				return err
			}
			cn.close(errGone)
			// As waitUnlocked waits for the old server to exit.
			<-old.closed
			return nil
		}
		if got, err := c.Load(false); err != nil || !reflect.DeepEqual(got, grData) || exited != 1 {
			t.Errorf("Load from a replaced server = %+v, %v, exited %d", got, err, exited)
		}

		// Another host's, not the client's to replace.
		other := newPipes()
		defer other.Close()
		go fakeServer(t, other, Protocol-1, &exited)
		want := fmt.Sprintf("the server's host runs an older kspaces, old, of protocol %d, where this one speaks %d: update it there", Protocol-1, Protocol)
		if _, err := NewClient(other.dial, "v2").Load(false); err == nil || err.Error() != want || exited != 1 {
			t.Errorf("Load from an older server not replaced = %v, exited %d, want %q", err, exited, want)
		}
		newer := newPipes()
		defer newer.Close()
		go fakeServer(t, newer, Protocol+1, &exited)
		// This machine's, the client's own, which kitty restarted runs again; another host's is
		// TestClientNewerRemote's.
		mine := NewClient(newer.dial, "v2")
		mine.replace = func(*Client, *clientConn) error { return errors.New("replaced a newer server") }
		if _, err := mine.Load(false); !errors.Is(err, ErrNewer) {
			t.Errorf("Load from a newer server = %v, want %v", err, ErrNewer)
		}
	})
}

// Another host's server of an older kspaces is an error naming the host, to update there: of protocol 2,
// from before complete-dir and the set-dir and hide edits, and of this protocol but built before a method
// or an edit it is asked. This machine's own is replaced instead, and its errors are as it says.
func TestClientOlderRemote(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		exited := 0
		two := newPipes()
		defer two.Close()
		go fakeServer(t, two, 2, &exited)
		remote := NewClient(two.dial, "v3")
		defer remote.Close()
		remote.host = "me@white"
		want := fmt.Sprintf("me@white runs an older kspaces, old, of protocol 2, where this one speaks %d: update it there", Protocol)
		if _, err := remote.CompleteDir("~/"); err == nil || err.Error() != want {
			t.Errorf("CompleteDir on protocol 2 = %v, want %q", err, want)
		}

		same := newPipes()
		defer same.Close()
		go fakeServer(t, same, Protocol, &exited)
		remote = NewClient(same.dial, "v3")
		defer remote.Close()
		remote.host = "me@white"
		_, dirErr := remote.CompleteDir("~/")
		editErr := remote.EditSpaces(spaces.SpaceEdit{Op: spaces.EditHide, Key: "gr"})
		got := []string{dirErr.Error(), editErr.Error()}
		wantErrs := []string{
			`me@white runs an older kspaces, old, with no method "complete-dir": update it there`,
			`me@white runs an older kspaces, old, with no edit "hide": update it there`,
		}
		if !reflect.DeepEqual(got, wantErrs) {
			t.Errorf("errors %q, want %q", got, wantErrs)
		}
		// Each says what runs there is to update, as the hosts tab shows.
		for _, err := range []error{dirErr, editErr} {
			if !errors.As(err, new(spaces.VersionError)) {
				t.Errorf("%v is no spaces.VersionError", err)
			}
		}

		local := NewClient(same.dial, "v3")
		defer local.Close()
		local.replace = func(*Client, *clientConn) error { return nil }
		if _, err := local.CompleteDir("~/"); err == nil || err.Error() != `no method "complete-dir"` {
			t.Errorf("CompleteDir of this machine's server = %v", err)
		}
	})
}

// The socket's lock lets one server listen at a time, and the one listening goes when it is closed.
func TestListenOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.sock")
	ln, unlock, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Listen(path); !errors.Is(err, ErrRunning) {
		t.Errorf("second Listen = %v, want %v", err, ErrRunning)
	}
	ln.Close()
	unlock()
	ln, unlock, err = Listen(path)
	if err != nil {
		t.Fatalf("Listen after the first closed = %v", err)
	}
	ln.Close()
	unlock()
}

// The host data the server sends is the host data the client gets back, config and all.
func TestHostDataRoundTrip(t *testing.T) {
	cfg, err := config.Parse(`
provider = ["kspaces-provider-cm"]
launch = ["launch", "--type=tab"]

[worktrees]
dir = ".worktrees"
branch_prefix = "pr/me"

[sidebar]
width = 30
popup = "panel"

[git]
timeout = "5s"

[[commands]]
name = "test"
run = ["go", "test", "{package}"]
inputs = [{ name = "package", default = "./..." }]

[[layouts]]
name = "agent"
[[layouts.tabs]]
title = "agent"
panes = [{ run = ["claude"] }, { split = "right", cwd = "{worktree}/docs" }]
`)
	if err != nil {
		t.Fatal(err)
	}
	hd := spaces.HostData{Config: &cfg, Pending: grData.Pending, Git: grStates}
	data, err := json.Marshal(hd)
	if err != nil {
		t.Fatal(err)
	}
	var got spaces.HostData
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, hd) {
		t.Errorf("got\n%#v\nwant\n%#v", *got.Config, cfg)
	}
}

// A client has the server's host create and remove worktrees and its spaces, and change its spaces'
// groups, and hears why it could not.
func TestClientWorktrees(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{data: grData}
		ln := newPipes()
		defer ln.Close()
		go New(h, "v1", "white").Serve(t.Context(), ln)
		c := NewClient(ln.dial, "v1")
		wt, err := c.NewWorktree("/src/gr", "dev", "main")
		if want := (spaces.Worktree{Path: "/src/gr/.worktrees/dev", Branch: "dev", Session: "gr@dev"}); err != nil || wt != want {
			t.Errorf("NewWorktree = %+v, %v; want %+v", wt, err, want)
		}
		if _, err := c.NewWorktree("/src/gr", "taken", ""); err == nil || err.Error() != "a branch named 'taken' already exists" {
			t.Errorf("NewWorktree of a taken branch = %v", err)
		}
		if err := c.RemoveWorktree("/src/gr/.worktrees/dev", spaces.RemoveOptions{Force: true, DeleteBranch: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.NewSpace(spaces.KeptSpace{Name: "scratch", Dir: "/tmp/x"}); err != nil {
			t.Fatal(err)
		}
		if err := c.RemoveSpace("scratch"); err != nil {
			t.Fatal(err)
		}
		if err := c.EditSpaces(spaces.SpaceEdit{Op: spaces.EditPlace, Key: "notes", Group: "work"}); err != nil {
			t.Fatal(err)
		}
		if dirs, err := c.CompleteDir("~/"); err != nil || !reflect.DeepEqual(dirs, []string{"~/src/"}) {
			t.Errorf("CompleteDir = %q, %v", dirs, err)
		}
		want := []string{"new /src/gr dev main", "new /src/gr taken ", "remove /src/gr/.worktrees/dev {Force:true DeleteBranch:true ForceBranch:false}",
			"new-space scratch /tmp/x", "remove-space scratch", "edit-spaces place notes work"}
		if !reflect.DeepEqual(h.asked, want) {
			t.Errorf("asked %q, want %q", h.asked, want)
		}
	})
}

// A client lists a space's branches, PRs and issues on the server's host, looks one up there, and has the
// host create the worktree of a PR or an issue.
func TestClientNewWorktreeForms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{data: grData}
		ln := newPipes()
		defer ln.Close()
		go New(h, "v1", "white").Serve(t.Context(), ln)
		c := NewClient(ln.dial, "v1")
		defer c.Close()
		type result struct {
			Branches []string
			PRs      []gh.PRView
			Issues   []gh.IssueView
			Listed   spaces.PR
			Typed    spaces.PR
			Missing  string
			Issue    gh.IssueView
			PRWT     spaces.Worktree
			IssueWT  spaces.Worktree
		}
		var got result
		var err error
		must := func(e error) {
			if e != nil {
				t.Fatal(e)
			}
		}
		got.Branches, err = c.Branches("/src/gr")
		must(err)
		got.PRs, err = c.OpenPRs("/src/gr")
		must(err)
		got.Issues, err = c.OpenIssues("/src/gr")
		must(err)
		got.Listed, err = c.LookUpPR("/src/gr", spaces.Ref{Arg: "7", Number: 7}, &got.PRs[0])
		must(err)
		got.Typed, err = c.LookUpPR("/src/gr", spaces.Ref{Arg: "8", Number: 8}, nil)
		must(err)
		_, err = c.LookUpPR("/src/gr", spaces.Ref{Arg: "9", Number: 9}, nil)
		got.Missing = err.Error()
		got.Issue, err = c.LookUpIssue("/src/gr", spaces.Ref{Arg: "3", Number: 3})
		must(err)
		got.PRWT, err = c.NewPRWorktree("/src/gr", got.Typed)
		must(err)
		got.IssueWT, err = c.NewIssueWorktree("/src/gr", 3, "me/3-crash", "dev")
		must(err)
		want := result{
			Branches: []string{"main", "dev"},
			PRs:      []gh.PRView{{Number: 7, Title: "Fix", Author: "me", HeadRef: "fix", URL: "https://github.com/o/gr/pull/7"}},
			Issues:   []gh.IssueView{{Number: 3, Title: "Crash", Author: "you", URL: "https://github.com/o/gr/issues/3"}},
			Listed:   spaces.PR{Number: 7, Title: "Fix", HeadRef: "fix", Remote: "origin", Branch: "fix"},
			Typed:    spaces.PR{Number: 8, Title: "Feat", HeadRef: "feat", Owner: "fork", Cross: true, Remote: "origin", Branch: "feat"},
			Missing:  "no PR 9",
			Issue:    gh.IssueView{Number: 3, Title: "Issue 3"},
			PRWT:     spaces.Worktree{Path: "/src/gr/.worktrees/feat", Branch: "feat", Session: "gr@feat"},
			IssueWT:  spaces.Worktree{Path: "/src/gr/.worktrees/me/3-crash", Branch: "me/3-crash", Session: "gr@me/3-crash"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got\n%+v\nwant\n%+v", got, want)
		}
		cleanups, err := c.Cleanups("/src/gr", []string{"gr", "gr@dev"})
		must(err)
		wantCleanups := []spaces.Cleanup{
			{Space: "gr", Worktree: spaces.Worktree{Path: "/src/gr/.worktrees/dev", Branch: "dev", Session: "gr@dev"}, Reasons: []string{"upstream gone"}, Changes: 2,
				Branch: spaces.Branch{Name: "dev", Merge: git.Merge{Unmerged: 1, Into: "main"}, PR: 4}},
			{Space: "gr", Worktree: spaces.Worktree{Path: "/src/gr", Branch: "main", Session: "gr"}, Refused: errors.New("gr,gr@dev")},
		}
		if !reflect.DeepEqual(cleanups, wantCleanups) {
			t.Errorf("cleanups\n%+v\nwant\n%+v", cleanups, wantCleanups)
		}
		file, err := c.SpaceFile("/src/gr")
		must(err)
		if want := (spaces.SpaceFile{Path: "/src/gr/.kspaces.toml", Exists: true, Data: []byte("layout = \"x\"\n")}); !reflect.DeepEqual(file, want) {
			t.Errorf("SpaceFile = %+v, want %+v", file, want)
		}
		must(c.Trust("/src/gr", file.Data, false))
		must(c.Trust("/src/gr", nil, true))
		closing, err := c.Closing("gr@dev")
		must(err)
		wantClosing := spaces.Closing{Caps: spaces.Capabilities{spaces.CapList: true, spaces.CapKill: true}, Fates: []spaces.Fate{spaces.FateEnd},
			Sessions: map[string][]spaces.ProviderSession{"gr@dev": {{ID: "@1", Name: "claude", Space: "gr", State: "running"}}}}
		if !reflect.DeepEqual(closing, wantClosing) {
			t.Errorf("Closing = %+v, want %+v", closing, wantClosing)
		}
		must(c.EndSessions("gr@dev", spaces.FateShelve))
		must(c.OpenSession("gr@dev", "/src/gr/.worktrees/dev", spaces.OpenOptions{NoLayout: true}))
		names, err := c.RexNames()
		must(err)
		if want := map[string]string{"session:1": "gr@dev"}; !reflect.DeepEqual(names, want) {
			t.Errorf("RexNames = %v, want %v", names, want)
		}
		must(c.SaveSpaceLayout("/src/gr", config.Layout{Name: "review", Tabs: []config.LayoutTab{{Panes: []config.Pane{{Command: "claude"}}}}}, true, false))
		wantAsked := []string{"new-pr /src/gr {Number:8 Title:Feat HeadRef:feat Owner:fork Cross:true Remote:origin Branch:feat Exists:false}",
			"new-issue /src/gr 3 me/3-crash dev", `trust /src/gr "layout = \"x\"\n" false`, `trust /src/gr "" true`, "end gr@dev shelve", "open gr@dev /src/gr/.worktrees/dev true", "save-layout /src/gr review 1 true false"}
		if !reflect.DeepEqual(h.asked, wantAsked) {
			t.Errorf("asked %q, want %q", h.asked, wantAsked)
		}
	})
}

// A client saves a copy's layout on the server's host at the revision it last had, and loads those saved
// since; a save behind another is a conflict.
func TestClientLayouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &fakeHost{data: grData, store: spaces.NewLocalHost("", "")}
		ln := newPipes()
		defer ln.Close()
		go New(h, "v1", "white").Serve(t.Context(), ln)
		a, b := NewClient(ln.dial, "v1"), NewClient(ln.dial, "v1")
		l := spaces.SharedLayout{Version: 1, Sessions: []string{"@a"}, Tabs: []spaces.SharedTab{{Panes: []spaces.SharedPane{{Session: 0}}}}}
		rev, err := a.SaveLayout("gr@dev", 0, l)
		if err != nil || rev != 1 {
			t.Fatalf("SaveLayout = %d, %v", rev, err)
		}
		if _, err := b.SaveLayout("gr@dev", 0, l); !errors.Is(err, spaces.ErrLayoutConflict) {
			t.Errorf("a save behind = %v, want %v", err, spaces.ErrLayoutConflict)
		}
		got, err := b.LoadLayouts([]spaces.CopyLayout{{Key: "gr@dev"}, {Key: "gr", Revision: 0}, {Key: "gr@old", Revision: 3}})
		want := []spaces.CopyLayout{{Key: "gr@dev", Revision: 1, Layout: &l}, {Key: "gr@old"}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("LoadLayouts = %+v, %v; want %+v", got, err, want)
		}
	})
}

// A client that writes its requests and stops, as a pipe through the proxy does, is answered before the
// server hangs up.
func TestServerAnswersBeforeHangup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.sock")
	ln, unlock, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	go New(&fakeHost{data: grData}, "v1", "white").Serve(t.Context(), ln)
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte(`{"id":1,"method":"hello","params":{"protocol":1,"version":"x"}}` + "\n")); err != nil {
		t.Fatal(err)
	}
	conn.(*net.UnixConn).CloseWrite()
	var got message
	if err := json.NewDecoder(conn).Decode(&got); err != nil {
		t.Fatalf("no answer: %v", err)
	}
	if want := fmt.Sprintf(`{"protocol":%d,"version":"v1","host":"white"}`, Protocol); got.ID != 1 || string(got.Result) != want {
		t.Errorf("answer %+v, want id 1 and %s", got, want)
	}
}

// A connection that goes after an edit was sent is not asked the edit again, as the server may have done
// it; a load is asked again on a new one.
func TestClientRetriesReadsAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ln := newPipes()
		defer ln.Close()
		asked := map[string]int{}
		var mu sync.Mutex
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				go func() {
					defer conn.Close()
					dec, enc := json.NewDecoder(conn), json.NewEncoder(conn)
					for {
						var msg message
						if err := dec.Decode(&msg); err != nil {
							return
						}
						mu.Lock()
						asked[msg.Method]++
						n := asked[msg.Method]
						mu.Unlock()
						switch {
						case msg.Method == methodHello:
							res, _ := json.Marshal(Hello{Protocol: Protocol, Version: "v1"})
							enc.Encode(message{ID: msg.ID, Result: res})
						case n == 1:
							// Gone before answering the first of each.
							return
						default:
							res, _ := json.Marshal(spaces.HostData{})
							enc.Encode(message{ID: msg.ID, Result: res})
						}
					}
				}()
			}
		}()
		c := NewClient(ln.dial, "v1")
		_, loadErr := c.Load(true)
		editErr := c.EditSpaces(spaces.SpaceEdit{Op: spaces.EditNewGroup, Group: "work"})
		mu.Lock()
		defer mu.Unlock()
		if loadErr != nil || editErr == nil || asked[methodLoad] != 2 || asked[methodEditSpaces] != 1 {
			t.Errorf("load %v, edit %v, asked %v: want the load asked again, the edit once", loadErr, editErr, asked)
		}
	})
}

// helloServer answers hello on each connection ln accepts, and every other request with grData, but on
// the connections quiet says, counted from 1, where it answers nothing else.
func helloServer(ln *pipes, quiet func(conn int) bool) {
	for n := 1; ; n++ {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		silent := quiet(n)
		go func() {
			defer conn.Close()
			dec, enc := json.NewDecoder(conn), json.NewEncoder(conn)
			for {
				var msg message
				if err := dec.Decode(&msg); err != nil {
					return
				}
				switch {
				case msg.Method == methodHello:
					res, _ := json.Marshal(Hello{Protocol: Protocol, Version: "v1"})
					enc.Encode(message{ID: msg.ID, Result: res})
				case !silent:
					res, _ := json.Marshal(grData)
					enc.Encode(message{ID: msg.ID, Result: res})
				}
			}
		}()
	}
}

// countDials is dial, and how many times it was called.
func countDials(dial func() (io.ReadWriteCloser, error)) (func() (io.ReadWriteCloser, error), func() int) {
	var mu sync.Mutex
	n := 0
	return func() (io.ReadWriteCloser, error) {
			mu.Lock()
			n++
			mu.Unlock()
			return dial()
		}, func() int {
			mu.Lock()
			defer mu.Unlock()
			return n
		}
}

// A call the server never answers, as over an ssh link that died, gives the connection up, so the next
// call connects again rather than wait on it too.
func TestClientDropsSilentServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ln := newPipes()
		defer ln.Close()
		go helloServer(ln, func(conn int) bool { return conn == 1 })
		dial, dials := countDials(ln.dial)
		c := NewClient(dial, "v1")
		defer c.Close()
		start := time.Now()
		_, firstErr := c.Load(true)
		took := time.Since(start)
		second, secondErr := c.Load(true)
		want := fmt.Sprintf("the kspaces server did not answer load in %s", callTimeout)
		if firstErr == nil || firstErr.Error() != want || took != callTimeout {
			t.Errorf("first Load = %v after %s, want %q after %s", firstErr, took, want, callTimeout)
		}
		if secondErr != nil || !reflect.DeepEqual(second, grData) || time.Since(start) != callTimeout || dials() != 2 {
			t.Errorf("second Load = %+v, %v after %s on %d connections, want it at once on a second", second, secondErr, time.Since(start), dials())
		}
	})
}

// A client closed connects no more: a load waiting on its connection, which a retry would ask again, and
// one waiting for a connection being made, which is hung up once made, fail, and nothing dials again.
func TestClientClosedConnectsNoMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ln := newPipes()
		defer ln.Close()
		go helloServer(ln, func(int) bool { return true })
		dial, dials := countDials(ln.dial)
		c := NewClient(dial, "v1")
		if _, err := c.Hello(); err != nil {
			t.Fatal(err)
		}
		loaded := make(chan error)
		go func() {
			_, err := c.Load(true)
			loaded <- err
		}()
		synctest.Wait()
		c.Close()
		if err := <-loaded; !errors.Is(err, errClosed) || dials() != 1 {
			t.Errorf("Load waiting on its connection = %v, dialed %d times, want %v after 1", err, dials(), errClosed)
		}

		// Closed while it dials: as Close says so before waiting for the connection being made.
		var closing *Client
		dial, dials = countDials(func() (io.ReadWriteCloser, error) {
			closing.closed.Store(true)
			return ln.dial()
		})
		closing = NewClient(dial, "v1")
		_, err := closing.Load(true)
		closing.mu.Lock()
		conn := closing.conn
		closing.mu.Unlock()
		if !errors.Is(err, errClosed) || dials() != 1 || conn != nil {
			t.Errorf("Load waiting for a connection = %v, dialed %d times, connection %v, want %v after 1 and none kept", err, dials(), conn, errClosed)
		}
	})
}

// One server keeps a state directory at a time: a second at another socket, as started in another
// environment, is refused saying which holds it, and a client that would reach it starts none; once the
// first goes, another may.
func TestOneServerPerState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("KSPACES_ENV", "white")
	dir := t.TempDir()
	first, second := filepath.Join(dir, "a.sock"), filepath.Join(dir, "b.sock")
	ln, unlock, err := Listen(first)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = Listen(second)
	var other *OtherServer
	if !errors.As(err, &other) || other.Holder.Socket != first || other.Holder.Env != "white" || other.Holder.PID != os.Getpid() {
		t.Errorf("a second server: %v", err)
	}
	if _, err := DialLocal(second, "/nonexistent/kspaces"); !errors.As(err, &other) {
		t.Errorf("a client of the second socket: %v, want the first server named", err)
	}
	ln.Close()
	unlock()
	ln, unlock, err = Listen(second)
	if err != nil {
		t.Fatalf("a server once the first went: %v", err)
	}
	ln.Close()
	unlock()
}

// Another host's newer server is this kspaces to update, not kitty to restart, as this machine's would be.
func TestClientNewerRemote(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		exited := 0
		newer := newPipes()
		defer newer.Close()
		go fakeServer(t, newer, Protocol+1, &exited)
		remote := NewClient(newer.dial, "v3")
		defer remote.Close()
		remote.host = "me@white"
		want := fmt.Sprintf("me@white runs a newer kspaces, old, of protocol %d, where this one speaks %d: update this one", Protocol+1, Protocol)
		if _, err := remote.CompleteDir("~/"); err == nil || err.Error() != want {
			t.Errorf("CompleteDir on a newer remote = %v, want %q", err, want)
		}
	})
}

// The methods a call asks again on a new connection change nothing the host keeps.
func TestReads(t *testing.T) {
	want := map[string]bool{methodHello: true, methodLoad: true, methodRefresh: true, methodSubscribe: true, methodLoadLayouts: true,
		methodCompleteDir: true, methodListBranches: true, methodListPRs: true, methodListIssues: true, methodLookUpPR: true,
		methodLookUpIssue: true, methodCleanups: true, methodSpaceFile: true, methodClosing: true}
	if !reflect.DeepEqual(reads, want) {
		t.Errorf("reads %v, want %v", reads, want)
	}
}

// A server loads its host every LoadEvery while a client is subscribed, pushing what changed, and stops
// once none is: the clients no longer ask for loads themselves.
func TestServerLoadsWhileSubscribed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		host := &fakeHost{data: grData}
		ln := newPipes()
		defer ln.Close()
		go New(host, "v1", "laptop").Serve(t.Context(), ln)
		loads := func() int {
			host.mu.Lock()
			defer host.mu.Unlock()
			return host.loads
		}
		time.Sleep(3 * LoadEvery)
		synctest.Wait()
		before := loads()

		c := NewClient(ln.dial, "v1")
		var mu sync.Mutex
		// How many pending worktrees each push has: one, then none once the host has none.
		var pushed []int
		c.Subscribe(func(hd spaces.HostData) {
			mu.Lock()
			defer mu.Unlock()
			pushed = append(pushed, len(hd.Pending))
		})
		synctest.Wait()
		time.Sleep(3*LoadEvery + time.Millisecond)
		synctest.Wait()
		subscribed := loads() - before
		host.set(spaces.HostData{})
		time.Sleep(LoadEvery)
		synctest.Wait()
		c.Close()
		synctest.Wait()
		closed := loads()
		time.Sleep(3 * LoadEvery)
		synctest.Wait()
		mu.Lock()
		got := []any{before, subscribed, loads() - closed, pushed}
		mu.Unlock()
		// The subscription's answer, the first load, which is new to the host, and the change.
		want := []any{0, 3, 0, []int{1, 1, 0}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("loads before, while subscribed, after; pushed: %v, want %v", got, want)
		}
	})
}
