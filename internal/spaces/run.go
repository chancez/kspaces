package spaces

import (
	"strconv"
	"strings"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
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
	return doSteps(actions)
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

// runActions are the steps that run r in wt and switch to wt's session. The launch opens it in the
// worktree and its session, with its environment, held, so the pane stays usable once the command exits;
// not an overlay, which closes back to the pane it was over. A session with no windows gets it as its
// first tab, as OpenWorktree would open one. In a session with windows it opens where r.Open says, by the
// session's window that switching to it focuses. With r.Stay there is no switch, and the keyboard stays
// where it is. An error is a value of {NAME@file} that could not be written.
func runActions(cfg config.Config, st kitty.State, space Space, wt Worktree, r Run) ([]step, error) {
	vars := commandVars(space, wt, r)
	env, argv, err := commandWords(r.Command, vars)
	if err != nil {
		return nil, err
	}
	goTo := goToStep(SessionFile(cfg, wt.Session))
	id, open := st.Sessions[wt.Session]
	if !open {
		l := firstTab(cfg, wt.Path, wt.Session)
		l.KeepFocus, l.Env, l.Hold, l.Argv = r.Stay, append(l.Env, env...), true, argv
		if r.Stay {
			return []step{launchStep(l)}, nil
		}
		return []step{launchStep(l), goTo}, nil
	}
	l := inSessionOf(term.Launch{Anchor: id, Cwd: wt.Path, KeepFocus: r.Stay, Argv: argv, Via: cfg.Launch}, wt.Session)
	l.Env = append(l.Env, env...)
	switch r.Open {
	case "split", "hsplit", "vsplit":
		l.Place, l.Side = term.PlaceSplit, openSides[r.Open]
	case "overlay":
		l.Place = term.PlaceOverlay
	case "window":
		l.Place = term.PlaceWindow
	default:
		l.Place = term.PlaceTab
	}
	l.Hold = r.Open != "overlay"
	if r.Stay {
		return []step{launchStep(l)}, nil
	}
	return []step{goTo, launchStep(l)}, nil
}

// openSides are the side of each of config.Opens that splits.
var openSides = map[string]term.Side{"split": term.SideAuto, "vsplit": term.SideRight, "hsplit": term.SideBelow}

// commandWords are cmd's environment, KEY=VALUE, and its command line, with vars, the values it has as
// {NAME@file} written to files first, see withFiles.
func commandWords(cmd config.Command, vars map[string]string) (env, argv []string, err error) {
	vars, err = withFiles(cmd, vars)
	if err != nil {
		return nil, nil, err
	}
	return cmd.Environ(vars), cmd.Argv(vars), nil
}
