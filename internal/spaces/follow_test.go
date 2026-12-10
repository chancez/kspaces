package spaces

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// A session's space changing is what moves its windows, not its space differing from theirs: the first sight
// of a session only records it, so starting the sidebar rearranges nothing, and one that had no windows is
// recorded when it gains them.
func TestSpaceWatchChanged(t *testing.T) {
	var w spaceWatch
	shown := func(id, space string) ProviderSession {
		return ProviderSession{ID: id, Space: space, Windows: PaneIDs{"1"}}
	}
	first := &ProviderState{Sessions: []ProviderSession{shown("a", ""), shown("b", "cm"), {ID: "c", Space: "cm"}}}
	if got := w.changed(first); len(got) != 0 {
		t.Errorf("first poll changed %v, want nothing", got)
	}
	second := &ProviderState{Sessions: []ProviderSession{shown("a", "homelab"), shown("b", "cm"), shown("c", "infra")}}
	if got, want := w.changed(second), []ProviderSession{shown("a", "homelab")}; !reflect.DeepEqual(got, want) {
		t.Errorf("second poll changed %v, want %v", got, want)
	}
	if got := w.changed(second); len(got) != 0 {
		t.Errorf("third poll changed %v, want nothing once recorded", got)
	}
}

// The windows of a moved session move into a tab of its new space's session, each by the sidebar of its own
// OS window, and the keyboard goes along only from the window that had it. A window already in the space, and
// one of kspaces' own, stay. A window sharing its tab with another, but for kspaces' own, says so, as it
// leaves the tab.
func TestPlanMoves(t *testing.T) {
	data := []kitty.OSWindow{
		{IsFocused: true, Tabs: []kitty.Tab{
			{IsActive: true, Windows: []kitty.Window{
				{ID: 1, UserVars: map[string]string{"kspaces_dock": "1"}},
				{ID: 2, SessionName: "default", IsActive: true},
			}},
			{Windows: []kitty.Window{{ID: 3, SessionName: "cm@fix", IsActive: true}, {ID: 5, SessionName: "cm@fix"}}},
			{Windows: []kitty.Window{{ID: 4, SessionName: "homelab", IsActive: true}}},
		}},
		{Tabs: []kitty.Tab{{IsActive: true, Windows: []kitty.Window{{ID: 9, SessionName: "default", IsActive: true}}}}},
	}
	homelab := Space{Name: "homelab", Worktrees: []Worktree{{Session: "homelab"}}}
	moved := ProviderSession{ID: "white:@aaaa", Space: "homelab", Windows: PaneIDs{"2", "3", "4", "9"}}
	own := ProviderSession{ID: "@bbbb", Space: "notes", Windows: PaneIDs{"1"}}

	got := planMoves([]ProviderSession{moved, own}, []Space{homelab}, kitty.State{}, kitty.SnapshotOf(data), "1")
	want := []spaceMove{
		{Window: "2", Session: moved, Target: Worktree{Session: "homelab"}, Focused: true},
		{Window: "3", Session: moved, Target: Worktree{Session: "homelab"}, Shared: true},
		// 4 is in homelab already, 9 is another OS window's sidebar's, and 1 is the sidebar itself.
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("planMoves() = %#v\nwant %#v", got, want)
	}

	// A space no repository's space is, a topic space, is a session of its own name.
	topic := ProviderSession{ID: "@cccc", Space: "scratch", Windows: PaneIDs{"3"}}
	if got, want := planMoves([]ProviderSession{topic}, nil, kitty.State{}, kitty.SnapshotOf(data), "1"),
		[]spaceMove{{Window: "3", Session: topic, Target: Worktree{Session: "scratch"}, Shared: true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("planMoves(topic) = %#v\nwant %#v", got, want)
	}
}

// A window moving without the keyboard opens behind: a tab with --keep-focus, in the space's session and by
// its window when it has one, and no goto_session, which would switch to it.
func TestBehindLaunch(t *testing.T) {
	cfg := config.Config{Launch: []string{"launch"}}
	got := []term.Launch{
		behindLaunch(cfg, Worktree{Session: "cm@fix", Path: "/src/cm/.worktrees/fix"}, "7", []string{"cm", "attach", "white:@aaaa"}, ""),
		// With no window of its session to go by, the tab is the session's first.
		behindLaunch(cfg, Worktree{Session: "scratch"}, "", []string{"x"}, "/tmp"),
	}
	want := []term.Launch{
		{
			Place: term.PlaceTab, Session: "cm@fix", Anchor: "7", Cwd: "/src/cm/.worktrees/fix",
			Vars: []string{"kspaces_space=cm", "kspaces_worktree=fix"}, Argv: []string{"cm", "attach", "white:@aaaa"},
			KeepFocus: true, Via: []string{"launch"},
		},
		{Place: term.PlaceTab, Session: "scratch", Cwd: "/tmp", Vars: []string{"kspaces_space=scratch"}, Argv: []string{"x"}, KeepFocus: true, Via: []string{"launch"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("behindLaunch() =\n%+v\nwant\n%+v", got, want)
	}
}

// A window moved to a session gets that session's placeVars, and loses the ones it had that the session
// does not.
func TestMovedVars(t *testing.T) {
	keepIDs(t)
	for _, tt := range []struct {
		session string
		want    []string
	}{
		{"cm@fix", []string{"kspaces_space=cm", "kspaces_worktree=fix", "kspaces_host", "kspaces_space_id"}},
		{"scratch", []string{"kspaces_space=scratch", "kspaces_worktree", "kspaces_host", "kspaces_space_id"}},
		{"white:cm", []string{"kspaces_space=cm", "kspaces_host=white", "kspaces_worktree", "kspaces_space_id"}},
		{"gr@fix", []string{"kspaces_space=gr", "kspaces_worktree=fix", "kspaces_space_id=k3x9", "kspaces_host"}},
		{"white:gr", []string{"kspaces_space=gr", "kspaces_host=white", "kspaces_space_id=w7z2", "kspaces_worktree"}},
	} {
		if got := movedVars(tt.session); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("movedVars(%q) = %q, want %q", tt.session, got, tt.want)
		}
	}
}

// A move is kitty's set-session, then, for a window sharing its tab, a tab of its own, the keyboard staying
// put for one that did not have it, and the session's launch variables. A kitty before set-session refuses
// it and changes nothing, and the move reopens the provider's session in a tab of the space's session and
// closes the window, marked kept.
func TestMoveWindow(t *testing.T) {
	dir, _ := fakeProvider(t, map[string]string{"open": `{"argv": ["cm", "attach", "@aaaa"]}`}, nil)
	log := filepath.Join(dir, "kitten-calls")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\n" +
		"if [ \"$2\" = set-session ] && [ -f " + filepath.Join(dir, "old") + " ]; then echo 'Error: set-session is not a known subcommand for @.' >&2; exit 1; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "kitten"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KITTY_INSTALLATION_DIR", "")
	calls := func() []string {
		data, _ := os.ReadFile(log)
		os.Remove(log)
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
	cfg := config.Config{Launch: []string{"launch"}, Provider: []string{filepath.Join(dir, "prov")}}
	st := kitty.State{Sessions: map[string]term.ID{"homelab": "7"}}
	s := ProviderSession{ID: "@aaaa", Name: "notes"}
	target := Worktree{Session: "homelab", Path: "/src/homelab"}
	vars := "set-user-vars --match id:3 kspaces_space=homelab kspaces_worktree kspaces_host kspaces_space_id"

	if err := moveWindow(cfg, st, spaceMove{Window: "3", Session: s, Target: target}); err != nil {
		t.Fatal(err)
	}
	if got, want := calls(), []string{"@ set-session --match id:3 homelab", "@ " + vars}; !reflect.DeepEqual(got, want) {
		t.Errorf("alone in its tab: kitten %q\nwant %q", got, want)
	}

	if err := moveWindow(cfg, st, spaceMove{Window: "3", Session: s, Target: target, Shared: true}); err != nil {
		t.Fatal(err)
	}
	want := []string{"@ set-session --match id:3 homelab", "@ detach-window --match id:3 --target-tab new --stay-in-tab", "@ " + vars}
	if got := calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("sharing its tab: kitten %q\nwant %q", got, want)
	}

	if err := os.WriteFile(filepath.Join(dir, "old"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := moveWindow(cfg, st, spaceMove{Window: "3", Session: s, Target: target}); err != nil {
		t.Fatal(err)
	}
	want = []string{
		"@ set-session --match id:3 homelab",
		"@ action --match=id:7 launch --type=tab --cwd=/src/homelab --add-to-session=homelab --var=kspaces_space=homelab --keep-focus cm attach @aaaa",
		"@ set-user-vars --match id:3 kspaces_keep=" + string(KeepClosed),
		"@ close-window --ignore-no-match --match id:3",
	}
	if got := calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("kitty before set-session: kitten %q\nwant %q", got, want)
	}
}
