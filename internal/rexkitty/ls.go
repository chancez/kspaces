package rexkitty

import (
	"cmp"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/status"
	"github.com/chancez/kspaces/internal/term"
)

// SidebarLabel labels the sidebar's block, kitty's sidebar dock.
const SidebarLabel = "kspaces"

// dockVar is the user variable that marks kitty's sidebar dock, see kitty's dockVar.
const dockVar = "kspaces"

// ref is where a block is: its session and window, or for a window only those.
type ref struct {
	Session string
	Window  string
	Block   string
	// Floating is a block in a floating layer, Layer.
	Floating bool
	Layer    string
	// Server is the host whose Rex server has it, "" for this machine's, see hostServers.
	Server string
}

// listing is a snapshot in kspaces' terms, and where each pane and tab in it is in Rex.
type listing struct {
	snap term.Snapshot
	// blocks and tabs are where each pane and tab is, by its ID, the block's or the window's.
	blocks map[term.ID]ref
	tabs   map[term.ID]ref
	// names are the session names of the sessions, and servers the hosts whose servers have them, "" for
	// this machine's, by session ID.
	names   map[string]string
	servers map[string]string
}

// sessionName is the session's kspaces name, from the store, else its label.
func sessionName(st store, v rex.View) string {
	if n, ok := st.Names[v.SessionID]; ok {
		return n
	}
	return v.Label
}

// listingOf is snap seen from the block self, "" for none: each session is a display, the one with self
// focused, else the one focused last. A pane is a terminal block, a tab a window, each by its ID.
func listingOf(snap snapshot, st store, focus focusTimes, self string) listing {
	l := listing{blocks: map[term.ID]ref{}, tabs: map[term.ID]ref{}, names: map[string]string{}, servers: map[string]string{}}
	latest, latestAt := -1, 0.0
	for _, s := range snap {
		v := s.View
		name := sessionName(st, v)
		// Another host's session is its copy here, named as one, see spaces.CopyName.
		if s.Server != "" {
			name = s.Server + ":" + cmp.Or(s.Name, v.Label)
		}
		l.names[v.SessionID], l.servers[v.SessionID] = name, s.Server
		d := term.Display{}
		for _, w := range v.Windows {
			tab := term.Tab{ID: w.ID, Active: w.ID == v.ActiveWindowID, Layout: "splits", Title: w.Label, TitleSet: !defaultLabel(w)}
			l.tabs[tab.ID] = ref{Session: v.SessionID, Window: w.ID, Server: s.Server}
			for _, layer := range w.Layers {
				floating := layer.Kind != "tiled"
				if !floating {
					tab.Tree = treeOf(layer.Layout)
				}
				for _, b := range layer.Blocks {
					l.blocks[b.ID] = ref{Session: v.SessionID, Window: w.ID, Block: b.ID, Floating: floating, Layer: layer.ID, Server: s.Server}
					if b.Creator != "com.superlogical.terminal" {
						continue
					}
					p := paneOf(s.Blocks[b.ID], st, focus, b, name, w.FocusedID == b.ID)
					if b.ID == self {
						d.Focused, d.LastFocused = true, true
					}
					if p.FocusedAt > latestAt {
						latest, latestAt = len(l.snap.Displays), p.FocusedAt
					}
					if p.Active && !tab.TitleSet {
						tab.Title = p.Title
					}
					tab.Panes = append(tab.Panes, p)
					if !floating {
						tab.Groups = append(tab.Groups, term.Group{ID: b.ID, Panes: []term.ID{b.ID}})
						if w.FocusedID == b.ID {
							tab.ActiveGroup = len(tab.Groups) - 1
						}
					}
				}
			}
			d.Tabs = append(d.Tabs, tab)
		}
		l.snap.Displays = append(l.snap.Displays, d)
	}
	if self == "" && latest >= 0 {
		l.snap.Displays[latest].Focused, l.snap.Displays[latest].LastFocused = true, true
	}
	return l
}

// defaultLabel reports whether w has the label Rex gives a window, Window and its ID's end.
func defaultLabel(w rex.Window) bool {
	return w.Label == "" || strings.HasPrefix(w.Label, "Window ") && strings.HasSuffix(w.ID, strings.TrimPrefix(w.Label, "Window "))
}

// paneOf is the terminal block b, reporting r, as a pane of session.
func paneOf(r snapBlock, st store, focus focusTimes, b rex.Block, session string, active bool) term.Pane {
	p := term.Pane{ID: b.ID, Active: active, Session: session, FocusedAt: focus[b.ID], Vars: map[string]string{}}
	for k, v := range st.Vars[b.ID] {
		p.Vars[k] = v
	}
	if b.Label == SidebarLabel {
		p.Vars[dockVar] = "1"
		p.Aside = true
	}
	if r.Title != nil {
		p.Title = r.Title.Title
	}
	if proc := r.Process; proc != nil {
		if proc.Child != nil {
			p.PID = proc.Child.PID
			p.Program = []string{proc.Child.program()}
		}
		if proc.Foreground != nil {
			p.Foreground = [][]string{{proc.Foreground.program()}}
			p.Cwd = proc.Foreground.Cwd
		}
	}
	if c, ok := st.Cmdlines[b.ID]; ok {
		p.Program = c
		// Rex sees no further than login into a program it started, which is the one kspaces launched.
		if len(p.Foreground) == 0 || filepath.Base(p.Foreground[0][0]) == "login" {
			p.Foreground = [][]string{c}
		}
	}
	if r.Pwd != nil && r.Pwd.Pwd != "" {
		p.Cwd = localPath(r.Pwd.Pwd)
	}
	// A cm pane is labeled with its cm session's title, which cm keeps, see Daemon.share.
	if p.Title == "" && b.Label != "" && b.Label != "shell" && b.Label != SidebarLabel {
		p.Title = b.Label
	}
	// kitty titles a window after what runs in it until the program sets a title.
	if p.Title == "" && len(p.Foreground) > 0 {
		p.Title = filepath.Base(p.Foreground[0][0])
	}
	if r.Status != nil {
		at := map[string][2]any{}
		for _, rec := range r.Status.Records {
			if cleared, ok := st.Cleared[b.ID][rec.ID]; ok && !rec.UpdatedAt.After(cleared) {
				continue
			}
			p.Statuses = append(p.Statuses, status.Record{ID: rec.ID, State: rec.State, Kind: rec.Kind, Progress: rec.Progress, App: rec.App, Title: rec.Title, Msg: rec.Msg})
			if !rec.UpdatedAt.IsZero() {
				at[rec.ID] = [2]any{rec.State, float64(rec.UpdatedAt.UnixNano()) / 1e9}
			}
		}
		if len(at) > 0 {
			raw, _ := json.Marshal(map[string]any{"records": at})
			p.Vars[status.AtVar] = string(raw)
		}
	}
	p.Own = kitty.OwnVars(p.Vars)
	return p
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

// treeOf is the tiled layout n as a tab's tree of splits, each block a group of its own.
func treeOf(n *rex.Node) *term.Split {
	switch {
	case n == nil:
		return nil
	case n.Split == nil:
		return &term.Split{Group: n.BlockID}
	}
	return &term.Split{Horizontal: n.Split.Direction == "horizontal", Bias: n.Split.Ratio, One: treeOf(n.Split.Before), Two: treeOf(n.Split.After)}
}

// sessionBlocks are the blocks of the session name, in order.
func (l listing) sessionBlocks(name string) []ref {
	var out []ref
	for _, d := range l.snap.Displays {
		for _, tab := range d.Tabs {
			for _, p := range tab.Panes {
				if p.Session == name {
					out = append(out, l.blocks[p.ID])
				}
			}
		}
	}
	return out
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
