package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
)

// rowAction is what a row of a space or a session offers wherever it shows, the sidebar's spaces list and
// the picker alike: its menu title and section, whether it applies by what snap says, and what it does,
// which opens a form in a popup, run off the UI loop. Each host makes its own interact.Action of it.
type rowAction struct {
	title string
	// name is the menu's label when it says more than title, nil for title.
	name    func(snap spaces.Snapshot, r spaces.Row) string
	section string
	applies func(snap spaces.Snapshot, r spaces.Row) bool
	ask     func(snap spaces.Snapshot, r spaces.Row) error
	// key runs it on a row, wherever the row shows, see bindRow.
	key string
	// desc is what help says of key.
	desc string
	// remote applies it to another host's copy too, see Row.Remote: it acts on kitty here, not in the
	// worktree's directory.
	remote bool
	// offline applies it to another host's copy while that host does not answer, see unreachable: it
	// needs nothing of the host.
	offline bool
}

// reaches is whether a can act on r as its host is now: this machine's, one that answers, or a needs
// nothing of it.
func (a *rowAction) reaches(snap spaces.Snapshot, r spaces.Row) bool {
	return a.offline || unreachable(snap.Remotes, rowHost(r)) == nil
}

// onEntry is a as the sidebar's spaces list offers it.
func onEntry(a *rowAction) *interact.Action[*sidebar, entrySubject] {
	act := &interact.Action[*sidebar, entrySubject]{
		Title:   a.title,
		Section: a.section,
		// Nothing is done to a worktree being created or removed, see spaces.MarkPending, nor to another host's
		// copy, which is in a directory there, nor what needs a host that does not answer.
		Applies: func(m *sidebar, s entrySubject) bool {
			snap := m.view()
			return !m.isBusy(s.row) && (a.remote || !s.row.Remote()) && a.reaches(snap, s.row) && a.applies(snap, s.row)
		},
		Run: func(m *sidebar, s entrySubject) tea.Cmd {
			m.remote = false
			snap, r := m.view(), s.row
			return func() tea.Msg {
				if err := a.ask(snap, r); err != nil {
					return failedMsg{err}
				}
				return nil
			}
		},
	}
	if a.name != nil {
		act.Name = func(m *sidebar, s entrySubject) string { return a.name(m.view(), s.row) }
	}
	return act
}

// isBusy says whether r is the row of a worktree being created or removed.
func (m *sidebar) isBusy(r spaces.Row) bool {
	// By host: another host's worktree at the same path is not this machine's.
	return r.Worktree != nil && r.Worktree.Path != "" && m.busy[spaces.GitKey(*r.Worktree)] != ""
}

// pendingOn is what is being done to wt as snap says, see spaces.MarkPending: created or removed, empty
// for nothing. Another host's as that host last said, which the picker has apart from snap's own.
func pendingOn(snap spaces.Snapshot, wt spaces.Worktree) spaces.PendingOp {
	if wt.Path == "" {
		return ""
	}
	key := spaces.GitKey(wt)
	if op := snap.Pending[key]; op != "" || wt.Host == "" {
		return op
	}
	return snap.Remotes[wt.Host].Pending[key]
}

// busyThere is why another host's worktree wt is not opened while its host does op to it.
func busyThere(wt spaces.Worktree, op spaces.PendingOp) error {
	does := map[spaces.PendingOp]string{spaces.PendingCreate: "created", spaces.PendingRemove: "removed"}[op]
	return fmt.Errorf("%s is being %s on %s", wt.Session, does, wt.Host)
}

// newWorktreeApplies is whether a worktree can be created in a row's space: one configured and read.
func newWorktreeApplies(_ spaces.Snapshot, r spaces.Row) bool {
	return !r.Other && !r.Absent() && r.Space.Err == nil
}

// rowBranch is the branch of the linked worktree r is the row of, which a new worktree made from its row
// starts from; empty for the space's own row, whose branch is the default.
func rowBranch(r spaces.Row) string {
	if r.Main || r.Worktree == nil {
		return ""
	}
	return r.Worktree.Branch
}

// rowPR is the PR of r's worktree's branch the poller found, the one its row shows, nil for none.
func rowPR(snap spaces.Snapshot, r spaces.Row) *gh.PR {
	if r.Worktree == nil {
		return nil
	}
	return snap.Git[spaces.GitKey(*r.Worktree)].PR
}

// newWorktreeFrom opens the form that creates a worktree in the row's space, on the tab from says, a new
// branch starting from the row's: the dock is too narrow to type a name in and read back where it goes.
func newWorktreeFrom(from spaces.From, title, key, desc string) *rowAction {
	return &rowAction{
		title:   title,
		key:     key,
		desc:    desc,
		section: sectionSpace,
		// Another host's copy's too, which that host creates, with its git and gh, see spaces.CreateOnHost.
		remote:  true,
		applies: newWorktreeApplies,
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			base := rowBranch(r)
			if from == spaces.FromPR {
				base = ""
			}
			if r.Remote() {
				return spaces.AskNewCopyWorktree(*snap.Config, snap.Kitty, r.Worktree.Host, r.Space.Root, from, base)
			}
			return spaces.NewWorktree(*snap.Config, snap.Kitty, r.Space.Root, from, base)
		},
	}
}

// The forms a row opens, each in a popup for the tab st is seen from.
var (
	rowNewWorktree          = newWorktreeFrom(spaces.FromBranch, "New worktree", "n", "new worktree")
	rowNewWorktreeFromPR    = newWorktreeFrom(spaces.FromPR, "New worktree from PR", "N", "new worktree from PR")
	rowNewWorktreeFromIssue = newWorktreeFrom(spaces.FromIssue, "New worktree from issue", "I", "new worktree from issue")
	rowRemoveWorktree       = &rowAction{
		title:   "Remove worktree",
		key:     "x",
		desc:    "remove worktree",
		section: sectionWorktree,
		// Another host's copy's too, which that host removes, see spaces.RemoveOnHost.
		remote: true,
		// Only a linked worktree: the main one is the repository itself.
		applies: func(_ spaces.Snapshot, r spaces.Row) bool { return !r.Main && !r.Absent() && r.Worktree != nil },
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			if r.Remote() {
				return spaces.AskRemoveCopyWorktree(*snap.Config, snap.Kitty, r.Worktree.Host, r.Worktree.Path)
			}
			return spaces.AskRemoveWorktree(*snap.Config, snap.Kitty, r.Worktree.Path)
		},
	}
	// rowOpenPR opens the PR in the browser with gh, in the worktree for its repository, rather than a form.
	rowOpenPR = &rowAction{
		title: "Open PR",
		key:   "b",
		desc:  "open the PR in the browser",
		name: func(snap spaces.Snapshot, r spaces.Row) string {
			return fmt.Sprintf("Open PR #%d", rowPR(snap, r).Number)
		},
		section: sectionWorktree,
		// Another host's copy's too, by the PR's URL, as its directory is there.
		remote:  true,
		offline: true,
		// Not on a missing worktree: its directory, where gh would run, is gone. Not on a copy whose host
		// said no URL, as one from before PRs had them.
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			pr := rowPR(snap, r)
			return !r.Absent() && pr != nil && (!r.Remote() || pr.URL != "")
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			if r.Remote() {
				return gh.BrowseURL(rowPR(snap, r).URL)
			}
			return gh.Browse(r.Worktree.Path, rowPR(snap, r).Number)
		},
	}
	// rowRunCommand runs a command in the worktree, the first of its space's chosen.
	rowRunCommand = &rowAction{
		title:   "Run",
		key:     "R",
		desc:    "run a command",
		section: sectionSession,
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			return !r.Other && !r.Absent() && r.Worktree != nil && len(r.Space.ConfigOf(*snap.Config).Commands) > 0
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			name := r.Space.ConfigOf(*snap.Config).Commands[0].Name
			return spaces.AskRunCommand(*snap.Config, snap.Kitty, name, r.Worktree.Path)
		},
	}
	// rowOpenLayout opens a layout in the worktree's session, its default layout chosen, else the first.
	rowOpenLayout = &rowAction{
		title:   "Open layout",
		key:     "L",
		desc:    "open a layout",
		section: sectionSession,
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			return !r.Other && !r.Absent() && r.Worktree != nil && len(r.Space.ConfigOf(*snap.Config).Layouts) > 0
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			cfg := r.Space.ConfigOf(*snap.Config)
			name := cfg.LayoutFor(r.Space.Name, !r.Main)
			if name == "" {
				name = cfg.Layouts[0].Name
			}
			return spaces.AskOpenLayout(*snap.Config, snap.Kitty, name, r.Worktree.Path)
		},
	}
	rowSaveAsLayout = &rowAction{
		title:   "Save as layout",
		section: sectionSession,
		// Another host's copy's too, to its space's own file there, which that host writes.
		remote: true,
		// A worktree's session with windows to save, whose cwds are templates of the worktree's.
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			return !r.Other && !r.Absent() && r.Worktree != nil && snap.Kitty.Windows[r.Worktree.Session] > 0
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			if r.Remote() {
				return spaces.AskSaveLayoutCopy(*snap.Config, snap.Kitty, r.Worktree.Host, r.Worktree.Path)
			}
			return spaces.AskSaveLayout(*snap.Config, snap.Kitty, r.Worktree.Path)
		},
	}
	rowCloseSession = &rowAction{
		title:   "Close session",
		key:     "c",
		desc:    "close session",
		section: sectionSession,
		remote:  true,
		offline: true,
		// A worktree closed here whose sessions still run is closed by ending or shelving them, on this
		// machine or, for another host's copy, by its host.
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			if r.Worktree == nil {
				return false
			}
			running, _ := spaces.SessionCounts(r.Sessions)
			return snap.Kitty.Windows[r.Worktree.Session] > 0 || running > 0 && !r.Folded
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			return spaces.AskCloseSession(*snap.Config, snap.Kitty, r.Worktree.Session)
		},
	}
	rowSuspendSession = &rowAction{
		title:   "Suspend session",
		key:     "z",
		desc:    "suspend session",
		section: sectionSession,
		// Another host's copy's too: its windows and saved file are here, and resuming opens it from the file.
		remote:  true,
		offline: true,
		// Suspending keeps the session's file, which only the session saver writes.
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			return r.Worktree != nil && snap.Kitty.Windows[r.Worktree.Session] > 0 && spaces.CanKeep(*snap.Config)
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			return spaces.AskSuspendSession(*snap.Config, snap.Kitty, r.Worktree.Session)
		},
	}
	rowForgetSession = &rowAction{
		title: "Forget",
		// x, as a missing worktree has nothing to remove but its saved file.
		key:     "x",
		desc:    "forget the saved session",
		section: sectionWorktree,
		// Another host's copy's too, whose saved file is this machine's.
		remote:  true,
		offline: true,
		// A session with only its saved file left, which kitty would restore it from: a missing worktree's,
		// or a closed or suspended one's.
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			return r.Worktree != nil && snap.Kitty.Windows[r.Worktree.Session] == 0 && snap.Saved[r.Worktree.Session]
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			return spaces.AskForgetSession(*snap.Config, snap.Kitty, r.Worktree.Session)
		},
	}
	rowCleanup = &rowAction{
		title:   "Clean up worktrees",
		key:     "p",
		desc:    "clean up worktrees",
		section: sectionSpace,
		// Another host's copy's too, which that host works out and removes, see spaces.CleanupsOnHost.
		remote: true,
		// On the space's own row: it offers removing any of the space's linked worktrees.
		applies: func(_ spaces.Snapshot, r spaces.Row) bool {
			return r.Main && !r.Other && r.Space.Err == nil && len(r.Space.Worktrees) > 1
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			if r.Remote() {
				return spaces.AskCleanupCopy(*snap.Config, snap.Kitty, r.Worktree.Host, r.Space.Root)
			}
			return spaces.AskCleanup(*snap.Config, snap.Kitty, r.Space.Root)
		},
	}
	// rowRenameSpace changes a space its host keeps, this machine's or another host's: its name, which its
	// form refuses while it has windows open here, and its directory.
	rowRenameSpace = &rowAction{
		title:   "Edit space",
		desc:    "change the space's name or directory",
		section: sectionSpace,
		remote:  true,
		applies: func(_ spaces.Snapshot, r spaces.Row) bool {
			return r.Main && r.Worktree != nil && (r.AdHoc || r.Space != nil && r.Space.Root != "")
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			return spaces.AskEditSpace(*snap.Config, snap.Kitty, r.Worktree.Session)
		},
	}
	// rowRemoveSpace removes a space: a repository forgotten by its host, a topic space from the provider,
	// with what becomes of the provider's sessions in it chosen in its form.
	rowRemoveSpace = &rowAction{
		title:   "Remove space",
		key:     "D",
		desc:    "remove the space",
		section: sectionSpace,
		// Another host's spaces too: one of its sessions in no space, which its host removes, or a
		// repository, which it forgets or takes out of its config.
		remote: true,
		applies: func(snap spaces.Snapshot, r spaces.Row) bool {
			switch {
			case r.Space == nil || !r.Main || r.Space.Name == "default":
				return false
			case r.Remote():
				return true
			case !r.Other:
				return true
			case slices.ContainsFunc(snap.AdHoc, func(a spaces.KeptSpace) bool { return a.Name == r.Space.Name }):
				return true
			}
			return snap.Caps[spaces.CapRemoveSpace] && slices.Contains(snap.ProviderSpaces, r.Space.Name)
		},
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			if r.Remote() {
				return spaces.AskRemoveSpace(*snap.Config, snap.Kitty, r.Worktree.Session)
			}
			return spaces.AskRemoveSpace(*snap.Config, snap.Kitty, r.Space.Name)
		},
	}
	// rowTrustConfig shows what the space's own config adds, and trusts it.
	rowTrustConfig = &rowAction{
		title:   "Trust space config",
		section: sectionSpace,
		// Another host's copy's too, whose file its host shows and trusts.
		remote: true,
		// Its file is there, but not trusted as it is: never, or not since it changed.
		applies: func(_ spaces.Snapshot, r spaces.Row) bool { return !r.Other && r.Space.Untrusted },
		ask: func(snap spaces.Snapshot, r spaces.Row) error {
			if r.Remote() {
				return spaces.AskTrustCopy(*snap.Config, snap.Kitty, r.Worktree.Host, r.Space.Root)
			}
			return spaces.AskTrust(*snap.Config, snap.Kitty, r.Space.Root)
		},
	}
)

// bindRow binds r's key on k to a, the action k's host made of r, so a row takes the same key in every
// place it shows.
func bindRow[M, S any](k *interact.Kind[M, S], a *interact.Action[M, S], r *rowAction) {
	if r.key != "" {
		k.Bind(a, r.key, r.desc, r.key)
	}
}
