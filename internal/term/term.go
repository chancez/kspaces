// Package term is what kspaces knows of the terminal it runs on, kitty or Rex, in terms of neither: its
// displays, their tabs, and their panes, and the State kspaces reads of them. See docs/term.md.
package term

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/chancez/kspaces/internal/status"
)

// ID names a pane or a tab, as its terminal does: kitty's are numbers, Rex's UUIDs. "" names none.
type ID = string

// Snapshot is all a terminal has: its displays, each with tabs, each with panes, in order. A kitty OS
// window is a display.
type Snapshot struct {
	Displays []Display
	// SidebarWidths are the widths, in columns, of the sidebar's docks, each once, for a terminal that docks
	// it by columns, as kitty does.
	SidebarWidths []int
}

// Display is a window of the terminal's on the screen, and its tabs.
type Display struct {
	// Focused has the keyboard; LastFocused had it last, for when the terminal does not have it.
	Focused     bool
	LastFocused bool
	Tabs        []Tab
}

// Tab is a tab of a display, its panes, and how they are laid out.
type Tab struct {
	ID     ID
	Active bool
	Panes  []Pane
	// Title is its title; TitleSet says it was set, rather than taken from a pane.
	Title    string
	TitleSet bool
	// Layout is how its panes are laid out, its layout's name: splits for a tree of splits, Tree, or one
	// of kitty's others, such as stack.
	Layout string
	Tree   *Split
	// Groups are its panes as laid out, in order: a pane and the ones over it each, as an overlay is.
	// ActiveGroup is the index of the one with focus.
	Groups      []Group
	ActiveGroup int
	// Maximized are, for each pane filling the tab, the biases its splits had, which unmaximizing puts
	// back.
	Maximized [][]Restore
}

// Split is a node of a tab's tree of splits: a group, by its id, or a pair of nodes side by side when
// Horizontal, else One above Two, One taking Bias of the room.
type Split struct {
	Group      ID
	Horizontal bool
	Bias       float64
	// Nil for a group.
	One, Two *Split
}

// IsGroup says whether s is a group rather than a pair.
func (s *Split) IsGroup() bool { return s.One == nil && s.Two == nil }

// Group is a group of a tab's panes, a pane and those over it.
type Group struct {
	ID    ID
	Panes []ID
}

// Restore is a bias of a pair to put back: the pair, by the path to it from the tree's root, one or two at
// each pair.
type Restore struct {
	Path []string
	Bias float64
}

// Pane is a terminal of a tab.
type Pane struct {
	ID ID
	// Session is the kspaces session it is in, "" for none.
	Session string
	Title   string
	Cwd     string
	// Program is what it was started with; Foreground what runs in its foreground, each a command line, the
	// last the innermost, as a shell running a command reports it.
	Program    []string
	Foreground [][]string
	PID        int
	// Vars are its variables, kspaces' own among them: its space, the kept mark, the cm session it shows.
	Vars map[string]string
	// Own is one of kspaces' own panes, the sidebar, a form or the picker, which shows nothing of a session.
	Own bool
	// Aside is kept beside the tabs rather than in one, as the sidebar is, and kitty's menu float: a pane
	// of no session, wherever it is.
	Aside bool
	// Active is the pane its tab would focus.
	Active bool
	// FocusedAt is when it last had focus, in seconds, zero when not known.
	FocusedAt float64
	Statuses  []status.Record
	// LastCommand is the command line its shell ran last, with shell integration, and AtPrompt says the
	// shell is at its prompt again.
	LastCommand string
	AtPrompt    bool
}

// ProgramName is the name of what runs in p's foreground, else of what p was started with; empty when
// neither is known.
func (p Pane) ProgramName() string {
	cmdline := p.Program
	if n := len(p.Foreground); n > 0 && len(p.Foreground[n-1]) > 0 {
		cmdline = p.Foreground[n-1]
	}
	if len(cmdline) == 0 {
		return ""
	}
	return strings.TrimPrefix(filepath.Base(cmdline[0]), "-")
}

// State is the part of a Snapshot kspaces reads, as seen from one pane.
type State struct {
	// For each session with panes, the one focused most recently. Switching to a session focuses it.
	Sessions map[string]ID
	// How many panes each session with panes has, not counting the sidebar.
	Windows map[string]int
	// For each session with panes, when one of them, not counting the sidebar, was last focused, in
	// seconds. Zero when the terminal gives no times.
	Focused map[string]float64
	// The session of the tab the pane it is seen from is in, empty when it belongs to none. The sidebar is
	// kept in the active tab.
	Current string
	// The pane focused most recently in that tab, not counting the sidebar. Leaving the sidebar returns
	// focus to it. "" when unknown.
	Home ID
	// The working directory of Home, empty when unknown.
	HomeDir string
	// Every pane that reports a program status, grouped by state, most urgent first.
	Statuses []status.Status
	// For each session with panes, the one whose screen shows what the session is up to: the one
	// switching to it focuses, leaving out kspaces' own panes and the one it is seen from.
	Screens map[string]ID
	// kspaces' own panes, the sidebar, forms and the picker, whose screens show nothing of a session.
	Own map[ID]bool
	// Tabs are each session's tabs, in order, but those of kspaces' own panes alone.
	Tabs map[string][]SessionTab
}

// SessionTab is a tab of a session, as the pane switching to it would focus shows it: its title, what runs
// in its foreground, and its directory.
type SessionTab struct {
	ID     ID
	Window ID
	// Index is a kept tab's place among its session's, for a copy the host keeps with no panes here.
	Index   int
	Title   string
	Program string
	Cwd     string
}

// StateOf is snap as seen from the pane self, its tab the one of the pane from, or self's when from is
// "", as a popup is for the pane it was opened from.
func StateOf(snap Snapshot, self, from ID) State {
	if from == "" {
		from = self
	}
	st := State{Sessions: map[string]ID{}, Windows: map[string]int{}, Screens: map[string]ID{}, Own: map[ID]bool{}}
	lastFocused, screenAt, activeScreen := map[string]float64{}, map[string]float64{}, map[string]ID{}
	st.Focused = lastFocused
	for _, d := range snap.Displays {
		for _, tab := range d.Tabs {
			hasFrom, session := false, ""
			home, homeAt, homeDir := ID(""), 0.0, ""
			// The tab's pane that shows it: the one its tab would focus, else the first.
			var shows *Pane
			for i := range tab.Panes {
				p := &tab.Panes[i]
				if p.ID == from {
					hasFrom = true
				}
				if p.Own {
					st.Own[p.ID] = true
				}
				// The sidebar follows the active tab, keeping the session it started in.
				if p.Aside {
					continue
				}
				if home == "" || p.FocusedAt > homeAt {
					home, homeAt, homeDir = p.ID, p.FocusedAt, p.Cwd
				}
				if s, ok := status.OfWindow(p.ID, p.Session, p.Title, p.Vars, p.Statuses); ok {
					st.Statuses = append(st.Statuses, s)
				}
				if p.Session == "" {
					continue
				}
				session = p.Session
				st.Windows[p.Session]++
				if t, seen := lastFocused[p.Session]; !seen || p.FocusedAt > t {
					lastFocused[p.Session] = p.FocusedAt
					st.Sessions[p.Session] = p.ID
				}
				if p.Own || p.ID == self {
					continue
				}
				if shows == nil || p.Active && !shows.Active {
					shows = p
				}
				// Switching to a session focuses the most recently focused, the first of equals. A terminal
				// that gives no times leaves the active pane of the session's active tab, else its first.
				if _, seen := st.Screens[p.Session]; !seen || p.FocusedAt > screenAt[p.Session] {
					st.Screens[p.Session], screenAt[p.Session] = p.ID, p.FocusedAt
				}
				if _, seen := activeScreen[p.Session]; !seen && tab.Active && p.Active {
					activeScreen[p.Session] = p.ID
				}
			}
			if hasFrom {
				st.Current, st.Home, st.HomeDir = session, home, homeDir
			}
			if shows != nil {
				if st.Tabs == nil {
					st.Tabs = map[string][]SessionTab{}
				}
				st.Tabs[shows.Session] = append(st.Tabs[shows.Session], SessionTab{ID: tab.ID, Window: shows.ID, Title: shows.Title, Program: shows.ProgramName(), Cwd: shows.Cwd})
			}
		}
	}
	for session, id := range activeScreen {
		if screenAt[session] == 0 {
			st.Screens[session] = id
		}
	}
	status.Sort(st.Statuses)
	return st
}

// Terminal is what kspaces has the terminal it runs on do. See docs/term.md.
type Terminal interface {
	// Focus gives the pane the keyboard, showing its session.
	Focus(pane ID) error
	// CloseSession, CloseTab and ClosePane close what they say, as closing them by hand would, so what runs
	// as each pane closes runs for it, such as ending its cm session.
	CloseSession(session string) error
	CloseTab(tab ID) error
	ClosePane(pane ID) error
	// MarkSession sets the variable key to value on every pane of session, or unsets it when value is
	// empty. MarkPane sets vars, each KEY=VALUE, or KEY to unset it, on the pane.
	MarkSession(session, key, value string) error
	MarkPane(pane ID, vars ...string) error
	// MoveSession moves every tab of the session from to the session to. MovePane moves the pane to the
	// session, its tab too when no other pane of it stays in another, and DetachPane moves it to a tab of
	// its own, the keyboard going along unless keepFocus.
	MoveSession(from, to string) error
	MovePane(pane ID, session string) error
	DetachPane(pane ID, keepFocus bool) error
	// SendText types text into the pane, then Enter with enter. ScreenText is what the pane shows, its
	// colors and styles as SGR sequences.
	SendText(pane ID, text string, enter bool) error
	ScreenText(pane ID) (string, error)
	// ClearStatus removes the program status records of panes in states, or in any state with none.
	ClearStatus(panes []ID, states ...string) error
	// SetLayout lays out the tab of the pane as the layout named, one of kitty's, such as splits or
	// stack. A terminal that lays out by splits alone, as Rex does, leaves it as it is.
	SetLayout(pane ID, layout string) error
	// ShowError shows an error, for a process with no pane of its own to show it in.
	ShowError(title, msg string) error
	// Launch opens a pane as l says, and is its ID, "" when the terminal cannot say, as kitty cannot of a
	// launch action.
	Launch(l Launch) (ID, error)
	// Popup runs this kspaces with args, such as `new ROOT`, in a popup for the pane from, as p says,
	// marked with the variable mark, kspaces_form or kspaces_picker. A popup the terminal could not open as
	// p says opens over from, and the error is a *PopupRefused.
	Popup(p Popup, from ID, mark string, args ...string) error
	// ScreenSize is how many columns and lines of the pane's cells fit its screen.
	ScreenSize(pane ID) (columns, lines int, err error)
	// Background runs this kspaces with args with no pane, so it outlives the one that started it.
	Background(args ...string) error
	// Switch shows the session, restoring it from file, the one it is saved in, when it has no panes.
	Switch(session, file string) error
	// Save saves the sessions to their files now, for kspaces to keep them, see spaces.KeepSession.
	Save(sessions ...string) error
	// Snapshot is all the terminal has, now.
	Snapshot() (Snapshot, error)
	// Self is the pane kspaces runs in, "" for none. From is the pane the popup kspaces runs in is for, ""
	// when it runs in none.
	Self() ID
	From() ID
	// Acted says whether this process has focused a pane, launched one or opened a popup, each of which
	// leaves the keyboard where it wants it.
	Acted() bool
}

// FocusedPane stands for the pane with the keyboard, for kspaces run from a key binding rather than a
// pane of its own.
const FocusedPane ID = "focused"

// This is the pane kspaces works for: in a popup the one it was opened from, else the one it runs in.
func This() ID {
	if from := current.From(); from != "" {
		return from
	}
	return current.Self()
}

// LoadState is the terminal's State as seen from the pane self, or from the pane with the keyboard when
// that is FocusedPane; in a popup its tab is the one of the pane the popup is for.
func LoadState(self ID) (State, error) {
	snap, err := current.Snapshot()
	if err != nil {
		return State{}, err
	}
	return snap.StateFor(self), nil
}

// StateFor is snap's State as LoadState sees it from self.
func (snap Snapshot) StateFor(self ID) State {
	if self == FocusedPane {
		self = snap.KeyboardPane()
	}
	return StateOf(snap, self, current.From())
}

// Tabs are every tab of snap, in order.
func (snap Snapshot) Tabs() []Tab {
	var out []Tab
	for _, d := range snap.Displays {
		out = append(out, d.Tabs...)
	}
	return out
}

// Pane is the pane id of snap, false when it has none.
func (snap Snapshot) Pane(id ID) (Pane, bool) {
	for _, d := range snap.Displays {
		for _, t := range d.Tabs {
			for _, p := range t.Panes {
				if p.ID == id {
					return p, true
				}
			}
		}
	}
	return Pane{}, false
}

// DisplayOf is the index of the display that has the pane id, -1 when none does.
func (snap Snapshot) DisplayOf(id ID) int {
	for i, d := range snap.Displays {
		for _, t := range d.Tabs {
			for _, p := range t.Panes {
				if p.ID == id {
					return i
				}
			}
		}
	}
	return -1
}

// SessionPanes are the panes of session, kspaces' own left out.
func (snap Snapshot) SessionPanes(session string) []ID {
	var out []ID
	for _, d := range snap.Displays {
		for _, t := range d.Tabs {
			for _, p := range t.Panes {
				if p.Session == session && !p.Own {
					out = append(out, p.ID)
				}
			}
		}
	}
	return out
}

// SharesTab says whether the tab of the pane id has panes other than it and kspaces' own.
func (snap Snapshot) SharesTab(id ID) bool {
	for _, d := range snap.Displays {
		for _, t := range d.Tabs {
			if !slices.ContainsFunc(t.Panes, func(p Pane) bool { return p.ID == id }) {
				continue
			}
			return slices.ContainsFunc(t.Panes, func(p Pane) bool { return p.ID != id && !p.Own })
		}
	}
	return false
}

// KeyboardPane is the pane with the keyboard: the active pane of the active tab of the focused display,
// else of the one focused last. "" when none is.
func (snap Snapshot) KeyboardPane() ID {
	var d *Display
	for i := range snap.Displays {
		if snap.Displays[i].Focused || (d == nil && snap.Displays[i].LastFocused) {
			d = &snap.Displays[i]
		}
	}
	if d == nil {
		return ""
	}
	for _, t := range d.Tabs {
		if !t.Active {
			continue
		}
		for _, p := range t.Panes {
			if p.Active {
				return p.ID
			}
		}
	}
	return ""
}

// Popup is where a form or the picker opens.
type Popup struct {
	// Panel opens it in a window of its own, centered on the screen, Columns by Lines cells, rather than
	// over the pane it is for.
	Panel          bool
	Columns, Lines int
	// Float opens it floating over the tab of the pane it is for, Size big: COLUMNSxLINES, each in cells or
	// a percentage of the tab.
	Float bool
	Size  string
}

// PopupRefused is Popup's error when the terminal could not open a panel or a float, the Kind, and the
// popup opened over the pane instead.
type PopupRefused struct {
	Kind string
	Err  error
}

func (e *PopupRefused) Error() string {
	return "opened an overlay, as the terminal could not open a " + e.Kind + ": " + e.Err.Error()
}

func (e *PopupRefused) Unwrap() error { return e.Err }

// current is the terminal Use set.
var current Terminal

// Use has kspaces drive t, for this process.
func Use(t Terminal) { current = t }

// Current is the terminal kspaces drives, see Use.
func Current() Terminal { return current }

// Place is where a Launch opens its pane.
type Place int

const (
	// PlaceTab is a new tab of the session.
	PlaceTab Place = iota
	// PlaceSplit is beside Anchor, on Side.
	PlaceSplit
	// PlaceOverlay is over Anchor, until its program exits.
	PlaceOverlay
	// PlaceWindow is a window of its own, as kitty's OS windows are.
	PlaceWindow
)

// Side is the side of Anchor a split goes on.
type Side int

const (
	// SideAuto lets the terminal choose, as kitty's split does.
	SideAuto Side = iota
	SideRight
	SideBelow
	// SideAfter is after Anchor in a layout that is not a tree of splits, as kitty's other layouts are.
	SideAfter
)

// Launch is a pane to open: where, in which session, and what it runs.
type Launch struct {
	Place Place
	// Session is the kspaces session it goes in, "" for the one of Anchor.
	Session string
	// Anchor is the pane it goes beside or over, or a new tab goes by, "" for none.
	Anchor ID
	Side   Side
	// Size is the share of Anchor's room a split takes, in percent, 0 for half.
	Size int
	Cwd  string
	// Vars are its variables, KEY=VALUE, in order: where it is filed, as kitty's launch wrapper reads them.
	Vars []string
	// Env is its environment, KEY=VALUE, beside the terminal's.
	Env []string
	// Argv is its program, nil for a shell. Hold keeps the pane, a shell in it, once the program exits.
	Argv []string
	Hold bool
	// KeepFocus leaves the keyboard where it is. TabTitle names a new tab.
	KeepFocus bool
	TabTitle  string
	// Via is kitty's launch action, the config's launch, which kitty runs it through; another terminal
	// ignores it.
	Via []string
}
