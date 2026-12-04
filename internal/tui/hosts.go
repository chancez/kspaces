package tui

import (
	"fmt"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/look"
)

// With other hosts the config names, the spaces list is by host: each host's row, then what the list
// would have of that host, see spaces.HostViews, this machine first. Each host's spaces are its copies, see
// docs/stories.md, and its detached sessions are under them alone.

// byHost is whether the spaces list is by host: when the config names other hosts.
func (m *sidebar) byHost() bool {
	return len(m.remotes) > 0
}

// hostRows are the rows by host: for each host, its row, then the rows the list's filters keep of what the
// host has, see listRows, left out while the host is folded. A host whose rows a filter leaves none of is
// left out whole, and a blank row goes between hosts.
func (m *sidebar) hostRows() []spaces.Row {
	var out []spaces.Row
	for _, v := range spaces.HostViews(m.others, m.listedOn(""), m.sessions, m.detached, m.remotes) {
		if v.Host != "" {
			v.Spaces = m.listedOn(v.Host)
		}
		rows := m.listRows(v.Host, v.Others, v.Spaces, v.Detached)
		if len(rows) == 0 && m.narrowed() {
			continue
		}
		if len(out) > 0 {
			out = append(out, spaces.Row{})
		}
		folded := m.hostsFolded[v.Host] && !m.filtering
		out = append(out, spaces.Row{ByHost: true, Host: v.Host, HostHeader: true, Folded: folded})
		if folded {
			continue
		}
		for _, r := range rows {
			if !r.Blank() {
				r.ByHost, r.Host = true, v.Host
			}
			out = append(out, r)
		}
	}
	return out
}

// toggleHost folds or unfolds host's part of the hosts tab.
func (m *sidebar) toggleHost(host string) {
	if m.hostsFolded == nil {
		m.hostsFolded = map[string]bool{}
	}
	if m.hostsFolded[host] {
		delete(m.hostsFolded, host)
	} else {
		m.hostsFolded[host] = true
	}
	if err := spaces.SaveHostsFolded(m.hostsFolded); err != nil {
		m.failed = err
	}
	m.setRows()
}

// tabTitle is the list's title.
func (m *sidebar) tabTitle() []look.Span {
	return []look.Span{look.Title("SPACES")}
}

// renderHostHeader draws row i, a host's row on the hosts tab, marked as its entry: its caret, its name,
// local for this machine, connecting until it first answers, unreachable when its server could not load, needs update when it runs another
// kspaces, config error when its config does not load there, and a rule across the rest, as it is
// the outermost of what the tab lists.
func (m *sidebar) renderHostHeader(i int) string {
	r, width, th := m.rows[i], m.contentWidth(), m.th
	spans := append(look.Mark(fmt.Sprintf(caretZone, i), look.Caret(r.Folded)...), look.Title(hostName(r.Host)))
	switch rv := m.remotes[r.Host]; {
	case rv.Outdated:
		spans = append(spans, look.Muted(" "), look.Outdated())
	case rv.Err != "":
		spans = append(spans, look.Muted(" "), look.Unreachable())
	case rv.ConfigErr != "":
		spans = append(spans, look.Muted(" "), look.ConfigError())
	case r.Host != "" && !rv.Loaded:
		spans = append(spans, look.Muted(" "), look.Connecting())
	}
	if rest := width - th.Width(spans...) - 1; rest > 0 {
		spans = append(spans, look.Muted(" "), th.GroupRule(rest))
	}
	surface := look.Plain
	if i == m.cursor && m.cursorShown() && !m.selecting {
		surface = look.Cursor
	}
	return th.DrawZone(fmt.Sprintf(entryZone, i), surface, width, th.Cut(width, spans...)...)
}

// unreachable is why host, another host the config names, cannot be acted on now: it has not answered yet,
// its server did not load, or runs another kspaces, see spaces.RemoteView.Err. Nil for this machine and a
// host that answers.
func unreachable(remotes map[string]spaces.RemoteView, host string) error {
	rv := remotes[host]
	switch {
	case host == "":
		return nil
	case rv.Err == "" && !rv.Loaded:
		return fmt.Errorf("%s has not answered yet", host)
	case rv.Err == "":
		return nil
	case rv.Outdated:
		return fmt.Errorf("%s needs update: %s", host, rv.Err)
	}
	return fmt.Errorf("%s is unreachable: %s", host, rv.Err)
}

// rowHost is the host r is of: its worktree's, else the host it is listed under, empty for this machine.
func rowHost(r spaces.Row) string {
	if r.Worktree != nil && r.Worktree.Host != "" {
		return r.Worktree.Host
	}
	return r.Host
}

// reaches is whether host is this machine or another host that answers.
func (m *sidebar) reaches(host string) bool {
	return unreachable(m.remotes, host) == nil
}

// cutOff is why a click or enter on row r does nothing: it would open what only its host, which does not
// answer, can, rather than switch to windows open here. Nil for a row that opens, and one that folds.
func (m *sidebar) cutOff(r spaces.Row) error {
	switch {
	case r.Space == nil || r.Group != nil || r.HostHeader || r.HiddenWorktrees || r.Worktree == nil:
		return nil
	case r.Tab != nil && !r.Kept, r.Tab == nil && m.isOpen(r.Worktree):
		return nil
	}
	return unreachable(m.remotes, rowHost(r))
}
