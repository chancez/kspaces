package spaces

import (
	"slices"

	"github.com/chancez/kspaces/internal/status"
	"github.com/chancez/kspaces/internal/term"
)

// Narrow keeps the rows, as BuildRows lists them, that keep says to: a linked or missing worktree when
// keepLinked says so, and a space's own row when keepHead says so or when any of its rows is kept, so a
// kept worktree shows under its space, a hidden one under its row, which folded is kept when any of its
// worktrees is. A group's header shows above the first of its spaces kept, and on
// its own when it is folded and keepHead says so, as it stands for its spaces. Blank rows go between
// spaces and above headers as BuildRows puts them.
func Narrow(rows []Row, keepHead, keepLinked func(Row) bool) []Row {
	var out []Row
	blank := func() {
		if len(out) > 0 {
			out = append(out, Row{})
		}
	}
	// The header of the group being gone over, until one of its spaces is kept.
	var header *Row
	for i := 0; i < len(rows); i++ {
		head := rows[i]
		switch {
		case head.Group != nil:
			header = &rows[i]
			if head.Folded && keepHead(head) {
				blank()
				out, header = append(out, head), nil
			}
			continue
		case head.Space == nil:
			continue
		}
		var linked []Row
		// The space's hidden worktrees' row, unfolded, until one of them is kept.
		var fold *Row
		for i+1 < len(rows) && rows[i+1].Space == head.Space && !rows[i+1].Main {
			i++
			switch r := rows[i]; {
			// Folded, it stands for its worktrees.
			case r.HiddenWorktrees && r.Folded:
				if slices.ContainsFunc(r.Space.HiddenRows(), keepLinked) {
					linked = append(linked, r)
				}
			case r.HiddenWorktrees:
				fold = &rows[i]
			case keepLinked(r):
				if r.Hidden && fold != nil {
					linked, fold = append(linked, *fold), nil
				}
				linked = append(linked, r)
			}
		}
		if len(linked) == 0 && !keepHead(head) {
			continue
		}
		switch {
		case header != nil:
			blank()
			out, header = append(out, *header), nil
		case !head.Other:
			blank()
		}
		out = append(append(out, head), linked...)
	}
	return out
}

// AttentionRows keeps the rows whose session has a status entry that is not idle, with their spaces' rows
// for context. Working counts, unlike Attention's: the filter is for what is going on, not only for what
// waits for me. A folded space's row stands for all of its sessions, the hidden ones too, and a folded
// group's header for all of its spaces'.
func AttentionRows(rows []Row, statuses []status.Status) []Row {
	stirring := map[string]bool{}
	for _, s := range statuses {
		if s.State != "idle" {
			stirring[s.Session] = true
		}
	}
	return sessionRows(rows, false, func(session string) bool { return stirring[session] })
}

// OpenRows keeps the rows whose session has windows, open being kitty.State.Sessions, with their spaces'
// rows for context, as AttentionRows does.
func OpenRows(rows []Row, open map[string]term.ID) []Row {
	return sessionRows(rows, false, func(session string) bool {
		_, ok := open[session]
		return ok
	})
}

// AwakeRows drops the rows whose session is suspended, suspended being Snapshot.Suspended, keeping their
// spaces' rows for context when any other row of theirs is kept, as AttentionRows does. A folded space's
// row or a folded group's header goes only when every session it stands for is suspended, and a space
// with no sessions, as one whose worktrees could not be listed, stays, as nothing of it is suspended.
func AwakeRows(rows []Row, suspended map[string]bool) []Row {
	return sessionRows(rows, true, func(session string) bool { return !suspended[session] })
}

// sessionRows keeps the rows whose session keep says to, a folded space's row or a folded group's header
// when any of the sessions it stands for is kept, and a space's row that stands for no session when bare
// says so.
func sessionRows(rows []Row, bare bool, keep func(session string) bool) []Row {
	return Narrow(rows, func(head Row) bool {
		var sessions []Worktree
		switch {
		case head.Group != nil:
			for _, s := range head.Group.Spaces {
				sessions = slices.Concat(sessions, s.Worktrees, s.Missing)
			}
		case head.Folded:
			sessions = slices.Concat(head.Space.Worktrees, head.Space.Missing)
		case head.Worktree != nil:
			sessions = []Worktree{*head.Worktree}
		}
		if len(sessions) == 0 {
			return bare
		}
		return slices.ContainsFunc(sessions, func(wt Worktree) bool { return keep(wt.Session) })
	}, func(r Row) bool { return keep(r.Worktree.Session) })
}
