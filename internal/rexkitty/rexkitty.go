// Package rexkitty has kspaces run on the Rex terminal: it answers the `kitten @` remote control commands
// kspaces sends kitty, in kitty's terms, from Rex's sessions, so the rest of kspaces works as it does in
// kitty. See docs/rex/port.md for how kitty's windows, tabs and sessions map onto Rex's.
package rexkitty

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chancez/kspaces/internal/rex"
)

// timeout bounds one remote control command, as kitten's does.
const timeout = 15 * time.Second

// Terminal is Rex standing in for kitty, see kitty.Terminal.
type Terminal struct {
	c rex.Client
	// self is the block kspaces runs in, REX_BLOCK, "" for none.
	self string
	// shown is the block whose session is the focused OS window when self is "", see FocusEnv.
	shown string
	// last is the latest listing, which ids in later commands are looked up in, and listed again when one
	// is not in it.
	last *listing
	// acted says it focused a pane, launched one, opened a popup or switched sessions, see Acted.
	acted *acted
}

// New is the Rex server c as kitty, seen from the block self, "" for none.
func New(c rex.Client, self string) *Terminal { return &Terminal{c: c, self: self, acted: new(acted)} }

// FocusEnv names the block whose session counts as the one the app shows, for a process in no block, as
// kitty's focused OS window: Rex does not say which session the app shows. See Run.
const FocusEnv = "KSPACES_REX_FOCUS"

// FromEnv is the Rex server this process runs under as kitty, seen from its block, REX_BLOCK.
func FromEnv() *Terminal {
	t := New(rex.Client{}, os.Getenv("REX_BLOCK"))
	t.shown = os.Getenv(FocusEnv)
	return t
}

// Active reports whether this process should run on Rex: KSPACES_TERMINAL says so, or, when it says
// nothing, the process runs in a Rex terminal and not a kitty one.
func Active() bool {
	switch os.Getenv("KSPACES_TERMINAL") {
	case "rex":
		return true
	case "kitty":
		return false
	}
	return os.Getenv("REX_BLOCK") != "" && os.Getenv("KITTY_WINDOW_ID") == ""
}

// Self is the kitty id of the block kspaces runs in.
func (t *Terminal) Self() int {
	if t.self == "" {
		return 0
	}
	return ID(t.self)
}

// Remote answers the `kitten @` command args, see kitty.Terminal.
func (t *Terminal) Remote(args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, errors.New("rex: no command")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "ls":
		if len(rest) > 0 {
			return nil, fmt.Errorf("rex: ls %s is not supported", strings.Join(rest, " "))
		}
		l, err := t.listLatest(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(l.data)
	case "action":
		return t.action(ctx, rest)
	case "launch":
		return t.launch(ctx, "", rest)
	case "focus-window":
		return nil, t.forEach(ctx, rest, false, func(r ref) error { return t.focus(ctx, r) })
	case "close-window":
		return nil, t.closeWindows(ctx, rest)
	case "close-tab":
		return nil, t.forEach(ctx, rest, true, func(r ref) error { return t.closeTab(ctx, r) })
	case "set-user-vars":
		return nil, t.setVars(ctx, rest)
	case "set-session":
		return nil, t.setSession(ctx, rest)
	case "detach-window":
		return nil, t.detach(ctx, rest)
	case "goto-layout":
		// Rex lays out by splits alone, which is kitty's splits layout.
		return nil, nil
	case "get-text":
		return t.getText(ctx, rest)
	case "send-text":
		return nil, t.sendText(ctx, rest)
	}
	return nil, fmt.Errorf("rex: kitten @ %s is not supported", cmd)
}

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
	l := toKitty(snap, st, focus, cmp.Or(t.self, t.shown))
	t.last = &l
	return l, nil
}

// current is the latest listing, listing again when there is none, or it has none of ids.
func (t *Terminal) current(ctx context.Context, ids ...int) (listing, error) {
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

// options splits a remote control command's arguments into its options, by name, each value in order, and
// the words after them. Options in values take the next word unless given as --name=value; bools take
// none. -- ends the options.
func options(args []string, values ...string) (map[string][]string, []string) {
	opts := map[string][]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return opts, args[i+1:]
		}
		if !strings.HasPrefix(a, "--") {
			return opts, args[i:]
		}
		name, value, eq := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		switch {
		case eq:
		case contains(values, name) && i+1 < len(args):
			i++
			value = args[i]
		default:
			value = "true"
		}
		opts[name] = append(opts[name], value)
	}
	return opts, nil
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

func last(opts map[string][]string, name string) string {
	if v := opts[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

// matchIDs are the ids an id:N match names, for looking them up, none for another kind of match.
func matchIDs(expr string) []int {
	expr, _, _ = strings.Cut(expr, " and ")
	if v, ok := strings.CutPrefix(expr, "id:"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return []int{n}
		}
	}
	if v, ok := strings.CutPrefix(expr, "window_id:"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return []int{n}
		}
	}
	return nil
}

// matched are the blocks args' --match finds, or --match-tab's when tab, and the words after the options.
func (t *Terminal) matched(ctx context.Context, args []string, tab bool) ([]ref, []string, error) {
	opts, rest := options(args, "match", "match-tab", "target-tab", "extent")
	key := "match"
	if tab && len(opts["match-tab"]) > 0 {
		key = "match-tab"
	}
	expr := last(opts, key)
	if expr == "" {
		return nil, rest, fmt.Errorf("rex: no --%s", key)
	}
	l, err := t.current(ctx, matchIDs(expr)...)
	if err != nil {
		return nil, nil, err
	}
	if key == "match-tab" {
		if ids := matchIDs(expr); len(ids) == 1 {
			if r, ok := l.tabs[ids[0]]; ok {
				return []ref{r}, rest, nil
			}
		}
	}
	refs, err := l.match(expr)
	return refs, rest, err
}

// forEach does f to each block args match, or each window holding one when tabs, once.
func (t *Terminal) forEach(ctx context.Context, args []string, tabs bool, f func(ref) error) error {
	refs, _, err := t.matched(ctx, args, tabs)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var errs []error
	for _, r := range refs {
		key := r.Block
		if tabs {
			key = r.Window
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		errs = append(errs, f(r))
	}
	return errors.Join(errs...)
}

// focus focuses the block r and shows its session in the app.
func (t *Terminal) focus(ctx context.Context, r ref) error {
	if err := t.c.Call(ctx, "session.focus_block", map[string]any{"session_id": r.Session, "block_id": r.Block}, nil); err != nil {
		return err
	}
	return t.show(ctx, r.Session)
}

// show shows the session in the Rex app, which needs Remote Control on there. With no app to show it in,
// or KSPACES_REX_NOSHOW set, there is nothing to do.
func (t *Terminal) show(ctx context.Context, session string) error {
	// For trying kspaces on Rex without moving the app from what it shows.
	if os.Getenv("KSPACES_REX_NOSHOW") != "" {
		return nil
	}
	client, err := t.c.AppClient(ctx)
	if err != nil || client == "" {
		return err
	}
	if err := t.c.Do(ctx, client, "session.select", map[string]string{"session_id": session}); err != nil {
		return err
	}
	// Rex says nothing of the app switching, so the block it shows is recorded as focused now.
	if v, err := t.c.View(ctx, session); err == nil {
		if w := v.Window(v.ActiveWindowID); w != nil {
			return Touch(w.FocusedID)
		}
	}
	return nil
}

// closeWindows closes the blocks args match: a whole session's as the session, so it goes from Rex too.
func (t *Terminal) closeWindows(ctx context.Context, args []string) error {
	opts, _ := options(args, "match")
	if name, ok := strings.CutPrefix(last(opts, "match"), "session:"); ok {
		l, err := t.list(ctx)
		if err != nil {
			return err
		}
		return t.destroySession(ctx, l, unquoteMeta(strings.TrimSuffix(strings.TrimPrefix(name, "^"), "$")))
	}
	return t.forEach(ctx, args, false, func(r ref) error { return t.closeBlock(ctx, r) })
}

// destroySession closes the session name, as l has it, and forgets its name.
func (t *Terminal) destroySession(ctx context.Context, l listing, name string) error {
	id := l.session(name)
	if id == "" {
		return nil
	}
	if err := t.c.Call(ctx, "session.destroy", map[string]any{"session_id": id}, nil); err != nil {
		return err
	}
	return update(func(s *store) { delete(s.Names, id) })
}

// closeBlock closes the block r.
func (t *Terminal) closeBlock(ctx context.Context, r ref) error {
	return t.c.Call(ctx, "block.close", map[string]any{"session_id": r.Session, "block_id": r.Block}, nil)
}

// closeTab closes the tab of the block r.
func (t *Terminal) closeTab(ctx context.Context, r ref) error {
	return t.c.Call(ctx, "session.close_window", map[string]any{"session_id": r.Session, "window_id": r.Window}, nil)
}

// setVars sets or unsets, KEY=VALUE or KEY, the user variables of the blocks args match.
func (t *Terminal) setVars(ctx context.Context, args []string) error {
	refs, vars, err := t.matched(ctx, args, false)
	if err != nil {
		return err
	}
	return setBlockVars(refs, vars)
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

// setSession moves the tabs of the blocks args match to the session the last word names. A block in a tab
// of several moves its whole tab: Rex moves windows between sessions, not blocks.
func (t *Terminal) setSession(ctx context.Context, args []string) error {
	refs, rest, err := t.matched(ctx, args, true)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return errors.New("rex: set-session takes one session name")
	}
	return t.moveTabs(ctx, refs, rest[0])
}

// moveTabs moves the tabs of the blocks refs to the session name, made when there is none.
func (t *Terminal) moveTabs(ctx context.Context, refs []ref, name string) error {
	to, err := t.sessionNamed(ctx, name)
	if err != nil {
		return err
	}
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

// detach moves the block args match to a tab of its own: a new tab with a placeholder, the block moved
// beside it, and the placeholder closed.
func (t *Terminal) detach(ctx context.Context, args []string) error {
	opts, _ := options(args, "match", "target-tab")
	keep := last(opts, "stay-in-tab") == "true"
	return t.forEach(ctx, args, false, func(r ref) error { return t.detachBlock(ctx, r, keep) })
}

// detachBlock moves the block r to a tab of its own, the keyboard going along unless keep.
func (t *Terminal) detachBlock(ctx context.Context, r ref, keep bool) error {
	{
		var res struct {
			BlockIDs []string `json:"block_ids"`
		}
		in := map[string]any{"session_id": r.Session, "focus": !keep, "layout": map[string]any{"block": map[string]any{"flavor": shellFlavor, "options": map[string]any{"command": []string{"sleep", "30"}}}}}
		if err := t.c.Call(ctx, "session.new_window", in, &res); err != nil {
			return err
		}
		if len(res.BlockIDs) == 0 {
			return errors.New("rex: made no placeholder")
		}
		mv := map[string]any{"session_id": r.Session, "block_id": r.Block, "anchor_block_id": res.BlockIDs[0]}
		if err := t.c.Call(ctx, "session.move_block", mv, nil); err != nil {
			return err
		}
		return t.c.Call(ctx, "block.close", map[string]any{"session_id": r.Session, "block_id": res.BlockIDs[0]}, nil)
	}
}

// getText is the screen of the block args match, its colors as escape sequences with --ansi.
func (t *Terminal) getText(ctx context.Context, args []string) ([]byte, error) {
	opts, _ := options(args, "match", "extent")
	refs, _, err := t.matched(ctx, args, false)
	if err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return nil, errors.New("rex: get-text matched no window")
	}
	text, err := t.screenText(ctx, refs[0], last(opts, "ansi") == "true")
	return []byte(text), err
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
	_ = t.c.Call(ctx, "block.method", map[string]any{"session_id": r.Session, "block_id": r.Block, "method": "size"}, &size)
	var out struct {
		Text string `json:"content"`
	}
	in := map[string]any{"session_id": r.Session, "block_id": r.Block, "method": "format", "args": map[string]any{"format": format, "trim": true}}
	if err := t.c.Call(ctx, "block.method", in, &out); err != nil {
		return "", err
	}
	text := out.Text
	// kitty's screen extent is the screen's lines, without the scrollback.
	if lines := strings.Split(text, "\n"); size.Rows > 0 && len(lines) > size.Rows {
		text = strings.Join(lines[len(lines)-size.Rows:], "\n")
	}
	return text, nil
}

// sendText types text into the block args match, read with bash's $'...' escapes as kitten reads it.
func (t *Terminal) sendText(ctx context.Context, args []string) error {
	refs, rest, err := t.matched(ctx, args, false)
	if err != nil {
		return err
	}
	text := unescapeText(strings.Join(rest, " "))
	var errs []error
	for _, r := range refs {
		errs = append(errs, t.writeText(ctx, r, text))
	}
	return errors.Join(errs...)
}

// writeText types text into the block r.
func (t *Terminal) writeText(ctx context.Context, r ref, text string) error {
	in := map[string]any{"session_id": r.Session, "block_id": r.Block, "method": "write", "args": map[string]any{"data": text}}
	return t.c.Call(ctx, "block.method", in, nil)
}

// unescapeText reads the escapes kitty's send-text does: \\, \r, \n, \t and \e.
func unescapeText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'r':
			b.WriteByte('\r')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'e':
			b.WriteByte(0x1b)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// clearStatus clears the program status records of the blocks args name, in the states --state says, or
// in any, as kitty.conf's kspaces_clear_status does. Only the program in a terminal can clear what it
// reported in Rex, so kspaces keeps which it cleared, and leaves them out until they are reported again;
// and marks each block read in the app, which takes it off Rex's own list of what wants attention.
func (t *Terminal) clearStatus(ctx context.Context, args []string) error {
	opts, ids := options(args, "state")
	var states []string
	if s := last(opts, "state"); s != "" {
		states = strings.Split(s, ",")
	}
	var nums []int
	for _, id := range ids {
		n, err := strconv.Atoi(id)
		if err != nil {
			return fmt.Errorf("rex: kspaces_clear_status %s: %w", id, err)
		}
		nums = append(nums, n)
	}
	return t.clearStatuses(ctx, nums, states)
}

// clearStatuses clears the program status records of the blocks nums in states, or in any, see clearStatus.
func (t *Terminal) clearStatuses(ctx context.Context, nums []int, states []string) error {
	snap, err := readSnapshot(ctx, t.c)
	if err != nil {
		return err
	}
	l, err := t.current(ctx, nums...)
	if err != nil {
		return err
	}
	type cleared struct {
		session, block string
		records        map[string]time.Time
	}
	var all []cleared
	for _, n := range nums {
		r, ok := l.blocks[n]
		if !ok {
			continue
		}
		c := cleared{session: r.Session, block: r.Block, records: map[string]time.Time{}}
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
	client, err := t.c.AppClient(ctx)
	if err != nil || client == "" {
		return nil
	}
	for _, c := range all {
		// What Rex marks wanting attention; a Rex that does not mark a block so says no, which changes nothing.
		_ = t.c.Do(ctx, client, "client.tab.unread", map[string]string{"block_id": c.block, "unread": "false"})
	}
	return nil
}
