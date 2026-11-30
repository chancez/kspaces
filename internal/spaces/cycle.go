package spaces

import (
	"fmt"
	"slices"
	"strings"

	"github.com/chancez/kspaces/internal/kitty"
)

// Cycle switches to the session delta places from the focused window's session, in the sidebar's order,
// wrapping around. Only sessions with windows open count, as with kitty's next_tab, so stepping through
// never creates a session.
func Cycle(delta int) error {
	snap := Load(kitty.FocusedWindow)
	if snap.Config == nil || snap.Err != nil {
		return snap.Err
	}
	open := openInOrder(snap)
	if len(open) == 0 {
		return fmt.Errorf("no session has windows open")
	}
	current := slices.IndexFunc(open, func(wt Worktree) bool { return wt.Session == snap.Kitty.Current })
	return OpenWorktree(*snap.Config, snap.Kitty, open[cycleIndex(len(open), current, delta)], OpenOptions{})
}

// openInOrder are the worktrees of snap whose sessions have windows open: this machine's in the sidebar's
// order, then the other hosts' copies, by host and session, which needs no host asked, as kitty has their
// sessions.
func openInOrder(snap Snapshot) []Worktree {
	var open []Worktree
	for _, r := range BuildRows(snap.Others, snap.Spaces, nil, nil, snap.Order) {
		if r.Worktree == nil {
			continue
		}
		if _, ok := snap.Kitty.Sessions[r.Worktree.Session]; ok {
			open = append(open, *r.Worktree)
		}
	}
	var copies []Worktree
	for name := range snap.Kitty.Sessions {
		if snap.Config != nil && isCopy(snap.Config, name) {
			host, _ := SplitCopy(name)
			copies = append(copies, Worktree{Session: name, Host: host})
		}
	}
	slices.SortFunc(copies, func(a, b Worktree) int {
		return strings.Compare(a.Host+"\x00"+a.Session, b.Host+"\x00"+b.Session)
	})
	return append(open, copies...)
}

// cycleIndex steps delta places from current among n, wrapping around. From outside the list, current -1,
// a step forward lands on the first and a step back on the last.
func cycleIndex(n, current, delta int) int {
	if current < 0 && delta < 0 {
		current = 0
	}
	return ((current+delta)%n + n) % n
}
