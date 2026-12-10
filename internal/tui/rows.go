package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/chancez/kspaces/internal/gitstate"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/status"
	"github.com/chancez/kspaces/internal/term"
	"github.com/chancez/kspaces/internal/tui/look"
)

// Zones the sidebar marks what it draws with, so a click finds what is there.
const (
	// entryZone is entry i of the cursor's list: a row of the spaces list or a status entry, all of it.
	entryZone = "entry:%d"
	// caretZone is the fold caret of row i.
	caretZone = "caret:%d"
	// menuZone is item i of the context menu.
	menuZone = "menu:%d"
	// popupZone is the hover popup, all of it.
	popupZone = "popup"
	// addZone is the button on the SPACES title that makes a space.
	addZone = "add"
	// sortZone is the button on the SPACES title that shows and changes the sort mode.
	sortZone = "sort"
	// attentionZone is the button on the SPACES title that turns the attention filter on and off.
	attentionZone = "attention"
	// pickZone is the button on the SPACES title that opens the picker.
	pickZone = "pick"
)

// rowSessions are the worktrees a row stands for: its own, for a folded space all of the space's, missing
// ones too, for a folded group's header all of its spaces', and none for a host's row.
func rowSessions(r spaces.Row) []spaces.Worktree {
	switch {
	case r.HostHeader, r.Tab != nil:
		// A host's row, folded or not, is no space's, and a tab's is of its worktree's row.
		return nil
	case r.HiddenWorktrees && r.Folded:
		var ans []spaces.Worktree
		for _, h := range r.Space.HiddenRows() {
			ans = append(ans, *h.Worktree)
		}
		return ans
	case r.HiddenWorktrees:
		return nil
	case r.Group != nil && r.Folded:
		var ans []spaces.Worktree
		for _, s := range r.Group.Spaces {
			ans = slices.Concat(ans, s.Worktrees, s.Missing)
		}
		return ans
	case r.Group != nil:
		return nil
	case r.Folded:
		return slices.Concat(r.Space.Worktrees, r.Space.Missing)
	case r.Worktree != nil:
		return []spaces.Worktree{*r.Worktree}
	}
	return nil
}

func rowHolds(r spaces.Row, session string) bool {
	for _, wt := range rowSessions(r) {
		if wt.Session == session {
			return true
		}
	}
	return false
}

// renderRow draws row i of the spaces list, marked as its entry: the fold caret, or as wide a blank, which
// indents linked worktrees under their space, its box in the select mode, then the row's icon and its
// name. The icon says what the row is, and is replaced by the most urgent status of its sessions' windows;
// see look.RowIcon. A missing worktree has the gone marker and `gone` for its branch, faint only once its
// session has no windows. A suspended session has the suspended marker, and one being suspended or closed
// says so until it is. A worktree with no windows whose provider sessions still run has the running
// marker and is not faint: closed here, its work goes on. One whose sessions are all shelved is suspended. A worktree being created or removed has the pending marker, over its status.
func (m *sidebar) renderRow(i int) string {
	r, width, th := m.rows[i], m.contentWidth(), m.th
	switch {
	case r.Group != nil:
		return m.renderHeader(i)
	case r.HostHeader:
		return m.renderHostHeader(i)
	case r.Space == nil:
		return th.Draw(look.Plain, width)
	case r.HiddenWorktrees:
		return m.renderHiddenWorktrees(i)
	case r.Tab != nil:
		return m.renderTab(i)
	}
	kind, label := look.RowSpace, look.Space(*r.Space)
	switch {
	// A session in no space, another host's too, is one by its name.
	case r.Other:
		kind, label = look.RowOther, look.OtherSession(*r.Space)
	case r.Absent():
		kind, label = look.RowWorktree, look.MissingWorktree(r)
	case !r.Main:
		kind, label = look.RowWorktree, look.Worktree(*r.Worktree)
	}
	// A folded space stands for all its worktrees: it is current, open or in a state if any of them is.
	current, open, state := false, false, ""
	for _, wt := range rowSessions(r) {
		current = current || wt.Session == m.kitty.Current
		open = open || m.isOpen(&wt)
		if s := status.OfSession(m.kitty.Statuses, wt.Session); status.Urgency(s) > status.Urgency(state) {
			state = s
		}
	}
	running, shelved := spaces.SessionCounts(r.Sessions)
	background := !open && running > 0
	icon := look.RowIcon(kind, state, open, r.Worktree == nil)
	switch {
	case !open && r.Worktree != nil && m.isOpening(r.Worktree.Session):
		icon = look.OpeningMarker()
	case m.isBusy(r):
		icon = look.PendingMarker(m.busy[spaces.GitKey(*r.Worktree)] == spaces.PendingRemove)
	case r.Missing && state == "":
		icon = look.DimIf(!open, look.GoneMarker(open)...)
	case state == "" && r.Worktree != nil && m.keeping[r.Worktree.Session] != "":
		icon = look.KeepingMarker(m.keeping[r.Worktree.Session] == spaces.KeepSuspending)
	case !open && r.Worktree != nil && m.elsewhere[r.Worktree.Session]:
		icon = look.ElsewhereMarker()
	case state == "" && background:
		icon = look.RunningMarker()
	case state == "" && !open && r.Worktree != nil && (m.suspended[r.Worktree.Session] || shelved > 0):
		icon = look.SuspendedMarker()
	case state == "" && r.Worktree != nil:
		icon = look.DimIf(!open, icon...)
	}
	// The sidebar's own session's row is marked at its edge, its caret in the accent when it has one, and
	// its name bold, rather than drawn as a bar, which would read as the cursor's. No caret while
	// filtering, which ignores folds, so it would fold what the list does not show.
	caret := []look.Span{look.NoCaret()}
	folds := r.Main && !r.Other && r.Space.HasLinked() && !m.filtering
	switch {
	case folds && current:
		caret = look.Mark(fmt.Sprintf(caretZone, i), look.CurrentCaret(r.Folded)...)
	case folds:
		caret = look.Mark(fmt.Sprintf(caretZone, i), look.Caret(r.Folded)...)
	case current:
		caret = look.CurrentEdge()
	}
	if current {
		label = label.With(look.Strong)
	}
	// A hidden space's rows are faint too, so what is under the hidden spaces' header reads as put away; the
	// icon still says what is open. So is a row a click on does nothing but say its host does not answer,
	// its branch and icon included.
	cut := m.cutOff(r) != nil
	faint := !open && !background || r.Space.Hidden || r.Hidden || cut
	if cut {
		icon = look.DimIf(true, icon...)
	}
	head := slices.Concat(hiddenIndent(r), caret, m.box(i), icon)
	room := max(width-th.Width(head...), 0)
	// The git state takes the right end, after a space, and the branch what is left between. A space whose
	// own config is not in use says so there instead, on its own row.
	gitRow := r.Worktree != nil && !r.Folded && !r.Other && !r.Absent()
	var pieces gitRowPieces
	if gitRow {
		pieces = gitPieces(m.git[spaces.GitKey(*r.Worktree)])
	}
	// The name gives way to the changes and the PR, its checks and review included, down to labelFloor
	// cells, so a long name does not hide them. Ahead and behind get only what the name leaves.
	nameRoom := room
	if gitRow {
		kept := pieces
		kept[pieceAheadBehind] = nil
		if w := th.Width(m.fitGit(kept, room-min(th.Width(label), labelFloor)-1)...); w > 0 {
			nameRoom = room - w - 1
		}
	}
	spans := append(head, look.DimIf(faint, th.Cut(nameRoom, label)...)...)
	rest := width - th.Width(spans...)
	var git []look.Span
	switch {
	case r.Main && !r.Other && (r.Space.Untrusted || r.Space.ConfigErr != nil):
		git = look.DimIf(faint, m.configSpans(*r.Space, rest-1)...)
	case gitRow:
		git = look.DimIf(faint, m.fitGit(pieces, rest-1)...)
	}
	if w := th.Width(git...); w > 0 {
		rest -= w + 1
	}
	switch {
	case r.Missing && rest > 2:
		spans = append(append(spans, look.Muted(" ")), look.DimIf(faint, th.Cut(rest-1, look.Gone())...)...)
	case r.Worktree != nil && r.Worktree.Branch != "" && rest > 2:
		spans = append(append(spans, look.Muted(" ")), look.DimIf(cut, th.Cut(rest-1, look.Branch(*r.Worktree))...)...)
	}
	if len(git) > 0 {
		pad := look.Default(strings.Repeat(" ", max(width-th.Width(spans...)-th.Width(git...), 1)))
		spans = append(append(spans, pad), git...)
	}
	// A highlighted row is drawn on a surface across its whole width, so it reads as one bar. So is the row
	// whose popup shows, heading it.
	surface := look.Plain
	if m.dragging(r) || i == m.cursor && m.cursorShown() && !m.selecting || m.hoverShown && rowKey(r) == m.hoverRow {
		surface = look.Cursor
	}
	return th.DrawZone(fmt.Sprintf(entryZone, i), surface, width, spans...)
}

// hiddenIndent sets a hidden space's rows in from the hidden spaces' header, so they read as under it.
func hiddenIndent(r spaces.Row) []look.Span {
	if r.Space == nil || !r.Space.Hidden {
		return nil
	}
	return []look.Span{look.Default("  ")}
}

// renderTab draws row i, a tab of its worktree's session, marked as its entry: set in under the worktree's
// row, its icon, by what runs in it or its window's status, and its title, bold and marked at the edge for
// the sidebar's own tab.
func (m *sidebar) renderTab(i int) string {
	r, width, th := m.rows[i], m.contentWidth(), m.th
	current := r.Worktree.Session == m.kitty.Current && r.Tab.Window == m.kitty.Home
	edge := []look.Span{look.NoCaret()}
	if current {
		edge = look.CurrentEdge()
	}
	icon := look.TabIcon(r.Tab.Program, windowState(m.kitty.Statuses, r.Tab.Window))
	title := []look.Span{look.TabTitle(r.Tab.Title, current)}
	// A tab its host keeps of a copy with no windows here is faint, as a session closed here is: it opens
	// with the copy.
	if r.Kept {
		icon, title = look.DimIf(true, look.TabIcon(r.Tab.Program, "")...), look.DimIf(true, title...)
	}
	head := slices.Concat(hiddenIndent(r), edge, []look.Span{look.Default("  ")}, icon)
	spans := append(head, th.Cut(max(width-th.Width(head...), 0), title...)...)
	surface := look.Plain
	if i == m.cursor && m.cursorShown() && !m.selecting {
		surface = look.Cursor
	}
	return th.DrawZone(fmt.Sprintf(entryZone, i), surface, width, spans...)
}

// windowState is the state of the status entry of the window id, empty for none.
func windowState(statuses []status.Status, id term.ID) string {
	for _, s := range statuses {
		if s.Window == id {
			return s.State
		}
	}
	return ""
}

// renderHiddenWorktrees draws row i, a space's hidden worktrees' row, marked as its entry, under the
// space's others: its box in the select mode, its fold caret, set in with the worktrees, but while
// filtering, and how many there are, muted. Folded, it is marked as the sidebar's own session's row while that session is one of them.
func (m *sidebar) renderHiddenWorktrees(i int) string {
	r, width, th := m.rows[i], m.contentWidth(), m.th
	caret := []look.Span{look.NoCaret()}
	switch current := rowHolds(r, m.kitty.Current); {
	case !m.filtering && current:
		caret = look.Mark(fmt.Sprintf(caretZone, i), look.CurrentCaret(r.Folded)...)
	case !m.filtering:
		caret = look.Mark(fmt.Sprintf(caretZone, i), look.Caret(r.Folded)...)
	case current:
		caret = look.CurrentEdge()
	}
	// Its caret is set in with the worktrees it folds, after the box, as its space's caret is above them.
	head := slices.Concat(hiddenIndent(r), []look.Span{look.NoCaret()}, m.box(i), caret)
	text := look.Muted(fmt.Sprintf("%d hidden", len(r.Space.HiddenRows())))
	surface := look.Plain
	if i == m.cursor && m.cursorShown() && !m.selecting {
		surface = look.Cursor
	}
	return th.DrawZone(fmt.Sprintf(entryZone, i), surface, width, append(head, th.Cut(max(width-th.Width(head...), 0), text)...)...)
}

// renderHeader draws row i, a group's header, marked as its entry, as a divider: its box in the select
// mode, a rule in the caret column, the group's name, its fold icon, but while filtering, which ignores
// folds, and the rule on to the right edge. A narrow sidebar loses the rule after the icon first, then the
// name's end, so the icon stays. A folded group stands for its spaces' sessions, so it is current when one
// of them is, and marked so as a row is: its edge in place of the rule's start, and its name bold.
func (m *sidebar) renderHeader(i int) string {
	r, width, th := m.rows[i], m.contentWidth(), m.th
	current := rowHolds(r, m.kitty.Current)
	// On the hosts tab a group is inside its host, whose row has the rule, so it is indented instead and
	// has none: a rule across the sidebar read as a divider between hosts.
	nested := r.ByHost
	start := []look.Span{th.GroupRule(th.Width(look.NoCaret()))}
	if nested {
		start = []look.Span{look.NoCaret()}
	}
	name := look.GroupHeader(r.Group.Name)
	if r.Group.Hidden {
		name = look.HiddenHeader()
	}
	if current {
		start, name = look.CurrentEdge(), name.With(look.Strong)
	}
	lead := append(append(m.box(i), start...), look.Muted(" "))
	var fold []look.Span
	if !m.filtering {
		fold = append([]look.Span{look.Muted(" ")}, look.Mark(fmt.Sprintf(caretZone, i), look.GroupFold(r.Folded)...)...)
	}
	room := max(width-th.Width(lead...)-th.Width(fold...), 0)
	spans := append(append(lead, th.Cut(room, name)...), fold...)
	if rest := width - th.Width(spans...); rest > 0 && !nested {
		if len(fold) == 0 {
			spans, rest = append(spans, look.Muted(" ")), rest-1
		}
		spans = append(spans, th.GroupRule(rest))
	}
	surface := look.Plain
	if i == m.cursor && m.cursorShown() && !m.selecting {
		surface = look.Cursor
	}
	return th.DrawZone(fmt.Sprintf(entryZone, i), surface, width, spans...)
}

// rowPopup is the hovered row's worktree in detail, as the picker's preview says it, and the screen row
// it starts at: under the row, over what is below it, with a rule closing it off, and moved up over the
// rows above when it would run off the bottom. Nil when no row's popup shows or the row is out of view.
// All of it is marked, so the mouse on it is on the popup rather than on what it covers.
func (m *sidebar) rowPopup() ([]string, int) {
	i := m.hoveredRow()
	y := i - m.offset
	h := m.layout().spaces
	above, below := m.spacesMore(m.offset)
	if i < 0 || y < 0 || y >= h || above && y == 0 || below && y == h-1 || m.rows[i].Tab != nil {
		return nil, 0
	}
	th, width := m.th, m.contentWidth()
	snap := m.view()
	var popup []string
	for _, l := range worktreeFields(th, snap, m.rows[i], width) {
		popup = append(popup, th.DrawZone(popupZone, look.Plain, width, th.Cut(width, l...)...))
	}
	popup = append(popup, th.DrawZone(popupZone, look.Plain, width, look.Rule(width, true)))
	bottom := m.height - 1
	top := max(min(headerRows+y+1, bottom-len(popup)), headerRows)
	return popup[:max(min(len(popup), bottom-top), 0)], top
}

// configSpans mark a space whose own config is not in use, untrusted or broken, in at most width cells:
// what it is, in fewer words, or only its mark, when that does not fit.
func (m *sidebar) configSpans(s spaces.Space, width int) []look.Span {
	mark, words := look.BrokenConfig, look.BrokenWords
	if s.Untrusted {
		mark, words = look.UntrustedConfig, look.UntrustedWords
	}
	for _, w := range words {
		if out := mark(w); m.th.Width(out...) <= width {
			return out
		}
	}
	return nil
}

// labelFloor is the fewest cells a row's name gives way to its git state down to.
const labelFloor = 6

// The pieces of a worktree's git state on its row, in the order they are drawn.
const (
	pieceChanges = iota
	pieceAheadBehind
	piecePR
	pieceChecks
	pieceReview
	numPieces
)

// gitRowPieces are a worktree's git state, apart, by piece.
type gitRowPieces [numPieces][]look.Span

// pieceDrops are the pieces fitGit leaves out, in turn, until the rest fit: ahead and behind first and the
// changes last, as they are what removing the worktree loses, and the PR's review and checks before its
// number.
var pieceDrops = [numPieces]int{pieceAheadBehind, pieceReview, pieceChecks, piecePR, pieceChanges}

// gitPieces are a worktree's git state, apart: the files it has not committed, how far it is ahead of
// and behind its upstream, and its pull request, with what its checks come to and its review decision.
func gitPieces(st gitstate.State) gitRowPieces {
	var pieces gitRowPieces
	if s := st.Status; s != nil {
		if s.Changes > 0 {
			pieces[pieceChanges] = look.Changes(s.Changes)
		}
		pieces[pieceAheadBehind] = look.AheadBehind(s.Ahead, s.Behind)
	}
	if st.PR != nil {
		pieces[piecePR] = []look.Span{look.PRNumber(*st.PR)}
		pieces[pieceChecks] = look.PRChecks(*st.PR)
		pieces[pieceReview] = look.PRReview(*st.PR)
	}
	return pieces
}

// fitGit is gitPieces in at most width cells, a space apart. What does not fit is left out, in the order
// of pieceDrops.
func (m *sidebar) fitGit(pieces gitRowPieces, width int) []look.Span {
	join := func() []look.Span {
		var out []look.Span
		for _, p := range pieces {
			if len(p) == 0 {
				continue
			}
			if len(out) > 0 {
				out = append(out, look.Default(" "))
			}
			out = append(out, p...)
		}
		return out
	}
	for _, drop := range pieceDrops {
		if out := join(); m.th.Width(out...) <= width {
			return out
		}
		pieces[drop] = nil
	}
	return nil
}
