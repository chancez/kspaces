package spaces

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/status"
)

// attentionStates are the states of a program waiting for me: asking, failed or finished. Working and idle
// ones are not.
var attentionStates = map[string]bool{"blocked": true, "error": true, "done": true}

// Attention are the windows whose program needs me, most urgent first, as the status list sorts them:
// blocked, then failed, then done, the most recent change first within a state.
func Attention(statuses []status.Status) []status.Status {
	var ans []status.Status
	for _, s := range statuses {
		if attentionStates[s.State] {
			ans = append(ans, s)
		}
	}
	status.Sort(ans)
	return ans
}

// Shown are the statuses but those of the sessions of spaces in hidden groups, which are out of sight: a
// space of local, this machine's spaces in their groups, by its sessions' names, the space's own or
// SPACE@DIR. Another host's group is hidden as HOST:NAME, see FoldKey, its spaces as remotes, the other
// hosts' views, have them, their copies' sessions HOST:SPACE and HOST:SPACE@DIR. A session in no space is
// always shown.
func Shown(local []Space, hidden map[string]bool, remotes map[string]RemoteView, statuses []status.Status) []status.Status {
	var gone []string
	for _, s := range local {
		if s.Group != "" && hidden[s.Group] {
			gone = append(gone, s.Name)
		}
	}
	for host, v := range remotes {
		for _, s := range v.Spaces {
			if s.Group != "" && hidden[FoldKey(host, s.Group)] {
				gone = append(gone, CopyName(host, s.Name))
			}
		}
	}
	if len(gone) == 0 {
		return statuses
	}
	var ans []status.Status
	for _, s := range statuses {
		if !slices.ContainsFunc(gone, func(name string) bool { return s.Session == name || strings.HasPrefix(s.Session, name+"@") }) {
			ans = append(ans, s)
		}
	}
	return ans
}

// attentionStep is the status delta places from the window current among those that need me, wrapping
// around, or false when none does. From a window that is not one of them, a step forward lands on the most
// urgent and a step back on the least.
func attentionStep(statuses []status.Status, current, delta int) (status.Status, bool) {
	need := Attention(statuses)
	if len(need) == 0 {
		return status.Status{}, false
	}
	at := -1
	for i, s := range need {
		if s.Window == current {
			at = i
		}
	}
	return need[cycleIndex(len(need), at, delta)], true
}

// Attend focuses the window delta places from the focused one among those that need me, see
// attentionStep, but for those in hidden groups, see Shown. With none, it does nothing: there is nothing
// to go to, which is not an error. Only kitty, the config, the spaces' groups and the hidden groups are
// read, as the spaces' worktrees play no part.
func Attend(delta int) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := kitty.LoadState(kitty.FocusedWindow)
	if err != nil {
		return err
	}
	// This machine's spaces in their groups, as its server keeps them; no other host is asked.
	var local []Space
	if hd, err := ThisHost().Load(false); err == nil {
		for _, a := range hd.AdHoc {
			local = append(local, Space{Name: cmp.Or(a.Name, filepath.Base(a.Root)), Group: a.Group})
		}
	}
	// Seen from the focused window, Home is that window: the one focused most recently in its tab.
	s, ok := attentionStep(Shown(local, LoadHidden(), nil, st.Statuses), st.Home, delta)
	if !ok {
		return nil
	}
	return OpenWindow(cfg, st, s.Window, s.Session)
}
