package spaces

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/gittest"
	"github.com/chancez/kspaces/internal/spacestest"
)

// A host's server creates a worktree where the space's config puts it, and removes one ending the
// provider's sessions tagged with it, with no kitty to ask: the windows are another machine's.
func TestHostWorktrees(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	r := gittest.New(t)
	r.Commit("first")
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	scripts := map[string]string{
		// Any kitty asked fails the test's removal.
		"kitten": "#!/bin/sh\necho kitten \"$*\" >> " + log + "\nexit 1\n",
		"prov": "#!/bin/sh\ncat > /dev/null\ncase $1 in\n" +
			"capabilities) echo '{\"capabilities\": [\"list\", \"kill\", \"remove\"]}' ;;\n" +
			"list) echo '{\"sessions\": [" +
			"{\"id\": \"@a\", \"name\": \"a\", \"space\": \"" + filepath.Base(r.Dir) + "\", \"state\": \"running\", \"tags\": {\"worktree\": \"dev\"}}, " +
			"{\"id\": \"@b\", \"name\": \"b\", \"space\": \"" + filepath.Base(r.Dir) + "\", \"state\": \"running\"}]}' ;;\n" +
			"*) echo \"$1\" >> " + log + " ;;\nesac\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("KITTY_INSTALLATION_DIR", "")
	spacestest.Keep(t, r.Dir)
	cfg := config.Config{Provider: []string{filepath.Join(bin, "prov")}, Worktrees: config.Worktrees{Dir: ".worktrees", BranchPrefix: "pr/me"}}

	wt, err := CreateOnHost(cfg, r.Dir, "pr/me/dev", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(r.Dir, ".worktrees", "dev")
	if want := (Worktree{Path: dir, Branch: "pr/me/dev", Session: filepath.Base(r.Dir) + "@dev"}); wt != want {
		t.Errorf("created %+v, want %+v", wt, want)
	}
	if err := RemoveOnHost(cfg, dir, RemoveOptions{DeleteBranch: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v", dir, err)
	}
	if branches := strings.TrimSpace(r.Git("branch", "--format=%(refname:short)")); branches != "main" {
		t.Errorf("branches %q, want main alone", branches)
	}
	data, _ := os.ReadFile(log)
	// The session tagged with dev was killed; nothing asked kitty.
	if got, want := strings.Fields(string(data)), []string{"kill"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}

// A host's server looks a PR up as the space there checks it out, from gh or from one gh listed, and
// creates the worktrees of a PR and of an issue where the space's config puts them, recording the issue.
func TestHostPRAndIssueWorktrees(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	r, _ := prRepos(t)
	root := r.Dir
	fakeGH(t, map[string]string{
		"3": `{"headRefName":"feat","headRepositoryOwner":{"id":"U_1","login":"o"},"isCrossRepository":false,"number":3,"title":"Add feat","url":"https://github.com/o/r/pull/3"}`,
	})
	spacestest.Keep(t, root)
	cfg := config.Config{Worktrees: config.Worktrees{Dir: ".worktrees", BranchPrefix: "pr/me"}}
	type result struct {
		Typed, Listed PR
		PRWT, IssueWT Worktree
		Issue         int
	}
	var got result
	var err error
	if got.Typed, err = LookUpPROnHost(cfg, root, Ref{Arg: "3", Number: 3}, nil); err != nil {
		t.Fatal(err)
	}
	if got.Listed, err = LookUpPROnHost(cfg, root, Ref{}, &gh.PRView{Number: 5, Title: "Use 123", HeadRef: "123", Owner: "o", URL: "https://github.com/o/r/pull/5"}); err != nil {
		t.Fatal(err)
	}
	if got.PRWT, err = CreatePROnHost(cfg, root, got.Typed); err != nil {
		t.Fatal(err)
	}
	if got.IssueWT, err = CreateIssueOnHost(cfg, root, 12, "pr/me/12-crash", ""); err != nil {
		t.Fatal(err)
	}
	got.Issue = git.BranchIssue(root, "pr/me/12-crash")
	want := result{
		Typed:   PR{Number: 3, Title: "Add feat", HeadRef: "feat", Owner: "o", Remote: "origin", Branch: "feat"},
		Listed:  PR{Number: 5, Title: "Use 123", HeadRef: "123", Owner: "o", Remote: "origin", Branch: "123", Exists: true},
		PRWT:    Worktree{Path: filepath.Join(root, ".worktrees", "feat"), Branch: "feat", Session: "space@feat"},
		IssueWT: Worktree{Path: filepath.Join(root, ".worktrees", "12-crash"), Branch: "pr/me/12-crash", Session: "space@12-crash"},
		Issue:   12,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
	if _, err := CreateIssueOnHost(cfg, root, 13, " ", ""); err == nil || err.Error() != "give a branch" {
		t.Errorf("no branch: %v", err)
	}
}

// A host's server says which of its provider's sessions closing one of its worktrees' kitty sessions on
// another machine comes to, by their worktree, and ends or shelves them; leaving them is no choice.
func TestHostClosing(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	r := gittest.New(t)
	r.Commit("first")
	r.Worktree("dev", filepath.Join(r.Dir, ".worktrees", "dev"))
	name := filepath.Base(r.Dir)
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	prov := "#!/bin/sh\ncase $1 in\n" +
		"capabilities) cat > /dev/null; echo '{\"capabilities\": [\"list\", \"kill\", \"shelve\"]}' ;;\n" +
		"list) cat > /dev/null; echo '{\"sessions\": [" +
		"{\"id\": \"@a\", \"name\": \"a\", \"space\": \"" + name + "\", \"state\": \"running\", \"tags\": {\"worktree\": \"dev\"}}, " +
		"{\"id\": \"@b\", \"name\": \"b\", \"space\": \"" + name + "\", \"state\": \"running\"}, " +
		"{\"id\": \"@c\", \"name\": \"c\", \"space\": \"other\", \"state\": \"running\"}]}' ;;\n" +
		"*) echo \"$1 $(cat)\" >> " + log + " ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "prov"), []byte(prov), 0o755); err != nil {
		t.Fatal(err)
	}
	spacestest.Keep(t, r.Dir)
	cfg := config.Config{Provider: []string{filepath.Join(bin, "prov")}, Worktrees: config.Worktrees{Dir: ".worktrees"}}
	dev, err := ClosingOnHost(cfg, name+"@dev")
	if err != nil {
		t.Fatal(err)
	}
	main, err := ClosingOnHost(cfg, name)
	if err != nil {
		t.Fatal(err)
	}
	caps := Capabilities{CapList: true, CapKill: true, CapShelve: true}
	a := ProviderSession{ID: "@a", Name: "a", Space: name, State: "running", Tags: map[string]string{"worktree": "dev"}}
	b := ProviderSession{ID: "@b", Name: "b", Space: name, State: "running"}
	want := []Closing{
		{Caps: caps, Fates: []Fate{FateEnd, FateShelve}, Sessions: map[string][]ProviderSession{name + "@dev": {a}}},
		{Caps: caps, Fates: []Fate{FateEnd, FateShelve}, Sessions: map[string][]ProviderSession{name: {b}}},
	}
	if got := []Closing{dev, main}; !reflect.DeepEqual(got, want) {
		t.Errorf("closing\n%+v\nwant\n%+v", got, want)
	}
	if err := EndOnHost(cfg, name+"@dev", FateEnd); err != nil {
		t.Fatal(err)
	}
	if err := EndOnHost(cfg, name, FateShelve); err != nil {
		t.Fatal(err)
	}
	left := EndOnHost(cfg, name, FateLeave)
	data, _ := os.ReadFile(log)
	type result struct {
		Ran  []string
		Left string
	}
	got := result{strings.Split(strings.TrimSpace(string(data)), "\n"), left.Error()}
	wantRan := result{[]string{`kill {"session":"@a"}`, `shelve {"session":"@b"}`}, "the session provider cannot leave the sessions of " + name}
	if !reflect.DeepEqual(got, wantRan) {
		t.Errorf("got %q, want %q", got, wantRan)
	}
}
