package tui

import (
	"maps"
	"path/filepath"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
)

// The spaces list's order: the sort mode every sidebar shares, and moving rows by hand.

// orderOn is the order host's rows are built in, "" for this machine's: the snapshot's, with host's
// groups and what is held of host's rows kept where it is. The order of linked worktrees is this
// machine's, saved by spaces.FoldKey, so another host's space at the same root has its own.
func (m *sidebar) orderOn(host string) spaces.Order {
	o := m.order
	o.Held, o.Groups = m.held[host], m.groupOrderOn(host)
	if host != "" {
		o.Worktrees = map[string][]string{}
		for _, s := range m.spacesOn(host) {
			if dirs, ok := m.order.Worktrees[spaces.FoldKey(host, s.Root)]; ok {
				o.Worktrees[s.Root] = dirs
			}
		}
	}
	return o
}

// sortMode is the sort mode the rows are in, the zero mode being manual.
func (m *sidebar) sortMode() spaces.SortMode {
	if m.order.Mode == "" {
		return spaces.SortManual
	}
	return m.order.Mode
}

// setSort orders the rows by mode, in every sidebar, letting go of any order held. The cursor stays on
// its row, wherever that goes.
func (m *sidebar) setSort(mode spaces.SortMode) {
	m.order.Mode, m.held = mode, nil
	if err := spaces.SaveSort(mode); err != nil {
		m.failed = err
	}
	m.setRows()
	m.scrollToCursor()
}

// openSortMenu opens the spaces list's menu, of the sort button, the title and the list's empty rows,
// drawn from screen row y: the sort modes, the one chosen now marked and selected, the attention, open
// and suspended filters, each marked while it is on, and, of the host whose part of the list y is in, see
// hostAt, each group, marked while it is shown, and what makes a space or a group there.
func (m *sidebar) openSortMenu(y int) {
	host := m.hostAt(y)
	targets := []interact.Target[*sidebar]{theSort.Target(sortSubject{}), theSpacesMenu.Target(spacesSubject{host: host})}
	for _, name := range m.groupNamesOn(host) {
		targets = append(targets, theGroups.Target(groupFilterSubject{host: host, name: name}))
	}
	targets = append(targets, theNewGroup.Target(newGroupSubject{host: host}))
	m.openMenu(y, targets...)
	if m.menu == nil {
		return
	}
	m.menu.chosen = map[int]bool{}
	for i, it := range m.menu.items {
		switch {
		case it.Is(sortActions[m.sortMode()]):
			m.menu.chosen[i], m.menu.sel = true, i
		case it.Is(actAttentionItem):
			m.menu.chosen[i] = m.attending
		case it.Is(actOpenItem):
			m.menu.chosen[i] = m.openOnly
		case it.Is(actAwakeItem):
			m.menu.chosen[i] = m.awakeOnly
		case it.Is(actShowGroup):
			m.menu.chosen[i] = !m.hidden[hiddenKey(host, it.Title)]
		}
	}
}

// arrangement is an order of the spaces, and of each one's linked worktrees, as the rows show it or as a
// move will leave it.
type arrangement struct {
	// host is whose spaces they are, empty for this machine.
	host string
	// The sessions in no space, which do not move but are held where they are with the rest.
	others []string
	// Each group's spaces together, as BuildRows lists them, by spaces.Space.Key, and the hidden spaces,
	// which are listed apart and do not move.
	roots  []string
	hidden []string
	// By key: the group of each space, and its linked worktrees.
	groups map[string]string
	linked map[string][]spaces.Worktree
}

// shownOn is the order host's rows are in, "" for this machine's, folded spaces' worktrees too, and
// folded and hidden groups' spaces.
func (m *sidebar) shownOn(host string) arrangement {
	a := arrangement{host: host, groups: map[string]string{}, linked: map[string][]spaces.Worktree{}}
	o := m.orderOn(host)
	o.Groups = m.order.Groups
	others := m.others
	if host != "" {
		o.Groups, others = m.remotes[host].Groups, nil
	}
	for _, r := range spaces.BuildRows(others, m.spacesOn(host), nil, nil, o) {
		switch {
		// A hidden worktree does not move, as a hidden space does not, and its row is none.
		case r.Space == nil || r.Missing || r.HiddenWorktrees || r.Hidden:
		case r.Other && !r.AdHoc:
			a.others = append(a.others, r.Worktree.Session)
		case r.Main && r.Space.Hidden:
			a.hidden = append(a.hidden, r.Space.Key())
			a.groups[r.Space.Key()] = r.Space.Group
		case r.Main:
			a.roots = append(a.roots, r.Space.Key())
			a.groups[r.Space.Key()] = r.Space.Group
		default:
			a.linked[r.Space.Root] = append(a.linked[r.Space.Root], *r.Worktree)
		}
	}
	return a
}

// spacesOn are host's spaces, "" for this machine's, as the sidebar has them.
func (m *sidebar) spacesOn(host string) []spaces.Space {
	if host == "" {
		return m.spaces
	}
	return m.remotes[host].Spaces
}

// setSpacesOn makes list host's spaces, as a move leaves them before its server says.
func (m *sidebar) setSpacesOn(host string, list []spaces.Space) {
	if host == "" {
		m.spaces = list
		return
	}
	rv := m.remotes[host]
	rv.Spaces = list
	remotes := maps.Clone(m.remotes)
	remotes[host] = rv
	m.remotes = remotes
}

// keys are the spaces of a, the hidden ones last, as BuildRows lists them.
func (a arrangement) keys() []string {
	return slices.Concat(a.roots, a.hidden)
}

// held ranks everything in a for spaces.Order.Held.
func (a arrangement) held() map[string]int {
	h := map[string]int{}
	for i, s := range a.others {
		h[s] = i
	}
	for i, root := range a.keys() {
		h[root] = i
	}
	for _, wts := range a.linked {
		for i, wt := range wts {
			h[wt.Session] = i
		}
	}
	return h
}

// movable reports whether a row can be moved by hand: a space, this machine's or another host's, but a
// hidden one, or a linked worktree within its space, but a hidden one. Sessions in no space keep their
// names' order, and a missing worktree stays last.
func movable(r spaces.Row) bool {
	return r.Space != nil && r.Tab == nil && (!r.Other || r.AdHoc) && !r.Missing && (r.Main && !r.Space.Hidden || !r.Main && !r.Hidden && r.Worktree != nil)
}

// place is where r is in a, and how many it is among: a space among the spaces of its group, a linked
// worktree among its space's. -1 when a does not have it.
func (a arrangement) place(r spaces.Row) (int, int) {
	if r.Main {
		start, n := a.group(r.Space.Key())
		return slices.Index(a.roots[start:start+n], r.Space.Key()), n
	}
	wts := a.linked[r.Space.Root]
	return slices.IndexFunc(wts, func(wt spaces.Worktree) bool { return wt.Session == r.Worktree.Session }), len(wts)
}

// group is where the spaces of root's group start in a.roots, and how many there are; none when a does
// not have root.
func (a arrangement) group(root string) (start, n int) {
	g, ok := a.groups[root]
	if !ok {
		return 0, 0
	}
	start = slices.IndexFunc(a.roots, func(r string) bool { return a.groups[r] == g })
	for start+n < len(a.roots) && a.groups[a.roots[start+n]] == g {
		n++
	}
	return start, n
}

// move is a with r moved to place to among its own, a copy.
func (a arrangement) move(r spaces.Row, to int) arrangement {
	from, n := a.place(r)
	if from < 0 {
		return a
	}
	to = min(max(to, 0), n-1)
	out := arrangement{host: a.host, others: a.others, roots: a.roots, hidden: a.hidden, groups: a.groups, linked: maps.Clone(a.linked)}
	if r.Main {
		start, _ := a.group(r.Space.Key())
		out.roots = moved(a.roots, start+from, start+to)
	} else {
		out.linked[r.Space.Root] = moved(a.linked[r.Space.Root], from, to)
	}
	return out
}

// regroup is a with the space of r moved into group, at place to among its spaces, a copy.
func (a arrangement) regroup(r spaces.Row, group string, to int) arrangement {
	root := r.Space.Key()
	out := arrangement{host: a.host, others: a.others, hidden: a.hidden, groups: maps.Clone(a.groups), linked: a.linked}
	out.roots = slices.DeleteFunc(slices.Clone(a.roots), func(x string) bool { return x == root })
	out.groups[root] = group
	start, n := out.block(group)
	out.roots = slices.Insert(out.roots, start+min(max(to, 0), n), root)
	return out
}

// block is where the spaces of group start in a.roots, and how many there are. A group none is in yet
// starts where BuildRows would list it: no group first, any other last.
func (a arrangement) block(group string) (start, n int) {
	start = slices.IndexFunc(a.roots, func(r string) bool { return a.groups[r] == group })
	switch {
	case start < 0 && group == "":
		return 0, 0
	case start < 0:
		return len(a.roots), 0
	}
	for start+n < len(a.roots) && a.groups[a.roots[start+n]] == group {
		n++
	}
	return start, n
}

// moved is a copy of s with its item from at to.
func moved[T any](s []T, from, to int) []T {
	return slices.Insert(slices.Delete(slices.Clone(s), from, from+1), to, s[from])
}

// dirs names the worktrees by directory, as the saved order does.
func dirs(wts []spaces.Worktree) []string {
	var ans []string
	for _, wt := range wts {
		ans = append(ans, filepath.Base(wt.Path))
	}
	return ans
}

// keep makes a, the order after moving r, the manual order, in every sidebar: the spaces', with the group
// a space was moved into, on their host's server, see spaces.SpaceEdit, and this machine's linked
// worktrees' in the state directory. Moving in an automatic mode switches to manual, from the order shown,
// so every space's worktrees are saved as they are shown. The rows show a at once, and a fresh load
// follows for what the server now says; what it refuses puts the rows back. Another host's server is
// asked in the background, as it is reached over ssh.
func (m *sidebar) keep(a arrangement, r spaces.Row) tea.Cmd {
	automatic := m.sortMode() != spaces.SortManual
	own := m.spacesOn(a.host)
	order := spaces.Order{Groups: m.order.Groups}
	if a.host != "" {
		order.Groups = m.remotes[a.host].Groups
	}
	// The order as the manual mode shows it, each group's spaces together: a move that leaves it as it is,
	// as of a worktree, need not be saved.
	var listed []string
	for _, row := range spaces.BuildRows(nil, own, nil, nil, order) {
		if row.Main {
			listed = append(listed, row.Space.Key())
		}
	}
	var remote tea.Cmd
	regrouped := r.Main && a.groups[r.Space.Key()] != r.Space.Group
	if regrouped || !slices.Equal(a.keys(), listed) {
		e := spaces.SpaceEdit{Op: spaces.EditArrange, Keys: a.keys(), Configs: m.configuredOn(a.host), Groups: a.groups}
		if a.host == "" {
			if err := m.editSpaces(e); err != nil {
				m.failed, m.held = err, nil
				m.setRows()
				return nil
			}
		} else {
			remote = m.remoteEdit(a.host, e)
		}
		byKey := map[string]spaces.Space{}
		for _, s := range own {
			if g, ok := a.groups[s.Key()]; ok {
				s.Group = g
			}
			byKey[s.Key()] = s
		}
		moved := make([]spaces.Space, 0, len(a.keys()))
		for _, key := range a.keys() {
			moved = append(moved, byKey[key])
		}
		m.setSpacesOn(a.host, moved)
	}
	// Linked worktrees' order is this machine's, every host's by spaces.FoldKey. Moving in an automatic
	// mode switches every host's rows to manual, so all of their worktrees are saved as shown.
	saved := maps.Clone(m.order.Worktrees)
	if saved == nil {
		saved = map[string][]string{}
	}
	hosts := []string{a.host}
	if automatic {
		hosts = m.hostNames()
	}
	for _, host := range hosts {
		shown := a
		if host != a.host {
			shown = m.shownOn(host)
		}
		for root, wts := range shown.linked {
			if automatic || !r.Main && root == r.Space.Root {
				saved[spaces.FoldKey(host, root)] = dirs(wts)
			}
		}
	}
	if !maps.EqualFunc(saved, m.order.Worktrees, slices.Equal) {
		if err := spaces.SaveOrder(saved); err != nil {
			m.failed = err
		}
		m.order.Worktrees = saved
	}
	m.held = nil
	if automatic {
		m.order.Mode = spaces.SortManual
		if err := spaces.SaveSort(spaces.SortManual); err != nil {
			m.failed = err
		}
	}
	m.setRows()
	m.scrollToCursor()
	if a.host != "" {
		return remote
	}
	p, self := m.poller, m.self
	return func() tea.Msg { return p.Poll().View(self) }
}

// moveRow moves the cursor's row by delta among its own, as dragging it does: K and J. A group's header
// moves the group among its host's.
func (m *sidebar) moveRow(delta int) tea.Cmd {
	if !m.narrowed() && m.cursor >= 0 && m.cursor < len(m.rows) && m.rows[m.cursor].Group != nil && !m.rows[m.cursor].Group.Hidden {
		r := m.rows[m.cursor]
		names := m.groupNamesOn(r.Host)
		from := slices.Index(names, r.Group.Name)
		if from < 0 || from+delta < 0 || from+delta >= len(names) {
			return nil
		}
		return m.keepGroups(r.Host, moved(names, from, from+delta))
	}
	if m.narrowed() || m.cursor < 0 || m.cursor >= len(m.rows) || !movable(m.rows[m.cursor]) {
		return nil
	}
	r := m.rows[m.cursor]
	a := m.shownOn(r.Host)
	from, n := a.place(r)
	if from < 0 || from+delta < 0 || from+delta >= n {
		return nil
	}
	return m.keep(a.move(r, from+delta), r)
}

// keepOrder holds the order the rows show while the mouse is pressed on one or a menu is open, so a
// refresh, as in an automatic sort mode, does not move rows from under it, and lets go after. A drag holds
// the order it moves to itself.
func (m *sidebar) keepOrder() {
	switch {
	case m.press != nil || m.menu != nil:
		if m.held == nil {
			m.held = map[string]map[string]int{}
			for _, host := range m.hostNames() {
				m.held[host] = m.shownOn(host).held()
			}
		}
	default:
		m.held = nil
	}
}

// hostNames are the hosts the rows are of: this machine, "", then each other host the config names.
func (m *sidebar) hostNames() []string {
	return append([]string{""}, slices.Sorted(maps.Keys(m.remotes))...)
}

// holding is what is held with a, which a drag moves to: a's host's rows as a has them, the other hosts'
// as they are held now.
func (m *sidebar) holding(a arrangement) map[string]map[string]int {
	held := maps.Clone(m.held)
	if held == nil {
		held = map[string]map[string]int{}
	}
	held[a.host] = a.held()
	return held
}

// hostAt is the host whose part of the list screen row y is in, on the list by host: the host of the row
// there or of the last before it; this machine above the list or when the list is not by host.
func (m *sidebar) hostAt(y int) string {
	if !m.byHost() {
		return ""
	}
	for i := min(m.rowAtY(y), len(m.rows)-1); i >= 0; i-- {
		if r := m.rows[i]; !r.Blank() {
			return r.Host
		}
	}
	return ""
}

// onHost is title, of what acts on host, named after the host on the list by host, where which host it
// acts on is not otherwise plain.
func (m *sidebar) onHost(title, host string) string {
	if !m.byHost() {
		return title
	}
	return title + " on " + hostName(host)
}

// groupOrderOn is the order of host's groups, "" for this machine's, as a header being dragged leaves it.
func (m *sidebar) groupOrderOn(host string) []string {
	if m.press != nil && m.press.groups != nil && m.press.groups.host == host {
		return m.press.groups.names
	}
	if host == "" {
		return m.order.Groups
	}
	return m.remotes[host].Groups
}

// groupNamesOn are host's groups as the rows list them, empty ones too.
func (m *sidebar) groupNamesOn(host string) []string {
	return spaces.Order{Groups: m.groupOrderOn(host)}.GroupNames(m.spacesOn(host))
}

// keepGroups makes names the order of host's groups, on its server, in the background for another
// host's, as for its spaces, see keep. The rows show it at once, the cursor on the group it was on.
func (m *sidebar) keepGroups(host string, names []string) tea.Cmd {
	e := spaces.SpaceEdit{Op: spaces.EditOrderGroups, Names: names}
	var cmd tea.Cmd
	if host == "" {
		if err := m.editSpaces(e); err != nil {
			m.failed = err
			m.setRows()
			return nil
		}
		m.order.Groups = names
		p, self := m.poller, m.self
		cmd = func() tea.Msg { return p.Poll().View(self) }
	} else {
		rv := m.remotes[host]
		rv.Groups = names
		remotes := maps.Clone(m.remotes)
		remotes[host] = rv
		m.remotes = remotes
		cmd = m.remoteEdit(host, e)
	}
	m.setRows()
	m.scrollToCursor()
	return cmd
}

// remoteEdit has another host do e, queued now, after what was asked of it before, so quick moves land in
// order, and is what waits for it: the poll after, which has it, or why it failed.
func (m *sidebar) remoteEdit(host string, e spaces.SpaceEdit) tea.Cmd {
	done, p, self := queueEdit(m.poller, host, e), m.poller, m.self
	return func() tea.Msg {
		if err := <-done; err != nil {
			return failedMsg{err}
		}
		return p.Poll().View(self)
	}
}

// queueEdit is spaces.Poller.EditRemote, which tests watch.
var queueEdit = func(p *spaces.Poller, host string, e spaces.SpaceEdit) <-chan error { return p.EditRemote(host, e) }

// editOn is spaces.EditOn.
var editOn = spaces.EditOn

// editSpaces has this machine's server change the spaces and groups it keeps, see spaces.SpaceEdit.
func (m *sidebar) editSpaces(e spaces.SpaceEdit) error {
	return spaces.ThisHost().EditSpaces(e)
}

// configuredOn are the roots of host's configured spaces, "" for this machine's: those its server keeps
// no repository of, which an arrangement places there.
func (m *sidebar) configuredOn(host string) []string {
	kept := m.cfg.Kept
	if host != "" {
		kept = nil
		for _, a := range m.remotes[host].AdHoc {
			if a.Root != "" && !a.Config {
				kept = append(kept, a.Root)
			}
		}
	}
	var out []string
	for _, s := range m.spacesOn(host) {
		if s.Root != "" && !slices.Contains(kept, s.Root) {
			out = append(out, s.Root)
		}
	}
	return out
}
