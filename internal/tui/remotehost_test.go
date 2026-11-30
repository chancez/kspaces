package tui

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
)

// Dragging another host's space onto that host's group's header has the host put it first in the group.
func TestDragRemoteIntoGroup(t *testing.T) {
	e := newSidebarEnv(t)
	var edits []spaces.SpaceEdit
	was := queueEdit
	queueEdit = func(_ *spaces.Poller, host string, ed spaces.SpaceEdit) <-chan error {
		edits = append(edits, ed)
		done := make(chan error, 1)
		done <- nil
		return done
	}
	t.Cleanup(func() { queueEdit = was })
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.Groups = []string{"media"}
	rv.Spaces = append(rv.Spaces, spaces.Space{Name: "jellyfin", Group: "media", Worktrees: []spaces.Worktree{{Session: "white:jellyfin", Host: "white"}}})
	rv.Spaces = append(rv.Spaces, spaces.Space{Name: "scratch", Worktrees: []spaces.Worktree{{Session: "white:scratch", Host: "white", Path: "/srv/scratch"}}})
	rv.AdHoc = []spaces.KeptSpace{{Name: "homelab", Root: "/home/me/homelab"}, {Name: "jellyfin", Group: "media"}, {Name: "scratch", Dir: "/srv/scratch"}}
	snap.Remotes["white"] = rv
	e.m.Update(snap)
	e.m.render()
	header := slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.Group != nil && r.Group.Name == "media" && r.Host == "white" })
	from := e.hostRow("white", "white:scratch")
	x, y := e.zone(fmt.Sprintf(entryZone, from))
	hy := headerRows + header - e.m.offset
	e.m.Update(tea.MouseClickMsg{X: x + 4, Y: y, Button: tea.MouseLeft})
	e.m.Update(tea.MouseMotionMsg{X: x + 4, Y: hy, Button: tea.MouseLeft})
	e.m.render()
	if cmd := e.letGo(hy); cmd != nil {
		cmd()
	}
	want := []spaces.SpaceEdit{{Op: spaces.EditArrange, Keys: []string{"/home/me/homelab", "scratch", "jellyfin"}, Groups: map[string]string{"/home/me/homelab": "", "scratch": "media", "jellyfin": "media"}}}
	if !reflect.DeepEqual(edits, want) {
		t.Errorf("edits %+v\nwant %+v", edits, want)
	}
}

// Another host whose config does not load there says so by its name, and the last line says why.
func TestRemoteConfigError(t *testing.T) {
	e := newSidebarEnv(t)
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.ConfigErr = "kspaces.white.toml: unknown keys: spaces"
	snap.Remotes["white"] = rv
	e.m.Update(snap)
	screen := e.screen()
	header := slices.IndexFunc(screen, func(l string) bool { return strings.HasPrefix(l, "\u25bc white") })
	got := []string{strings.TrimRight(strings.Split(screen[max(header, 0)], " \u2500")[0], " "), screen[len(screen)-1]}
	if want := []string{"\u25bc white config error", "white: kspaces.white.toml: un\u2026"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
