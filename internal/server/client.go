package server

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/spaces"
)

// callTimeout is how long a call waits for its answer, a load running git for every space, before the
// connection is given up.
const callTimeout = time.Minute

// ErrNewer is a server of a newer protocol than the client's, as when kspaces was installed again under a
// sidebar still running the old one.
var ErrNewer = errors.New("the kspaces server is newer than this kspaces: restart kitty")

// Client is a spaces.Host that asks a server. It connects at the first call, and again at the next call
// after losing the server, subscribing again if it had. It is safe to call from several goroutines.
type Client struct {
	// dial connects to the server, starting it if need be.
	dial func() (io.ReadWriteCloser, error)
	// replace has the server of an older protocol replaced, given a connection to it: asks it to exit, and
	// waits until it has. Nil for a server that is not the client's to replace, as another host's.
	replace func(c *Client, cn *clientConn) error
	version string
	// host is what the errors call the server's host when it does not say, empty for none.
	host string
	// closed is set by Close, after which the client connects no more. It is apart from mu, which a
	// connection being made holds, so that connection sees it.
	closed atomic.Bool

	mu   sync.Mutex
	conn *clientConn
	// The subscribers, by id.
	subs   map[int]func(spaces.HostData)
	nextID int
}

// NewClient is a client of the server dial connects to, kspaces at version.
func NewClient(dial func() (io.ReadWriteCloser, error), version string) *Client {
	return &Client{dial: dial, version: version, subs: map[int]func(spaces.HostData){}}
}

// clientConn is one connection to the server, with the calls waiting on it.
type clientConn struct {
	rw    io.ReadWriteCloser
	encMu sync.Mutex
	enc   *json.Encoder
	mu    sync.Mutex
	calls map[int64]chan message
	next  int64
	// err is why the connection ended, once it has, and done closed then.
	err  error
	done chan struct{}
	// hello is what the server said it is.
	hello Hello
}

// Load is the host data, loaded now when fresh.
func (c *Client) Load(fresh bool) (spaces.HostData, error) {
	var hd spaces.HostData
	err := c.call(methodLoad, loadParams{Fresh: fresh}, &hd)
	return hd, err
}

// Refresh has git and gh asked again at the server's next load.
func (c *Client) Refresh() error {
	return c.call(methodRefresh, struct{}{}, nil)
}

// NewWorktree has the server's host create a worktree, see spaces.CreateOnHost.
func (c *Client) NewWorktree(root, branch, base string) (spaces.Worktree, error) {
	var wt spaces.Worktree
	err := c.call(methodNewWorktree, newWorktreeParams{Root: root, Branch: branch, Base: base}, &wt)
	return wt, err
}

// NewPRWorktree has the server's host create a worktree checking out pr, see spaces.CreatePROnHost.
func (c *Client) NewPRWorktree(root string, pr spaces.PR) (spaces.Worktree, error) {
	var wt spaces.Worktree
	err := c.call(methodNewPRWorktree, newPRWorktreeParams{Root: root, PR: pr}, &wt)
	return wt, err
}

// NewIssueWorktree has the server's host create a worktree for issue, see spaces.CreateIssueOnHost.
func (c *Client) NewIssueWorktree(root string, issue int, branch, base string) (spaces.Worktree, error) {
	var wt spaces.Worktree
	err := c.call(methodNewIssueWorktree, newIssueWorktreeParams{Root: root, Issue: issue, Branch: branch, Base: base}, &wt)
	return wt, err
}

// Branches are the local branches of the server's host's space at root.
func (c *Client) Branches(root string) ([]string, error) {
	var got []string
	err := c.call(methodListBranches, rootParams{Root: root}, &got)
	return got, err
}

// OpenPRs are the open PRs of the server's host's space at root, as gh lists them there.
func (c *Client) OpenPRs(root string) ([]gh.PRView, error) {
	var got []gh.PRView
	err := c.call(methodListPRs, rootParams{Root: root}, &got)
	return got, err
}

// OpenIssues are the open issues of the server's host's space at root, as gh lists them there.
func (c *Client) OpenIssues(root string) ([]gh.IssueView, error) {
	var got []gh.IssueView
	err := c.call(methodListIssues, rootParams{Root: root}, &got)
	return got, err
}

// LookUpPR is how the server's host's space at root checks out a PR, see spaces.LookUpPROnHost.
func (c *Client) LookUpPR(root string, ref spaces.Ref, view *gh.PRView) (spaces.PR, error) {
	var got spaces.PR
	err := c.call(methodLookUpPR, lookUpParams{Root: root, Ref: ref, View: view}, &got)
	return got, err
}

// LookUpIssue is the issue ref names, of the server's host's space at root.
func (c *Client) LookUpIssue(root string, ref spaces.Ref) (gh.IssueView, error) {
	var got gh.IssueView
	err := c.call(methodLookUpIssue, lookUpParams{Root: root, Ref: ref}, &got)
	return got, err
}

// Cleanups are the cleanups of the server's host's space at root, or of its sessions, see
// spaces.CleanupsOnHost.
func (c *Client) Cleanups(root string, sessions []string) ([]spaces.Cleanup, error) {
	var got []spaces.Cleanup
	err := c.call(methodCleanups, cleanupsParams{Root: root, Sessions: sessions}, &got)
	return got, err
}

// SpaceFile is the own file of the server's host's space at root.
func (c *Client) SpaceFile(root string) (spaces.SpaceFile, error) {
	var got spaces.SpaceFile
	err := c.call(methodSpaceFile, rootParams{Root: root}, &got)
	return got, err
}

// Trust has the server's host trust data as the file of its space at root, or forget it.
func (c *Client) Trust(root string, data []byte, revoke bool) error {
	return c.call(methodTrust, trustParams{Root: root, Data: data, Revoke: revoke}, nil)
}

// SaveSpaceLayout has the server's host save l to the own file of its space at root.
func (c *Client) SaveSpaceLayout(root string, l config.Layout, replace, exclude bool) error {
	return c.call(methodSaveSpaceLayout, saveSpaceLayoutParams{Root: root, Layout: l, Replace: replace, Exclude: exclude}, nil)
}

// Closing is what closing session, the kitty session of one of the server's host's worktrees, with no
// window here, comes to there, see spaces.ClosingOnHost.
func (c *Client) Closing(session string) (spaces.Closing, error) {
	var got spaces.Closing
	err := c.call(methodClosing, sessionParams{Session: session}, &got)
	return got, err
}

// EndSessions has the server's host do fate to the provider's sessions there that session's are.
func (c *Client) EndSessions(session string, fate spaces.Fate) error {
	return c.call(methodEndSessions, sessionParams{Session: session, Fate: fate}, nil)
}

// OpenSession has the server's host open its session, of its worktree at path, in its Rex, see
// spaces.OpenOnHost.
func (c *Client) OpenSession(session, path string, opts spaces.OpenOptions) error {
	return c.call(methodOpenSession, openSessionParams{Session: session, Path: path, NoLayout: opts.NoLayout}, nil)
}

// RexNames are the kspaces names of the server's host's Rex sessions, by session ID.
func (c *Client) RexNames() (map[string]string, error) {
	var got map[string]string
	err := c.call(methodRexNames, struct{}{}, &got)
	return got, err
}

// RemoveWorktree has the server's host remove a worktree, see spaces.RemoveOnHost.
func (c *Client) RemoveWorktree(path string, opts spaces.RemoveOptions) error {
	return c.call(methodRemoveWorktree, removeWorktreeParams{Path: path, Force: opts.Force, DeleteBranch: opts.DeleteBranch, ForceBranch: opts.ForceBranch}, nil)
}

// LoadLayouts are the layouts of the server's host's copies known names at another revision.
func (c *Client) LoadLayouts(known []spaces.CopyLayout) ([]spaces.CopyLayout, error) {
	var got loadLayoutsParams
	err := c.call(methodLoadLayouts, loadLayoutsParams{Layouts: known}, &got)
	return got.Layouts, err
}

// SaveLayout saves l as the layout of the copy key names on the server's host, if it is still at revision.
// spaces.ErrLayoutConflict when it is not.
func (c *Client) SaveLayout(key string, revision int64, l spaces.SharedLayout) (int64, error) {
	var got saved
	err := c.call(methodSaveLayout, saveLayoutParams{Key: key, Revision: revision, Layout: l}, &got)
	if err != nil && err.Error() == spaces.ErrLayoutConflict.Error() {
		return 0, spaces.ErrLayoutConflict
	}
	return got.Revision, err
}

// NewSpace has the server's host make an ad hoc space, see spaces.KeptSpace.
func (c *Client) NewSpace(a spaces.KeptSpace) (spaces.KeptSpace, error) {
	var made spaces.KeptSpace
	err := c.call(methodNewSpace, spaceParams{Name: a.Name, Dir: a.Dir, Root: a.Root, Group: a.Group}, &made)
	return made, err
}

// CompleteDir are the server's host's directories prefix can be completed to, see spaces.CompleteDir.
func (c *Client) CompleteDir(prefix string) ([]string, error) {
	var dirs []string
	err := c.call(methodCompleteDir, struct {
		Prefix string `json:"prefix"`
	}{prefix}, &dirs)
	return dirs, err
}

// EditSpaces has the server's host change the spaces and groups it keeps, see spaces.SpaceEdit.
func (c *Client) EditSpaces(e spaces.SpaceEdit) error {
	return c.call(methodEditSpaces, e, nil)
}

// RemoveSpace has the server's host remove its ad hoc space name.
func (c *Client) RemoveSpace(name string) error {
	return c.call(methodRemoveSpace, spaceParams{Name: name}, nil)
}

// Exit asks the server to exit.
func (c *Client) Exit() error {
	return c.call(methodExit, struct{}{}, nil)
}

// errClosed is a call on a client closed.
var errClosed = errors.New("hung up on the kspaces server")

// Close hangs up, if connected, and for good: a call after fails, and a connection being made is hung up
// once made, so a call that was waiting on one does not connect again either.
func (c *Client) Close() error {
	c.closed.Store(true)
	c.mu.Lock()
	cn := c.conn
	c.conn = nil
	c.mu.Unlock()
	if cn != nil {
		cn.close(errGone)
	}
	return nil
}

// Hello is what the server said it is, connecting if need be.
func (c *Client) Hello() (Hello, error) {
	cn, err := c.connected()
	if err != nil {
		return Hello{}, err
	}
	return cn.hello, nil
}

// Subscribe calls f with the host data whenever the server pushes it, from the next connection, made now
// in the background, or at once on the one there is.
func (c *Client) Subscribe(f func(spaces.HostData)) (stop func()) {
	c.mu.Lock()
	id := c.nextID
	c.nextID++
	c.subs[id] = f
	first := len(c.subs) == 1
	cn := c.conn
	c.mu.Unlock()
	go func() {
		if cn == nil {
			// Connecting subscribes.
			if _, err := c.connected(); err != nil {
				logs.Error("subscribing to the kspaces server", err)
			}
			return
		}
		if first {
			c.subscribe(cn)
		}
	}()
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.subs, id)
	}
}

// subscribe asks the server on cn for its pushes, and gives the subscribers the host data it answers with.
func (c *Client) subscribe(cn *clientConn) {
	var hd spaces.HostData
	if err := cn.call(methodSubscribe, struct{}{}, &hd); err != nil {
		logs.Error("subscribing to the kspaces server", err)
		return
	}
	c.publish(hd)
}

func (c *Client) publish(hd spaces.HostData) {
	c.mu.Lock()
	subs := make([]func(spaces.HostData), 0, len(c.subs))
	for _, f := range c.subs {
		subs = append(subs, f)
	}
	c.mu.Unlock()
	for _, f := range subs {
		f(hd)
	}
}

// call asks the server for method, once again on a new connection when the one there was is gone: always
// for a method that only reads, as asking twice is asking once, and for one that changes what the server
// keeps only when the request was never sent, as the server may have done it before the connection went.
func (c *Client) call(method string, params, result any) error {
	for try := 0; ; try++ {
		cn, err := c.connected()
		if err != nil {
			return err
		}
		err = cn.call(method, params, result)
		if !errors.Is(err, errGone) || try > 0 || !reads[method] && !errors.Is(err, errUnsent) {
			return c.older(cn, err)
		}
		c.drop(cn)
	}
}

// older is err, but for a server that is not the client's to replace saying it has no such method or edit,
// as one of the same protocol built before it had them: what runs there is to update.
func (c *Client) older(cn *clientConn, err error) error {
	if err == nil || c.replace != nil {
		return err
	}
	what, ok := strings.CutPrefix(err.Error(), "no ")
	if !ok || !strings.HasPrefix(what, `method "`) && !strings.HasPrefix(what, `edit "`) {
		return err
	}
	return spaces.VersionError{Msg: fmt.Sprintf("%s runs an older kspaces, %s, with no %s: update it there", c.hostName(cn), cmp.Or(cn.hello.Version, "of no version"), what)}
}

// hostName is what the errors call the server's host: as it says, else as the client knows it.
func (c *Client) hostName(cn *clientConn) string {
	return cmp.Or(cn.hello.Host, c.host, "the server's host")
}

// reads are the methods that change nothing the server keeps, which a call can ask again.
var reads = map[string]bool{methodHello: true, methodLoad: true, methodRefresh: true, methodSubscribe: true, methodLoadLayouts: true, methodCompleteDir: true,
	methodListBranches: true, methodListPRs: true, methodListIssues: true, methodLookUpPR: true, methodLookUpIssue: true,
	methodCleanups: true, methodSpaceFile: true, methodClosing: true}

// errUnsent is a request the server never had, as on a connection already gone.
var errUnsent = errors.New("the request was not sent")

// drop forgets cn, so the next call connects again.
func (c *Client) drop(cn *clientConn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == cn {
		c.conn = nil
	}
}

// connected is the connection to the server, made now if there is none: said hello on, replacing a server
// of an older protocol, and subscribed on when there are subscribers.
func (c *Client) connected() (*clientConn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed.Load() {
		return nil, errClosed
	}
	if c.conn != nil {
		select {
		case <-c.conn.done:
			c.conn = nil
		default:
			return c.conn, nil
		}
	}
	cn, err := c.connect()
	if err != nil {
		return nil, err
	}
	if cn.hello.Protocol < Protocol && c.replace != nil {
		if err := c.replace(c, cn); err != nil {
			return nil, fmt.Errorf("replacing the kspaces server of protocol %d: %w", cn.hello.Protocol, err)
		}
		if cn, err = c.connect(); err != nil {
			return nil, err
		}
	}
	switch {
	case cn.hello.Protocol > Protocol && c.replace == nil:
		cn.close(ErrNewer)
		// Another host's: it is this kspaces that is to update, not kitty to restart.
		return nil, spaces.VersionError{Msg: fmt.Sprintf("%s runs a newer kspaces, %s, of protocol %d, where this one speaks %d: update this one", c.hostName(cn), cmp.Or(cn.hello.Version, "of no version"), cn.hello.Protocol, Protocol)}
	case cn.hello.Protocol > Protocol:
		cn.close(ErrNewer)
		return nil, ErrNewer
	case cn.hello.Protocol < Protocol:
		cn.close(errGone)
		// Another host's, which is not this client's to replace: what runs there is to update.
		return nil, spaces.VersionError{Msg: fmt.Sprintf("%s runs an older kspaces, %s, of protocol %d, where this one speaks %d: update it there",
			c.hostName(cn), cmp.Or(cn.hello.Version, "of no version"), cn.hello.Protocol, Protocol)}
	}
	if c.closed.Load() {
		cn.close(errClosed)
		return nil, errClosed
	}
	c.conn = cn
	if len(c.subs) > 0 {
		go c.subscribe(cn)
	}
	return cn, nil
}

// connect dials the server and says hello. c.mu is held.
func (c *Client) connect() (*clientConn, error) {
	rw, err := c.dial()
	if err != nil {
		return nil, err
	}
	cn := &clientConn{rw: rw, enc: json.NewEncoder(rw), calls: map[int64]chan message{}, done: make(chan struct{})}
	go cn.read(c)
	if err := cn.call(methodHello, Hello{Protocol: Protocol, Version: c.version}, &cn.hello); err != nil {
		cn.close(err)
		return nil, err
	}
	return cn, nil
}

// errGone is a connection that ended.
var errGone = errors.New("the kspaces server hung up")

// read takes the server's messages off cn until it ends: the answers to the calls waiting, and the pushes,
// for c's subscribers.
func (cn *clientConn) read(c *Client) {
	dec := json.NewDecoder(cn.rw)
	for {
		var msg message
		if err := dec.Decode(&msg); err != nil {
			cn.close(fmt.Errorf("%w: %w", errGone, err))
			return
		}
		if msg.ID == 0 {
			if msg.Method == methodUpdate {
				var hd spaces.HostData
				if err := json.Unmarshal(msg.Params, &hd); err == nil {
					c.publish(hd)
				}
			}
			continue
		}
		cn.mu.Lock()
		ch := cn.calls[msg.ID]
		delete(cn.calls, msg.ID)
		cn.mu.Unlock()
		if ch != nil {
			ch <- msg
		}
	}
}

// close ends cn with err, failing the calls waiting on it.
func (cn *clientConn) close(err error) {
	cn.mu.Lock()
	defer cn.mu.Unlock()
	if cn.err != nil {
		return
	}
	cn.err = err
	close(cn.done)
	cn.rw.Close()
}

// call sends method and waits for its answer, decoding it into result unless that is nil.
func (cn *clientConn) call(method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ch := make(chan message, 1)
	cn.mu.Lock()
	if cn.err != nil {
		cn.mu.Unlock()
		return fmt.Errorf("%w: %w", errUnsent, cn.err)
	}
	cn.next++
	id := cn.next
	cn.calls[id] = ch
	cn.mu.Unlock()
	cn.encMu.Lock()
	err = cn.enc.Encode(message{ID: id, Method: method, Params: raw})
	cn.encMu.Unlock()
	if err != nil {
		cn.close(fmt.Errorf("%w: %w", errGone, err))
		return cn.err
	}
	timer := time.NewTimer(callTimeout)
	defer timer.Stop()
	answer := func(msg message) error {
		if msg.Error != "" {
			return errors.New(msg.Error)
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(msg.Result, result)
	}
	select {
	case msg := <-ch:
		return answer(msg)
	case <-cn.done:
		// The answer came before the server hung up, as it does after answering exit.
		select {
		case msg := <-ch:
			return answer(msg)
		default:
			return cn.err
		}
	case <-timer.C:
		// As over an ssh link that died without a word: the next call connects again rather than wait on it
		// too.
		err := fmt.Errorf("the kspaces server did not answer %s in %s", method, callTimeout)
		cn.close(fmt.Errorf("%w: %w", errGone, err))
		return err
	}
}
