package tui

import (
	"errors"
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
	"github.com/chancez/kspaces/internal/gittest"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/spacestest"
)

// The new space form refuses a name that is none and, on this machine, a directory that is none, before
// anything is made; a directory in a repository adds the repository, and any other makes a space starting
// there, named as typed or after it; it opens what it made.
func TestNewSpaceForm(t *testing.T) {
	home := newSpaceEnv(t)
	cfg := config.Config{}
	f := newNewSpaceForm(cfg, "", "")
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	screen := func(name, dir, says, buttons string) []string {
		return []string{"", "  New space on " + hostName(""), "", "  name       " + name, "  directory  " + dir, "  group      no group", "", "  " + says, "", "   " + buttons, ""}
	}
	if got, want := formScreen(f), screen("the space's name", "the home directory", "Name the space, or a directory: one in a repository adds the repository", "Make    Cancel esc   tab next field"); !reflect.DeepEqual(got, want) {
		t.Errorf("empty:\n%q\nwant\n%q", got, want)
	}
	type step struct {
		name, dir string
		want      []string
	}
	for _, s := range []step{
		{"bad name", "", screen("bad name", "the home directory", `"bad name": a space's name is letters, digits, '.', '_' and '-'`, "Make    Cancel esc   tab next field")},
		{"scratch", "~/nothing", screen("scratch", "~/nothing", "~/nothing is not a directory", "Make    Cancel esc   tab next field")},
	} {
		f = newNewSpaceForm(cfg, "", s.dir)
		f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
		typeInto(f, s.name)
		f.Update(keyMsg("enter"))
		if got := formScreen(f); !reflect.DeepEqual(got, s.want) || f.busy {
			t.Errorf("%q in %q: busy %v\n%q\nwant\n%q", s.name, s.dir, f.busy, got, s.want)
		}
	}

	// A directory alone: in a repository, the repository's space, else one named after it.
	for dir, says := range map[string]string{
		"~/repo/sub": "Adds the repository ~/repo as the space repo, and opens it",
		"~/plain":    "Makes plain on " + hostName("") + ", starting in ~/plain, and opens it",
	} {
		f = newNewSpaceForm(cfg, "", dir)
		f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
		if got, want := formScreen(f), screen("the space's name", dir, says, "Make enter    Cancel esc   tab next field"); !reflect.DeepEqual(got, want) {
			t.Errorf("%q alone:\n%q\nwant\n%q", dir, got, want)
		}
	}

	type made struct {
		name, dir string
		opened    spaces.Worktree
	}
	for _, c := range []struct {
		host, dir string
		says      string
		want      made
	}{
		{"", "", "Makes scratch on " + hostName("") + ", starting in the home directory, and opens it", made{"scratch", "", spaces.Worktree{Session: "scratch"}}},
		{"", "~/plain", "Makes scratch on " + hostName("") + ", starting in ~/plain, and opens it", made{"scratch", filepath.Join(home, "plain"), spaces.Worktree{Session: "scratch", Path: filepath.Join(home, "plain")}}},
		// Another host's directory is the host's, as typed.
		{"white", "/srv/x", "Makes scratch on white, starting in /srv/x, and opens it", made{"scratch", "/srv/x", spaces.Worktree{Session: "white:scratch", Host: "white", Path: "/srv/x"}}},
	} {
		var got made
		f = newNewSpaceForm(cfg, c.host, c.dir)
		f.newSpace = func(a spaces.AdHocSpace) (spaces.AdHocSpace, error) { got.name, got.dir = a.Name, a.Dir; return a, nil }
		f.open = func(made spaces.AdHocSpace, _ string) error {
			got.opened = spaces.AdHocWorktree(c.host, made.Name, made.Dir)
			return nil
		}
		f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
		typeInto(f, "scratch")
		if says := formScreen(f)[7]; says != "  "+c.says {
			t.Errorf("on %q in %q it says %q, want %q", c.host, c.dir, says, c.says)
		}
		_, cmd := f.Update(keyMsg("enter"))
		if cmd == nil {
			t.Fatalf("enter on %q in %q ran nothing", c.host, c.dir)
		}
		if _, quit := f.Update(cmd()); quit == nil || quit() != tea.Quit() {
			t.Errorf("the form stayed after making: %v", f.err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("on %q in %q made %+v, want %+v", c.host, c.dir, got, c.want)
		}
	}
}

// Another host's space may have a name this machine's repository's space has: only the host checks it
// against its own.
func TestNewSpaceFormOtherHostsNames(t *testing.T) {
	spacestest.Keep(t, "/home/me/.dotfiles")
	cfg := config.Config{}
	var got []string
	for _, host := range []string{"", "white"} {
		f := newNewSpaceForm(cfg, host, "")
		f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
		typeInto(f, ".dotfiles")
		got = append(got, fmt.Sprint(f.problem()))
	}
	if want := []string{".dotfiles is a repository's space", "<nil>"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A space made that could not be opened is only opened when tried again, not made a second time.
func TestNewSpaceFormOpensAgain(t *testing.T) {
	made, opens := 0, 0
	f := newNewSpaceForm(config.Config{}, "white", "")
	f.newSpace = func(a spaces.AdHocSpace) (spaces.AdHocSpace, error) { made++; return a, nil }
	f.open = func(spaces.AdHocSpace, string) error {
		opens++
		if opens == 1 {
			return errors.New("kitty went away")
		}
		return nil
	}
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	typeInto(f, "scratch")
	for range 2 {
		if _, cmd := f.Update(keyMsg("enter")); cmd != nil {
			f.Update(cmd())
		}
	}
	if made != 1 || opens != 2 || f.err != nil {
		t.Errorf("made %d, opened %d times, err %v; want made once, opened twice", made, opens, f.err)
	}
}

// a on an ad hoc space's row in a group makes the new space in that group.
func TestNewSpaceInAdHocsGroup(t *testing.T) {
	e := newSidebarEnv(t)
	calls := fakeKittenCalls(t)
	snap := fixture(time.Now())
	snap.Spaces = append(snap.Spaces, spaces.Space{Name: "scratch", Group: "work", Worktrees: []spaces.Worktree{{Session: "scratch"}}})
	e.m.Update(snap)
	e.m.Update(tea.FocusMsg{})
	e.m.cursor = e.row("scratch")
	cmd := e.press("a")
	if cmd == nil {
		t.Fatal("a ran nothing")
	}
	cmd()
	got := calls()
	if last := got[len(got)-1]; !slices.Equal(last[len(last)-3:], []string{"new-space", "--group", "work"}) {
		t.Errorf("a launched %q, want the form on work", last)
	}
}

// What the form says wraps in a narrow popup rather than being cut short.
func TestNewSpaceFormWraps(t *testing.T) {
	f := newNewSpaceForm(config.Config{}, "white", "/srv/a/rather/long/directory/to/start/in")
	f.Update(tea.WindowSizeMsg{Width: 44, Height: 20})
	typeInto(f, "scratch")
	text := strings.Join(formScreen(f), "\n")
	for _, want := range []string{"scratch", "white", "/srv/a/rather/long/directory/to/start/in", "opens it"} {
		if !strings.Contains(text, want) || strings.Contains(text, "\u2026") {
			t.Errorf("the form says\n%s\nwant %q in it, uncut", text, want)
		}
	}
}

// The form says the group the space goes in, the one it was opened from at first, which can be changed
// to another of the host's, or to a name of none, which makes a new group.
func TestNewSpaceFormGroup(t *testing.T) {
	var made []spaces.AdHocSpace
	f := newNewSpaceForm(config.Config{}, "white", "").setGroup("work", []string{"work", "home"})
	f.newSpace = func(a spaces.AdHocSpace) (spaces.AdHocSpace, error) { made = append(made, a); return a, nil }
	f.open = func(spaces.AdHocSpace, string) error { return nil }
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	typeInto(f, "scratch")
	says := func() string { return strings.Join(formScreen(f), "\n") }
	var got []bool
	got = append(got, strings.Contains(says(), "groups: work, home"), strings.Contains(says(), "on white, in work,"))
	f.focus = 2
	f.group.Focus()
	f.Update(keyMsg("ctrl+u"))
	typeInto(f, "play")
	got = append(got, strings.Contains(says(), "on white, in a new group play,"))
	if _, cmd := f.Update(keyMsg("enter")); cmd != nil {
		f.Update(cmd())
	}
	if !reflect.DeepEqual(got, []bool{true, true, true}) || len(made) != 1 || made[0].Group != "play" {
		t.Errorf("said %v, made %+v; the form:\n%s", got, made, says())
	}
}

// The directory field lists the host's directories what is typed completes to, as the host says, and tab
// completes it as far as they agree, then goes on to the next field.
func TestNewSpaceFormCompletes(t *testing.T) {
	var asked []string
	f := newNewSpaceForm(config.Config{}, "white", "")
	f.completion.complete = func(prefix string) ([]string, error) {
		asked = append(asked, prefix)
		if prefix == "~/s" {
			return []string{"~/src/", "~/srv/"}, nil
		}
		if prefix == "~/sr" {
			return []string{"~/src/", "~/srv/"}, nil
		}
		return nil, nil
	}
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 20})
	// Only the host's answers, as a field's blink goes on for ever.
	var drain func(cmd tea.Cmd)
	drain = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				drain(c)
			}
		case dirsMsg:
			f.Update(msg)
		}
	}
	_, cmd := f.Update(keyMsg("tab"))
	drain(cmd)
	for _, r := range "~/s" {
		_, cmd = f.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		drain(cmd)
	}
	shown := strings.Contains(strings.Join(formScreen(f), "\n"), "src/  srv/")
	_, cmd = f.Update(keyMsg("tab"))
	drain(cmd)
	completed := f.dir.Value()
	_, cmd = f.Update(keyMsg("tab"))
	drain(cmd)
	if !shown || completed != "~/sr" || f.focus != 2 {
		t.Errorf("shown %v, completed to %q, focus %d, asked %q", shown, completed, f.focus, asked)
	}
}

// newSpaceEnv is a home directory of the test's own with a repository, repo, with a directory in it, and a
// directory in none, plain, and this machine's server, in memory.
func newSpaceEnv(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
	spaces.UseHost(nil)
	t.Cleanup(func() { spaces.UseHost(nil) })
	for _, dir := range []string{filepath.Join(home, "repo", "sub"), filepath.Join(home, "plain"), filepath.Join(home, ".config", "kspaces")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gittest.At(t, filepath.Join(home, "repo"))
	return home
}
