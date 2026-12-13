// Package rexkitty has kspaces run on the Rex terminal: it is Rex as a term.Terminal, its sessions, tabs
// and blocks listed as kitty lists its windows, so the rest of kspaces works as it does in kitty. See
// docs/rex/port.md for how kitty's windows, tabs and sessions map onto Rex's.
package rexkitty

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chancez/kspaces/internal/mirror"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/term"
)

// timeout bounds one remote control command, as kitten's does.
const timeout = 15 * time.Second

// Terminal is the Rex server, as kspaces drives it, see term.Terminal.
type Terminal struct {
	c rex.Client
	// self is the block kspaces runs in, REX_BLOCK, "" for none.
	self string
	// shown is the block whose session is the focused OS window when self is "", see FocusEnv.
	shown string
	// last is the latest listing, which ids in later commands are looked up in, and listed again when one
	// is not in it, or a command changed where blocks are.
	last *listing
	// acted says it focused a pane, launched one, opened a popup or switched sessions, see Acted.
	acted *acted
	// showing is the session the app shows, as this process last knew it, see showing, and showingTab the
	// tab of it this process last showed, "" for one it did not say.
	showing    string
	showingTab string
}

// New is the Rex server c as kitty, seen from the block self, "" for none.
func New(c rex.Client, self string) *Terminal { return &Terminal{c: c, self: self, acted: new(acted)} }

// FocusEnv names the block whose session counts as the one the app shows, for a process in no block, as
// kitty's focused OS window: Rex does not say which session the app shows. See Run.
const FocusEnv = "KSPACES_REX_FOCUS"

// FromEnv is the Rex server this process runs under as kitty, seen from its block, REX_BLOCK.
func FromEnv() *Terminal {
	// A sidebar the machine you work from serves for another host's block has that block as its own.
	t := New(rex.Client{}, cmp.Or(os.Getenv("REX_BLOCK"), os.Getenv(mirror.BlockEnv), cmBlockOf()))
	t.shown = os.Getenv(FocusEnv)
	return t
}

// Active reports whether this process should run on Rex: KSPACES_TERMINAL says so, or, when it says
// nothing, the process runs in a Rex terminal and not a kitty one.
//
// A program in a cm session has the environment the session started with, kitty's for one kitty started,
// whichever terminal shows it now: one Rex shows runs on Rex, as from the block attached to it, see
// cmBlockOf. So does one whose kitty is gone, kitty's socket with it, while Rex runs.
func Active() bool {
	switch os.Getenv("KSPACES_TERMINAL") {
	case "rex":
		return true
	case "kitty":
		return false
	}
	if os.Getenv("REX_BLOCK") != "" && os.Getenv("KITTY_WINDOW_ID") == "" {
		return true
	}
	if cmBlockOf() != "" {
		return true
	}
	return os.Getenv("KITTY_WINDOW_ID") != "" && !socketExists(os.Getenv("KITTY_LISTEN_ON")) && socketExists(rexSocket())
}

// cmBlockOf is the Rex block attached to the cm session this process runs in, CM_SESSION, "" when it
// runs in none, or Rex shows it in no block. Asked once.
var cmBlockOf = sync.OnceValue(func() string {
	id := strings.TrimPrefix(os.Getenv("CM_SESSION"), "@")
	if id == "" {
		return ""
	}
	st, err := loadStore()
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	live, err := listCM(ctx)
	if err != nil {
		return ""
	}
	return blockShowing(st, live, id)
})

// blockShowing is the block of st attached to the cm session whose ID is id, among the sessions live has
// by name, "" for none.
func blockShowing(st store, live map[string]cmSession, id string) string {
	var blocks []string
	for b, vars := range st.Vars {
		if s, ok := live[vars[sessionVar]]; ok && s.ID == id {
			blocks = append(blocks, b)
		}
	}
	// The same each time, should more than one show it.
	slices.Sort(blocks)
	if len(blocks) == 0 {
		return ""
	}
	return blocks[0]
}

// socketExists says whether addr, a unix:PATH address or a unix:// URL, names a socket that is there.
// An address of another kind, or an abstract socket, unix:@NAME, is taken to be there.
func socketExists(addr string) bool {
	path, ok := strings.CutPrefix(addr, "unix:")
	if !ok || strings.HasPrefix(path, "@") {
		return addr != ""
	}
	if u, err := url.Parse(addr); err == nil && u.Scheme == "unix" && u.Path != "" {
		path = u.Path
	}
	fi, err := os.Stat(path)
	return err == nil && fi.Mode()&os.ModeSocket != 0
}

// rexSocket is the address of the Rex server, REX_SERVER, else where the Rex app runs it.
func rexSocket() string {
	if s := os.Getenv("REX_SERVER"); s != "" {
		return s
	}
	home, _ := os.UserHomeDir()
	return "unix:" + filepath.Join(home, "Library", "Application Support", "rex", "server.sock")
}

// on is the client of the Rex server of host, "" for this machine's: the one PublishHosts names, else as
// rex reaches it.
func (t *Terminal) on(host string) rex.Client {
	c := t.c
	c.Server = cmp.Or(hostServers()[host], host)
	return c
}

// serverOf is the host whose Rex server has the session, by its ID, as the last listing says: "" for this
// machine's.
func (t *Terminal) serverOf(session string) string {
	if t.last == nil {
		return ""
	}
	return t.last.servers[session]
}

// Self is the block kspaces runs in.
func (t *Terminal) Self() term.ID { return t.self }

// list is every session in kitty's terms, now.
func (t *Terminal) list(ctx context.Context) (listing, error) {
	snap, err := readSnapshot(ctx, t.c)
	if err != nil {
		return listing{}, err
	}
	return t.listOf(snap)
}

// listLatest is every session in kitty's terms as the daemon published them last, see latestSnapshot:
// what a poll lists.
func (t *Terminal) listLatest(ctx context.Context) (listing, error) {
	snap, err := latestSnapshot(ctx, t.c)
	if err != nil {
		return listing{}, err
	}
	return t.listOf(snap)
}

// listOf is snap in kitty's terms.
func (t *Terminal) listOf(snap snapshot) (listing, error) {
	st, err := loadStore()
	if err != nil {
		return listing{}, err
	}
	focus, err := loadFocus()
	if err != nil {
		return listing{}, err
	}
	// The focus hint stands in for self only as the focused OS window: kspaces still runs in no window.
	l := listingOf(snap, st, focus, cmp.Or(t.self, t.shown))
	t.last = &l
	return l, nil
}

// current is the latest listing, listing again when there is none, or it has none of ids.
func (t *Terminal) current(ctx context.Context, ids ...term.ID) (listing, error) {
	if t.last != nil {
		missing := false
		for _, id := range ids {
			if _, ok := t.last.blocks[id]; !ok {
				missing = true
			}
		}
		if !missing {
			return *t.last, nil
		}
	}
	return t.list(ctx)
}

// focus focuses the block r and shows its session in the app, see show.
func (t *Terminal) focus(ctx context.Context, r ref) error {
	if err := t.on(r.Server).Call(ctx, "session.focus_block", map[string]any{"session_id": r.Session, "block_id": r.Block}, nil); err != nil {
		return err
	}
	// The app's tab too, but for a pane of the tab kspaces runs in, as the sidebar hands focus back to
	// before it switches: that shows nothing.
	window := r.Window
	if t.last != nil && t.last.blocks[t.self].Window == window {
		window = ""
	}
	return t.showWindow(ctx, r.Session, window)
}

// show shows the session in the Rex app, which needs Remote Control on there. With no app to show it in,
// or KSPACES_REX_NOSHOW set, there is nothing to do, and the session the app shows already is not shown
// again: each time the app is told to, it sizes the session's panes for its switch, and a program in
// one, such as Neovim, lays itself out again for every size.
func (t *Terminal) show(ctx context.Context, session string) error {
	return t.showWindow(ctx, session, "")
}

// showWindow is show, with the session's window window as the app's tab, "" for the one the app shows of
// it: the app keeps a tab of its own, which the session's active window does not move. It is shown even
// in the session the app shows.
func (t *Terminal) showWindow(ctx context.Context, session, window string) error {
	// For trying kspaces on Rex without moving the app from what it shows.
	if os.Getenv("KSPACES_REX_NOSHOW") != "" {
		return nil
	}
	if session == t.appSession(ctx) && (window == "" || window == t.showingTab) {
		return nil
	}
	c := t.on(t.serverOf(session))
	client, err := c.AppClient(ctx)
	if err != nil || client == "" {
		return err
	}
	args := map[string]string{"session_id": session}
	if window != "" {
		args["window_id"] = window
	}
	if err := c.Do(ctx, client, "session.select", args); err != nil {
		return err
	}
	t.showing, t.showingTab = session, window
	// Rex says nothing of the app switching, so the block it shows is recorded as focused now.
	if v, err := c.View(ctx, session); err == nil {
		if w := v.Window(v.ActiveWindowID); w != nil {
			return Touch(w.FocusedID)
		}
	}
	return nil
}

// appSession is the session the app shows, as far as this process knows: the one it last showed, else the
// session of the block it runs in, or of the one an action ran for, FocusEnv, which is the app's. ""
// when it cannot say.
func (t *Terminal) appSession(ctx context.Context) string {
	if t.showing != "" {
		return t.showing
	}
	block := cmp.Or(t.shown, t.self)
	if block == "" {
		return ""
	}
	if l, err := t.current(ctx, block); err == nil {
		t.showing = l.blocks[block].Session
	}
	return t.showing
}

// destroySession closes the session name, as l has it, and forgets its name.
func (t *Terminal) destroySession(ctx context.Context, l listing, name string) error {
	id := l.session(name)
	if id == "" {
		return nil
	}
	t.last = nil
	if err := t.on(l.servers[id]).Call(ctx, "session.destroy", map[string]any{"session_id": id}, nil); err != nil {
		return err
	}
	return update(func(s *store) { delete(s.Names, id) })
}

// closeBlock closes the block r.
func (t *Terminal) closeBlock(ctx context.Context, r ref) error {
	t.last = nil
	return t.on(r.Server).Call(ctx, "block.close", map[string]any{"session_id": r.Session, "block_id": r.Block}, nil)
}

// closeTab closes the tab of the block r.
func (t *Terminal) closeTab(ctx context.Context, r ref) error {
	t.last = nil
	return t.on(r.Server).Call(ctx, "session.close_window", map[string]any{"session_id": r.Session, "window_id": r.Window}, nil)
}

// setBlockVars sets or unsets, KEY=VALUE or KEY, the user variables of the blocks refs.
func setBlockVars(refs []ref, vars []string) error {
	return update(func(s *store) {
		for _, r := range refs {
			m := s.Vars[r.Block]
			if m == nil {
				m = map[string]string{}
				s.Vars[r.Block] = m
			}
			for _, kv := range vars {
				if k, v, ok := strings.Cut(kv, "="); ok {
					m[k] = v
				} else {
					delete(m, kv)
				}
			}
		}
	})
}

// sessionNamed is the session named name, created with no windows when there is none.
func (t *Terminal) sessionNamed(ctx context.Context, name string) (string, error) {
	l, err := t.current(ctx)
	if err != nil {
		return "", err
	}
	if id := l.session(name); id != "" {
		return id, nil
	}
	var res struct {
		SessionID string `json:"session_id"`
	}
	if err := t.c.Call(ctx, "session.create", map[string]any{"label": name}, &res); err != nil {
		return "", err
	}
	if err := update(func(s *store) { s.Names[res.SessionID] = name }); err != nil {
		return "", err
	}
	l.names[res.SessionID] = name
	return res.SessionID, nil
}

// moveTabs moves the tabs of the blocks refs to the session name, made when there is none.
func (t *Terminal) moveTabs(ctx context.Context, refs []ref, name string) error {
	to, err := t.sessionNamed(ctx, name)
	if err != nil {
		return err
	}
	t.last = nil
	seen := map[string]bool{}
	for _, r := range refs {
		if seen[r.Window] || r.Session == to {
			continue
		}
		seen[r.Window] = true
		in := map[string]any{"session_id": r.Session, "window_id": r.Window, "to_session_id": to}
		if err := t.c.Call(ctx, "session.transfer_window", in, nil); err != nil {
			return err
		}
	}
	return nil
}

// detachBlock moves the block r to a tab of its own, the keyboard going along unless keep.
func (t *Terminal) detachBlock(ctx context.Context, r ref, keep bool) error {
	t.last = nil
	{
		var res struct {
			BlockIDs []string `json:"block_ids"`
		}
		in := map[string]any{"session_id": r.Session, "focus": !keep, "layout": map[string]any{"block": map[string]any{"flavor": shellFlavor, "options": map[string]any{"command": []string{"sleep", "30"}}}}}
		if err := t.on(r.Server).Call(ctx, "session.new_window", in, &res); err != nil {
			return err
		}
		if len(res.BlockIDs) == 0 {
			return errors.New("rex: made no placeholder")
		}
		mv := map[string]any{"session_id": r.Session, "block_id": r.Block, "anchor_block_id": res.BlockIDs[0]}
		if err := t.on(r.Server).Call(ctx, "session.move_block", mv, nil); err != nil {
			return err
		}
		return t.on(r.Server).Call(ctx, "block.close", map[string]any{"session_id": r.Session, "block_id": res.BlockIDs[0]}, nil)
	}
}

// screenText is the screen of the block r, its colors as escape sequences with ansi.
func (t *Terminal) screenText(ctx context.Context, r ref, ansi bool) (string, error) {
	format := "text"
	if ansi {
		format = "vt"
	}
	var size struct {
		Rows int `json:"rows"`
	}
	_ = t.on(r.Server).Call(ctx, "block.method", map[string]any{"session_id": r.Session, "block_id": r.Block, "method": "size"}, &size)
	var out struct {
		Text string `json:"content"`
	}
	in := map[string]any{"session_id": r.Session, "block_id": r.Block, "method": "format", "args": map[string]any{"format": format, "trim": true}}
	if err := t.on(r.Server).Call(ctx, "block.method", in, &out); err != nil {
		return "", err
	}
	text := out.Text
	// kitty's screen extent is the screen's lines, without the scrollback.
	if lines := strings.Split(text, "\n"); size.Rows > 0 && len(lines) > size.Rows {
		text = strings.Join(lines[len(lines)-size.Rows:], "\n")
	}
	return text, nil
}

// writeText types text into the block r.
func (t *Terminal) writeText(ctx context.Context, r ref, text string) error {
	in := map[string]any{"session_id": r.Session, "block_id": r.Block, "method": "write", "args": map[string]any{"data": text}}
	return t.on(r.Server).Call(ctx, "block.method", in, nil)
}

// clearStatuses clears the program status records of the blocks nums in states, or in any, see clearStatus.
func (t *Terminal) clearStatuses(ctx context.Context, nums []term.ID, states []string) error {
	snap, err := readSnapshot(ctx, t.c)
	if err != nil {
		return err
	}
	l, err := t.current(ctx, nums...)
	if err != nil {
		return err
	}
	type cleared struct {
		session, block, server string
		records                map[string]time.Time
	}
	var all []cleared
	for _, n := range nums {
		r, ok := l.blocks[n]
		if !ok {
			continue
		}
		c := cleared{session: r.Session, block: r.Block, server: r.Server, records: map[string]time.Time{}}
		for _, s := range snap {
			if b, ok := s.Blocks[r.Block]; ok && b.Status != nil {
				for _, rec := range b.Status.Records {
					if len(states) == 0 || slices.Contains(states, rec.State) {
						c.records[rec.ID] = rec.UpdatedAt
					}
				}
			}
		}
		all = append(all, c)
	}
	if err := update(func(s *store) {
		for _, c := range all {
			if s.Cleared[c.block] == nil {
				s.Cleared[c.block] = map[string]time.Time{}
			}
			for id, at := range c.records {
				s.Cleared[c.block][id] = at
			}
		}
	}); err != nil {
		return err
	}
	t.last = nil
	if os.Getenv("KSPACES_REX_NOSHOW") != "" {
		return nil
	}
	for _, c := range all {
		client, err := t.on(c.server).AppClient(ctx)
		if err != nil || client == "" {
			continue
		}
		// What Rex marks wanting attention; a Rex that does not mark a block so says no, which changes nothing.
		_ = t.on(c.server).Do(ctx, client, "client.tab.unread", map[string]string{"block_id": c.block, "unread": "false"})
	}
	return nil
}
