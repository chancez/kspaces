package tui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/spaces"
)

// pressKey sends the key s names, see keyMsg, and is the command it returns.
func pressKey(m tea.Model, s string) tea.Cmd {
	_, cmd := m.Update(keyMsg(s))
	return cmd
}

// run runs cmd and what it leads to, as the program would, until it is done or quits.
func run(m tea.Model, cmd tea.Cmd) {
	for cmd != nil {
		msg := cmd()
		if _, quit := msg.(tea.QuitMsg); quit || msg == nil {
			return
		}
		_, cmd = m.Update(msg)
	}
}

// formHost is a copy's host for its new worktree form: it lists main and dev, the open PR #7 and issue #3,
// looks up PR #8 and issue #3 too, and records what it is asked to create, failing for the branch
// me/taken.
type formHost struct {
	spaces.Host
	asked *[]string
}

func (h formHost) Branches(string) ([]string, error) { return []string{"main", "dev"}, nil }

func (h formHost) OpenPRs(string) ([]gh.PRView, error) {
	return []gh.PRView{{Number: 7, Title: "Fix", Author: "me", HeadRef: "fix", URL: "https://github.com/o/homelab/pull/7"}}, nil
}

func (h formHost) OpenIssues(string) ([]gh.IssueView, error) {
	return []gh.IssueView{{Number: 3, Title: "Crash on start", Author: "you", URL: "https://github.com/o/homelab/issues/3"}}, nil
}

func (h formHost) LookUpPR(root string, ref spaces.Ref, view *gh.PRView) (spaces.PR, error) {
	switch {
	case view != nil:
		*h.asked = append(*h.asked, fmt.Sprintf("look up listed PR %d", view.Number))
		return spaces.PR{Number: view.Number, Title: view.Title, HeadRef: view.HeadRef, Remote: "origin", Branch: view.HeadRef}, nil
	case ref.Number == 8:
		*h.asked = append(*h.asked, "look up PR "+ref.Arg)
		return spaces.PR{Number: 8, Title: "Feat", HeadRef: "main", Owner: "fork", Cross: true, Remote: "origin", Branch: "pr-8-main"}, nil
	}
	return spaces.PR{}, fmt.Errorf("no PR %s", ref.Arg)
}

func (h formHost) LookUpIssue(root string, ref spaces.Ref) (gh.IssueView, error) {
	*h.asked = append(*h.asked, "look up issue "+ref.Arg)
	if ref.Number != 3 {
		return gh.IssueView{}, fmt.Errorf("no issue %s", ref.Arg)
	}
	return gh.IssueView{Number: 3, Title: "Crash on start", Author: "you"}, nil
}

func (h formHost) NewWorktree(root, branch, base string) (spaces.Worktree, error) {
	*h.asked = append(*h.asked, "new "+root+" "+branch+" "+base)
	if branch == "me/taken" {
		return spaces.Worktree{}, errors.New("a branch named 'me/taken' already exists")
	}
	return spaces.Worktree{Path: root + "/.worktrees/" + strings.TrimPrefix(branch, "me/"), Branch: branch, Session: "homelab@" + strings.TrimPrefix(branch, "me/")}, nil
}

func (h formHost) NewPRWorktree(root string, pr spaces.PR) (spaces.Worktree, error) {
	*h.asked = append(*h.asked, fmt.Sprintf("new %s %+v", root, pr))
	return spaces.Worktree{Path: root + "/.worktrees/" + pr.Branch, Branch: pr.Branch, Session: "homelab@" + pr.Branch}, nil
}

func (h formHost) NewIssueWorktree(root string, issue int, branch, base string) (spaces.Worktree, error) {
	*h.asked = append(*h.asked, fmt.Sprintf("new %s issue %d %s %s", root, issue, branch, base))
	name := strings.TrimPrefix(branch, "me/")
	return spaces.Worktree{Path: root + "/.worktrees/" + name, Branch: branch, Session: "homelab@" + name}, nil
}

// homelabForm is the new worktree form of white's copy of homelab, its branch prefix me, and where what
// white was asked and what the form opened are recorded.
func homelabForm(t *testing.T) (*copyNewForm, *[]string, *[]spaces.Worktree) {
	t.Helper()
	space := spaces.Space{Name: "homelab", Root: "/home/me/homelab", Config: &config.Config{Worktrees: config.Worktrees{Dir: ".worktrees", BranchPrefix: "me"}},
		Worktrees: []spaces.Worktree{{Path: "/home/me/homelab", Branch: "main", Session: "white:homelab", Host: "white"}}}
	asked, opened := new([]string), new([]spaces.Worktree)
	h := formHost{asked: asked}
	f := newCopyNewForm(config.Config{}, "white", h, space, must(h.Branches(space.Root)))
	f.open = func(wt spaces.Worktree) error { *opened = append(*opened, wt); return nil }
	f.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	return f, asked, opened
}

// copyListed and copyLookedUp have p, a picker of f, list the open ones and look up the one chosen, as the
// program would run what the form asked.
func copyListed[V, L any](f *copyNewForm, p *ghPicker[V, L]) {
	p.open.asked = false
	f.Update(p.listOpen()())
}

func copyLookedUp[V, L any](t *testing.T, f *copyNewForm, p *ghPicker[V, L]) {
	t.Helper()
	delete(p.lookups, p.chosen.Arg)
	cmd := p.lookUp()
	if cmd == nil {
		t.Fatal("nothing chosen to look up")
	}
	f.Update(cmd())
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// The new worktree form of another host's copy starts on the host's branch prefix, has the host create the
// branch typed, from the base chosen among the host's branches, and opens it as the host's copy; what the
// host says when it cannot is the form's error.
func TestCopyNewForm(t *testing.T) {
	f, asked, opened := homelabForm(t)
	if cmd := pressKey(f, "enter"); cmd != nil {
		t.Error("enter with the prefix alone ran something")
	}
	typeInto(f, "taken")
	run(f, pressKey(f, "enter"))
	if f.err == nil || f.err.Error() != "a branch named 'me/taken' already exists" {
		t.Errorf("error %v", f.err)
	}
	f.branch.fill("me/dns")
	pressKey(f, "tab")
	pressKey(f, "right")
	run(f, pressKey(f, "enter"))
	if want := []string{"new /home/me/homelab me/taken ", "new /home/me/homelab me/dns dev"}; !reflect.DeepEqual(*asked, want) {
		t.Errorf("asked %q, want %q", *asked, want)
	}
	if want := []spaces.Worktree{{Path: "/home/me/homelab/.worktrees/dns", Branch: "me/dns", Session: "white:homelab@dns", Host: "white"}}; !reflect.DeepEqual(*opened, want) {
		t.Errorf("opened %+v, want %+v", *opened, want)
	}
}

// The PR tab lists the host's open PRs, the one chosen checked out as the host works it out; a number no
// open PR has is looked up on the host when created. # in the branch field goes to it.
func TestCopyNewFormPR(t *testing.T) {
	f, asked, opened := homelabForm(t)
	typeInto(f, "#")
	copyListed(f, f.prs)
	copyLookedUp(t, f, f.prs)
	screen := formScreen(f)
	run(f, pressKey(f, "enter"))
	pressKey(f, "ctrl+u")
	typeInto(f, "8")
	run(f, pressKey(f, "enter"))
	type result struct {
		Tab    int
		Screen []string
		Asked  []string
		Opened []spaces.Worktree
	}
	got := result{f.tab, screen, *asked, *opened}
	want := result{
		Tab: tabPR,
		Screen: []string{
			"",
			"  New worktree in homelab on white",
			"",
			"   Branch   Pull request   Issue",
			"",
			"  PR         number, URL or title",
			"              #7 Fix  me",
			"",
			"  PR #7 Fix",
			"  Checks out fix from origin, tracking it",
			"  Puts it in /home/me/homelab/.worktrees/fix on white, and opens it",
			"",
			"   Create enter    Cancel esc   tab next field",
			"",
		},
		Asked: []string{
			"look up listed PR 7",
			"new /home/me/homelab {Number:7 Title:Fix HeadRef:fix Owner: Cross:false Remote:origin Branch:fix Exists:false}",
			"look up PR 8",
			"new /home/me/homelab {Number:8 Title:Feat HeadRef:main Owner:fork Cross:true Remote:origin Branch:pr-8-main Exists:false}",
		},
		Opened: []spaces.Worktree{
			{Path: "/home/me/homelab/.worktrees/fix", Branch: "fix", Session: "white:homelab@fix", Host: "white"},
			{Path: "/home/me/homelab/.worktrees/pr-8-main", Branch: "pr-8-main", Session: "white:homelab@pr-8-main", Host: "white"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// The Issue tab lists the host's open issues, the branch for the one chosen named after it, from the base
// chosen; the host records the issue.
func TestCopyNewFormIssue(t *testing.T) {
	f, asked, opened := homelabForm(t)
	if err := startCopyOn(f, tabIssue, f.issues, "3"); err != nil {
		t.Fatal(err)
	}
	copyListed(f, f.issues)
	copyLookedUp(t, f, f.issues)
	pressKey(f, "tab")
	pressKey(f, "tab")
	pressKey(f, "right")
	screen := formScreen(f)
	run(f, pressKey(f, "enter"))
	type result struct {
		Screen []string
		Asked  []string
		Opened []spaces.Worktree
	}
	got := result{screen, *asked, *opened}
	want := result{
		Screen: []string{
			"",
			"  New worktree in homelab on white",
			"",
			"   Branch   Pull request   Issue",
			"",
			"  issue      #3 Crash on start",
			"  branch     me/3-crash-on-start",
			"  from       < dev >  left/right change  space list",
			"",
			"  Issue #3 Crash on start",
			"  Creates me/3-crash-on-start from dev",
			"  Puts it in /home/me/homelab/.worktrees/3-crash-on-start on white, and opens it",
			"",
			"   Create enter    Cancel esc   tab next field  left/right base  space list",
			"",
		},
		Asked: []string{"new /home/me/homelab issue 3 me/3-crash-on-start dev"},
		Opened: []spaces.Worktree{
			{Path: "/home/me/homelab/.worktrees/3-crash-on-start", Branch: "me/3-crash-on-start", Session: "white:homelab@3-crash-on-start", Host: "white"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// The remove form of another host's copy closes the copy's kitty session here, then has the host remove
// the worktree as chosen; one with changes is only force removed.
func TestCopyRemoveForm(t *testing.T) {
	wt := spaces.Worktree{Path: "/home/me/homelab/.worktrees/dns", Branch: "me/dns", Session: "white:homelab@dns", Host: "white"}
	var did []string
	form := func(changes int) *copyRemoveForm {
		f := &copyRemoveForm{th: newSidebar("").th, host: "white", wt: wt, changes: changes,
			end: func(session string) error { did = append(did, "end "+session); return nil },
			remove: func(path string, opts spaces.RemoveOptions) error {
				did = append(did, "remove "+path+" "+map[bool]string{true: "force", false: "keep"}[opts.Force]+" "+map[bool]string{true: "branch", false: "no branch"}[opts.DeleteBranch])
				return nil
			}}
		f.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
		return f
	}
	f := form(0)
	run(f, pressKey(f, "y"))
	f = form(0)
	run(f, pressKey(f, "d"))
	f = form(3)
	if cmd := pressKey(f, "y"); cmd != nil {
		t.Error("y with changes ran something")
	}
	run(f, pressKey(f, "f"))
	want := []string{
		"end white:homelab@dns", "remove /home/me/homelab/.worktrees/dns keep no branch",
		"end white:homelab@dns", "remove /home/me/homelab/.worktrees/dns keep branch",
		"end white:homelab@dns", "remove /home/me/homelab/.worktrees/dns force no branch",
	}
	if !reflect.DeepEqual(did, want) {
		t.Errorf("did\n%q\nwant\n%q", did, want)
	}
}

// The forms say what they do, on which host.
func TestCopyFormScreens(t *testing.T) {
	n, _, _ := homelabForm(t)
	typeInto(n, "dns")
	wt := spaces.Worktree{Path: "/home/me/homelab/.worktrees/dns", Branch: "dns", Session: "white:homelab@dns", Host: "white"}
	r := &copyRemoveForm{th: n.th, host: "white", wt: wt, changes: 2}
	r.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	got := [][]string{formScreen(n), formScreen(r)}
	want := [][]string{{
		"",
		"  New worktree in homelab on white",
		"",
		"   Branch   Pull request   Issue",
		"",
		"  branch     me/dns",
		"  from       < main >",
		"",
		"  Creates me/dns from main",
		"  Puts it in /home/me/homelab/.worktrees/dns on white, and opens it",
		"",
		"   Create enter    Cancel esc   tab next field",
		"",
	}, {
		"",
		"  Remove homelab@dns on white",
		"",
		"  Closes white:homelab@dns here, then removes /home/me/homelab/.worktrees/dns",
		"  on white, ending the sessions there tagged with it.",
		"  branch dns",
		"  2 files not committed, which only Force remove loses",
		"",
		"   Remove    Remove and delete branch    Force remove f    Cancel n",
		"",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("screens\n%q\nwant\n%q", got, want)
	}
}

// The new worktree form of another host's copy given a base starts from it, one of the host's branches.
func TestCopyNewFormBase(t *testing.T) {
	f, asked, _ := homelabForm(t)
	if err := f.startFrom("dev"); err != nil {
		t.Fatal(err)
	}
	typeInto(f, "dns")
	run(f, pressKey(f, "enter"))
	err := f.startFrom("gone")
	type result struct {
		Asked []string
		Err   string
	}
	got := result{*asked, err.Error()}
	want := result{[]string{"new /home/me/homelab me/dns dev"}, "gone is not a local branch of homelab on white"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
