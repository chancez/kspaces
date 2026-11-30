package spaces

import (
	"fmt"
	"strings"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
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
	return ApplyFate(cfg.Provider, caps, FateEnd, ClosingSessions(st, nil, session, true))
}
