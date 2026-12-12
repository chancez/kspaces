package spaces

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/term"
)

// What a host's server does for another machine's copy of one of its spaces, see docs/server.md: in its
// directories, with its git and its provider, and no kitty, which is the other machine's.

// CreateOnHost creates a worktree in the space at root on branch, from base when not empty, where the
// space's config puts it, marked pending while git makes it.
func CreateOnHost(cfg config.Config, root, branch, base string) (Worktree, error) {
	return createOnHost(cfg, root, branch, func(space Space, dir string) (Worktree, error) {
		return CreateWorktreeFrom(space, branch, base, dir)
	})
}

// CreatePROnHost creates a worktree in the space at root checking out pr, as the host worked it out, see
// CheckoutPR, where the space's config puts it, as CreateOnHost does a branch's.
func CreatePROnHost(cfg config.Config, root string, pr PR) (Worktree, error) {
	return createOnHost(cfg, root, pr.Branch, func(space Space, dir string) (Worktree, error) {
		return CreatePRWorktree(space, pr, dir)
	})
}

// CreateIssueOnHost creates a worktree in the space at root on branch for issue, from base when not
// empty, see CreateIssueWorktree, where the space's config puts it, as CreateOnHost does a branch's.
func CreateIssueOnHost(cfg config.Config, root string, issue int, branch, base string) (Worktree, error) {
	return createOnHost(cfg, root, branch, func(space Space, dir string) (Worktree, error) {
		return CreateIssueWorktree(space, issue, branch, base, dir)
	})
}

// createOnHost has create make the worktree of branch in the space at root, in the directory the space's
// config puts it in, marked pending meanwhile.
func createOnHost(cfg config.Config, root, branch string, create func(space Space, dir string) (Worktree, error)) (Worktree, error) {
	space, err := Find(cfg, root)
	if err != nil {
		return Worktree{}, err
	}
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return Worktree{}, fmt.Errorf("give a branch")
	}
	dir := WorktreeDir(space.ConfigOf(cfg), space.Root, branch, "")
	unmark, err := MarkPending(PendingCreate, space.Root, dir, branch)
	if err != nil {
		return Worktree{}, err
	}
	defer unmark()
	return create(space, dir)
}

// LookUpPROnHost is how the space at root checks out the PR ref names, looked up with gh there, or view,
// one gh listed there, when not nil, see CheckoutPR.
func LookUpPROnHost(cfg config.Config, root string, ref Ref, view *gh.PRView) (PR, error) {
	space, err := Find(cfg, root)
	if err != nil {
		return PR{}, err
	}
	if view != nil {
		return CheckoutPR(space, *view)
	}
	return ResolvePR(space, ref)
}

// RemoveOnHost removes the worktree at path as RemoveWorktree does, ending the provider's sessions tagged
// with it, which run in its directory; the windows showing it are the other machine's to close.
func RemoveOnHost(cfg config.Config, path string, opts RemoveOptions) error {
	space, wt, err := FindWorktree(cfg, path)
	if err != nil {
		return err
	}
	return removeWorktree(cfg, space, wt, opts, func() (ended, err error) { return endTagged(cfg, wt.Session), nil })
}

// endTagged ends the provider's sessions tagged with the worktree whose session is session, see
// ClosingSessions, as no window here shows any.
func endTagged(cfg config.Config, session string) error {
	if len(cfg.Provider) == 0 {
		return nil
	}
	caps := ProviderCapabilities(cfg.Provider)
	if !caps[CapList] {
		return nil
	}
	st, err := listSessions(cfg.Provider, nil)
	if err != nil {
		return err
	}
	return ApplyFate(cfg.Provider, caps, FateEnd, ClosingSessions(st, term.Snapshot{}, session, true))
}

// ClosingOnHost is Closing for session, the kitty session of one of this host's worktrees or spaces, as
// another machine names it but for the host, shown by no window there: the provider's sessions here that
// are its, by their space and worktree, see orphansOf, and what can become of them. Leaving them is no
// choice, as closing a session with no window is ending or shelving what runs in it.
func ClosingOnHost(cfg config.Config, session string) (Closing, error) {
	if len(cfg.Provider) == 0 {
		return Closing{}, nil
	}
	caps := ProviderCapabilities(cfg.Provider)
	if !caps[CapList] {
		return Closing{Caps: caps}, nil
	}
	st, err := listSessions(cfg.Provider, nil)
	if err != nil {
		return Closing{}, err
	}
	space, err := spaceOfSession(cfg, session)
	if err != nil {
		return Closing{}, err
	}
	fates := slices.DeleteFunc(Fates(caps, false), func(f Fate) bool { return f == FateLeave })
	return Closing{Caps: caps, Fates: fates, Sessions: map[string][]ProviderSession{session: orphansOf(space, session, st.Sessions, keptHandles(cfg.SessionsDir))}}, nil
}

// EndOnHost does fate, ending or shelving, to the provider's sessions here that session's are, see
// ClosingOnHost.
func EndOnHost(cfg config.Config, session string, fate Fate) error {
	c, err := ClosingOnHost(cfg, session)
	if err != nil {
		return err
	}
	if !slices.Contains(c.Fates, fate) {
		return fmt.Errorf("the session provider cannot %s the sessions of %s", fate, session)
	}
	return ApplyFate(cfg.Provider, c.Caps, fate, c.Sessions[session])
}

// OpenOnHost opens session, of the worktree at path, in this host's Rex, as `kspaces open` in a Rex
// terminal does, and shows it in the Rex app: another machine's app, which shows this host's sessions
// beside its own. A session of no worktree, such as the default one, opens by its name. It runs kspaces
// for it, as the terminal a process drives is chosen as it starts, and the server is neither terminal's.
func OpenOnHost(session, path string, opts OpenOptions) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"open"}
	if opts.NoLayout {
		args = append(args, "--no-layout")
	}
	if path == "" {
		args = append(args, "--session", cmp.Or(session, "default"))
	} else {
		args = append(args, path)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), config.TerminalEnv+"=rex")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("kspaces %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// OpenNamed switches to session, of no worktree, such as the default one, creating it in the home
// directory if needed.
func OpenNamed(cfg config.Config, session string, opts OpenOptions) error {
	st, err := term.LoadState(term.Current().Self())
	if err != nil {
		return err
	}
	return OpenWorktree(cfg, st, Worktree{Session: session}, opts)
}
