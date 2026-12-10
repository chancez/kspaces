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
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/spacestest"
	"github.com/chancez/kspaces/internal/state"
	"github.com/chancez/kspaces/internal/term"
)

// testCommands are a command with a required input and one with none.
func testCommands(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Parse(`
[[commands]]
name = "claude"
run = ["claude", "{prompt}"]
[[commands.inputs]]
name = "prompt"
label = "Prompt"
required = true
[[commands]]
name = "gr"
run = ["gr"]
open = "split"
`)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// fakeKittenLs puts a kitten on PATH that answers `kitten @ ls` with ls and records every other call, its
// arguments and -- after each, and returns those calls. They are recorded ended by NULs, so an argument
// with a newline stays one.
func fakeKittenLs(t *testing.T, ls string) func() []string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	if err := os.WriteFile(filepath.Join(dir, "ls.json"), []byte(ls), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n[ \"$2\" = ls ] && exec cat " + filepath.Join(dir, "ls.json") + "\n" +
		"{ for a; do printf '%s\\0' \"$a\"; done; printf -- '--\\0'; } >> " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "kitten"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("KITTY_INSTALLATION_DIR", "")
	t.Setenv("KITTY_WINDOW_ID", "")
	return func() []string {
		data, err := os.ReadFile(log)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	}
}

// lsWith is `kitten @ ls` with one window, 7, in session.
func lsWith(session string) string {
	return fmt.Sprintf(`[{"is_focused":true,"tabs":[{"id":1,"is_active":true,"windows":[{"id":7,"is_active":true,"session_name":%q,"last_focused_at":1}]}]}]`, session)
}

// Run is on a worktree's menu, and R its key, only with commands configured; it opens the run form in
// an overlay for the first command.
func TestRunKey(t *testing.T) {
	e := newSidebarEnv(t)
	launched := fakeKitten(t)
	e.m.cursor = e.row("gr@dev")
	if _, ok := runOn(e.m, keyMsg("R"), e.m.chain()...); ok {
		t.Error("R ran something with no commands")
	}
	snap := fixture(time.Now())
	cfg := testCommands(t)
	snap.Config = &cfg
	e.m.Update(snap)
	e.m.render()
	dev := e.row("gr@dev")
	e.click(fmt.Sprintf(entryZone, dev), tea.MouseRight)
	_, y := e.zone(fmt.Sprintf(entryZone, dev))
	want := []string{
		menuRule("Session dev"), " Open", menuItem("New tab", "t"), menuItem("Run", "R"), " Save as layout", menuItem("Close session", "c"),
		menuRule("Worktree dev"), menuItem("Remove worktree", "x"), menuItem("Hide worktree", "H"),
		menuRule("Space gr"), menuItem("New worktree", "n"), menuItem("New worktree from PR", "N"), menuItem("New worktree from issue", "I"), menuItem("Fold worktrees", "space"), " Select", menuItem("New space", "a"),
		menuRule(""),
	}
	if got := e.screen()[y+1 : y+18]; !reflect.DeepEqual(got, want) {
		t.Errorf("menu:\n%q\nwant\n%q", got, want)
	}
	e.press("esc")

	e.m.cursor = dev
	cmd, ok := runOn(e.m, keyMsg("R"), e.m.chain()...)
	if !ok || cmd == nil {
		t.Fatal("R ran nothing")
	}
	if msg := cmd(); msg != nil {
		t.Errorf("R said %v", msg)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := launched(), []string{"@", "launch", "--type=overlay", "--var=kspaces_form=1", "--next-to", "id:11", exe, "run", "claude", "/src/gr/.worktrees/dev"}; !reflect.DeepEqual(got, want) {
		t.Errorf("R launched %q, want %q", got, want)
	}
}

// The run form chooses between the commands, with a field for each input, and says where the command
// opens: where configured, or as --open says, or as the first tab of a session with no windows. A required
// input left empty refuses to run. Run goes to the session and opens the command by its window.
func TestRunForm(t *testing.T) {
	// Running looks up the worktree's PR with git, in a repository that is not there.
	gittest.Isolate(t)
	calls := fakeKittenLs(t, lsWith("gr@fix"))
	cfg := testCommands(t)
	cfg.Launch = []string{"launch"}
	space := spaces.Space{Name: "gr", Root: "/src/gr", Worktrees: []spaces.Worktree{{Path: "/src/gr", Branch: "main", Session: "gr"}}}
	wt := spaces.Worktree{Path: "/src/gr/.worktrees/fix", Branch: "fix", Session: "gr@fix"}
	open := kitty.State{Sessions: map[string]term.ID{"gr@fix": "7"}}
	screen := func(fields []string, says ...string) []string {
		lines := append([]string{"", "  Run in gr@fix", ""}, fields...)
		lines = append(lines, "")
		for _, s := range says {
			if s != "" {
				s = "  " + s
			}
			lines = append(lines, s)
		}
		return lines
	}
	sized := func(f *runForm) *runForm {
		f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
		return f
	}
	f := sized(newRunForm([]runTarget{{cfg, space, wt}}, open, "gr", nil, ""))
	want := screen([]string{"  command    < gr >  left/right change  space list"}, "Runs gr", "Opens in a split beside gr@fix's window", "",
		" Run enter    Cancel esc   left/right command  space list", "")
	if got := formScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("gr:\n%q\nwant\n%q", got, want)
	}
	// The list says what each command runs.
	f.Update(keyMsg("space"))
	rule := "             " + strings.Repeat("\u2500", 55)
	want = []string{"", "  Run in gr@fix", "", "  command    < gr >  left/right change  space list",
		rule, "               claude  claude {prompt}", "             \uf00c gr  gr", rule,
		"  up/down move  type filter  enter choose  esc close", ""}
	if got := formScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("the list:\n%q\nwant\n%q", got, want)
	}
	f.Update(keyMsg("esc"))
	f.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	f.Update(keyMsg("tab"))
	f.Update(keyMsg("enter"))
	want = screen([]string{"  command    < claude >", "  Prompt     required"}, "Runs claude", "Opens in a new tab in gr@fix", "",
		"claude needs Prompt", "", " Run enter    Cancel esc   tab next field  shift+enter newline", "")
	if got := formScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("claude, its prompt empty:\n%q\nwant\n%q", got, want)
	}

	// Prefilled, for one run in an overlay, and with the session closed.
	if got, want := formScreen(sized(newRunForm([]runTarget{{cfg, space, wt}}, open, "claude", map[string]string{"prompt": "hi"}, "overlay")))[3:8],
		[]string{"  command    < claude >  left/right change  space list", "  Prompt     hi", "", "  Runs claude", "  Opens over gr@fix's window, closing back to it"}; !reflect.DeepEqual(got, want) {
		t.Errorf("prefilled:\n%q\nwant\n%q", got, want)
	}
	if got, want := formScreen(sized(newRunForm([]runTarget{{cfg, space, wt}}, kitty.State{}, "gr", nil, "")))[6], "  Opens as the first tab of gr@fix, which has no windows"; got != want {
		t.Errorf("closed: %q, want %q", got, want)
	}
	// With one command there is nothing to choose.
	one := cfg
	one.Commands = cfg.Commands[1:]
	if got, want := formScreen(sized(newRunForm([]runTarget{{one, space, wt}}, open, "gr", nil, "")))[1:6], []string{"  Run in gr@fix", "", "  Runs gr", "  Opens in a split beside gr@fix's window", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("one command:\n%q\nwant\n%q", got, want)
	}

	typeInto(f, "fix it")
	// enter runs from the choice too, as from any field.
	f.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	_, cmd := f.Update(keyMsg("enter"))
	if cmd == nil {
		t.Fatal("enter ran nothing")
	}
	if _, quit := f.Update(cmd()); quit == nil || f.err != nil {
		t.Fatalf("the form stayed: %v", f.err)
	}
	if got, want := calls(), []string{
		"@", "action", "goto_session", "gr@fix.kitty-session", "--",
		"@", "action", "--match=id:7", "launch", "--type=tab", "--cwd=/src/gr/.worktrees/fix", "--add-to-session=gr@fix", "--var=kspaces_space=gr", "--var=kspaces_worktree=fix",
		"--env=KSPACES_SPACE=gr", "--env=KSPACES_ROOT=/src/gr", "--env=KSPACES_WORKTREE=/src/gr/.worktrees/fix",
		"--env=KSPACES_BRANCH=fix", "--env=KSPACES_BASE=main", "--env=KSPACES_SESSION=gr@fix", "--env=KSPACES_PR=", "--env=KSPACES_ISSUE=",
		"'--env=KSPACES_INPUT_PROMPT=fix it'", "--hold", "claude", "'fix it'", "--",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("kitten ran as\n%q\nwant\n%q", got, want)
	}
}

// kspaces run --yes runs the command in the worktree a directory is in, refusing a required input not
// given, an input the command does not have and an --open that is no place.
func TestRunCommandNow(t *testing.T) {
	root := mainRepo(t)
	cfg := testCommands(t)
	spacestest.Keep(t, root)
	space := spaces.LoadSpace(root)
	wt, err := spaces.CreateWorktree(space, "fix", filepath.Join(root, ".worktrees", "fix"))
	if err != nil {
		t.Fatal(err)
	}
	calls := fakeKittenLs(t, lsWith(wt.Session))
	sub := filepath.Join(wt.Path, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range []struct {
		name       string
		inputs     map[string]string
		open       string
		background bool
	}{
		{"claude", nil, "", false},
		{"claude", map[string]string{"model": "opus"}, "", false},
		{"gr", nil, "sideways", false},
		{"nope", nil, "", false},
		{"gr", nil, "overlay", false},
		{"gr", nil, "", true},
	} {
		got = append(got, errString(RunCommandNow(cfg, []string{sub}, c.name, c.inputs, c.open, c.background)))
	}
	want := []string{
		"claude needs Prompt",
		"claude has no input model",
		`--open is "sideways", it must be one of tab, split, hsplit, vsplit, overlay, window`,
		"no command nope in the config",
		"<nil>",
		"<nil>",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	env := []string{
		"--env=KSPACES_SPACE=" + filepath.Base(root), "--env=KSPACES_ROOT=" + root, "--env=KSPACES_WORKTREE=" + wt.Path,
		"--env=KSPACES_BRANCH=fix", "--env=KSPACES_BASE=main", "--env=KSPACES_SESSION=" + wt.Session, "--env=KSPACES_PR=", "--env=KSPACES_ISSUE=",
	}
	// In the background there is no goto_session, and the launch keeps the focus.
	if got, want := calls(), slices.Concat([]string{
		"@", "action", "goto_session", wt.Session + ".kitty-session", "--",
		"@", "action", "--match=id:7", "launch", "--type=overlay", "--next-to=id:7", "--cwd=" + wt.Path}, inSession(wt.Session), env,
		[]string{"gr", "--",
			"@", "action", "--match=id:7", "launch", "--type=window", "--location=split", "--next-to=id:7", "--cwd=" + wt.Path},
		inSession(wt.Session), []string{"--keep-focus"}, env, []string{"--hold", "gr", "--"},
	); !reflect.DeepEqual(got, want) {
		t.Errorf("kitten ran as\n%q\nwant\n%q", got, want)
	}
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

// In several worktrees the run form lists their sessions and offers the commands they all have, the
// first standing in for one they do not; run opens the command in each without switching sessions, by
// its window in one with windows and as the first tab of one without, and the form stays to say which
// failed. kspaces run --yes runs in each the same.
func TestRunSeveral(t *testing.T) {
	root := mainRepo(t)
	cfg := testCommands(t)
	spacestest.Keep(t, root)
	space := spaces.LoadSpace(root)
	var wts []spaces.Worktree
	for _, name := range []string{"fix", "dev"} {
		wt, err := spaces.CreateWorktree(space, name, filepath.Join(root, ".worktrees", name))
		if err != nil {
			t.Fatal(err)
		}
		wts = append(wts, wt)
	}
	calls := fakeKittenLs(t, lsWith(wts[0].Session))
	targets, cmd, err := findRun(cfg, []string{wts[0].Path, wts[1].Path}, "nope", nil, "", true)
	if err != nil || cmd.Name != "claude" {
		t.Fatalf("findRun: %v, %s", err, cmd.Name)
	}
	if _, _, err := findRun(cfg, []string{wts[0].Path, wts[1].Path}, "nope", nil, "", false); errString(err) != "not every worktree has command nope" {
		t.Errorf("--yes with nope: %v", err)
	}
	f := newRunForm(targets, kitty.State{}, "gr", nil, "")
	f.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	want := []string{"", "  Run in 2 worktrees", "", "  " + wts[0].Session, "  " + wts[1].Session, "",
		"  command    < gr >  left/right change  space list", "",
		"  Runs gr", "  Opens in a split beside each session's window, or as the first tab of one with no windows", "",
		"   Run enter    Cancel esc   left/right command  space list", ""}
	if got := formScreen(f); !reflect.DeepEqual(got, want) {
		t.Errorf("form:\n%q\nwant\n%q", got, want)
	}
	_, run := f.Update(keyMsg("enter"))
	if _, quit := f.Update(run()); quit == nil || f.err != nil {
		t.Fatalf("the form stayed: %v", f.err)
	}
	env := func(wt spaces.Worktree) []string {
		return []string{"--env=KSPACES_SPACE=" + filepath.Base(root), "--env=KSPACES_ROOT=" + root, "--env=KSPACES_WORKTREE=" + wt.Path,
			"--env=KSPACES_BRANCH=" + wt.Branch, "--env=KSPACES_BASE=main", "--env=KSPACES_SESSION=" + wt.Session, "--env=KSPACES_PR=",
			"--env=KSPACES_ISSUE="}
	}
	ran := slices.Concat(
		[]string{"@", "action", "--match=id:7", "launch", "--type=window", "--location=split", "--next-to=id:7",
			"--cwd=" + wts[0].Path}, inSession(wts[0].Session), []string{"--keep-focus"}, env(wts[0]), []string{"--hold", "gr", "--"},
		[]string{"@", "action", "launch", "--type=tab", "--cwd=" + wts[1].Path}, inSession(wts[1].Session), []string{"--keep-focus"},
		env(wts[1]), []string{"--hold", "gr", "--"})
	if got := calls(); !reflect.DeepEqual(got, ran) {
		t.Errorf("kitten ran as\n%q\nwant\n%q", got, ran)
	}
	if err := RunCommandNow(cfg, []string{wts[0].Path, wts[1].Path}, "gr", nil, "", false); err != nil {
		t.Fatal(err)
	}
	if got, want := calls(), slices.Concat(ran, ran); !reflect.DeepEqual(got, want) {
		t.Errorf("--yes: kitten ran as\n%q\nwant\n%q", got, want)
	}

	// Failures are said one line each, and the form stays.
	f.Update(ranMsg{errors.Join(errors.New(wts[1].Session+": kitty said no"), errors.New(wts[0].Session+": so did git"))})
	if got, want := formScreen(f)[11:14], []string{"  " + wts[1].Session + ": kitty said no", "  " + wts[0].Session + ": so did git", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("failures %q, want %q", got, want)
	}
}

// In several worktrees an input left at its default is filled in for each with its own built-ins, the
// form showing the first's; one typed in is the same in each.
func TestRunSeveralDefaults(t *testing.T) {
	root := mainRepo(t)
	cfg, err := config.Parse(`
[[commands]]
name = "note"
run = ["note", "{msg}"]
inputs = [{ name = "msg", default = "on {branch}" }]
`)
	if err != nil {
		t.Fatal(err)
	}
	spacestest.Keep(t, root)
	space := spaces.LoadSpace(root)
	var dirs []string
	for _, name := range []string{"fix", "dev"} {
		wt, err := spaces.CreateWorktree(space, name, filepath.Join(root, ".worktrees", name))
		if err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, wt.Path)
	}
	calls := fakeKittenLs(t, "[]")
	msgs := func() []string {
		var out []string
		for _, c := range calls() {
			if _, v, ok := strings.Cut(c, "KSPACES_INPUT_MSG="); ok {
				out = append(out, strings.TrimSuffix(v, "'"))
			}
		}
		return out
	}
	targets, _, err := findRun(cfg, dirs, "note", nil, "", true)
	if err != nil {
		t.Fatal(err)
	}
	f := newRunForm(targets, kitty.State{}, "note", nil, "")
	f.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	shown := f.cmds.values()["msg"]
	_, run := f.Update(keyMsg("enter"))
	f.Update(run())
	typeInto(f, "!")
	_, run = f.Update(keyMsg("enter"))
	f.Update(run())
	type result struct {
		Shown string
		Ran   []string
	}
	got := result{shown, msgs()}
	want := result{"on fix", []string{"on fix", "on dev", "on fix!", "on fix!"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// The form left without running has its command and inputs back the next time it opens for the worktree
// the same way, and ctrl+r clears them.
func TestRunFormDraft(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cfg := testCommands(t)
	space := spaces.Space{Name: "gr", Root: "/src/gr", Worktrees: []spaces.Worktree{{Path: "/src/gr", Branch: "main", Session: "gr"}}}
	wt := spaces.Worktree{Path: "/src/gr/.worktrees/fix", Branch: "fix", Session: "gr@fix"}
	open := func(name string) *runForm {
		f := openRunForm([]runTarget{{cfg, space, wt}}, kitty.State{}, name, "claude", nil, "")
		f.Update(tea.WindowSizeMsg{Width: 70, Height: 20})
		return f
	}
	f := open("")
	f.Update(keyMsg("tab"))
	typeInto(f, "fix it")
	keepDraft(f)

	f = open("")
	if got, want := formScreen(f), []string{"", "  Run in gr@fix", "", "  command    < claude >  left/right change  space list", "  Prompt     fix it", "",
		"  Runs claude", "  Opens as the first tab of gr@fix, which has no windows", "",
		"   Run enter    Cancel esc    Clear ctrl+r   tab next field  left/right command  space list", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("reopened:\n%q\nwant\n%q", got, want)
	}
	// Asked for by name, it is another draft.
	if got := open("claude").draft()["command/claude/prompt"]; got != "" {
		t.Errorf("by name, the prompt is %q", got)
	}
	f.Update(keyMsg("ctrl+r"))
	if got := f.draft()["command/claude/prompt"]; got != "" {
		t.Errorf("cleared, the prompt is %q", got)
	}
	keepDraft(f)
	if got := state.Load().Drafts; got != nil {
		t.Errorf("cleared, kept %v", got)
	}
}

// kspaces run -- ARGS runs a command line no config names in a new tab, its braces as typed, and in the
// background without switching to the session.
func TestRunArgsNow(t *testing.T) {
	root := mainRepo(t)
	cfg := testCommands(t)
	spacestest.Keep(t, root)
	space := spaces.LoadSpace(root)
	wt, err := spaces.CreateWorktree(space, "fix", filepath.Join(root, ".worktrees", "fix"))
	if err != nil {
		t.Fatal(err)
	}
	calls := fakeKittenLs(t, lsWith(wt.Session))
	argv := []string{"find", ".", "-exec", "echo", "{}", "{branch}", ";"}
	got := []string{
		errString(RunArgsNow(cfg, []string{wt.Path}, argv, "sideways", false)),
		errString(RunArgsNow(cfg, []string{wt.Path}, argv, "", false)),
		errString(RunArgsNow(cfg, []string{wt.Path}, []string{"go", "test"}, "split", true)),
	}
	want := []string{`--open is "sideways", it must be one of tab, split, hsplit, vsplit, overlay, window`, "<nil>", "<nil>"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	env := []string{
		"--env=KSPACES_SPACE=" + filepath.Base(root), "--env=KSPACES_ROOT=" + root, "--env=KSPACES_WORKTREE=" + wt.Path,
		"--env=KSPACES_BRANCH=fix", "--env=KSPACES_BASE=main", "--env=KSPACES_SESSION=" + wt.Session, "--env=KSPACES_PR=", "--env=KSPACES_ISSUE=",
	}
	if got, want := calls(), slices.Concat([]string{
		"@", "action", "goto_session", wt.Session + ".kitty-session", "--",
		"@", "action", "--match=id:7", "launch", "--type=tab", "--cwd=" + wt.Path}, inSession(wt.Session), env,
		[]string{"--hold", "find", ".", "-exec", "echo", "{}", "{branch}", ";", "--",
			"@", "action", "--match=id:7", "launch", "--type=window", "--location=split", "--next-to=id:7", "--cwd=" + wt.Path},
		inSession(wt.Session), []string{"--keep-focus"}, env, []string{"--hold", "go", "test", "--"},
	); !reflect.DeepEqual(got, want) {
		t.Errorf("kitten ran as\n%q\nwant\n%q", got, want)
	}
}
