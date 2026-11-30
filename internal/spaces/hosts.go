package spaces

import (
	"maps"
	"slices"
)

// HostView is one host's part of the hosts tab, listed as the spaces tab lists everything: the sessions
// in no space and the spaces it has, and its detached sessions by space.
type HostView struct {
	// Host is empty for this machine.
	Host     string
	Others   []Space
	Spaces   []Space
	Detached map[string]Detached
	// Groups is the order of another host's groups, see RemoteView; nil for this machine, whose the
	// snapshot's Order has.
	Groups []string
	// Err is why another host's server could not load, see RemoteView.
	Err string
}

// HostViews are the list's hosts: this machine's first, with its spaces, its sessions in no space and its
// own detached sessions, then each host the config names, in remotes, by name, with its own copies of its
// spaces, once it has loaded, and its sessions in no space and detached ones, from sessions, every one the
// provider lists. A host with no kspaces server, which the config does not name, is left out: nothing says
// what its sessions are of. The spaces are copies.
func HostViews(others, spaces []Space, sessions []ProviderSession, detached map[string]Detached, remotes map[string]RemoteView) []HostView {
	views := []HostView{{Others: others, Spaces: spaces, Detached: detachedOn(detached, "")}}
	for _, host := range slices.Sorted(maps.Keys(remotes)) {
		rv := remotes[host]
		v := HostView{Host: host, Spaces: rv.Spaces, Detached: detachedOn(detached, host), Groups: rv.Groups, Err: rv.Err}
		listed := map[string]bool{}
		for _, s := range rv.Spaces {
			listed[s.Name] = true
		}
		// The provider's spaces of its sessions that are none of its spaces, as its own: each opens as a copy
		// of its one kitty session, in its home there, default's among its own. Its ad hoc spaces are among its
		// spaces.
		topics := map[string]bool{}
		for _, s := range sessions {
			if s.Host == host && !listed[s.SpaceName()] && s.SpaceName() != defaultSpace {
				topics[s.SpaceName()] = true
			}
		}
		// Its default first, its shell, as this machine's is: what the host's row opens. Before its server has
		// loaded too, or while it does not answer, as a shell there needs only ssh.
		v.Others = append(v.Others, Space{Name: defaultSpace, Worktrees: []Worktree{{Session: CopyName(host, defaultSpace), Host: host}}})
		for _, name := range slices.Sorted(maps.Keys(topics)) {
			v.Others = append(v.Others, Space{Name: name, Worktrees: []Worktree{{Session: CopyName(host, name), Host: host}}})
		}
		views = append(views, v)
	}
	return views
}

// DetachedOn are the sessions of detached that run on host, "" for this machine, by space.
func DetachedOn(detached map[string]Detached, host string) map[string]Detached {
	return detachedOn(detached, host)
}

// detachedOn are the sessions of detached that run on host, by space.
func detachedOn(detached map[string]Detached, host string) map[string]Detached {
	out := map[string]Detached{}
	for space, d := range detached {
		for _, h := range d.Hosts {
			if h.Host == host {
				out[space] = Detached{Hosts: []HostSessions{h}}
			}
		}
	}
	return out
}
