package term

import (
	"slices"
	"strings"
)

// The variables kspaces marks its panes with, on every terminal: they say what a pane is to kspaces.

// DockVar marks the sidebar's pane, so it is never mistaken for one of the session's own.
const DockVar = "kspaces"

// LaunchVars are the variables every pane kspaces opens in a session carries for a launch wrapper, see
// spaces.inSession, which mark no pane of kspaces' own, unlike every other kspaces* variable. A pane of
// another host's copy carries kspaces_host and kspaces_dir too: the host, and its directory there; one of a
// space with an ID, kspaces_space_id.
var LaunchVars = []string{"kspaces_space", "kspaces_worktree", "kspaces_host", "kspaces_dir", "kspaces_space_id"}

// OwnVars says whether a pane with the variables vars is one of kspaces' own, a dock, form or picker, which
// mark themselves with a variable starting kspaces, as the saved sessions leave them out; a launch variable
// is not one.
func OwnVars(vars map[string]string) bool {
	for k := range vars {
		if strings.HasPrefix(k, DockVar) && !slices.Contains(LaunchVars, k) {
			return true
		}
	}
	return false
}

// KeepVar marks the panes of a session kspaces closes to open again later, its value the way it keeps the
// session, see spaces.KeepSession. The session saver leaves the file of a session whose panes close with
// it, and a watcher that ends each pane's multiplexer session as it closes can leave that too. As it starts
// with kspaces, the marked panes are no longer saved, nor counted as the session's own.
const KeepVar = "kspaces_keep"

// PopupVar marks every panel kspaces opens, beside kspaces_form or kspaces_picker, so kitty.conf's watcher
// can hide its tab bar.
const PopupVar = "kspaces_popup"

// FromEnv tells kspaces in a panel which pane it was opened from. A panel is a window of its own, in no
// session, so it cannot learn the session it is for from its own tab as an overlay does.
const FromEnv = "KSPACES_FROM"
