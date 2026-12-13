// Package server is kspaces' host server, see docs/server.md: it serves a host's data, spaces.HostData, to
// kspaces' processes on the host, over a Unix socket, and to other machines, over ssh.
package server

import (
	"encoding/json"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/spaces"
)

// Protocol is the version of what is said over the socket. A client of a newer one replaces an older
// server; a client of an older one refuses a newer server, see Client. 2 added the spaces a host keeps,
// with groups: new-space's root and group, and edit-spaces. 3 added complete-dir, the set-dir and hide
// edits, and the host data's gone. 4 added what another machine's forms ask of the host's spaces: their
// branches, PRs and issues and the worktrees made of them, the worktrees to clean up, their own files to
// trust and save layouts to, the provider's sessions of a copy to end, and a repository to take out of the
// config. 6 added open-session, another machine's Rex opening a copy in the host's Rex. 7 added rex-names,
// the names of the host's Rex sessions.
const Protocol = 7

// message is one line of the protocol: a request, with an id and a method, its response, with the id and
// a result or an error, or a push, with a method and no id.
type message struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// The methods.
const (
	methodHello     = "hello"
	methodLoad      = "load"
	methodRefresh   = "refresh"
	methodSubscribe = "subscribe"
	methodExit      = "exit"
	// What the host does to its spaces for another machine, see spaces.CreateOnHost and
	// spaces.RemoveOnHost.
	methodNewWorktree    = "new-worktree"
	methodRemoveWorktree = "remove-worktree"
	// The new worktree form of another machine's copy, see spaces.CreatePROnHost and
	// spaces.CreateIssueOnHost, and what it lists and looks up.
	methodNewPRWorktree    = "new-pr-worktree"
	methodNewIssueWorktree = "new-issue-worktree"
	methodListBranches     = "list-branches"
	methodListPRs          = "list-prs"
	methodListIssues       = "list-issues"
	methodLookUpPR         = "look-up-pr"
	methodLookUpIssue      = "look-up-issue"
	// The clean up form of another machine's copy, see spaces.CleanupsOnHost.
	methodCleanups = "cleanups"
	// The trust form of another machine's copy, see spaces.ReadSpaceFileOnHost and spaces.TrustOnHost.
	methodSpaceFile = "space-file"
	methodTrust     = "trust"
	// The save layout form of another machine's copy, see spaces.SaveSpaceLayoutOnHost.
	methodSaveSpaceLayout = "save-space-layout"
	// Closing a copy's session with no window on another machine, see spaces.ClosingOnHost and
	// spaces.EndOnHost.
	methodClosing     = "closing"
	methodEndSessions = "end-sessions"
	// Another machine's Rex opening a copy in the host's Rex, see spaces.OpenOnHost.
	methodOpenSession = "open-session"
	// The kspaces names of the host's Rex sessions, see rexkitty.SessionNames.
	methodRexNames = "rex-names"
	// The layouts of the host's copies, see spaces.CopyLayout.
	methodLoadLayouts = "load-layouts"
	methodSaveLayout  = "save-layout"
	// The host's ad hoc spaces, see spaces.KeptSpace.
	methodNewSpace    = "new-space"
	methodRemoveSpace = "remove-space"
	methodEditSpaces  = "edit-spaces"
	// The host's directories a path typed can be completed to, see spaces.CompleteDir.
	methodCompleteDir = "complete-dir"
	// methodUpdate is the push of the host data to a client that subscribed.
	methodUpdate = "update"
)

// Hello is what each side says first: its protocol and kspaces' version, and the server its host's name.
type Hello struct {
	Protocol int    `json:"protocol"`
	Version  string `json:"version"`
	Host     string `json:"host,omitempty"`
}

// loadParams are a load's: whether to load now rather than give the last.
type loadParams struct {
	Fresh bool `json:"fresh,omitempty"`
}

// newWorktreeParams are a new-worktree's: the space's root, the new branch, and what it starts from, empty
// for the main worktree's branch.
type newWorktreeParams struct {
	Root   string `json:"root"`
	Branch string `json:"branch"`
	Base   string `json:"base,omitempty"`
}

// newPRWorktreeParams are a new-pr-worktree's: the space's root and the PR as look-up-pr worked it out.
type newPRWorktreeParams struct {
	Root string    `json:"root"`
	PR   spaces.PR `json:"pr"`
}

// newIssueWorktreeParams are a new-issue-worktree's: the space's root, the issue's number, the new branch,
// and what it starts from, empty for the main worktree's branch.
type newIssueWorktreeParams struct {
	Root   string `json:"root"`
	Issue  int    `json:"issue"`
	Branch string `json:"branch"`
	Base   string `json:"base,omitempty"`
}

// rootParams are the params of a method of a space alone: its root.
type rootParams struct {
	Root string `json:"root"`
}

// lookUpParams are a look-up-pr's and a look-up-issue's: the space's root, and the PR or issue as typed,
// or, for a PR, one list-prs listed.
type lookUpParams struct {
	Root string     `json:"root"`
	Ref  spaces.Ref `json:"ref"`
	View *gh.PRView `json:"view,omitempty"`
}

// cleanupsParams are a cleanups': the space's root, or the host's sessions.
type cleanupsParams struct {
	Root     string   `json:"root,omitempty"`
	Sessions []string `json:"sessions,omitempty"`
}

// trustParams are a trust's: the space's root, and the content of its file shown, or to forget it.
type trustParams struct {
	Root   string `json:"root"`
	Data   []byte `json:"data,omitempty"`
	Revoke bool   `json:"revoke,omitempty"`
}

// saveSpaceLayoutParams are a save-space-layout's: the space's root, the layout, whether it replaces one
// of its name, and whether a file made is kept out of git.
type saveSpaceLayoutParams struct {
	Root    string        `json:"root"`
	Layout  config.Layout `json:"layout"`
	Replace bool          `json:"replace,omitempty"`
	Exclude bool          `json:"exclude,omitempty"`
}

// sessionParams are a closing's and an end-sessions': the host's kitty session of one of its worktrees,
// and what becomes of the provider's sessions that are its.
type sessionParams struct {
	Session string      `json:"session"`
	Fate    spaces.Fate `json:"fate,omitempty"`
}

// openSessionParams are an open-session's: the session, the worktree's path, empty for a session of no
// worktree, and whether to open it with one tab, see spaces.OpenOptions.
type openSessionParams struct {
	Session  string `json:"session,omitempty"`
	Path     string `json:"path,omitempty"`
	NoLayout bool   `json:"no_layout,omitempty"`
}

// removeWorktreeParams are a remove-worktree's: the worktree's path and how to remove it, see
// spaces.RemoveOptions.
type removeWorktreeParams struct {
	Path         string `json:"path"`
	Force        bool   `json:"force,omitempty"`
	DeleteBranch bool   `json:"delete_branch,omitempty"`
	ForceBranch  bool   `json:"force_branch,omitempty"`
}

// loadLayoutsParams are a load-layouts': the layouts known, by key and revision.
type loadLayoutsParams struct {
	Layouts []spaces.CopyLayout `json:"layouts"`
}

// saveLayoutParams are a save-layout's, and saved its answer.
type saveLayoutParams struct {
	Key      string              `json:"key"`
	Revision int64               `json:"revision"`
	Layout   spaces.SharedLayout `json:"layout"`
}

type saved struct {
	Revision int64 `json:"revision"`
}

// spaceParams are a new-space's and a remove-space's: the space's name, and where a new one starts.
type spaceParams struct {
	Name  string `json:"name"`
	Dir   string `json:"dir,omitempty"`
	Root  string `json:"root,omitempty"`
	Group string `json:"group,omitempty"`
}
