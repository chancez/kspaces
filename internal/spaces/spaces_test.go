package spaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/gittest"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/status"
	"github.com/chancez/kspaces/internal/term"
)

func TestWorktreeSessions(t *testing.T) {
	porcelain := `worktree /src/gr
HEAD 1111111111111111111111111111111111111111
branch refs/heads/main

worktree /src/gr/.worktrees/dev
HEAD 2222222222222222222222222222222222222222
branch refs/heads/pr/chancez/dev

worktree /src/gr/.worktrees/gone
HEAD 3333333333333333333333333333333333333333
branch refs/heads/old
prunable gitdir file points to non-existent location

worktree /src/gr/.worktrees/bisect
HEAD 4444444444444444444444444444444444444444
detached
`
	got := fromGit("gr", git.ParseWorktrees(porcelain))
	want := []Worktree{
		{Path: "/src/gr", Branch: "main", Session: "gr"},
		{Path: "/src/gr/.worktrees/dev", Branch: "pr/chancez/dev", Session: "gr@dev"},
		{Path: "/src/gr/.worktrees/bisect", Branch: "", Session: "gr@bisect"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

// A bare repository has no files to open, so its first checked out worktree is the space's main one.
func TestWorktreeSessionsBare(t *testing.T) {
	porcelain := `worktree /src/gr.git
bare

worktree /src/gr/main
HEAD 1111111111111111111111111111111111111111
branch refs/heads/main
`
	got := fromGit("gr", git.ParseWorktrees(porcelain))
	want := []Worktree{{Path: "/src/gr/main", Branch: "main", Session: "gr"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

// rowNames shows rows as their worktree's session, with "" for the blank rows between spaces, a group's
// header as [NAME], and a space's row with no worktree, as one whose worktrees could not be listed, as
// its name.
func rowNames(rows []Row) []string {
	var ans []string
	for _, r := range rows {
		switch {
		case r.HiddenWorktrees && r.Folded:
			ans = append(ans, "[hidden worktrees] (folded)")
		case r.HiddenWorktrees:
			ans = append(ans, "[hidden worktrees]")
		case r.Group != nil && r.Group.Hidden && r.Folded:
			ans = append(ans, "[hidden] (folded)")
		case r.Group != nil && r.Group.Hidden:
			ans = append(ans, "[hidden]")
		case r.Group != nil && r.Folded:
			ans = append(ans, "["+r.Group.Name+"] (folded)")
		case r.Group != nil:
			ans = append(ans, "["+r.Group.Name+"]")
		case r.Space == nil:
			ans = append(ans, "")
		case r.Worktree == nil:
			ans = append(ans, r.Space.Name)
		case r.Folded:
			ans = append(ans, r.Worktree.Session+" (folded)")
		default:
			ans = append(ans, r.Worktree.Session)
		}
	}
	return ans
}

func TestBuildRows(t *testing.T) {
	others := []Space{{Name: "default", Worktrees: []Worktree{{Session: "default"}}}}
	spaces := []Space{
		{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{{Session: "gr"}, {Session: "gr@dev"}, {Session: "gr@fix"}}},
		{Name: "kitty", Root: "/src/kitty", Worktrees: []Worktree{{Session: "kitty"}}},
		{Name: "docs", Root: "/src/docs", Worktrees: []Worktree{{Session: "docs"}, {Session: "docs@notes"}}},
	}
	// Folding a space with no linked worktrees changes nothing.
	got := rowNames(BuildRows(others, spaces, map[string]bool{"/src/docs": true, "/src/kitty": true}, nil, Order{}))
	want := []string{"default", "", "gr", "gr@dev", "gr@fix", "", "kitty", "", "docs (folded)"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// The hidden spaces are listed last, under their header, which is folded until HiddenKey says otherwise
// or nothing is folded, whatever group each is in, and a group whose spaces are all hidden is left with its header alone. A
// group left out of the list leaves its hidden spaces out too.
func TestBuildRowsHidden(t *testing.T) {
	spaces := []Space{
		{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{{Session: "gr"}}},
		{Name: "old", Root: "/src/old", Hidden: true, Worktrees: []Worktree{{Session: "old"}, {Session: "old@dev"}}},
		{Name: "kitty", Root: "/src/kitty", Group: "work", Worktrees: []Worktree{{Session: "kitty"}}, Hidden: true},
		{Name: "dune", Root: "/src/dune", Group: "home", Worktrees: []Worktree{{Session: "dune"}}, Hidden: true},
	}
	got := [][]string{
		rowNames(BuildRows(nil, spaces, map[string]bool{}, nil, Order{})),
		rowNames(BuildRows(nil, spaces, map[string]bool{HiddenKey: true}, map[string]bool{"home": true}, Order{})),
		rowNames(BuildRows(nil, spaces, nil, map[string]bool{"home": true}, Order{})),
	}
	want := [][]string{
		{"gr", "", "[home]", "", "[work]", "", "[hidden] (folded)"},
		{"gr", "", "[work]", "", "[hidden]", "old", "old@dev", "", "kitty"},
		{"gr", "", "[work]", "", "[hidden]", "old", "old@dev", "", "kitty"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// A space's hidden worktrees go after its others and its missing ones, under a row of their own, folded
// until HiddenWorktreesKey says otherwise or nothing is folded; a filter keeps the row when one of them
// matches, folded, or above the match, unfolded.
func TestBuildRowsHiddenWorktrees(t *testing.T) {
	spaces := []Space{{Name: "gr", Root: "/src/gr", HiddenWorktrees: []string{"old", "fix"},
		Worktrees: []Worktree{{Session: "gr", Path: "/src/gr"}, {Session: "gr@dev", Path: "/w/dev"}, {Session: "gr@fix", Path: "/w/fix"}, {Session: "gr@old", Path: "/w/old"}},
		Missing:   []Worktree{{Session: "gr@gone"}}}}
	fixOnly := func(rows []Row) []Row {
		return Narrow(rows, func(Row) bool { return false }, func(r Row) bool { return r.Worktree.Session == "gr@fix" })
	}
	got := [][]string{
		rowNames(BuildRows(nil, spaces, map[string]bool{}, nil, Order{})),
		rowNames(BuildRows(nil, spaces, nil, nil, Order{})),
		rowNames(fixOnly(BuildRows(nil, spaces, map[string]bool{}, nil, Order{}))),
		rowNames(fixOnly(BuildRows(nil, spaces, map[string]bool{HiddenWorktreesKey("/src/gr"): true}, nil, Order{}))),
	}
	want := [][]string{
		{"gr", "gr@dev", "gr@gone", "[hidden worktrees] (folded)"},
		{"gr", "gr@dev", "gr@gone", "[hidden worktrees]", "gr@fix", "gr@old"},
		{"gr", "[hidden worktrees] (folded)"},
		{"gr", "[hidden worktrees]", "gr@fix"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestWorktreeDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Worktrees: config.Worktrees{Dir: ".worktrees", BranchPrefix: "pr/me"}}
	got := []string{
		// The default drops the prefix and turns / into -.
		WorktreeDir(cfg, "/src/gr", "pr/me/fix/bug", ""),
		// A branch without the prefix keeps all of its name.
		WorktreeDir(cfg, "/src/gr", "release/1.0", ""),
		// A given directory: relative to the space, absolute, or under the home directory.
		WorktreeDir(cfg, "/src/gr", "pr/me/x", "../gr-x"),
		WorktreeDir(cfg, "/src/gr", "pr/me/x", "/tmp/x/"),
		WorktreeDir(cfg, "/src/gr", "pr/me/x", "~/wt/x"),
	}
	want := []string{"/src/gr/.worktrees/fix-bug", "/src/gr/.worktrees/release-1.0", "/src/gr-x", "/tmp/x", filepath.Join(home, "wt/x")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	// A trailing / in the prefix is the same prefix.
	starts := []string{
		BranchStart(cfg),
		BranchStart(config.Config{Worktrees: config.Worktrees{BranchPrefix: "pr/me/"}}),
		BranchStart(config.Config{}),
	}
	if want := []string{"pr/me/", "pr/me/", ""}; !reflect.DeepEqual(starts, want) {
		t.Fatalf("got %q, want %q", starts, want)
	}
}

func TestCreateWorktree(t *testing.T) {
	r := gittest.New(t)
	r.Commit("first")
	r.Git("branch", "old")
	root := r.Dir
	space := Space{Name: "repo", Root: root}

	// A new branch.
	got, err := CreateWorktree(space, "pr/me/fix", filepath.Join(root, ".worktrees", "fix"))
	if err != nil {
		t.Fatal(err)
	}
	want := Worktree{Path: filepath.Join(root, ".worktrees", "fix"), Branch: "pr/me/fix", Session: "repo@fix"}
	if got != want {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
	// An existing branch is checked out rather than created, wherever it is put.
	if got, err = CreateWorktree(space, "old", filepath.Join(root, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	if want := (Worktree{Path: filepath.Join(root, "elsewhere"), Branch: "old", Session: "repo@elsewhere"}); got != want {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
	if ws := LoadSpace(root).Worktrees; len(ws) != 3 || ws[1].Branch != "pr/me/fix" || ws[2].Branch != "old" {
		t.Fatalf("git lists %#v", ws)
	}
	// git's own refusal comes back as the error: the directory is taken.
	if _, err := CreateWorktree(space, "new", filepath.Join(root, "elsewhere")); err == nil {
		t.Fatal("a second worktree in the same directory was created")
	}
	for _, branch := range []string{"two words", "pr/me/", " "} {
		if _, err := CreateWorktree(space, branch, filepath.Join(root, "bad")); err == nil {
			t.Fatalf("branch %q was accepted", branch)
		}
	}
}

func TestPlaceSessions(t *testing.T) {
	spaces := []Space{
		{Name: "gr", Worktrees: []Worktree{
			{Path: "/src/gr", Session: "gr"},
			{Path: "/src/gr/.worktrees/dev", Session: "gr@dev"},
		}},
		{Name: "broken", Err: errors.New("not a git repository")},
	}
	open := map[string]term.ID{"gr": "1", "default": "2", "scratch": "3", "gr@gone": "4", "broken@x": "5", "nope@x": "6"}
	saved := []string{"default", "gr@dev", "old", "gr@saved", "gr@gone", "gr@"}

	got := placeSessions(spaces, open, saved, nil)
	// gr's sessions that match no worktree of it are its missing ones; a broken space's and an unknown
	// space's stay others, as does a bare gr@.
	want := []Space{
		{Name: "broken@x", Worktrees: []Worktree{{Session: "broken@x"}}},
		{Name: "default", Worktrees: []Worktree{{Session: "default"}}},
		{Name: "gr@", Worktrees: []Worktree{{Session: "gr@"}}},
		{Name: "nope@x", Worktrees: []Worktree{{Session: "nope@x"}}},
		{Name: "old", Worktrees: []Worktree{{Session: "old"}}},
		{Name: "scratch", Worktrees: []Worktree{{Session: "scratch"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("others %#v\nwant %#v", got, want)
	}
	if want := []Worktree{{Session: "gr@gone"}, {Session: "gr@saved"}}; !reflect.DeepEqual(spaces[0].Missing, want) {
		t.Fatalf("missing %#v\nwant %#v", spaces[0].Missing, want)
	}
}

// A space's missing worktrees are listed after its linked ones, and fold with them.
func TestMissingRows(t *testing.T) {
	spaces := []Space{{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{
		{Path: "/src/gr", Branch: "main", Session: "gr"},
		{Path: "/src/gr/.worktrees/dev", Branch: "dev", Session: "gr@dev"},
	}}}
	open := map[string]term.ID{"gr": "1", "gr@open": "2", "kitty@x": "3", "default": "4"}
	others := placeSessions(spaces, open, []string{"gr@saved", "default"}, nil)
	gr := &spaces[0]
	got := BuildRows(others, spaces, nil, nil, Order{})
	want := []Row{
		{Space: &others[0], Worktree: &others[0].Worktrees[0], Main: true, Other: true},
		{Space: &others[1], Worktree: &others[1].Worktrees[0], Main: true, Other: true},
		{},
		{Space: gr, Worktree: &gr.Worktrees[0], Main: true},
		{Space: gr, Worktree: &gr.Worktrees[1]},
		{Space: gr, Worktree: &gr.Missing[0], Missing: true},
		{Space: gr, Worktree: &gr.Missing[1], Missing: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
	if got := rowNames(got); !reflect.DeepEqual(got, []string{"default", "kitty@x", "", "gr", "gr@dev", "gr@open", "gr@saved"}) {
		t.Fatalf("rows %q", got)
	}
	var dirs []string
	for _, r := range want[4:] {
		dirs = append(dirs, r.Dir())
	}
	if want := []string{"dev", "open", "saved"}; !reflect.DeepEqual(dirs, want) {
		t.Fatalf("dirs %q, want %q", dirs, want)
	}

	// Missing ones alone make a space foldable, and folding hides them.
	solo := []Space{{Name: "kitty", Root: "/src/kitty", Worktrees: []Worktree{{Path: "/src/kitty", Session: "kitty"}}, Missing: []Worktree{{Session: "kitty@x"}}}}
	got = BuildRows(nil, solo, map[string]bool{"/src/kitty": true}, nil, Order{})
	if want := []Row{{Space: &solo[0], Worktree: &solo[0].Worktrees[0], Main: true, Folded: true}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("folded %#v\nwant %#v", got, want)
	}
}

func TestOpenActions(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	files := map[string]string{
		"gr":     "new_tab\ncd /src/gr\nlaunch\n",
		"gr@dev": "",
		// What save_sessions.py leaves for the default session once its last window has closed.
		"default": "",
		"old":     "new_tab\nlayout tall\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name+".kitty-session"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{Launch: []string{"launch"}, SessionsDir: dir}
	st := kitty.State{Sessions: map[string]term.ID{"gr@fix": "7"}}
	file := func(name string) string { return filepath.Join(dir, name+".kitty-session") }
	newTab := func(cwd, session string, vars ...string) []string {
		return append([]string{"launch", "--type=tab", "--cwd=" + cwd, "--add-to-session=" + session}, vars...)
	}
	for _, c := range []struct {
		cfg  config.Config
		wt   Worktree
		want [][]string
	}{
		{cfg, Worktree{Path: "/src/gr/.worktrees/fix", Session: "gr@fix"}, [][]string{{"goto_session", file("gr@fix")}}},
		{cfg, Worktree{Path: "/src/gr", Session: "gr"}, [][]string{{"goto_session", file("gr")}}},
		// A file kitty would open no window from is not restored: goto_session does nothing with it.
		{cfg, Worktree{Path: "/src/gr/.worktrees/dev", Session: "gr@dev"}, [][]string{newTab("/src/gr/.worktrees/dev", "gr@dev", "--var=kspaces_space=gr", "--var=kspaces_worktree=dev"), {"goto_session", file("gr@dev")}}},
		{cfg, Worktree{Path: "/src/gr/.worktrees/new", Session: "gr@new"}, [][]string{newTab("/src/gr/.worktrees/new", "gr@new", "--var=kspaces_space=gr", "--var=kspaces_worktree=new"), {"goto_session", file("gr@new")}}},
		// A session in no space starts in the home directory.
		{cfg, Worktree{Session: "default"}, [][]string{newTab(home, "default", "--var=kspaces_space=default"), {"goto_session", file("default")}}},
		{cfg, Worktree{Session: "old"}, [][]string{newTab(home, "old", "--var=kspaces_space=old"), {"goto_session", file("old")}}},
		// Without a sessions directory nothing is restored, and the file only names the session.
		{config.Config{Launch: cfg.Launch}, Worktree{Path: "/src/gr", Session: "gr"}, [][]string{newTab("/src/gr", "gr", "--var=kspaces_space=gr"), {"goto_session", "gr.kitty-session"}}},
	} {
		got, err := stepArgsOf(openActions(c.cfg, st, c.wt))
		if err != nil {
			t.Errorf("%s: %v", c.wt.Session, err)
		} else if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q\nwant %q", c.wt.Session, got, c.want)
		}
	}
}

func TestCycleIndex(t *testing.T) {
	got := []int{
		cycleIndex(3, 0, 1),
		cycleIndex(3, 2, 1),
		cycleIndex(3, 0, -1),
		cycleIndex(3, -1, 1),
		cycleIndex(3, -1, -1),
		cycleIndex(1, 0, 1),
	}
	if want := []int{1, 0, 2, 0, 2, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// next and prev step through this machine's open sessions in the sidebar's order, then the other hosts'
// open copies, by host and session; a session not open is passed over.
func TestOpenInOrder(t *testing.T) {
	cfg := config.Config{Hosts: map[string]config.HostSettings{"white": {}, "nas": {}}}
	snap := Snapshot{Config: &cfg,
		Spaces: []Space{{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{{Path: "/src/gr", Session: "gr"}, {Path: "/src/gr/.worktrees/dev", Session: "gr@dev"}}}},
		Kitty:  kitty.State{Sessions: map[string]term.ID{"gr@dev": "1", "white:x@y": "1", "nas:a": "2", "white:b": "1"}}}
	want := []Worktree{
		{Path: "/src/gr/.worktrees/dev", Session: "gr@dev"},
		{Session: "nas:a", Host: "nas"},
		{Session: "white:b", Host: "white"},
		{Session: "white:x@y", Host: "white"},
	}
	if got := openInOrder(snap); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// Stepping through what needs me goes blocked, failed, then done, the most recent change first in each,
// past working and idle, wrapping around; from a window that is none of them it starts at either end.
func TestAttentionStep(t *testing.T) {
	at := func(min int) time.Time { return time.Unix(int64(min)*60, 0) }
	statuses := []status.Status{
		{Window: "1", Record: status.Record{State: "done", Since: at(5)}},
		{Window: "2", Record: status.Record{State: "working", Since: at(9)}},
		{Window: "3", Record: status.Record{State: "error", Since: at(1)}},
		{Window: "4", Record: status.Record{State: "blocked", Since: at(2)}},
		{Window: "5", Record: status.Record{State: "idle", Since: at(9)}},
		{Window: "6", Record: status.Record{State: "done", Since: at(7)}},
		{Window: "7", Record: status.Record{State: "blocked", Since: at(3)}},
	}
	var order []term.ID
	for _, s := range Attention(statuses) {
		order = append(order, s.Window)
	}
	if want := []term.ID{"7", "4", "3", "6", "1"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order %v, want %v", order, want)
	}
	step := func(current term.ID, delta int) term.ID {
		s, ok := attentionStep(statuses, current, delta)
		if !ok {
			return ""
		}
		return s.Window
	}
	got := []term.ID{step("7", 1), step("3", 1), step("1", 1), step("7", -1), step("2", 1), step("2", -1), step("", 1)}
	if want := []term.ID{"4", "6", "7", "1", "7", "1", "7"}; !reflect.DeepEqual(got, want) {
		t.Errorf("steps %v, want %v", got, want)
	}
	// Nothing to attend to: working and idle only, or no statuses at all.
	if _, ok := attentionStep(statuses[1:2], "2", 1); ok {
		t.Error("a working window needs me")
	}
	if _, ok := attentionStep(nil, "", -1); ok {
		t.Error("no statuses gave a window")
	}
}

// NewSpaceRoot adds the top of the work tree a path is in, ~/ expanded, and says why it cannot add a path
// that is no directory, in no repository, or a space already, by any name.
func TestNewSpaceRoot(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	repo, plain := filepath.Join(home, "repo"), filepath.Join(home, "plain")
	for _, dir := range []string{filepath.Join(repo, "sub"), plain} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := gittest.At(t, repo)
	link := filepath.Join(home, "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	// A linked worktree, outside the repository, as one in another directory would be.
	wt := filepath.Join(home, "wt")
	r.Commit("first")
	r.Worktree("dev", wt)

	type result struct{ Root, Err string }
	check := func(roots []string, paths ...string) []result {
		var out []result
		for _, p := range paths {
			root, err := NewSpaceRoot(roots, p)
			r := result{Root: root}
			if err != nil {
				r.Err = err.Error()
			}
			out = append(out, r)
		}
		return out
	}
	// A linked worktree adds its repository: spaces are repositories, and their worktrees come with them.
	got := check([]string{plain}, repo, " ~/repo/sub ", link, "~/wt", "", "~/nothing", "~/file", plain)
	want := []result{
		{Root: repo},
		{Root: repo},
		{Root: repo},
		{Root: repo},
		{Err: "name a repository to add"},
		{Err: "~/nothing is not a directory"},
		{Err: "~/file is not a directory"},
		{Err: plain + " is not in a git repository"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	// A space configured through a symlink is the same repository.
	got = check([]string{link}, filepath.Join(repo, "sub"), wt)
	if want := []result{{Err: "~/repo is already a space"}, {Err: "~/repo is already a space"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A worktree's session lists its tabs under its row, one tab too, but folded; a folded space's row and a
// missing worktree list none.
func TestWithTabs(t *testing.T) {
	spaces := []Space{
		{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{{Session: "gr", Path: "/src/gr"}, {Session: "gr@dev", Path: "/w/dev"}}, Missing: []Worktree{{Session: "gr@gone"}}},
		{Name: "docs", Root: "/src/docs", Worktrees: []Worktree{{Session: "docs", Path: "/src/docs"}, {Session: "docs@x", Path: "/w/x"}}},
		{Name: "kitty", Root: "/src/kitty", Worktrees: []Worktree{{Session: "kitty", Path: "/src/kitty"}}},
	}
	two := func(id int) []kitty.SessionTab {
		return []kitty.SessionTab{{ID: strconv.Itoa(id), Title: "a"}, {ID: strconv.Itoa(id + 1), Title: "b"}}
	}
	tabs := map[string][]kitty.SessionTab{"gr": two(1), "gr@dev": two(3), "gr@gone": two(5), "docs": two(7), "kitty": {{ID: "9"}}}
	rows := WithTabs(BuildRows(nil, spaces, map[string]bool{"/src/docs": true}, nil, Order{}), tabs, nil, func(s string) bool { return s == "gr@dev" })
	var got []string
	for _, r := range rows {
		if r.Tab != nil {
			got = append(got, fmt.Sprintf("  tab %s %s", r.Tab.ID, r.Worktree.Session))
			continue
		}
		got = append(got, rowNames([]Row{r})...)
	}
	want := []string{"gr", "  tab 1 gr", "  tab 2 gr", "gr@dev", "gr@gone", "", "docs (folded)", "", "kitty", "  tab 9 kitty"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Another host's copy with no windows here lists the tabs its host keeps of it, each by its title, else its
// first session's title, command or directory, with what runs in it, while any of their sessions runs
// there; none once they all ended or were shelved, nor another host's, nor for one with windows here, which
// lists kitty's.
func TestKeptTabs(t *testing.T) {
	v := RemoteView{Layouts: map[string][]KeptTab{
		"homelab": {{Title: "logs", Sessions: []string{"@a"}}, {Sessions: []string{"@b", "@a"}}, {Sessions: []string{"@gone"}}},
		"media":   {{Sessions: []string{"@c"}}},
	}}
	sessions := []ProviderSession{
		{ID: "white:@a", State: "running", Title: "tail", Command: "/usr/bin/tail -f x", Cwd: "/srv"},
		{ID: "white:@b", State: "running", Command: "nvim main.go", Cwd: "/home/me"},
		{ID: "white:@c", State: "shelved", Command: "zsh"},
	}
	got := [][]kitty.SessionTab{
		KeptTabs(v, "white", "white:homelab", sessions),
		KeptTabs(v, "white", "white:media", sessions),
		KeptTabs(v, "nas", "white:homelab", sessions),
	}
	want := [][]kitty.SessionTab{
		{{ID: "0", Index: 0, Title: "logs", Program: "tail", Cwd: "/srv"}, {ID: "1", Index: 1, Title: "nvim main.go", Program: "nvim", Cwd: "/home/me"}, {ID: "2", Index: 2, Title: "tab 3"}},
		nil,
		nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	// Under the copy's row, kitty's own tabs taking their place once it has windows here.
	space := []Space{{Name: "homelab", Worktrees: []Worktree{{Session: "white:homelab", Host: "white"}}}}
	kept := func(session string) []kitty.SessionTab { return KeptTabs(v, "white", session, sessions) }
	var rows []string
	for _, r := range WithTabs(BuildRows(nil, space, nil, nil, Order{}), nil, kept, func(string) bool { return false }) {
		rows = append(rows, fmt.Sprint(r.Worktree.Session, " kept=", r.Kept, " tab=", r.Tab != nil))
	}
	open := WithTabs(BuildRows(nil, space, nil, nil, Order{}), map[string][]kitty.SessionTab{"white:homelab": {{ID: "9"}}}, kept, func(string) bool { return false })
	if want := []string{"white:homelab kept=false tab=false", "white:homelab kept=true tab=true", "white:homelab kept=true tab=true", "white:homelab kept=true tab=true"}; !reflect.DeepEqual(rows, want) || len(open) != 2 || open[1].Kept {
		t.Errorf("rows %q, open %+v", rows, open)
	}
}
