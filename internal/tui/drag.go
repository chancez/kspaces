package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
)

// Dragging a row of the spaces list moves it, as K and J do: a space among the spaces, into another group
// on a row of it, a linked worktree among its space's. A left press on a row is held until its release:
// let go on the row, it is a click and opens the row; moved onto another row, it drags. The rows show the
// order the drag will leave as it goes, the dragged row lit, and the release keeps it. esc or a right
// click puts them back.

// press is a left press on a row of the spaces list, until its release.
type press struct {
	row spaces.Row
	key string
	// drag is the order the rows will be left in, nil until the mouse moves off the row.
	drag *arrangement
	// groups is the order of the groups a group's header dragged leaves, nil until it moves off its row.
	groups *groupOrder
	// In the select mode the press paints rather than drags, see paint; nil when it does not.
	paint *paint
}

// groupOrder is an order of host's groups, empty for this machine's.
type groupOrder struct {
	host  string
	names []string
}

// dragging reports whether r is the row being dragged.
func (m *sidebar) dragging(r spaces.Row) bool {
	return m.press != nil && (m.press.drag != nil || m.press.groups != nil) && rowKey(r) == m.press.key
}

// dragGroupTo moves the group whose header was pressed on to where the mouse is, on row i: before the
// group of the header or the space it is on, first on a space in no group or above the list, last below
// it. The rows show the order as it goes.
func (m *sidebar) dragGroupTo(i int) {
	p := m.press
	host := p.row.Host
	if p.groups == nil {
		if i >= 0 && i < len(m.rows) && rowKey(m.rows[i]) == p.key {
			return
		}
		p.groups = &groupOrder{host: host, names: m.groupNamesOn(host)}
		m.unhover()
	}
	names := p.groups.names
	from := slices.Index(names, p.row.Group.Name)
	to := 0
	switch {
	case from < 0:
		return
	case i >= len(m.rows):
		to = len(names) - 1
	case i >= 0:
		r := m.rows[i]
		if r.Host != host {
			return
		}
		g := ""
		if r.Group != nil {
			g = r.Group.Name
		} else if r.Space != nil {
			g = r.Space.Group
		}
		if j := slices.Index(names, g); j >= 0 {
			to = j
		}
	}
	if to == from {
		return
	}
	p.groups.names = moved(names, from, to)
	m.setRows()
}

// rowAtY is the index of the spaces row drawn at screen row y: -1 above the list, len(m.rows) below it.
func (m *sidebar) rowAtY(y int) int {
	switch {
	case y < headerRows:
		return -1
	case y >= headerRows+m.layout().spaces:
		return len(m.rows)
	}
	return min(m.offset+y-headerRows, len(m.rows))
}

// dragTo moves the row pressed on to where the mouse is, at screen row y, once it is off the row. In the
// select mode nothing moves, and a press that ticked its row paints instead.
func (m *sidebar) dragTo(y int) {
	p := m.press
	if p != nil && p.paint != nil {
		m.paintTo(y)
		return
	}
	if p != nil && p.row.Group != nil && !p.row.Group.Hidden && !m.selecting && !m.narrowed() {
		m.dragGroupTo(m.rowAtY(y))
		return
	}
	if p == nil || m.selecting || m.narrowed() || !movable(p.row) {
		return
	}
	i := m.rowAtY(y)
	if p.drag == nil {
		if i >= 0 && i < len(m.rows) && rowKey(m.rows[i]) == p.key {
			return
		}
		a := m.shownOn(p.row.Host)
		p.drag = &a
		m.unhover()
	}
	group, to, on, ok := m.dropAt(i)
	if !ok {
		return
	}
	var next arrangement
	if key := p.row.Space.Key(); p.row.Main && group != p.drag.groups[key] {
		next = p.drag.regroup(p.row, group, to)
	} else if from, _ := p.drag.place(p.row); from != to {
		next = p.drag.move(p.row, to)
	} else {
		return
	}
	// Moving past a row taller than the dragged one would leave the mouse on it, which would move the
	// dragged one back: wait for the mouse to go further.
	if on != "" {
		was, held := *p.drag, m.held
		*p.drag, m.held = next, m.holding(next)
		rows := m.computeRows()
		*p.drag, m.held = was, held
		if i >= 0 && i < len(rows) && dragItem(rows[i], p.row) == on {
			return
		}
	}
	*p.drag = next
	m.held = m.holding(next)
	m.setRows()
}

// listedOn are host's spaces, "" for this machine's, as the rows show them: while a drag moves one of
// them into another group, in it.
func (m *sidebar) listedOn(host string) []spaces.Space {
	if m.press == nil || m.press.drag == nil || m.press.drag.host != host {
		return m.spacesOn(host)
	}
	return m.regrouped(*m.press.drag)
}

// regrouped are a's host's spaces in the groups a says: as they are when a moves none into another, else
// a copy.
func (m *sidebar) regrouped(a arrangement) []spaces.Space {
	own := m.spacesOn(a.host)
	var out []spaces.Space
	for i, s := range own {
		if g, ok := a.groups[s.Key()]; ok && g != s.Group {
			if out == nil {
				out = slices.Clone(own)
			}
			out[i].Group = g
		}
	}
	if out == nil {
		return own
	}
	return out
}

// dropAt is where the dragged row goes with the mouse on row i: for a space, the group, on a space's row
// that space's, on a group's header that group, first in it, on a session in no space no group, first,
// and above or below the list the first or the last group; for a worktree, its space's. Then the place
// among its own there, and what the mouse is on that it moves past: a space's root or a worktree's
// session, empty for none.
func (m *sidebar) dropAt(i int) (group string, to int, on string, ok bool) {
	p := m.press
	// The rows of the dragged row's host alone: another host's spaces are its own.
	if i >= 0 && i < len(m.rows) && (m.rows[i].Host != p.drag.host || m.rows[i].HostHeader) {
		return "", 0, "", false
	}
	if p.row.Main {
		var first, last *spaces.Space
		for _, r := range m.rows {
			if r.Space != nil && (!r.Other || r.AdHoc) && !r.Space.Hidden && r.Host == p.drag.host {
				if first == nil {
					first = r.Space
				}
				last = r.Space
			}
		}
		switch {
		case first == nil:
			return "", 0, "", false
		case i < 0:
			return first.Group, 0, "", true
		case i >= len(m.rows):
			_, n := p.drag.block(last.Group)
			return last.Group, n, "", true
		}
		switch r := m.rows[i]; {
		// The hidden spaces do not move, and a space is hidden by Hide rather than by a drag.
		case r.Blank() || r.Group != nil && r.Group.Hidden || r.Space != nil && r.Space.Hidden:
			return "", 0, "", false
		case r.Group != nil:
			return r.Group.Name, 0, "", true
		case r.Other && !r.AdHoc || r.Space == nil:
			return "", 0, "", true
		default:
			to, _ := p.drag.place(spaces.Row{Space: r.Space, Main: true})
			return r.Space.Group, to, r.Space.Key(), true
		}
	}
	root := p.row.Space.Root
	group = p.row.Space.Group
	last := len(p.drag.linked[root]) - 1
	if i >= 0 && i < len(m.rows) && dragItem(m.rows[i], spaces.Row{Main: true}) == root {
		switch r := m.rows[i]; {
		case r.Main:
			return group, 0, "", true
		case r.Missing:
			return group, last, "", true
		default:
			to, _ := p.drag.place(r)
			return group, to, r.Worktree.Session, true
		}
	}
	for j := 0; j < len(m.rows) && j < i; j++ {
		if m.rows[j].Host == p.drag.host && dragItem(m.rows[j], spaces.Row{Main: true}) == root {
			return group, last, "", true
		}
	}
	return group, 0, "", true
}

// dragItem is what r is among what dragged moves among: a space's key, or a worktree's session.
func dragItem(r, dragged spaces.Row) string {
	switch {
	case r.Space == nil || r.Other && !r.AdHoc || r.Tab != nil:
		return ""
	case dragged.Main:
		return r.Space.Key()
	case r.Worktree != nil:
		return r.Worktree.Session
	}
	return ""
}

// release ends the press: a drag keeps the order it moved to, and a click opens its row when let go on it,
// or folds the group of a group's header, which has nothing to open. In the select mode the press did all
// there is to do.
func (m *sidebar) release(x, y int) tea.Cmd {
	p := m.press
	m.press = nil
	switch {
	case p == nil, p.paint != nil, m.selecting:
		return nil
	case p.drag != nil:
		return m.keep(*p.drag, p.row)
	case p.groups != nil:
		return m.keepGroups(p.groups.host, p.groups.names)
	}
	i, ok := m.clickedEntry(x, y)
	m.unhover()
	if !ok || i >= len(m.rows) || rowKey(m.rows[i]) != p.key {
		return nil
	}
	m.cursor = i
	if err := m.cutOff(m.rows[i]); err != nil {
		m.failed = err
		return nil
	}
	t, _ := m.entryTarget(i)
	return runFirst(m, t, actOpenWorktree, actOpenTab, actFoldGroup, actUnfoldGroup, actFoldHidden, actUnfoldHidden, actFoldHiddenWorktrees, actUnfoldHiddenWorktrees, actFoldHost, actUnfoldHost)
}

// cancelPress lets go of the press, and puts the rows back where a drag found them.
func (m *sidebar) cancelPress() {
	dragged := m.press != nil && m.press.drag != nil
	m.press, m.held = nil, nil
	if dragged {
		m.setRows()
	}
}
