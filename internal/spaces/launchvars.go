package spaces

import (
	"slices"
	"strings"
)

// placeVars are the user variables a window opened in session carries for a launch wrapper, KEY=VALUE:
// kspaces_space, the space part of the session's name, and for a linked worktree's session, SPACE@DIR,
// kspaces_worktree, the DIR. The wrapper cannot see which kitty session a window goes in, as it runs before
// kitty adds the window to one, but it sees the window's --var options. A session in no space, such as
// default or a topic space's, is a space of its own name. A window of another host's copy, HOST:SESSION,
// carries kspaces_host too, see SplitCopy. A window of a space with an ID, see SpaceIDOf, carries it as
// kspaces_space_id, and as KSPACES_SPACE_ID in its environment, see placeEnv, so a program in it finds its
// space by an ID that a rename leaves as it was. See kitty.LaunchVars, which are not kspaces' own windows'
// marks.
func placeVars(session string) []string {
	id := SpaceIDOf(session)
	host, session := SplitCopy(session)
	space, dir, linked := strings.Cut(session, "@")
	if space == "" {
		return nil
	}
	vars := []string{"kspaces_space=" + space}
	if linked && dir != "" {
		vars = append(vars, "kspaces_worktree="+dir)
	}
	if host != "" {
		vars = append(vars, "kspaces_host="+host)
	}
	if id != "" {
		vars = append(vars, "kspaces_space_id="+id)
	}
	return vars
}

// placeVarNames are the user variables placeVars sets.
var placeVarNames = []string{"kspaces_space", "kspaces_worktree", "kspaces_host", "kspaces_space_id"}

// movedVars are the user variables of a window moved to session: placeVars, and the name alone, which
// set-user-vars unsets, of each the session has none of.
func movedVars(session string) []string {
	vars := placeVars(session)
	for _, name := range placeVarNames {
		if !slices.ContainsFunc(vars, func(v string) bool { return strings.HasPrefix(v, name+"=") }) {
			vars = append(vars, name)
		}
	}
	return vars
}
