package rexkitty

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/status"
)

// ID is the kitty id that stands for the Rex block, window or session with the UUID id: a hash of it, the
// same in every process, so ids from one listing name the same blocks in the next.
func ID(id string) int {
	h := fnv.New64a()
	h.Write([]byte(id))
	n := int(h.Sum64() & 0x3fffffff)
	if n == 0 {
		n = 1
	}
	return n
}

// SidebarLabel labels the sidebar's block, kitty's sidebar dock.
const SidebarLabel = "kspaces"

// dockVar is the user variable that marks kitty's sidebar dock, see kitty's dockVar.
const dockVar = "kspaces"

// The kitty `ls` JSON, as much of it as kitty.OSWindow reads.
type (
	lsOSWindow struct {
		ID          int     `json:"id"`
		IsFocused   bool    `json:"is_focused"`
		LastFocused bool    `json:"last_focused"`
		Tabs        []lsTab `json:"tabs"`
	}
	lsTab struct {
		ID              int           `json:"id"`
		IsActive        bool          `json:"is_active"`
		Title           string        `json:"title"`
		TitleOverridden bool          `json:"title_overridden"`
		Layout          string        `json:"layout"`
		LayoutState     lsLayoutState `json:"layout_state"`
		Windows         []lsWindow    `json:"windows"`
	}
	lsLayoutState struct {
		Pairs      any `json:"pairs"`
		AllWindows struct {
			ActiveGroupIdx int       `json:"active_group_idx"`
			WindowGroups   []lsGroup `json:"window_groups"`
		} `json:"all_windows"`
	}
	lsGroup struct {
		ID        int   `json:"id"`
		WindowIDs []int `json:"window_ids"`
	}
	lsWindow struct {
		ID                  int               `json:"id"`
		Title               string            `json:"title"`
		IsActive            bool              `json:"is_active"`
		SessionName         string            `json:"session_name"`
		Cwd                 string            `json:"cwd"`
		LastFocusedAt       float64           `json:"last_focused_at"`
		UserVars            map[string]string `json:"user_vars"`
		ProgramStatus       []status.Record   `json:"program_status"`
		Cmdline             []string          `json:"cmdline,omitempty"`
		ForegroundProcesses []kitty.Process   `json:"foreground_processes,omitempty"`
		PID                 int               `json:"pid,omitempty"`
	}
)

// ref is where a block is: its session and window, or for a window only those.
type ref struct {
	Session string
	Window  string
	Block   string
	// Floating is a block in a floating layer, Layer.
	Floating bool
	Layer    string
}

// listing is a snapshot in kitty's terms, and where each id in it is in Rex.
type listing struct {
	data   []lsOSWindow
	blocks map[int]ref
	tabs   map[int]ref
	// names are the session names of the sessions, by session ID.
	names map[string]string
}

// sessionName is the session's kspaces name, from the store, else its label.
func sessionName(st store, v rex.View) string {
	if n, ok := st.Names[v.SessionID]; ok {
		return n
	}
	return v.Label
}

// toKitty is snap in kitty's terms, seen from the block self, "" for none: each session is an OS window,
// the one with self focused, else the one focused last.
func toKitty(snap snapshot, st store, focus focusTimes, self string) listing {
	l := listing{blocks: map[int]ref{}, tabs: map[int]ref{}, names: map[string]string{}}
	latest, latestAt := -1, 0.0
	for _, s := range snap {
		v := s.View
		name := sessionName(st, v)
		l.names[v.SessionID] = name
		osw := lsOSWindow{ID: ID(v.SessionID)}
		for _, w := range v.Windows {
			tab := lsTab{ID: ID(w.ID), IsActive: w.ID == v.ActiveWindowID, Layout: "splits"}
			l.tabs[tab.ID] = ref{Session: v.SessionID, Window: w.ID}
			tab.Title, tab.TitleOverridden = w.Label, !defaultLabel(w)
			for _, layer := range w.Layers {
				floating := layer.Kind != "tiled"
				if !floating {
					tab.LayoutState.Pairs = pairs(layer.Layout)
				}
				for _, b := range layer.Blocks {
					id := ID(b.ID)
					l.blocks[id] = ref{Session: v.SessionID, Window: w.ID, Block: b.ID, Floating: floating, Layer: layer.ID}
					if b.Creator != "com.superlogical.terminal" {
						continue
					}
					win := window(s.Blocks[b.ID], st, focus, b, name, w.FocusedID == b.ID)
					if b.ID == self {
						osw.IsFocused, osw.LastFocused = true, true
					}
					if win.LastFocusedAt > latestAt {
						latest, latestAt = len(l.data), win.LastFocusedAt
					}
					if win.IsActive && !tab.TitleOverridden {
						tab.Title = win.Title
					}
					tab.Windows = append(tab.Windows, win)
					if !floating {
						tab.LayoutState.AllWindows.WindowGroups = append(tab.LayoutState.AllWindows.WindowGroups, lsGroup{ID: id, WindowIDs: []int{id}})
						if w.FocusedID == b.ID {
							tab.LayoutState.AllWindows.ActiveGroupIdx = len(tab.LayoutState.AllWindows.WindowGroups) - 1
						}
					}
				}
			}
			osw.Tabs = append(osw.Tabs, tab)
		}
		l.data = append(l.data, osw)
	}
	if self == "" && latest >= 0 {
		l.data[latest].IsFocused, l.data[latest].LastFocused = true, true
	}
	return l
}

// defaultLabel reports whether w has the label Rex gives a window, Window and its ID's end.
func defaultLabel(w rex.Window) bool {
	return w.Label == "" || strings.HasPrefix(w.Label, "Window ") && strings.HasSuffix(w.ID, strings.TrimPrefix(w.Label, "Window "))
}

// window is the terminal block b, reporting r, as a kitty window of session.
func window(r snapBlock, st store, focus focusTimes, b rex.Block, session string, active bool) lsWindow {
	w := lsWindow{ID: ID(b.ID), IsActive: active, SessionName: session, LastFocusedAt: focus[b.ID], UserVars: map[string]string{}}
	for k, v := range st.Vars[b.ID] {
		w.UserVars[k] = v
	}
	if b.Label == SidebarLabel {
		w.UserVars[dockVar] = "1"
	}
	if r.Title != nil {
		w.Title = r.Title.Title
	}
	if p := r.Process; p != nil {
		if p.Child != nil {
			w.PID = p.Child.PID
			w.Cmdline = []string{p.Child.program()}
		}
		if p.Foreground != nil {
			w.ForegroundProcesses = []kitty.Process{{Cmdline: []string{p.Foreground.program()}, Cwd: p.Foreground.Cwd}}
			w.Cwd = p.Foreground.Cwd
		}
	}
	if c, ok := st.Cmdlines[b.ID]; ok {
		w.Cmdline = c
		// Rex sees no further than login into a program it started, which is the one kspaces launched.
		if len(w.ForegroundProcesses) == 0 || filepath.Base(w.ForegroundProcesses[0].Cmdline[0]) == "login" {
			w.ForegroundProcesses = []kitty.Process{{Cmdline: c, Cwd: w.Cwd}}
		}
	}
	if r.Pwd != nil && r.Pwd.Pwd != "" {
		w.Cwd = localPath(r.Pwd.Pwd)
	}
	// A cm pane is labeled with its cm session's title, which cm keeps, see Daemon.share.
	if w.Title == "" && b.Label != "" && b.Label != "shell" && b.Label != SidebarLabel {
		w.Title = b.Label
	}
	// kitty titles a window after what runs in it until the program sets a title.
	if w.Title == "" && len(w.ForegroundProcesses) > 0 {
		w.Title = filepath.Base(w.ForegroundProcesses[0].Cmdline[0])
	}
	if r.Status != nil {
		at := map[string][2]any{}
		for _, rec := range r.Status.Records {
			if cleared, ok := st.Cleared[b.ID][rec.ID]; ok && !rec.UpdatedAt.After(cleared) {
				continue
			}
			w.ProgramStatus = append(w.ProgramStatus, status.Record{ID: rec.ID, State: rec.State, Kind: rec.Kind, Progress: rec.Progress, App: rec.App, Title: rec.Title, Msg: rec.Msg})
			if !rec.UpdatedAt.IsZero() {
				at[rec.ID] = [2]any{rec.State, float64(rec.UpdatedAt.UnixNano()) / 1e9}
			}
		}
		if len(at) > 0 {
			raw, _ := json.Marshal(map[string]any{"records": at})
			w.UserVars[status.AtVar] = string(raw)
		}
	}
	return w
}

// program is what to call the process: the first of its script, argv0 and name it has.
func (p process) program() string {
	switch {
	case p.Script != "":
		return p.Script
	case p.Argv0 != "":
		return p.Argv0
	}
	return p.Name
}

// localPath is the path of a file:// URL, as OSC 7 reports it, or p itself when it is a plain path.
func localPath(p string) string {
	if u, err := url.Parse(p); err == nil && u.Scheme == "file" {
		return u.Path
	}
	return p
}

// pairs is the tiled layout n as kitty's splits layout's tree: a window group, the block's id, or a pair.
func pairs(n *rex.Node) any {
	switch {
	case n == nil:
		return nil
	case n.Split == nil:
		return ID(n.BlockID)
	}
	return map[string]any{
		"horizontal": n.Split.Direction == "horizontal",
		"bias":       n.Split.Ratio,
		"one":        pairs(n.Split.Before),
		"two":        pairs(n.Split.After),
	}
}

// match is the blocks a kitty --match finds: id:N or window_id:N, a window; session:^NAME$, the windows of
// a session. Anything else is an error.
func (l listing) match(expr string) ([]ref, error) {
	expr, _, _ = strings.Cut(expr, " and ")
	key, value, ok := strings.Cut(expr, ":")
	if !ok {
		return nil, fmt.Errorf("rex: --match %s is not supported", expr)
	}
	switch key {
	case "id", "window_id":
		var n int
		if _, err := fmt.Sscanf(value, "%d", &n); err != nil {
			return nil, fmt.Errorf("rex: --match %s: %w", expr, err)
		}
		if r, ok := l.blocks[n]; ok {
			return []ref{r}, nil
		}
		return nil, nil
	case "session":
		return l.sessionBlocks(unquoteMeta(strings.TrimSuffix(strings.TrimPrefix(value, "^"), "$"))), nil
	}
	return nil, fmt.Errorf("rex: --match %s is not supported", expr)
}

// sessionBlocks are the blocks of the session name, in order.
func (l listing) sessionBlocks(name string) []ref {
	var out []ref
	for _, osw := range l.data {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if w.SessionName == name {
					out = append(out, l.blocks[w.ID])
				}
			}
		}
	}
	return out
}

// unquoteMeta undoes regexp.QuoteMeta, which kspaces quotes a session's name with in a match.
func unquoteMeta(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// session is the ID of the session named name, "" for none.
func (l listing) session(name string) string {
	for id, n := range l.names {
		if n == name {
			return id
		}
	}
	return ""
}
