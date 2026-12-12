package spaces

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// A copy's first tab is a shell the launch wrapper puts on the host, when the provider says it does, and
// else kitten ssh there, in the copy's directory, the window here in the home directory; each with the
// launch variables that say where it belongs.
func TestRemoteTab(t *testing.T) {
	t.Setenv("KITTY_INSTALLATION_DIR", "")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Launch: []string{"launch"}, Hosts: map[string]config.HostSettings{"white": {SSH: "me@white.lan"}}}
	wt := Worktree{Path: "/home/me/gr/.worktrees/dev", Session: "white:gr@dev", Host: "white"}
	vars := []string{"--add-to-session=white:gr@dev", "--var=kspaces_space=gr", "--var=kspaces_worktree=dev", "--var=kspaces_host=white", "--var=kspaces_dir=/home/me/gr/.worktrees/dev"}
	start := append([]string{"launch", "--type=tab", "--cwd=" + home}, vars...)
	got := [][]string{}
	for _, caps := range []Capabilities{{CapHosts: true}, nil} {
		l, err := remoteTab(cfg, caps, wt)
		tab := kitty.LaunchArgs(l)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, tab)
	}
	defL, err := remoteTab(cfg, nil, Worktree{Session: "white:default", Host: "white"})
	def := kitty.LaunchArgs(defL)
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, def)
	want := [][]string{
		start,
		append(append([]string{}, start...), "kitten", "ssh", "--kitten", "cwd=/home/me/gr/.worktrees/dev", "me@white.lan"),
		{"launch", "--type=tab", "--cwd=" + home, "--add-to-session=white:default", "--var=kspaces_space=default", "--var=kspaces_host=white", "kitten", "ssh", "me@white.lan"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tabs\n%q\nwant\n%q", got, want)
	}
}

// A copy is found by its session's name on its host, its space's name for its main worktree, and HOST:
// alone is the host's default; a host the config does not name is an error.
func TestFindCopy(t *testing.T) {
	data := HostData{Config: &config.Config{}, Spaces: []sharedSpace{{Name: "gr", Root: "/home/me/gr", Worktrees: []Worktree{
		{Path: "/home/me/gr", Branch: "main", Session: "gr"},
		{Path: "/home/me/gr/.worktrees/dev", Branch: "dev", Session: "gr@dev"},
	}}}, AdHoc: []KeptSpace{{Name: "notes", Dir: "/home/me/notes"}}}
	UseRemotes(func(name string, h config.HostSettings) Host { return &fakeHost{data: data} })
	t.Cleanup(func() { UseRemotes(nil) })
	cfg := config.Config{Hosts: map[string]config.HostSettings{"white": {}}}
	var got []Worktree
	for _, session := range []string{"gr@dev", "gr", "", "notes", "media"} {
		wt, err := FindCopy(cfg, "white", session)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, wt)
	}
	want := []Worktree{
		{Path: "/home/me/gr/.worktrees/dev", Branch: "dev", Session: "white:gr@dev", Host: "white"},
		{Path: "/home/me/gr", Branch: "main", Session: "white:gr", Host: "white"},
		{Session: "white:default", Host: "white"},
		// Its ad hoc space, in its directory, and a space of its sessions in no space, in its home.
		{Session: "white:notes", Host: "white", Path: "/home/me/notes"},
		{Session: "white:media", Host: "white"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("copies\n%+v\nwant\n%+v", got, want)
	}
	if _, err := FindCopy(cfg, "white", "gr@gone"); err == nil || err.Error() != "white has no worktree whose session is gr@gone" {
		t.Errorf("a worktree white has not: %v", err)
	}
	if _, err := FindCopy(cfg, "nas", "gr"); !errors.Is(err, ErrNoHost) {
		t.Errorf("a host not named: %v", err)
	}
}

// Another host's copies open here are not sessions in no space: the hosts tab lists them under their host.
func TestCopiesNotOthers(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg := config.Config{Hosts: map[string]config.HostSettings{"white": {}}}
	sh := Shared{Config: &cfg, Saved: []string{"white:gr", "notes"}, Windows: kitty.SnapshotOf([]kitty.OSWindow{{Tabs: []kitty.Tab{
		{ID: 1, Windows: []kitty.Window{{ID: 10, SessionName: "white:gr@dev"}}},
		{ID: 2, Windows: []kitty.Window{{ID: 20, SessionName: "nas:scratch"}}},
	}}})}
	var names []string
	for _, o := range sh.View("10").Others {
		names = append(names, o.Name)
	}
	if want := []string{"nas:scratch", "notes"}; !reflect.DeepEqual(names, want) {
		t.Errorf("others %q, want %q", names, want)
	}
}

// HOST:PATH is the host's worktree that path is in, ~ the home directory a worktree there is in; a path in
// none of them is an error, not a session in no space named after it.
func TestFindCopyAt(t *testing.T) {
	data := HostData{Config: &config.Config{}, Spaces: []sharedSpace{{Name: "gr", Root: "/home/me/gr", Worktrees: []Worktree{
		{Path: "/home/me/gr", Branch: "main", Session: "gr"},
		{Path: "/home/me/gr/.worktrees/dev", Branch: "dev", Session: "gr@dev"},
	}}}, AdHoc: []KeptSpace{{Name: "notes", Dir: "/home/me/notes"}}}
	UseRemotes(func(name string, h config.HostSettings) Host { return &fakeHost{data: data} })
	t.Cleanup(func() { UseRemotes(nil) })
	cfg := config.Config{Hosts: map[string]config.HostSettings{"white": {}}}
	var got []Worktree
	for _, path := range []string{"/home/me/gr/.worktrees/dev", "/home/me/gr/cmd/", "~/gr/.worktrees/dev/x", "~/notes", "~"} {
		wt, err := FindCopy(cfg, "white", path)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, wt)
	}
	dev := Worktree{Path: "/home/me/gr/.worktrees/dev", Branch: "dev", Session: "white:gr@dev", Host: "white"}
	want := []Worktree{
		dev,
		{Path: "/home/me/gr", Branch: "main", Session: "white:gr", Host: "white"},
		dev,
		{Session: "white:notes", Host: "white", Path: "/home/me/notes"},
		{Session: "white:default", Host: "white"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("copies\n%+v\nwant\n%+v", got, want)
	}
	for _, path := range []string{"/some/path", "~/grx"} {
		if _, err := FindCopy(cfg, "white", path); err == nil || err.Error() != "white has no worktree at "+path {
			t.Errorf("%s: %v", path, err)
		}
	}
}

// openingHost is a host that records the sessions it is asked to open.
type openingHost struct {
	Host
	opened *[]string
}

func (h openingHost) OpenSession(session, path string, opts OpenOptions) error {
	*h.opened = append(*h.opened, fmt.Sprintf("%s %s %v", session, path, opts.NoLayout))
	return nil
}

// switchingTerminal is a terminal that records the sessions it is asked to switch to.
type switchingTerminal struct {
	stubTerminal
	switched *[]string
}

func (s switchingTerminal) Switch(session, file string) error {
	*s.switched = append(*s.switched, session)
	return nil
}

// On Rex, a copy opens in its host's Rex, by its session and path there, unless it is open already, and is
// switched to from here.
func TestOpenCopyOnRex(t *testing.T) {
	var opened, switched []string
	UseRemotes(func(name string, h config.HostSettings) Host { return openingHost{opened: &opened} })
	t.Cleanup(func() { UseRemotes(nil) })
	prev := term.Current()
	term.Use(switchingTerminal{switched: &switched})
	t.Cleanup(func() { term.Use(prev) })
	cfg := config.Config{Hosts: map[string]config.HostSettings{"white": {}}}
	st := term.State{Sessions: map[string]term.ID{"white:notes": "block:1"}}
	for _, c := range []struct {
		wt   Worktree
		opts OpenOptions
	}{
		{Worktree{Path: "/home/me/gr/.worktrees/dev", Session: "white:gr@dev", Host: "white"}, OpenOptions{}},
		{Worktree{Session: "white:default", Host: "white"}, OpenOptions{NoLayout: true}},
		{Worktree{Path: "/home/me/notes", Session: "white:notes", Host: "white"}, OpenOptions{}},
	} {
		if err := OpenWorktree(cfg, st, c.wt, c.opts); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"gr@dev /home/me/gr/.worktrees/dev false", "default  true"}; !reflect.DeepEqual(opened, want) {
		t.Errorf("opened %q, want %q", opened, want)
	}
	if want := []string{"white:gr@dev", "white:default", "white:notes"}; !reflect.DeepEqual(switched, want) {
		t.Errorf("switched %q, want %q", switched, want)
	}
}
