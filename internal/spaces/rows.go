package spaces

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gitstate"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// Row is one line of the sidebar's list. The zero row is the blank line between spaces.
type Row struct {
	Space *Space
	// Nil when the space's worktrees could not be listed.
	Worktree *Worktree
	// The space's own row, which opens its main worktree.
	Main bool
	// A session that belongs to no space, see placeSessions, or an ad hoc space's, a space of its one session,
	// which AdHoc says, listed among the spaces.
	Other bool
	AdHoc bool
	// A missing worktree of the space, see Space.Missing. Its Worktree has no path.
	Missing bool
	// On a space's own row: its linked worktrees are hidden. On a group's header: its spaces are. On its
	// hidden worktrees' row: they are.
	Folded bool
	// HiddenWorktrees is the row of the space's hidden worktrees, see Space.HiddenWorktrees, after its
	// others, which has no Worktree; Hidden is the row of one of them.
	HiddenWorktrees bool
	Hidden          bool
	// Tab is one of the kitty tabs of the row's worktree's session, see WithTabs, on a row of its own
	// under the worktree's. With Kept it is one of the tabs its host keeps of another host's copy with no
	// windows here, see KeptTabs, by its place among them in ID, with no window.
	Tab  *kitty.SessionTab
	Kept bool
	// A group's header, which has no Space, heading its spaces' rows.
	Group *Group
	// Sessions are the provider's sessions no window shows that belong in the row's worktree, see homeOf,
	// all of its space's on a folded space's row: closed here, they still run, or are shelved to resume.
	// See WithSessions.
	Sessions []ProviderSession
	// A row of the hosts tab, see HostView: Host is the host whose part it is in, empty for this machine,
	// and HostHeader the host's own row, which heads that part and is nothing else.
	ByHost     bool
	Host       string
	HostHeader bool
}

// Group is a group of spaces, as its header has it: its name, and its spaces in the rows' order. With
// Hidden it is the hidden spaces, whatever group each is in, and has no name.
type Group struct {
	Name   string
	Spaces []*Space
	Hidden bool
}

// Blank reports whether r is the blank line between spaces, which is no entry.
func (r Row) Blank() bool {
	return r.Space == nil && r.Group == nil && !r.HostHeader
}

// Remote reports whether r is another host's copy of a worktree, from that host's server, or of a space of
// its sessions in no space, see docs/stories.md: its directory is there, so nothing done in a directory
// here applies to it.
func (r Row) Remote() bool {
	return r.Worktree != nil && r.Worktree.Host != "" && (r.Worktree.Path != "" || r.Other)
}

// Absent reports whether r's worktree has no directory here: a missing one. Nothing that works in the
// directory applies to it.
func (r Row) Absent() bool {
	return r.Missing
}

// Dir names a linked worktree's row: its directory, or for a missing one, or one only another host has, the
// directory its session is named after, as git has no path for it.
func (r Row) Dir() string {
	if r.Absent() {
		return strings.TrimPrefix(r.Worktree.Session, r.Space.Name+"@")
	}
	return filepath.Base(r.Worktree.Path)
}

// BuildRows lists the sessions that belong to no space first, then the spaces in no group, then each
// group's header followed by its spaces, each space followed by its linked worktrees and its missing ones,
// with a blank row between spaces and above each header, all in order's order, and last the hidden spaces,
// see Space.Hidden, under a header of their own. A space's own row opens its main worktree. The linked and
// missing worktrees of a space whose root is in folded are left out, its hidden worktrees go last, under a
// row of their own, folded unless HiddenWorktreesKey is, and so are the spaces of a group whose
// GroupKey is, and the hidden spaces unless HiddenKey is, or folded is nil, which folds nothing; the
// groups in hidden, by name, are left out whole, their hidden spaces too. The rows point into copies of
// others and spaces.
func BuildRows(others, spaces []Space, folded, hidden map[string]bool, order Order) []Row {
	others, spaces = order.arrange(others, spaces)
	var rows []Row
	for i := range others {
		rows = append(rows, Row{Space: &others[i], Worktree: &others[i].Worktrees[0], Main: true, Other: true})
	}
	apart := &Group{Hidden: true}
	var groups []*Group
	for _, g := range order.grouped(spaces) {
		if hidden[g.Name] && g.Name != "" {
			continue
		}
		shown := *g
		shown.Spaces = slices.DeleteFunc(slices.Clone(g.Spaces), func(s *Space) bool { return s.Hidden })
		apart.Spaces = slices.Concat(apart.Spaces, slices.DeleteFunc(slices.Clone(g.Spaces), func(s *Space) bool { return !s.Hidden }))
		groups = append(groups, &shown)
	}
	if len(apart.Spaces) > 0 {
		groups = append(groups, apart)
	}
	for _, g := range groups {
		if g.Name != "" || g.Hidden {
			if len(rows) > 0 {
				rows = append(rows, Row{})
			}
			header := Row{Group: g, Folded: folded[GroupKey(g.Name)]}
			if g.Hidden {
				header.Folded = folded != nil && !folded[HiddenKey]
			}
			if rows = append(rows, header); header.Folded {
				continue
			}
		}
		for j, s := range g.Spaces {
			// A group's first space goes right under its header.
			if len(rows) > 0 && (j > 0 || g.Name == "" && !g.Hidden) {
				rows = append(rows, Row{})
			}
			// An ad hoc space, with no root, is a space of its one session, as the sessions in no space are.
			r := Row{Space: s, Main: true, Folded: folded[s.Root] && s.HasLinked(), Other: s.Root == "", AdHoc: s.Root == ""}
			if len(s.Worktrees) > 0 {
				r.Worktree = &s.Worktrees[0]
			}
			rows = append(rows, r)
			if r.Folded {
				continue
			}
			var hiddenWts []Row
			for k := 1; k < len(s.Worktrees); k++ {
				if s.HidesWorktree(s.Worktrees[k]) {
					hiddenWts = append(hiddenWts, Row{Space: s, Worktree: &s.Worktrees[k], Hidden: true})
					continue
				}
				rows = append(rows, Row{Space: s, Worktree: &s.Worktrees[k]})
			}
			for k := range s.Missing {
				rows = append(rows, Row{Space: s, Worktree: &s.Missing[k], Missing: true})
			}
			if len(hiddenWts) > 0 {
				fold := Row{Space: s, HiddenWorktrees: true, Folded: folded != nil && !folded[HiddenWorktreesKey(s.Root)]}
				if rows = append(rows, fold); !fold.Folded {
					rows = append(rows, hiddenWts...)
				}
			}
		}
	}
	return rows
}

// HidesWorktree reports whether wt is one of the space's hidden linked worktrees.
func (s Space) HidesWorktree(wt Worktree) bool {
	return wt.Path != "" && len(s.HiddenWorktrees) > 0 && slices.Contains(s.HiddenWorktrees, filepath.Base(wt.Path))
}

// HiddenRows are the rows of the space's hidden worktrees, as an unfolded HiddenWorktrees row has them.
func (s *Space) HiddenRows() []Row {
	var out []Row
	for k := 1; k < len(s.Worktrees); k++ {
		if s.HidesWorktree(s.Worktrees[k]) {
			out = append(out, Row{Space: s, Worktree: &s.Worktrees[k], Hidden: true})
		}
	}
	return out
}

// TabsKey is how the folded spaces name the tabs of session, see WithTabs, listed unless it is set.
func TabsKey(session string) string {
	return "tabs:" + session
}

// WithTabs is rows with, under each worktree's row whose session has windows, a row for each of its tabs,
// from tabs, kitty's, else for one with none here kept's, see KeptTabs, but for a session folded says is:
// a folded space's row, which stands for its worktrees, has none, nor a missing worktree's.
func WithTabs(rows []Row, tabs map[string][]kitty.SessionTab, kept func(session string) []kitty.SessionTab, folded func(session string) bool) []Row {
	var out []Row
	for _, r := range rows {
		out = append(out, r)
		if r.Worktree == nil || r.Folded || r.Missing || r.HiddenWorktrees || r.Tab != nil {
			continue
		}
		ts, isKept := tabs[r.Worktree.Session], false
		if len(ts) == 0 && kept != nil {
			ts, isKept = kept(r.Worktree.Session), true
		}
		if len(ts) == 0 || folded(r.Worktree.Session) {
			continue
		}
		for i := range ts {
			out = append(out, Row{Space: r.Space, Worktree: r.Worktree, Tab: &ts[i], Kept: isKept, ByHost: r.ByHost, Host: r.Host})
		}
	}
	return out
}

// KeptTabs are the tabs v, host's view, keeps of its copy whose kitty session here is session, as a row of
// one shows them, when any of their sessions still runs there by sessions, the provider's: each by its
// title, else its first session's title, command or directory, else its place, what runs in it, and its
// place among them as its ID. None for a copy whose sessions all ended or were shelved, which nothing is left to resume.
func KeptTabs(v RemoteView, host, session string, sessions []ProviderSession) []kitty.SessionTab {
	h, key := SplitCopy(session)
	if h != host || host == "" {
		return nil
	}
	byID := map[string]ProviderSession{}
	for _, s := range sessions {
		byID[s.ID] = s
	}
	var out []kitty.SessionTab
	running := false
	for i, t := range v.Layouts[key] {
		tab := kitty.SessionTab{ID: strconv.Itoa(i), Index: i, Title: t.Title}
		for j, id := range t.Sessions {
			s, ok := byID[fromHost(host, id)]
			running = running || ok && s.State == "running"
			if j == 0 && ok {
				tab.Title = cmp.Or(tab.Title, s.Title, s.Command, s.Cwd)
				tab.Program, tab.Cwd = programOf(s.Command), s.Cwd
			}
		}
		// A tab whose sessions the provider no longer lists is still one of them, by its place.
		tab.Title = cmp.Or(tab.Title, fmt.Sprintf("tab %d", i+1))
		out = append(out, tab)
	}
	if !running {
		return nil
	}
	return out
}

// programOf is the name of the program command runs, its first word's base.
func programOf(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	return filepath.Base(fields[0])
}

// SessionCounts is how many of sessions, a row's Sessions, still run and how many are shelved to resume.
func SessionCounts(sessions []ProviderSession) (running, shelved int) {
	for _, s := range sessions {
		switch s.State {
		case "running":
			running++
		case "shelved":
			shelved++
		}
	}
	return running, shelved
}

// WithSessions is rows with each space's and worktree's Sessions, from detached, by space, see homeOf: a
// folded space's row has all of its space's, as it stands for its worktrees.
func WithSessions(rows []Row, detached map[string]Detached) []Row {
	if len(detached) == 0 {
		return rows
	}
	out := slices.Clone(rows)
	for i, r := range out {
		d, ok := Detached{}, false
		// The hidden worktrees' row is none's: each of them has its own.
		if r.Space != nil && !r.HiddenWorktrees {
			d, ok = detached[r.Space.Name]
		}
		if !ok {
			continue
		}
		wt := mainSession(*r.Space)
		if !r.Main && r.Worktree != nil {
			wt = r.Worktree.Session
		}
		for _, h := range d.Hosts {
			for _, s := range h.Sessions {
				home := mainSession(*r.Space)
				if w, ok := homeOf(*r.Space, s); ok {
					home = w.Session
				}
				if home == wt || r.Main && r.Folded {
					out[i].Sessions = append(out[i].Sessions, s)
				}
			}
		}
	}
	return out
}

// mainSession is the session of space's main worktree, empty for a space whose worktrees could not be
// listed.
func mainSession(space Space) string {
	if len(space.Worktrees) == 0 {
		return ""
	}
	return space.Worktrees[0].Session
}

// placeSessions sorts the sessions that are open or have a saved file but belong to no worktree, and the
// sessions of topics, the provider's spaces that are no repository's space's, whether or not they are either. One
// named SPACE@DIR after a space whose worktrees were listed is a missing worktree of that space, added to
// its Missing in name order: its directory is gone, as when a worktree is removed while its session has
// windows. The rest are returned as the others, such as the one kitty starts with, each a space of its
// own with one worktree that has no path, so one created afresh starts in the home directory.
func placeSessions(spaces []Space, open map[string]term.ID, saved []string, topics []string) (others []Space) {
	inSpace := map[string]bool{}
	for _, s := range spaces {
		for _, wt := range s.Worktrees {
			inSpace[wt.Session] = true
		}
	}
	names := map[string]bool{}
	for name := range open {
		names[name] = true
	}
	for _, name := range slices.Concat(saved, topics) {
		names[name] = true
	}
	var sorted []string
	for name := range names {
		if !inSpace[name] {
			sorted = append(sorted, name)
		}
	}
	slices.Sort(sorted)
	for _, name := range sorted {
		if s := missingOf(spaces, name); s != nil {
			s.Missing = append(s.Missing, Worktree{Session: name})
			continue
		}
		others = append(others, Space{Name: name, Worktrees: []Worktree{{Session: name}}})
	}
	return others
}

// missingOf is the space session would be a linked worktree of, by its name, if its worktrees were listed.
// The name is matched whole rather than cut at an @, which a space's or a directory's name may have.
func missingOf(spaces []Space, session string) *Space {
	for i := range spaces {
		s := &spaces[i]
		if dir, ok := strings.CutPrefix(session, s.Name+"@"); ok && dir != "" && s.Err == nil {
			return s
		}
	}
	return nil
}

// savedSessions names the session files in dir. An unreadable or missing directory has none.
func savedSessions(dir string) []string {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var ans []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".kitty-session"); ok && !e.IsDir() {
			ans = append(ans, name)
		}
	}
	return ans
}

// Snapshot is everything the sidebar and the picker show, read at once.
type Snapshot struct {
	// Nil when nothing was loaded, for example because opening a worktree failed.
	Config *config.Config
	Spaces []Space
	// Sessions that belong to no space, see placeSessions.
	Others []Space
	// Roots of the spaces whose linked worktrees are hidden, and the GroupKey of each group whose spaces
	// are.
	Folded map[string]bool
	// The groups left out of the sidebar, by name, see LoadHidden.
	Hidden map[string]bool
	// How the rows are ordered: the sort mode and the worktrees' manual order, saved as the folded spaces
	// are, with kitty's focus times and statuses.
	Order Order
	// Sessions with a file in the sessions directory, to be restored from.
	Saved map[string]bool
	// Saved sessions that were suspended, see KeepSuspended.
	Suspended map[string]bool
	// Sessions the provider is keeping, with the mode each is listed as, see KeepClosing.
	Keeping map[string]KeepMode
	// Elsewhere are the sessions the other terminal has, which this one does not open, see package owners.
	Elsewhere map[string]bool
	Kitty     kitty.State
	// What git and gh say of each worktree, by GitKey.
	Git map[string]gitstate.State
	// The other hosts the config names, by name, see RemoteView.
	Remotes map[string]RemoteView
	// This machine's ad hoc spaces, see KeptSpace.
	AdHoc []KeptSpace
	// The worktrees being created or removed, by GitKey, another host's too, see placePending.
	Pending map[string]PendingOp
	// The provider's sessions no kitty window shows, by space, which is a repository's space's name or a
	// session's in no space; nil without a provider that lists them. Only the sidebar asks.
	Detached map[string]Detached
	// Every session the provider lists, those windows show too, for the hosts tab, see HostRows.
	Sessions []ProviderSession
	// What the session provider does, see Capabilities; nil without one.
	Caps Capabilities
	// The provider's spaces, nil without a provider that lists them. Only the sidebar asks.
	ProviderSpaces []string
	Err            error
}

// Load reads the config on every call, so edits show up without restarting every dock, and a broken
// config is returned as the snapshot's error rather than ending the sidebar. kspaces_watcher.py would
// otherwise keep replacing a dock that exits the moment it starts. kitty's state is seen from the window
// self, or term.FocusedPane.
func Load(self term.ID) Snapshot {
	return LoadShared().View(self)
}
