package spaces

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// A command opens as the first tab of a session with no windows, wherever it is set to open. In a session
// with windows, it goes to the session, then opens where it is set to, on the session's window 7: the
// action runs on it, and a split or an overlay is next to it. Each word is quoted for kitty, and the
// --env values' $ doubled once more for launch. Through a kitten the same, after its own words.
func TestRunActions(t *testing.T) {
	space := Space{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{{Path: "/src/gr", Branch: "main", Session: "gr"}}}
	wt := Worktree{Path: "/src/gr/.worktrees/fix", Branch: "pr/me/fix", Session: "gr@fix"}
	cmd := config.Command{
		Name:   "claude",
		Run:    []string{"claude", "--name={space}", "{prompt}"},
		Env:    map[string]string{"TASK_PR": "#{pr}"},
		Inputs: []config.Input{{Name: "prompt", Label: "prompt"}},
	}
	env := []string{
		"--env=KSPACES_SPACE=gr", "--env=KSPACES_ROOT=/src/gr", "--env=KSPACES_WORKTREE=/src/gr/.worktrees/fix",
		"--env=KSPACES_BRANCH=pr/me/fix", "--env=KSPACES_BASE=main", "--env=KSPACES_SESSION=gr@fix", "--env=KSPACES_PR=12",
		"--env=KSPACES_ISSUE=4",
		`'--env=KSPACES_INPUT_PROMPT=fix it'\''s $$$$HOME'`, "--env=TASK_PR=#12",
	}
	argv := []string{"claude", "--name=gr", `'fix it'\''s $$HOME'`}
	at := []string{"--cwd=/src/gr/.worktrees/fix", "--add-to-session=gr@fix", "--var=kspaces_space=gr", "--var=kspaces_worktree=fix"}
	goTo := []string{"goto_session", "gr@fix.kitty-session"}
	// launch is a launch action: the launcher, the options, at, env, maybe --hold, then argv.
	launch := func(launcher []string, hold bool, opts ...string) []string {
		out := slices.Concat(launcher, opts, at, env)
		if hold {
			out = append(out, "--hold")
		}
		return append(out, argv...)
	}
	type result struct{ Open, Closed [][]string }
	for _, launcher := range [][]string{{"launch"}, {"kitten", "my_launch.py"}} {
		cfg := config.Config{Launch: launcher}
		on7 := slices.Concat([]string{"--match=id:7"}, launcher)
		first := [][]string{launch(launcher, true, "--type=tab"), goTo}
		want := map[string]result{
			"tab":     {[][]string{goTo, launch(on7, true, "--type=tab")}, first},
			"split":   {[][]string{goTo, launch(on7, true, "--type=window", "--location=split", "--next-to=id:7")}, first},
			"hsplit":  {[][]string{goTo, launch(on7, true, "--type=window", "--location=hsplit", "--next-to=id:7")}, first},
			"vsplit":  {[][]string{goTo, launch(on7, true, "--type=window", "--location=vsplit", "--next-to=id:7")}, first},
			"overlay": {[][]string{goTo, launch(on7, false, "--type=overlay", "--next-to=id:7")}, first},
			"window":  {[][]string{goTo, launch(on7, true, "--type=os-window")}, first},
		}
		got := map[string]result{}
		for _, open := range config.Opens {
			r := Run{Command: cmd, Inputs: map[string]string{"prompt": "fix it's $HOME"}, Open: open, Links: Links{PR: 12, Issue: 4}}
			got[open] = result{
				Open:   mustRunActions(t, cfg, kitty.State{Sessions: map[string]term.ID{"gr@fix": "7"}}, space, wt, r),
				Closed: mustRunActions(t, cfg, kitty.State{}, space, wt, r),
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\ngot  %q\nwant %q", launcher[0], got, want)
		}
	}

	// Staying, there is no switch, and the launch keeps the focus.
	r := Run{Command: cmd, Inputs: map[string]string{"prompt": "fix it's $HOME"}, Open: "split", Links: Links{PR: 12, Issue: 4}, Stay: true}
	cfg := config.Config{Launch: []string{"launch"}}
	got := result{
		Open:   mustRunActions(t, cfg, kitty.State{Sessions: map[string]term.ID{"gr@fix": "7"}}, space, wt, r),
		Closed: mustRunActions(t, cfg, kitty.State{}, space, wt, r),
	}
	at = append(at, "--keep-focus")
	want := result{
		Open:   [][]string{launch([]string{"--match=id:7", "launch"}, true, "--type=window", "--location=split", "--next-to=id:7")},
		Closed: [][]string{launch([]string{"launch"}, true, "--type=tab")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("staying:\ngot  %q\nwant %q", got, want)
	}
}

func mustRunActions(t *testing.T, cfg config.Config, st kitty.State, space Space, wt Worktree, r Run) [][]string {
	t.Helper()
	actions, err := stepArgsOf(runActions(cfg, st, space, wt, r))
	if err != nil {
		t.Fatal(err)
	}
	return actions
}

// {prompt@file} is the path of a file in the state directory holding the prompt, named by its hash, only
// readable by the user; running it again with the same prompt names the same file. The environment has
// the path too, so the prompt is in none of the launch action's words.
func TestRunActionsFile(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	space := Space{Name: "gr", Root: "/src/gr", Worktrees: []Worktree{{Path: "/src/gr", Branch: "main", Session: "gr"}}}
	wt := Worktree{Path: "/src/gr/.worktrees/fix", Branch: "pr/me/fix", Session: "gr@fix"}
	cmd := config.Command{
		Name:   "claude",
		Run:    []string{"claude", "Read {prompt@file}"},
		Inputs: []config.Input{{Name: "prompt", Label: "prompt"}},
	}
	prompt := "fix it's $HOME\nthen test"
	r := Run{Command: cmd, Inputs: map[string]string{"prompt": prompt}, Open: "tab", Stay: true}
	cfg := config.Config{Launch: []string{"launch"}}
	first := mustRunActions(t, cfg, kitty.State{}, space, wt, r)
	again := mustRunActions(t, cfg, kitty.State{}, space, wt, r)

	sum := sha256.Sum256([]byte(prompt))
	path := filepath.Join(stateHome, "kspaces", "inputs", hex.EncodeToString(sum[:])+".txt")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		Actions [][]string
		Same    bool
		Content string
		Mode    os.FileMode
	}
	got := result{first, reflect.DeepEqual(first, again), string(data), info.Mode().Perm()}
	want := result{
		Actions: [][]string{{
			"launch", "--type=tab", "--cwd=/src/gr/.worktrees/fix", "--add-to-session=gr@fix", "--var=kspaces_space=gr",
			"--var=kspaces_worktree=fix", "--keep-focus",
			"--env=KSPACES_SPACE=gr", "--env=KSPACES_ROOT=/src/gr", "--env=KSPACES_WORKTREE=/src/gr/.worktrees/fix",
			"--env=KSPACES_BRANCH=pr/me/fix", "--env=KSPACES_BASE=main", "--env=KSPACES_SESSION=gr@fix", "--env=KSPACES_PR=",
			"--env=KSPACES_ISSUE=", kitty.Quote("--env=KSPACES_INPUT_PROMPT_FILE=" + path),
			"--hold", "claude", kitty.Quote("Read " + path),
		}},
		Same:    true,
		Content: prompt,
		Mode:    0o600,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
}

// A worktree's PR is known from a branch that pulls from a PR's head, as one from a fork is set up.
func TestWorktreePR(t *testing.T) {
	r, _ := prRepos(t)
	r.Git("branch", "-q", "fork")
	r.Git("config", "branch.fork.merge", "refs/pull/7/head")
	space := Space{Name: "space", Root: r.Dir}
	var got []int
	for _, branch := range []string{"fork", "main", "123", ""} {
		got = append(got, WorktreePR(space, Worktree{Branch: branch}))
	}
	if want := []int{7, 0, 0, 0}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
