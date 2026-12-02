package spaces

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/kitty"
)

// Run is a configured command to run in a worktree.
type Run struct {
	Command config.Command
	// The inputs' values by name, as config.Command.Values gives them.
	Inputs map[string]string
	// Where it opens in a session with windows, one of config.Opens.
	Open string
	// What the worktree is for, as far as known.
	Links Links
	// Stay leaves the focus where it is, on the form that runs it in several worktrees, rather than
	// switching to each session in turn: no goto_session, and the launch is --keep-focus.
	Stay bool
}

// NewRun is cmd to run with inputs, the defaults filled in with vars, the built-ins, where it is
// configured to open. A required input left empty, or one cmd does not have, is an error.
func NewRun(cmd config.Command, inputs, vars map[string]string) (Run, error) {
	values, err := cmd.Values(inputs, vars)
	if err != nil {
		return Run{}, err
	}
	return Run{Command: cmd, Inputs: values, Open: cmd.Open}, nil
}

// Links are what a worktree is for, as far as known: the PR it checks out and the issue it was created
// for, by number, 0 for none, and the branch it was created from, empty for the main worktree's.
type Links struct {
	PR    int
	Issue int
	Base  string
}

// fill fills in the links l does not know with what git config says of wt, see WorktreePR,
// WorktreeIssue and WorktreeBase.
func (l Links) fill(space Space, wt Worktree) Links {
	if l.PR == 0 {
		l.PR = WorktreePR(space, wt)
	}
	if l.Issue == 0 {
		l.Issue = WorktreeIssue(space, wt)
	}
	if l.Base == "" {
		l.Base = WorktreeBase(space, wt)
	}
	return l
}

// WorktreeLinks are what git config says wt is for.
func WorktreeLinks(space Space, wt Worktree) Links { return Links{}.fill(space, wt) }

// WorktreeIssue is the issue wt's branch was created for, as CreateIssueWorktree records it, or 0.
func WorktreeIssue(space Space, wt Worktree) int {
	if wt.Branch == "" {
		return 0
	}
	return git.BranchIssue(space.Root, wt.Branch)
}

// WorktreeBase is the branch wt's branch was created from, as CreateWorktreeFrom records it, or empty.
func WorktreeBase(space Space, wt Worktree) string {
	if wt.Branch == "" {
		return ""
	}
	return git.BranchBase(space.Root, wt.Branch)
}

// WorktreePR is the PR whose head wt's branch pulls from, as CreatePRWorktree sets up a PR from a fork,
// or 0. Only what git config says, so a PR from the repository itself is not known.
func WorktreePR(space Space, wt Worktree) int {
	if wt.Branch == "" {
		return 0
	}
	merge := git.BranchMerge(space.Root, wt.Branch)
	n, ok := strings.CutPrefix(merge, "refs/pull/")
	if !ok {
		return 0
	}
	n, ok = strings.CutSuffix(n, "/head")
	if !ok {
		return 0
	}
	pr, err := strconv.Atoi(n)
	if err != nil {
		return 0
	}
	return pr
}

// RunCommand runs r in wt, a worktree of space, and switches to its session, see runActions; st says
// which sessions have windows. r's links are looked up when not given.
func RunCommand(cfg config.Config, st kitty.State, space Space, wt Worktree, r Run) error {
	r.Links = r.Links.fill(space, wt)
	actions, err := runActions(cfg, st, space, wt, r)
	if err != nil {
		return err
	}
	for _, args := range actions {
		if err := kitty.Action(args...); err != nil {
			return err
		}
	}
	return nil
}

// commandVars are the values of the placeholders of a command run in wt: the built-ins, then the inputs.
func commandVars(space Space, wt Worktree, r Run) map[string]string {
	vars := BuiltinVars(space, wt, r.Links)
	for k, v := range r.Inputs {
		vars[k] = v
	}
	return vars
}

// BuiltinVars are the values of the built-in placeholders, see config.Builtins, for wt, a worktree of
// space, and links, what it is for. The base is links' or else the main worktree's branch.
func BuiltinVars(space Space, wt Worktree, links Links) map[string]string {
	vars := map[string]string{
		"space":    space.Name,
		"root":     space.Root,
		"worktree": wt.Path,
		"branch":   wt.Branch,
		"session":  wt.Session,
		"base":     links.Base,
		"pr":       "",
		"issue":    "",
	}
	if links.Base == "" && len(space.Worktrees) > 0 {
		vars["base"] = space.Worktrees[0].Branch
	}
	if links.PR > 0 {
		vars["pr"] = strconv.Itoa(links.PR)
	}
	if links.Issue > 0 {
		vars["issue"] = strconv.Itoa(links.Issue)
	}
	return vars
}

// runActions are the kitty actions that run r in wt and switch to wt's session. The launch action opens
// it, with options for where, --cwd and --add-to-session, the --env options, --hold, then the command,
// each word quoted for kitty to pass on as it is. A session with no windows gets it as its first tab, as
// OpenWorktree would open one. In a session with windows it opens where r.Open says, by the session's
// window that goto_session focuses: kitty's action runs on that window, which launch acts next to, through
// a kitten as well as plain launch, and --next-to names it for a split or an overlay. --hold has kitty
// start the shell once the command exits, so the window stays usable; not for an overlay, which closes
// back to the window it was over. With r.Stay there is no switch, and --keep-focus, after
// --add-to-session, keeps kitty from focusing what launch opens. An error is a value of {NAME@file} that
// could not be written.
func runActions(cfg config.Config, st kitty.State, space Space, wt Worktree, r Run) ([][]string, error) {
	vars := commandVars(space, wt, r)
	env, argv, err := commandWords(r.Command, vars)
	if err != nil {
		return nil, err
	}
	goTo := []string{"goto_session", SessionFile(cfg, wt.Session)}
	var stay []string
	if r.Stay {
		stay = []string{"--keep-focus"}
	}
	id, open := st.Sessions[wt.Session]
	if !open {
		launch := append(append(firstTab(cfg, wt.Path, wt.Session), stay...), env...)
		launch = append(append(launch, "--hold"), argv...)
		if r.Stay {
			return [][]string{launch}, nil
		}
		return [][]string{launch, goTo}, nil
	}
	next := fmt.Sprintf("--next-to=id:%d", id)
	launch := append([]string{fmt.Sprintf("--match=id:%d", id)}, cfg.Launch...)
	switch r.Open {
	case "split", "hsplit", "vsplit":
		launch = append(launch, "--type=window", "--location="+r.Open, next)
	case "overlay":
		launch = append(launch, "--type=overlay", next)
	case "window":
		launch = append(launch, "--type=os-window")
	default:
		launch = append(launch, "--type=tab")
	}
	launch = append(append(append(launch, "--cwd="+wt.Path), inSession(wt.Session)...), stay...)
	launch = append(launch, env...)
	if r.Open != "overlay" {
		launch = append(launch, "--hold")
	}
	if r.Stay {
		return [][]string{append(launch, argv...)}, nil
	}
	return [][]string{goTo, append(launch, argv...)}, nil
}

// commandWords are cmd's --env options and its command line with vars, each word quoted for a kitty
// action to pass on as it is, the values it has as {NAME@file} written to files first, see withFiles.
func commandWords(cmd config.Command, vars map[string]string) (env, argv []string, err error) {
	vars, err = withFiles(cmd, vars)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range cmd.Environ(vars) {
		// launch expands $VAR in --env values itself, after kitty has in the action's words.
		env = append(env, kitty.Quote("--env="+strings.ReplaceAll(e, "$", "$$")))
	}
	for _, arg := range cmd.Argv(vars) {
		argv = append(argv, kitty.Quote(arg))
	}
	return env, argv, nil
}
