package rexkitty

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/owners"
	"github.com/chancez/kspaces/internal/rex"
)

// ErrRunning is that another daemon holds the lock.
var ErrRunning = errors.New("a kspaces rex daemon is already running")

// ErrReplaced is that kspaces was installed again while the daemon ran: it closed the sidebars, which run
// the old kspaces, for the daemon started in its place to dock new ones.
var ErrReplaced = errors.New("kspaces was replaced")

// dockEvents are the session events after which a tab of the session may have no sidebar.
var dockEvents = []string{"active_window_changed", "window_created", "window_closed", "block_closed"}

// Daemon does for Rex what kitty and kspaces' kitty watcher do for kitty: it docks the sidebar on the left
// of every tab of a session, as kitty docks it in each OS window, and records when each block has
// focus, as kitty's last_focused_at.
type Daemon struct {
	Client rex.Client
	// Dock is the sidebar's, nil to dock none.
	Dock *rex.Dock
	// All docks it in every session, not only those kspaces opened, which have a name in the store.
	All bool
	// Exe is the kspaces binary the daemon and its sidebars run, "" to not watch it, see ErrReplaced.
	Exe string
}

// Run runs the daemon until ctx is done. One runs at a time: another returns ErrRunning.
func (d Daemon) Run(ctx context.Context) error {
	unlock, err := lockDaemon()
	if err != nil {
		return err
	}
	defer unlock()
	// What it starts, such as its event stream, ends with it, as it may be replaced by a new kspaces.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	replaced := exeChanged(d.Exe)
	// The block each session last had focused, so only a change is recorded.
	focused := map[string]string{}
	pending := map[string]bool{}
	// closed are the sessions a pane or tab closed in since the last settle, whose tabs may have nothing
	// but the sidebar left.
	closed := map[string]bool{}
	// unfit are the sessions whose sidebar is not its width yet, as the app did not show it when it was
	// docked: it is sized once the app sizes it.
	unfit := map[string]bool{}
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	prune := time.NewTicker(time.Minute)
	defer prune.Stop()
	// What Rex has of each session is checked against kitty's claims every little while: neither terminal
	// hears of the other's.
	share := time.NewTicker(2 * time.Second)
	defer share.Stop()
	var sh sharing
	// restored are the sessions to look for sidebars Rex restored, as it does a block's label, but not
	// what ran in it, see closeRestored: each the daemon finds as it connects.
	restored := map[string]bool{}
	go publishSnapshots(ctx, d.Client)
	for {
		sessions, err := d.Client.Sessions(ctx)
		if err != nil {
			return err
		}
		for _, s := range sessions {
			pending[s.ID], restored[s.ID] = true, true
		}
		settle.Reset(0)
		events, err := d.Client.Events(ctx)
		if err != nil {
			return err
		}
	stream:
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-share.C:
				if replaced != nil && replaced() {
					d.closeSidebars(ctx)
					return ErrReplaced
				}
				if err := d.share(ctx, &sh); err != nil {
					logs.Error("sharing sessions with kitty", err)
				}
			case <-prune.C:
				if err := d.prune(ctx); err != nil {
					logs.Error("pruning the rex store", err)
				}
			case <-settle.C:
				var touched []string
				st, err := loadStore()
				if err != nil {
					logs.Error("reading the rex store", err)
				}
				for id := range pending {
					if restored[id] {
						delete(restored, id)
						if err := d.closeRestored(ctx, id); err != nil {
							logs.Error("closing the sidebars Rex restored in "+id, err)
						}
					}
					_, ours := st.Names[id]
					if closed[id] && d.Dock != nil && (d.All || ours) {
						if gone, err := d.closeLonely(ctx, id); err != nil {
							logs.Error("closing the tabs of nothing but the sidebar in "+id, err)
						} else if gone {
							continue
						}
					}
					if err := d.cmPanes(ctx, id, st); err != nil {
						logs.Error("making new panes of cm tabs cm sessions in "+id, err)
					}
					if d.Dock != nil && !st.Hidden && (d.All || ours) {
						if fitted, err := d.Dock.Place(ctx, d.Client, id); err != nil {
							logs.Error("docking the sidebar in "+id, err)
						} else if !fitted {
							unfit[id] = true
						}
						if unfit[id] {
							if fitted, err := d.Dock.Fit(ctx, d.Client, id); err != nil {
								logs.Error("sizing the sidebar in "+id, err)
							} else if fitted {
								delete(unfit, id)
							}
						}
					}
					if b := d.focusedBlock(ctx, id); b != "" && b != focused[id] {
						// Focus moving to it, not the daemon starting, clears it, see clearFocused.
						if focused[id] != "" {
							if err := d.clearFocused(ctx, id, b); err != nil {
								logs.Error("clearing what "+b+" reported", err)
							}
						}
						focused[id] = b
						touched = append(touched, b)
					}
				}
				clear(pending)
				clear(closed)
				if len(touched) > 0 {
					if err := updateFocus(func(t focusTimes) {
						for _, b := range touched {
							t[b] = now()
						}
					}); err != nil {
						logs.Error("writing focus times", err)
					}
				}
			case ev, ok := <-events:
				if !ok {
					break stream
				}
				id, name := ev.Payload.SessionID, ev.Name()
				switch {
				case name == "session_created":
					var p struct {
						Session struct {
							ID string `json:"session_id"`
						} `json:"session"`
					}
					if rawPayload(ev, &p) == nil && p.Session.ID != "" {
						pending[p.Session.ID] = true
						settle.Reset(150 * time.Millisecond)
					}
				case id != "" && unfit[id] && name == "size_changed":
					// The app showing the sidebar, it can be sized now.
					pending[id] = true
					settle.Reset(150 * time.Millisecond)
				case id != "" && (slices.Contains(dockEvents, name) || name == "session_view_changed"):
					pending[id] = true
					if name == "block_closed" || name == "window_closed" {
						closed[id] = true
					}
					if name == "block_closed" {
						var p struct {
							BlockID string `json:"block_id"`
						}
						if json.Unmarshal(ev.Payload.Event.Payload, &p) == nil && p.BlockID != "" {
							if err := closedCM(p.BlockID, time.Now()); err != nil {
								logs.Error("recording a closed cm pane", err)
							}
						}
					}
					settle.Reset(150 * time.Millisecond)
				}
			}
		}
		// The stream ends when the server restarts; listen again after a moment.
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}

// closedCM records the cm session the block showed as closed on Rex at now, unless kspaces kept the block
// to open again.
func closedCM(block string, now time.Time) error {
	return update(func(st *store) {
		if v := st.Vars[block]; v[sessionVar] != "" && v[kitty.KeepVar] == "" {
			st.Closed[v[sessionVar]] = now
		}
	})
}

// Toggle hides the sidebar in every session, closing each, or shows it again, docking it in the sessions
// the daemon would, as kitty's kspaces_toggle does.
func (d Daemon) Toggle(ctx context.Context) error {
	var hidden bool
	if err := update(func(s *store) { s.Hidden = !s.Hidden; hidden = s.Hidden }); err != nil {
		return err
	}
	snap, err := readSnapshot(ctx, d.Client)
	if err != nil {
		return err
	}
	st, err := loadStore()
	if err != nil {
		return err
	}
	var errs []error
	for _, s := range snap {
		id := s.View.SessionID
		if !hidden {
			if _, ours := st.Names[id]; d.Dock != nil && (d.All || ours) {
				_, err := d.Dock.Place(ctx, d.Client, id)
				errs = append(errs, err)
			}
			continue
		}
		for _, block := range sidebars(s.View) {
			errs = append(errs, d.Client.Call(ctx, "block.close", map[string]any{"session_id": id, "block_id": block}, nil))
		}
	}
	return errors.Join(errs...)
}

// sidebars are the sidebar's blocks of the session, one in each tab.
func sidebars(v rex.View) []string {
	var out []string
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.Label == SidebarLabel {
					out = append(out, b.ID)
				}
			}
		}
	}
	return out
}

// FocusSidebar focuses the sidebar of the tab of block, or when block is the sidebar, the block of its
// tab that had focus last, as kitty's kspaces_focus does.
func FocusSidebar(ctx context.Context, c rex.Client, block string) error {
	snap, err := readSnapshot(ctx, c)
	if err != nil {
		return err
	}
	focus, err := loadFocus()
	if err != nil {
		return err
	}
	for _, s := range snap {
		for _, w := range s.View.Windows {
			var ids []string
			sidebar, has := "", false
			for _, l := range w.Layers {
				for _, b := range l.Blocks {
					if b.ID == block {
						has = true
					}
					if b.Label == SidebarLabel {
						sidebar = b.ID
					} else if l.Kind == "tiled" {
						ids = append(ids, b.ID)
					}
				}
			}
			if !has {
				continue
			}
			target := sidebar
			if block == sidebar {
				target = ""
				for _, id := range ids {
					if target == "" || focus[id] > focus[target] {
						target = id
					}
				}
			}
			if target == "" {
				return nil
			}
			return c.Call(ctx, "session.focus_block", map[string]any{"session_id": s.View.SessionID, "block_id": target}, nil)
		}
	}
	return nil
}

// sharing is what share last did: what it said Rex has, and when it last labeled the cm panes.
type sharing struct {
	held    map[string]owners.Held
	labeled time.Time
}

// share does Rex's part of kitty and Rex sharing the host's sessions, see package owners: it says what Rex
// has of each session, gives kitty back the cm tabs of a session kitty claimed after they were taken, and
// labels each cm pane with its cm session's title, which cm keeps and Rex does not see.
func (d Daemon) share(ctx context.Context, sh *sharing) error {
	snap, err := latestSnapshot(ctx, d.Client)
	if err != nil {
		return err
	}
	st, err := loadStore()
	if err != nil {
		return err
	}
	o, err := owners.Load()
	if err != nil {
		return err
	}
	var live map[string]cmSession
	if time.Since(sh.labeled) > 5*time.Second {
		if live, err = listCM(ctx); err != nil {
			logs.Error("listing cm's sessions", err)
		}
		sh.labeled = time.Now()
	}
	held := map[string]owners.Held{}
	var errs []error
	for _, s := range snap {
		v := s.View
		name := sessionName(st, v)
		h, left := owners.Held{}, 0
		for _, w := range v.Windows {
			tiled := w.Tiled()
			if tiled == nil || !hasPanes(tiled.Blocks) {
				continue
			}
			taken, cm := st.CMTabs[w.ID]
			switch {
			case cm && o.ClaimedBy(name, owners.Kitty) && o.Claims[name].At.After(taken):
				// kitty opened it again: its windows show the cm sessions now.
				errs = append(errs, d.Client.Call(ctx, "session.close_window", map[string]any{"session_id": v.SessionID, "window_id": w.ID}, nil))
				continue
			case cm:
				h.CM = true
			default:
				h.Rex = true
			}
			left++
			for _, b := range tiled.Blocks {
				title := live[st.Vars[b.ID][sessionVar]].Title
				if live == nil || !cm || title == "" || title == b.Label {
					continue
				}
				errs = append(errs, d.Client.Call(ctx, "session.set_block_label", map[string]any{"session_id": v.SessionID, "block_id": b.ID, "label": title}, nil))
			}
		}
		if h.CM || h.Rex {
			held[name] = h
		}
		// A session whose every tab went back to kitty goes too.
		if left == 0 && len(v.Windows) > 0 && o.ClaimedBy(name, owners.Kitty) && st.Names[v.SessionID] != "" && heldCM(sh.held, name) {
			errs = append(errs, d.Client.Call(ctx, "session.destroy", map[string]any{"session_id": v.SessionID}, nil))
		}
	}
	if !maps.Equal(held, sh.held) {
		if err := owners.PublishRex(held); err != nil {
			return err
		}
		sh.held = held
	}
	return errors.Join(errs...)
}

func heldCM(held map[string]owners.Held, name string) bool { return held[name].CM }

// closeRestored closes the session's sidebars that do not run kspaces, so the dock puts one that does in
// their place: Rex restores a block's label when its server starts again, but runs a shell in it. A
// sidebar the daemon just docked runs a shell too, until it runs kspaces, so it asks only as it connects.
func (d Daemon) closeRestored(ctx context.Context, session string) error {
	v, err := d.Client.View(ctx, session)
	if err != nil {
		return err
	}
	var errs []error
	for _, b := range restoredSidebars(v, func(block string) bool { return d.runsKspaces(ctx, session, block) }) {
		errs = append(errs, d.Client.Call(ctx, "block.close", map[string]any{"session_id": session, "block_id": b}, nil))
	}
	return errors.Join(errs...)
}

// restoredSidebars are the blocks of v labeled as the sidebar that do not run kspaces, as runs says.
func restoredSidebars(v rex.View, runs func(block string) bool) []string {
	var out []string
	for _, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.Label == SidebarLabel && !runs(b.ID) {
					out = append(out, b.ID)
				}
			}
		}
	}
	return out
}

// runsKspaces says whether the block's program is kspaces, true when Rex cannot say.
func (d Daemon) runsKspaces(ctx context.Context, session, block string) bool {
	var p struct {
		Child *process `json:"child"`
	}
	in := map[string]any{"session_id": session, "block_id": block, "method": "process"}
	if err := d.Client.Call(ctx, "block.method", in, &p); err != nil || p.Child == nil {
		return true
	}
	// kspaces, or a build of it, such as kspaces-dev.
	return strings.HasPrefix(filepath.Base(p.Child.program()), "kspaces")
}

// closeLonely closes the session's tabs that have nothing but the sidebar left once their last pane
// closed, and the session itself when none of its tabs has more, as kitty ends a session whose last window
// closed. The daemon asks only after a pane or tab closed in the session, so a session it finds with only a
// sidebar, as when it starts, is left alone. It reports whether the session went.
func (d Daemon) closeLonely(ctx context.Context, session string) (bool, error) {
	v, err := d.Client.View(ctx, session)
	if err != nil {
		return false, err
	}
	var lonely []string
	for _, w := range v.Windows {
		alone := true
		for _, l := range w.Layers {
			if hasPanes(l.Blocks) {
				alone = false
			}
		}
		if alone {
			lonely = append(lonely, w.ID)
		}
	}
	switch {
	case len(lonely) == 0:
		return false, nil
	case len(lonely) == len(v.Windows):
		return true, d.Client.Call(ctx, "session.destroy", map[string]any{"session_id": session}, nil)
	}
	var errs []error
	for _, w := range lonely {
		errs = append(errs, d.Client.Call(ctx, "session.close_window", map[string]any{"session_id": session, "window_id": w}, nil))
	}
	return false, errors.Join(errs...)
}

// hasPanes reports whether blocks has any but the sidebar.
func hasPanes(blocks []rex.Block) bool {
	for _, b := range blocks {
		if b.Label != SidebarLabel {
			return true
		}
	}
	return false
}

// cmPanes makes each pane added to a cm tab of the session, which runs a shell as any new pane does, a cm
// session: a pane attached to a new cm session takes its place. One kspaces started is left as it is.
func (d Daemon) cmPanes(ctx context.Context, session string, st store) error {
	v, err := d.Client.View(ctx, session)
	if err != nil {
		return err
	}
	name := sessionName(st, v)
	space, worktree := spaceOf(name)
	var errs []error
	for _, w := range v.Windows {
		tiled := w.Tiled()
		if _, cm := st.CMTabs[w.ID]; !cm || tiled == nil {
			continue
		}
		dir := ""
		for _, b := range tiled.Blocks {
			if c := st.Cwds[b.ID]; c != "" && dir == "" {
				dir = c
			}
		}
		for _, b := range tiled.Blocks {
			if _, known := st.Cmdlines[b.ID]; known || b.Label == SidebarLabel || b.Creator != "com.superlogical.terminal" {
				continue
			}
			errs = append(errs, d.replaceWithCM(ctx, session, b.ID, newCMName(b.ID), space, worktree, dir))
		}
	}
	return errors.Join(errs...)
}

// replaceWithCM puts a pane attached to the new cm session name where the block is.
func (d Daemon) replaceWithCM(ctx context.Context, session, block, name, space, worktree, dir string) error {
	in := map[string]any{"session_id": session, "anchor_id": block, "direction": "horizontal", "side": "after", "focus": true,
		"layout": map[string]any{"block": cmBlock(name, space, worktree, dir, "")}}
	var res struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := d.Client.Call(ctx, "session.new_split", in, &res); err != nil {
		return err
	}
	if len(res.BlockIDs) == 0 {
		return errors.New("rex: made no cm pane")
	}
	id := res.BlockIDs[0]
	if err := update(func(st *store) {
		st.Vars[id] = map[string]string{sessionVar: name}
		st.Cmdlines[id] = []string{"cm", "attach", name}
		if dir != "" {
			st.Cwds[id] = dir
		}
	}); err != nil {
		return err
	}
	return d.Client.Call(ctx, "block.close", map[string]any{"session_id": session, "block_id": block}, nil)
}

// closeSidebars closes the sidebar of every session, as they run the kspaces that was replaced.
func (d Daemon) closeSidebars(ctx context.Context) {
	sessions, err := d.Client.Sessions(ctx)
	if err != nil {
		logs.Error("closing the sidebars of a kspaces replaced", err)
		return
	}
	for _, s := range sessions {
		v, err := d.Client.View(ctx, s.ID)
		if err != nil {
			continue
		}
		for _, block := range sidebars(v) {
			if err := d.Client.Call(ctx, "block.close", map[string]any{"session_id": s.ID, "block_id": block}, nil); err != nil {
				logs.Error("closing the sidebar of "+s.ID, err)
			}
		}
	}
}

// exeChanged is whether the file at path was replaced since it was called, as installing kspaces again
// replaces its binary; nil for "" or a path it cannot read.
func exeChanged(path string) func() bool {
	if path == "" {
		return nil
	}
	before, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return func() bool {
		now, err := os.Stat(path)
		return err == nil && (!os.SameFile(before, now) || !now.ModTime().Equal(before.ModTime()))
	}
}

// clearFocused clears the block's done and error statuses, as kitty does as a window gets focus: what it
// finished or failed at was seen. Only the program can clear what it reported in Rex, so kspaces leaves
// them out, as for a status cleared from the sidebar, see Terminal.clearStatus.
func (d Daemon) clearFocused(ctx context.Context, session, block string) error {
	var res struct {
		Records []statusRecord `json:"records"`
	}
	in := map[string]any{"session_id": session, "block_id": block, "method": "program_status"}
	if err := d.Client.Call(ctx, "block.method", in, &res); err != nil {
		return err
	}
	seen := map[string]time.Time{}
	for _, r := range res.Records {
		if r.State == "done" || r.State == "error" {
			seen[r.ID] = r.UpdatedAt
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return update(func(s *store) {
		if s.Cleared[block] == nil {
			s.Cleared[block] = map[string]time.Time{}
		}
		for id, at := range seen {
			s.Cleared[block][id] = at
		}
	})
}

// focusedBlock is the block focused in the session's active tab, "" when it cannot say.
func (d Daemon) focusedBlock(ctx context.Context, session string) string {
	v, err := d.Client.View(ctx, session)
	if err != nil {
		return ""
	}
	if w := v.Window(v.ActiveWindowID); w != nil {
		return w.FocusedID
	}
	return ""
}

// prune drops what the store and the focus times keep of sessions and blocks that are gone.
func (d Daemon) prune(ctx context.Context) error {
	snap, err := readSnapshot(ctx, d.Client)
	if err != nil {
		return err
	}
	sessions, windows, blocks := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range snap {
		sessions[s.View.SessionID] = true
		for _, w := range s.View.Windows {
			windows[w.ID] = true
			for _, l := range w.Layers {
				for _, b := range l.Blocks {
					blocks[b.ID] = true
				}
			}
		}
	}
	if err := updateFocus(func(t focusTimes) {
		for id := range t {
			if !blocks[id] {
				delete(t, id)
			}
		}
	}); err != nil {
		return err
	}
	return update(func(s *store) {
		for id := range s.Names {
			if !sessions[id] {
				delete(s.Names, id)
			}
		}
		for id := range s.Vars {
			if !blocks[id] {
				delete(s.Vars, id)
			}
		}
		for _, m := range []map[string][]string{s.Cmdlines, s.Envs} {
			for id := range m {
				if !blocks[id] {
					delete(m, id)
				}
			}
		}
		for id := range s.Cwds {
			if !blocks[id] {
				delete(s.Cwds, id)
			}
		}
		for id := range s.Cleared {
			if !blocks[id] {
				delete(s.Cleared, id)
			}
		}
		for id := range s.CMTabs {
			if !windows[id] {
				delete(s.CMTabs, id)
			}
		}
	})
}

// Watch calls changed after Rex's sessions change in a way the sidebar shows, until the returned stop: as
// kitty's watcher tells the sidebar its focus moved. While the daemon publishes snapshots, a change is a
// new one, which is what the sidebar lists; else it is Rex's events.
func Watch(c rex.Client, changed func()) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for ctx.Err() == nil {
			if publishing() {
				watchPublished(ctx, changed)
			} else {
				watchEvents(ctx, c, changed, publishing)
			}
		}
	}()
	return cancel
}

// publishing says whether a daemon that runs publishes snapshots.
func publishing() bool {
	var p published
	return readJSON(snapshotFile, &p) == nil && p.PID > 0 && alive(p.PID)
}

// watchPublished calls changed after each snapshot the daemon publishes, until ctx is done or the daemon
// stops publishing.
func watchPublished(ctx context.Context, changed func()) {
	dir, err := storeDir()
	if err != nil {
		return
	}
	path := filepath.Join(dir, snapshotFile)
	var at time.Time
	if fi, err := os.Stat(path); err == nil {
		at = fi.ModTime()
	}
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	for n := 1; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		}
		if fi, err := os.Stat(path); err == nil && !fi.ModTime().Equal(at) {
			at = fi.ModTime()
			changed()
		}
		if n%20 == 0 && !publishing() {
			return
		}
	}
}

// watchEvents calls changed after Rex's sessions change, but for clients coming and going, until ctx is
// done, or quit, asked every little while, says to.
func watchEvents(ctx context.Context, c rex.Client, changed func(), quit func() bool) {
	check := time.NewTicker(2 * time.Second)
	defer check.Stop()
	for ctx.Err() == nil {
		if events, err := c.Events(ctx); err == nil {
			var settle <-chan time.Time
		stream:
			for {
				select {
				case <-ctx.Done():
					return
				case <-check.C:
					if quit != nil && quit() {
						return
					}
				case <-settle:
					settle = nil
					changed()
				case ev, ok := <-events:
					if !ok {
						break stream
					}
					switch ev.Name() {
					case "client_joined", "client_left", "client_connected", "client_disconnected", "client_connection_changed", "client_changed":
						continue
					}
					if settle == nil {
						settle = time.After(50 * time.Millisecond)
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func rawPayload(ev rex.Event, v any) error {
	return json.Unmarshal(ev.Raw, v)
}

// lockDaemon takes the daemon's lock file, and is what lets go of it.
func lockDaemon() (func(), error) {
	dir, err := storeDir()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "daemon.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrRunning
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}
