package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/gitstate"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/status"
)

// remoteFixture is fixture with two other hosts the config names: white, whose server has its copy of
// homelab, and nas, whose server could not be reached.
func remoteFixture() spaces.Snapshot {
	snap := fixture(time.Now())
	snap.Config = &config.Config{Launch: []string{"launch"}}
	dns := spaces.Worktree{Path: "/home/me/homelab/.worktrees/dns", Branch: "dns", Session: "white:homelab@dns", Host: "white"}
	snap.Remotes = map[string]spaces.RemoteView{
		"white": {Loaded: true, Spaces: []spaces.Space{{Name: "homelab", Root: "/home/me/homelab", Worktrees: []spaces.Worktree{
			{Path: "/home/me/homelab", Branch: "main", Session: "white:homelab", Host: "white"}, dns,
		}}}},
		"nas": {Err: "ssh: connect to host nas: Connection refused"},
	}
	snap.Git = map[string]gitstate.State{spaces.GitKey(dns): {Status: &gitstate.Status{Changes: 2}}}
	return snap
}

// providerHostsFixture is remoteFixture with a provider listing sessions on this machine, on white, in
// homelab's dns and in a space white has no copy of, and on dune, which has no kspaces server.
func providerHostsFixture() spaces.Snapshot {
	snap := remoteFixture()
	snap.Config.Provider = []string{"prov"}
	snap.Caps = spaces.Capabilities{spaces.CapList: true, spaces.CapOpen: true}
	build := spaces.ProviderSession{ID: "a1", Name: "build", Space: "gr", State: "running"}
	logs := spaces.ProviderSession{ID: "white:@b2", Name: "logs", Space: "homelab", Host: "white", State: "running", Tags: map[string]string{"worktree": "dns"}}
	media := spaces.ProviderSession{ID: "white:@c3", Name: "jellyfin", Space: "homelab-media", Host: "white", State: "running"}
	far := spaces.ProviderSession{ID: "dune:@d4", Name: "far", Space: "gr", Host: "dune", State: "running"}
	snap.Sessions = []spaces.ProviderSession{build, logs, media, far}
	snap.Detached = map[string]spaces.Detached{
		"gr":            {Hosts: []spaces.HostSessions{{Sessions: []spaces.ProviderSession{build}}, {Host: "dune", Sessions: []spaces.ProviderSession{far}}}},
		"homelab":       {Hosts: []spaces.HostSessions{{Host: "white", Sessions: []spaces.ProviderSession{logs}}}},
		"homelab-media": {Hosts: []spaces.HostSessions{{Host: "white", Sessions: []spaces.ProviderSession{media}}}},
	}
	return snap
}

// hostRow is the index of the row of the worktree whose kitty session is session, under host.
func (e *sidebarEnv) hostRow(host, session string) int {
	e.t.Helper()
	i := slices.IndexFunc(e.m.rows, func(r spaces.Row) bool {
		return r.Host == host && r.Worktree != nil && r.Worktree.Session == session
	})
	if i < 0 {
		e.t.Fatalf("no row of %s under %q", session, host)
	}
	return i
}

// hostHeaderRow is the index of host's own row.
func (e *sidebarEnv) hostHeaderRow(host string) int {
	e.t.Helper()
	i := slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.HostHeader && r.Host == host })
	if i < 0 {
		e.t.Fatalf("no row of host %q", host)
	}
	return i
}

// With other hosts the config names, the list is by host: this machine first, by its name, then each other
// host by name, with its own copies and their git state, and one that cannot be reached says so. A host
// with no kspaces server is not listed, nor its sessions anywhere; each host's sessions no window shows are
// its own copies', and its sessions in a space it has no copy of a row of that space's.
func TestByHost(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(providerHostsFixture())
	got := e.spacesScreen()
	if got[0] != spacesTitle {
		t.Errorf("title %q, want %q", got[0], spacesTitle)
	}
	var hosts []string
	for _, r := range e.m.rows {
		if r.HostHeader {
			hosts = append(hosts, hostName(r.Host))
		}
		if r.Host == "dune" {
			t.Errorf("a row of dune, which has no kspaces server: %+v", r)
		}
		for _, s := range r.Sessions {
			if s.Host != r.Host {
				t.Errorf("%q's session %s under %q's %s", s.Host, s.ID, r.Host, r.Space.Name)
			}
		}
	}
	if want := []string{hostName(""), "nas", "white"}; !reflect.DeepEqual(hosts, want) {
		t.Errorf("hosts %q, want %q", hosts, want)
	}
	nas := "▼ nas unreachable " + strings.Repeat("─", 12)
	i := slices.Index(got, nas)
	if i < 0 {
		t.Fatalf("no unreachable nas in\n%q", got)
	}
	want := []string{
		nas,
		"  " + termIcon + "default",
		"",
		"▼ white " + strings.Repeat("─", 22),
		"  " + termIcon + "default",
		"  " + runningIcon + "homelab-media",
		"",
		"▼ " + repoIcon + "homelab main",
		"  " + runningIcon + "dns dns" + strings.Repeat(" ", 16) + "●2",
	}
	if !reflect.DeepEqual(got[i:], want) {
		t.Errorf("other hosts:\n%q\nwant\n%q", got[i:], want)
	}
}

// Without other hosts the config names, the list is this machine's, with no host's row, and its sessions
// alone: another host has no server to say what its sessions are of.
func TestNoHosts(t *testing.T) {
	e := newSidebarEnv(t)
	snap := providerHostsFixture()
	snap.Remotes = nil
	e.m.Update(snap)
	for _, r := range e.m.rows {
		if r.HostHeader {
			t.Errorf("a host's row: %+v", r)
		}
		for _, s := range r.Sessions {
			if s.Host != "" {
				t.Errorf("%q's session %s under %s", s.Host, s.ID, r.Space.Name)
			}
		}
	}
}

// On the list by host a group is inside its host, so its header is indented with no rule, while the host's
// row has one: a rule across the sidebar under a host read as the next host.
func TestByHostGroups(t *testing.T) {
	e := newSidebarEnv(t)
	snap := groupsFixture()
	snap.Remotes = remoteFixture().Remotes
	e.m.Update(snap)
	var headers []string
	for i, r := range e.m.rows {
		if (r.HostHeader || r.Group != nil) && r.Host == "" {
			headers = append(headers, e.spacesScreen()[i+2])
		}
	}
	local := "▼ " + hostName("") + " "
	want := []string{local + strings.Repeat("─", 30-len([]rune(local))), "   WORK ", "   PERSONAL "}
	if !reflect.DeepEqual(headers, want) {
		t.Errorf("headers\n%q\nwant\n%q", headers, want)
	}
}

// The cursor on a row of one host stays there across a poll.
func TestByHostKeepsTheCursorsHost(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(remoteFixture())
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	before := e.m.cursor
	e.m.Update(remoteFixture())
	if e.m.cursor != before || e.m.rows[e.m.cursor].Host != "white" {
		t.Errorf("cursor moved from %d to %d, on host %q", before, e.m.cursor, e.m.rows[e.m.cursor].Host)
	}
}

// The space's row of another host's copy opens the forms its host does the work of: p its clean up form,
// D its remove space form.
func TestByHostCopySpaceForms(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	e.m.Update(remoteFixture())
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab")
	for key, form := range map[string][]string{
		"p": {"cleanup", "--host", "white", "/home/me/homelab"},
		"D": {"remove-space", "white:homelab"},
	} {
		cmd := e.press(key)
		if cmd == nil {
			t.Fatalf("%s on white's homelab ran nothing", key)
		}
		cmd()
		got := calls()
		if last := got[len(got)-1]; !slices.Equal(last[len(last)-len(form):], form) {
			t.Errorf("%s launched %q, want it to end in %q", key, last, form)
		}
	}
}

// Nothing done in a directory here is done to another host's copy; enter opens it in a kitty session of
// its own, a tab of kitten ssh to the host, in its directory there, n, N, I and x open the copy's forms,
// which its host's server does them for, and o on the host's row opens a shell there.
func TestByHostCopies(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	e.m.Update(remoteFixture())
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	for _, key := range []string{"R", "c"} {
		if cmd := e.press(key); cmd != nil {
			t.Errorf("%s on white's copy ran something", key)
		}
	}
	for key, form := range map[string][]string{
		"n": {"new", "--host", "white", "--base", "dns", "/home/me/homelab"},
		"N": {"new", "--host", "white", "--from-pr", "/home/me/homelab"},
		"I": {"new", "--host", "white", "--from-issue", "--base", "dns", "/home/me/homelab"},
		"x": {"remove", "--host", "white", "/home/me/homelab/.worktrees/dns"},
	} {
		cmd := e.press(key)
		if cmd == nil {
			t.Fatalf("%s on white's copy ran nothing", key)
		}
		cmd()
		got := calls()
		if last := got[len(got)-1]; !slices.Equal(last[len(last)-len(form):], form) {
			t.Errorf("%s launched %q, want it to end in %q", key, last, form)
		}
	}
	start := len(calls())
	cmd := e.press("enter")
	if cmd == nil {
		t.Fatal("enter on white's copy ran nothing")
	}
	cmd()
	dir := "/home/me/homelab/.worktrees/dns"
	wantCalls := [][]string{
		{"@", "focus-window", "--match", "id:11"},
		{"@", "action", "launch", "--type=tab", "--cwd=" + home, "--add-to-session=white:homelab@dns",
			"--var=kspaces_space=homelab", "--var=kspaces_worktree=dns", "--var=kspaces_host=white", "--var=kspaces_dir=" + dir,
			"kitten", "ssh", "--kitten", "cwd=" + dir, "white"},
		{"@", "action", "goto_session", "white:homelab@dns.kitty-session"},
	}
	if got := calls()[start:]; !reflect.DeepEqual(got, wantCalls) {
		t.Errorf("kitten ran\n%q\nwant\n%q", got, wantCalls)
	}

	e.m.cursor = e.hostHeaderRow("white")
	before := len(calls())
	if cmd := e.press("o"); cmd == nil {
		t.Fatal("o on white ran nothing")
	} else {
		cmd()
	}
	shell := []string{"@", "action", "launch", "--type=tab", "--cwd=" + home, "--add-to-session=white:default",
		"--var=kspaces_space=default", "--var=kspaces_host=white", "kitten", "ssh", "white"}
	if got := calls()[before:]; len(got) < 2 || !reflect.DeepEqual(got[1], shell) {
		t.Errorf("o ran\n%q\nwant second\n%q", got, shell)
	}
}

// sameRootFixture is remoteFixture with white's copy of homelab at gr's root here, as two hosts can have a
// space at one path.
func sameRootFixture() spaces.Snapshot {
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	s := rv.Spaces[0]
	s.Root = "/src/gr"
	rv.Spaces = []spaces.Space{s}
	snap.Remotes["white"] = rv
	return snap
}

// Folding a space under one host leaves a space at the same root under another as it is, and the cursor on
// the row it folded.
func TestByHostFoldsPerHost(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(sameRootFixture())
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = slices.IndexFunc(e.m.rows, func(r spaces.Row) bool { return r.Host == "white" && r.Main && r.Space != nil && r.Space.Root != "" })
	e.press("space")
	folded := map[string]bool{}
	for _, r := range e.m.rows {
		if r.Main && r.Space != nil && r.Space.Root == "/src/gr" {
			folded[hostName(r.Host)] = r.Folded
		}
	}
	if want := map[string]bool{hostName(""): false, "white": true}; !reflect.DeepEqual(folded, want) {
		t.Errorf("folded %v, want %v", folded, want)
	}
	if r := e.m.rows[e.m.cursor]; r.Host != "white" || !r.Main {
		t.Errorf("cursor on %+v, want white's homelab", r)
	}
}

// A host's row folded is no space's: the sidebar taking focus, which puts the cursor on the current
// session's row, passes over it.
func TestByHostFoldedHostTakesFocus(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(remoteFixture())
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostHeaderRow("")
	e.press("space")
	e.m.Update(tea.BlurMsg{})
	e.m.Update(tea.FocusMsg{})
	if r := e.m.rows[0]; !r.HostHeader || !r.Folded {
		t.Errorf("first row %+v, want this machine's, folded", r)
	}
}

// A host folded is so in a sidebar started after, as the folded spaces are.
func TestByHostKeepsFolds(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(providerHostsFixture())
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostHeaderRow("nas")
	e.press("space")
	if got, want := newSidebar(0).hostsFolded, map[string]bool{"nas": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("a new sidebar has %v folded, want %v", got, want)
	}
}

// enter on another host's space of its sessions in no space, an ad hoc one or the provider's, opens it as
// a copy, its tab on that host.
func TestByHostOpensAdHoc(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.AdHoc = []spaces.AdHocSpace{{Name: "scratch", Dir: "/srv/scratch"}}
	rv.Spaces = append(rv.Spaces, spaces.Space{Name: "scratch", Worktrees: []spaces.Worktree{{Session: "white:scratch", Host: "white", Path: "/srv/scratch"}}})
	snap.Remotes["white"] = rv
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:scratch")
	cmd := e.press("enter")
	if cmd == nil {
		t.Fatal("enter on white's scratch ran nothing")
	}
	cmd()
	got := calls()
	launch := slices.IndexFunc(got, func(c []string) bool { return slices.Contains(c, "--add-to-session=white:scratch") })
	if launch < 0 {
		t.Fatalf("no tab of white:scratch in %q", got)
	}
	if tail := got[launch][len(got[launch])-5:]; !slices.Equal(tail, []string{"kitten", "ssh", "--kitten", "cwd=/srv/scratch", "white"}) {
		t.Errorf("the tab runs %q, want kitten ssh to white in /srv/scratch", tail)
	}
	// D confirms removing it, which white does.
	if cmd = e.press("D"); cmd == nil {
		t.Fatal("D on white's scratch ran nothing")
	}
	cmd()
	got = calls()
	if last := got[len(got)-1]; !slices.Equal(last[len(last)-2:], []string{"remove-space", "white:scratch"}) {
		t.Errorf("D launched %q, want the remove space form of white:scratch", last)
	}
}

// a opens the form that makes a space on the host under the cursor, and A the one that adds a repository
// there.
func TestByHostAddSpace(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	e.m.Update(remoteFixture())
	e.m.Update(tea.FocusMsg{})
	var got [][]string
	for _, host := range []string{"white", ""} {
		for _, key := range []string{"a", "A"} {
			e.m.cursor = e.hostHeaderRow(host)
			before := len(calls())
			if cmd := e.press(key); cmd != nil {
				cmd()
			}
			for _, call := range calls()[before:] {
				if i := slices.Index(call, exe); i >= 0 {
					got = append(got, append([]string{key}, call[i+1:]...))
				}
			}
		}
	}
	want := [][]string{{"a", "new-space", "white:"}, {"A", "add", "--host", "white"}, {"a", "new-space"}, {"A", "add"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("launched %q\nwant %q", got, want)
	}
}

// whiteSpacesFixture is remoteFixture with white keeping the ad hoc space scratch after homelab, its
// configured space, both in no group.
func whiteSpacesFixture() spaces.Snapshot {
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.AdHoc = []spaces.AdHocSpace{{Name: "scratch"}}
	rv.Spaces = append(rv.Spaces, spaces.Space{Name: "scratch", Worktrees: []spaces.Worktree{{Session: "white:scratch", Host: "white"}}})
	snap.Remotes["white"] = rv
	return snap
}

// K and J move another host's space among its spaces, as on this machine's: the rows show it at once, and
// the host's server keeps the order, its configured spaces placed there with the rest. A drag stays among
// the host's own rows: let go on this machine's, nothing moves.
func TestByHostMoveSpace(t *testing.T) {
	e := newSidebarEnv(t)
	var edits []string
	was := queueEdit
	queueEdit = func(_ *spaces.Poller, host string, ed spaces.SpaceEdit) <-chan error {
		edits = append(edits, fmt.Sprintf("%s %s %q %q", host, ed.Op, ed.Keys, ed.Configs))
		done := make(chan error, 1)
		done <- nil
		return done
	}
	t.Cleanup(func() { queueEdit = was })
	e.m.Update(whiteSpacesFixture())
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab")
	cmd := e.press("J")
	if cmd == nil {
		t.Fatal("J on white's homelab ran nothing")
	}
	var order []string
	for _, r := range e.m.rows {
		if r.Host == "white" && r.Main && (!r.Other || r.AdHoc) {
			order = append(order, r.Space.Name)
		}
	}
	cmd()
	want := []any{[]string{"scratch", "homelab"}, []string{`white arrange ["scratch" "/home/me/homelab"] ["/home/me/homelab"]`}}
	if got := []any{order, edits}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	// Dragged onto this machine's gr, white's homelab stays where it is.
	edits = nil
	e.m.render()
	from := e.hostRow("white", "white:homelab")
	e.m.press = &press{row: e.m.rows[from], key: rowKey(e.m.rows[from])}
	e.m.dragTo(headerRows + e.hostRow("", "gr") - e.m.offset)
	e.m.release(0, headerRows+e.hostRow("", "gr")-e.m.offset)
	if got := e.m.rows[from].Space.Name; got != "homelab" || len(edits) != 0 {
		t.Errorf("after dropping on gr, row %d is %s, edits %q", from, got, edits)
	}
}

// A worktree this machine is removing does not mark another host's copy at the same path busy, which
// would block what the copy's row offers.
func TestByHostPendingIsLocal(t *testing.T) {
	e := newSidebarEnv(t)
	snap := remoteFixture()
	snap.Pending = map[string]spaces.PendingOp{"/home/me/homelab/.worktrees/dns": spaces.PendingRemove}
	e.m.Update(snap)
	if r := e.m.rows[e.hostRow("white", "white:homelab@dns")]; e.m.isBusy(r) {
		t.Errorf("white's dns is busy with this machine's removal")
	}
}

// A worktree another host is removing is busy on every machine that shows it, and is not opened.
func TestByHostPendingThere(t *testing.T) {
	e := newSidebarEnv(t)
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.Pending = map[string]spaces.PendingOp{"white:/home/me/homelab/.worktrees/dns": spaces.PendingRemove}
	snap.Remotes["white"] = rv
	snap.Pending = map[string]spaces.PendingOp{"white:/home/me/homelab/.worktrees/dns": spaces.PendingRemove}
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	busy := e.m.isBusy(e.m.rows[e.m.cursor])
	cmd := e.m.openOrResumeCmd(*e.m.rows[e.m.cursor].Worktree, spaces.OpenOptions{})
	if !busy || cmd != nil || fmt.Sprint(e.m.failed) != "white:homelab@dns is being removed on white" {
		t.Errorf("busy %v, opened %v, failed %v", busy, cmd != nil, e.m.failed)
	}
}

// On the list by host, the list's own menu, right clicked below a host's rows, makes spaces and groups on
// that host, and says so; above the list, on this machine.
func TestByHostListMenuHost(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(remoteFixture())
	e.m.render()
	items := func(y int) []string {
		e.m.openSortMenu(y)
		defer func() { e.m.menu = nil }()
		var out []string
		for _, it := range e.m.menu.items {
			if title := it.Title; strings.Contains(title, " on ") {
				out = append(out, title)
			}
		}
		return out
	}
	below := headerRows + len(e.m.rows) - e.m.offset
	got := [][]string{items(below), items(0)}
	local := hostName("")
	want := [][]string{
		{"New space on white", "Add repository on white", "New group on white"},
		{"New space on " + local, "Add repository on " + local, "New group on " + local},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// Another host's copy with only its saved file here, as closing it with the session saver leaves, is
// forgotten here: the file is this machine's.
func TestByHostForgetsCopy(t *testing.T) {
	e := newSidebarEnv(t)
	launched := fakeKitten(t)
	snap := remoteFixture()
	snap.Saved = map[string]bool{"white:homelab": true}
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab")
	cmd := e.press("x")
	if cmd == nil {
		t.Fatal("x on white's saved copy ran nothing")
	}
	cmd()
	got := launched()
	if want := []string{"forget", "white:homelab"}; len(got) < len(want) || !slices.Equal(got[len(got)-len(want):], want) {
		t.Errorf("x launched %q, want it to end in %q", got, want)
	}
}

// twoWhiteSpacesFixture is remoteFixture with white keeping lab after homelab, at gr's root here, with
// linked worktrees a and b, in git's order.
func twoWhiteSpacesFixture() spaces.Snapshot {
	snap := remoteFixture()
	rv := snap.Remotes["white"]
	rv.Spaces = append(rv.Spaces, spaces.Space{Name: "lab", Root: "/src/gr", Worktrees: []spaces.Worktree{
		{Path: "/src/gr", Branch: "main", Session: "white:lab", Host: "white"},
		{Path: "/src/gr/.worktrees/a", Branch: "a", Session: "white:lab@a", Host: "white"},
		{Path: "/src/gr/.worktrees/b", Branch: "b", Session: "white:lab@b", Host: "white"},
	}})
	snap.Remotes["white"] = rv
	return snap
}

// whiteSessions are the sessions of white's rows, in order.
func (e *sidebarEnv) whiteSessions() []string {
	var out []string
	for _, r := range e.m.rows {
		if r.Host == "white" && r.Worktree != nil {
			out = append(out, r.Worktree.Session)
		}
	}
	return out
}

// This machine's order of a space's linked worktrees, and what it holds while the mouse is pressed, are
// its own spaces': another host's space at the same root keeps its own order.
func TestByHostOrderIsPerHost(t *testing.T) {
	e := newSidebarEnv(t)
	snap := twoWhiteSpacesFixture()
	snap.Order.Worktrees = map[string][]string{"/src/gr": {"b", "a"}}
	e.m.Update(snap)
	want := []string{"white:default", "white:homelab", "white:homelab@dns", "white:lab", "white:lab@a", "white:lab@b"}
	if got := e.whiteSessions(); !reflect.DeepEqual(got, want) {
		t.Errorf("white's rows %q, want %q", got, want)
	}
	gr := e.m.rows[e.hostRow("", "gr")]
	e.m.press = &press{row: gr, key: rowKey(gr)}
	e.m.keepOrder()
	e.m.setRows()
	if got := e.whiteSessions(); !reflect.DeepEqual(got, want) {
		t.Errorf("held, white's rows %q, want %q", got, want)
	}
}

// Moving another host's space in an automatic mode switches to manual, every host's worktrees saved in
// the order shown, so this machine's do not move.
func TestByHostMoveKeepsLocalOrder(t *testing.T) {
	e := newSidebarEnv(t)
	was := queueEdit
	queueEdit = func(*spaces.Poller, string, spaces.SpaceEdit) <-chan error {
		done := make(chan error, 1)
		done <- nil
		return done
	}
	t.Cleanup(func() { queueEdit = was })
	snap := whiteSpacesFixture()
	snap.Order = spaces.Order{Mode: spaces.SortActivity, Focused: map[string]float64{"gr@fix": 50, "gr@dev": 10}}
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab")
	if cmd := e.press("J"); cmd == nil {
		t.Fatal("J on white's homelab ran nothing")
	}
	var gr []string
	for _, r := range e.m.rows {
		if r.Host == "" && r.Space != nil && r.Space.Name == "gr" && r.Worktree != nil {
			gr = append(gr, r.Worktree.Session)
		}
	}
	type state struct {
		Sort  string
		Order map[string][]string
		Rows  []string
	}
	want := state{Sort: "manual", Order: map[string][]string{"/src/docs": {"notes"}, "/src/gr": {"fix", "dev"}, "white:/home/me/homelab": {"dns"}}, Rows: []string{"gr", "gr@fix", "gr@dev"}}
	if got := (state{savedSort(), savedOrder(), gr}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// K and J move another host's linked worktree among its space's, an order this machine keeps by host and
// root, which leaves this machine's space at the same root as it is.
func TestByHostMoveWorktree(t *testing.T) {
	e := newSidebarEnv(t)
	snap := twoWhiteSpacesFixture()
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:lab@a")
	e.press("J")
	local := func() []string {
		var out []string
		for _, r := range e.m.rows {
			if r.Host == "" && r.Space != nil && r.Space.Name == "gr" && r.Worktree != nil {
				out = append(out, r.Worktree.Session)
			}
		}
		return out
	}
	type state struct {
		Order map[string][]string
		White []string
		Local []string
	}
	want := state{
		Order: map[string][]string{"white:/src/gr": {"b", "a"}},
		White: []string{"white:default", "white:homelab", "white:homelab@dns", "white:lab", "white:lab@b", "white:lab@a"},
		Local: []string{"gr", "gr@dev", "gr@fix"},
	}
	if got := (state{savedOrder(), e.whiteSessions(), local()}); !reflect.DeepEqual(got, want) {
		t.Errorf("after J, got %+v, want %+v", got, want)
	}
	snap.Order.Worktrees = savedOrder()
	e.m.Update(snap)
	if got := (state{savedOrder(), e.whiteSessions(), local()}); !reflect.DeepEqual(got, want) {
		t.Errorf("loaded, got %+v, want %+v", got, want)
	}
}

// The list's menu below another host's rows lists that host's groups, and hides one of them alone, kept by
// host, so this machine's group of the same name stays.
func TestByHostHideGroup(t *testing.T) {
	e := newSidebarEnv(t)
	e.m.Update(tea.WindowSizeMsg{Width: 30, Height: 60})
	snap := groupsFixture()
	snap.Remotes = remoteFixture().Remotes
	rv := snap.Remotes["white"]
	rv.Spaces[0].Group, rv.Groups = "work", []string{"work"}
	snap.Remotes["white"] = rv
	e.m.Update(snap)
	e.m.render()
	type groups struct {
		Names []string
		Shown []bool
	}
	menu := func(y int) groups {
		e.m.openSortMenu(y)
		var g groups
		for i, it := range e.m.menu.items {
			if it.Is(actShowGroup) {
				g.Names, g.Shown = append(g.Names, it.Title), append(g.Shown, e.m.menu.chosen[i])
			}
		}
		return g
	}
	if got, want := menu(headerRows+len(e.m.rows)-e.m.offset), (groups{[]string{"work"}, []bool{true}}); !reflect.DeepEqual(got, want) {
		t.Errorf("white's groups %+v, want %+v", got, want)
	}
	e.m.render()
	e.menuItem("work")
	spacesOf := func(host string) []string {
		var out []string
		for _, r := range e.m.rows {
			if r.Host == host && r.Main && !r.Other {
				out = append(out, r.Space.Name)
			}
		}
		return out
	}
	type state struct {
		Saved []string
		White []string
		Local []string
		Menu  groups
	}
	e.m.menu = nil
	got := state{savedHidden(), spacesOf("white"), spacesOf(""), menu(0)}
	want := state{
		Saved: []string{"white:work"},
		Local: []string{"broken", "gr", "docs", "kitty"},
		Menu:  groups{[]string{"work", "personal"}, []bool{true, true}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// b on another host's copy opens its PR by the URL its host said, with gh told the repository, as the
// copy's directory is there; a PR with no URL is not offered.
func TestByHostOpenPR(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	e := newSidebarEnv(t)
	snap := remoteFixture()
	key := "white:/home/me/homelab/.worktrees/dns"
	snap.Git[key] = gitstate.State{PR: &gh.PR{Number: 7, State: "open"}}
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	noURL := e.press("b") != nil
	snap.Git[key] = gitstate.State{PR: &gh.PR{Number: 7, State: "open", URL: "https://github.com/o/homelab/pull/7"}}
	e.m.Update(snap)
	calls := fakeGh(t, false)
	var said tea.Msg
	if cmd := e.press("b"); cmd != nil {
		said = cmd()
	}
	got := []any{noURL, said, calls()}
	want := []any{false, nil, []string{dir, "browse", "7", "--repo", "github.com/o/homelab"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// With the session saver, another host's copy with windows open is suspended here, as it is closed here:
// its saved file is this machine's, and resuming it opens it from that file.
func TestByHostSuspendsCopy(t *testing.T) {
	e := newSidebarEnv(t)
	launched := fakeKitten(t)
	snap := remoteFixture()
	snap.Config.SessionsDir, snap.Config.Kitty.SaveSessions = t.TempDir(), true
	snap.Kitty.Windows = map[string]int{"white:homelab@dns": 1}
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.hostRow("white", "white:homelab@dns")
	cmd := e.press("z")
	if cmd == nil {
		t.Fatal("z on white's copy ran nothing")
	}
	cmd()
	got := launched()
	if want := []string{"suspend", "white:homelab@dns"}; len(got) < len(want) || !slices.Equal(got[len(got)-len(want):], want) {
		t.Errorf("z launched %q, want it to end in %q", got, want)
	}
}

// Hiding another host's group takes its copies' status entries out with its rows, and showing it again
// brings them back; this machine's statuses stay.
func TestByHostHiddenGroupStatuses(t *testing.T) {
	e := newSidebarEnv(t)
	snap := remoteFixture()
	white := snap.Remotes["white"]
	white.Spaces[0].Group = "lab"
	snap.Remotes["white"] = white
	snap.Kitty.Statuses = append(snap.Kitty.Statuses, status.Status{Window: 30, Session: "white:homelab@dns", Record: status.Record{State: "blocked"}})
	e.m.Update(snap)
	windows := func() []int {
		var out []int
		for _, s := range e.m.kitty.Statuses {
			out = append(out, s.Window)
		}
		return out
	}
	before := windows()
	e.m.toggleHidden("white", "lab")
	hidden := windows()
	e.m.toggleHidden("white", "lab")
	got := [][]int{before, hidden, windows()}
	if want := [][]int{{20, 21, 22, 23, 30}, {20, 21, 22, 23}, {20, 21, 22, 23, 30}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A host that answers but runs another kspaces is said to need an update, not to be unreachable.
func TestHostNeedsUpdate(t *testing.T) {
	e := newSidebarEnv(t)
	snap := remoteFixture()
	rv := snap.Remotes["nas"]
	rv.Outdated = true
	snap.Remotes["nas"] = rv
	e.m.Update(snap)
	e.m.render()
	want := "\u25bc nas needs update " + strings.Repeat("\u2500", 11)
	if got := e.spacesScreen(); !slices.Contains(got, want) {
		t.Errorf("no %q in\n%q", want, got)
	}
}
