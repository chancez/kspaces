// Package spaces is kspaces' domain: repositories ("spaces"), their worktrees and the kitty sessions that
// hold them, the order the sidebar lists them in, and switching kitty between them.
package spaces

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/term"
)

// Worktree is one checkout of a space's repository.
type Worktree struct {
	Path string
	// Branch without refs/heads/, or empty when HEAD is detached.
	Branch string
	// Session is the name of the kitty session that holds this worktree's tabs.
	Session string
	// Locked is set with git worktree lock, which keeps git from removing it.
	Locked bool
	// Host is the host that has it when no worktree here does: its sessions run there, tagged with its
	// directory, and it has no Path. Only the hosts tab lists one, see HostViews.
	Host string
}

// Space is a repository and its worktrees. The first worktree is the main one.
type Space struct {
	// ID is the one its host keeps it by, see KeptSpace.ID, empty for a space it keeps no entry of: a
	// repository listed a moment before it is kept, or the provider's topic space.
	ID        string
	Name      string
	Root      string
	Worktrees []Worktree
	// The group the sidebar lists it under, as kspaces.toml's [space.NAME] says; empty for none.
	Group string
	// Hidden is listed apart from its group, see KeptSpace.Hidden, and HiddenWorktrees are its linked
	// worktrees folded away, by directory name.
	Hidden          bool
	HiddenWorktrees []string
	// Missing are sessions named after a linked worktree of this space that git no longer lists, as when
	// one is removed while its session still has windows: open or saved, with no path. See placeSessions.
	Missing []Worktree
	// Err is why the worktrees could not be listed, for example because Root is not a repository.
	Err error
	// Config is the config as the space sees it: the global config with the space's own file, see
	// ConfigPath, merged in, see config.Config.WithSpace. Nil when it has no file in use: none, one not
	// trusted, or a broken one, which ConfigErr says what is wrong with.
	Config    *config.Config
	Untrusted bool
	ConfigErr error
}

// Key names s among the spaces: its root, or for an ad hoc space, which has none, its name, as
// KeptSpace.Key does.
func (s Space) Key() string { return cmp.Or(s.Root, s.Name) }

// HasLinked reports whether the space has rows under its own: linked worktrees, or missing ones.
func (s Space) HasLinked() bool {
	return len(s.Worktrees) > 1 || len(s.Missing) > 0
}

// sessionName names the kitty session of a worktree. The main worktree's session is named after the space,
// the others after the space and the worktree's directory, so two repositories that both have a worktree
// called `main` do not share a session.
func sessionName(space string, main bool, path string) string {
	if main {
		return space
	}
	return space + "@" + filepath.Base(path)
}

// LoadSpace lists the worktrees of the space at root, named as this machine keeps it, see SpaceName.
func LoadSpace(root string) Space {
	s := Space{Name: SpaceName(root), Root: root}
	wts, err := git.ListWorktrees(root)
	if err != nil {
		s.Err = err
		return s
	}
	s.Worktrees = fromGit(s.Name, wts)
	return s
}

// fromGit names the sessions of a space's worktrees, as git lists them, the main one first.
func fromGit(space string, wts []git.Worktree) []Worktree {
	var ans []Worktree
	for i, wt := range wts {
		ans = append(ans, Worktree{Path: wt.Path, Branch: wt.Branch, Session: sessionName(space, i == 0, wt.Path), Locked: wt.Locked})
	}
	return ans
}

// HasBranch reports whether the space's repository has a local branch named branch.
func (s Space) HasBranch(branch string) bool {
	return git.BranchExists(s.Root, branch)
}

// LocalBranches are the space's local branches, the last committed to first, none when git cannot say.
func (s Space) LocalBranches() []string {
	branches, _ := git.LocalBranches(s.Root)
	return branches
}

// BranchStart is what a new branch's name starts with: the configured prefix and a /, or nothing.
func BranchStart(cfg config.Config) string {
	if p := strings.Trim(cfg.Worktrees.BranchPrefix, "/"); p != "" {
		return p + "/"
	}
	return ""
}

// WorktreeDir is where the worktree of branch goes in the space at root. A given dir is used as is when
// absolute, ~ expanded, and relative to root otherwise. Without one it is WorktreeDir, under root, and the
// branch without the configured prefix, any / turned into -: `pr/me/fix/x` goes in `.worktrees/fix-x`.
func WorktreeDir(cfg config.Config, root, branch, dir string) string {
	if dir = expandHome(strings.TrimSpace(dir)); dir != "" {
		if filepath.IsAbs(dir) {
			return filepath.Clean(dir)
		}
		return filepath.Join(root, dir)
	}
	name := strings.TrimPrefix(branch, BranchStart(cfg))
	return filepath.Join(root, cfg.Worktrees.Dir, strings.ReplaceAll(name, "/", "-"))
}

// CreateWorktree adds a worktree at dir to the space, on branch. It checks out the branch when it exists
// and otherwise creates it from what the space's main worktree has checked out.
func CreateWorktree(space Space, branch, dir string) (Worktree, error) {
	return CreateWorktreeFrom(space, branch, "", dir)
}

// CreateWorktreeFrom is CreateWorktree creating a new branch from base, when not empty, and recording
// base in git config as the branch's kspaces-base, so {base} is it in the worktree from then on, see
// WorktreeBase. A base that is what the main worktree has checked out is not recorded, being the default.
func CreateWorktreeFrom(space Space, branch, base, dir string) (_ Worktree, err error) {
	defer func(start time.Time) {
		logs.Action("create worktree", start, err, "space", space.Name, "branch", branch, "base", base, "dir", dir)
	}(time.Now())
	branch, base = strings.TrimSpace(branch), strings.TrimSpace(base)
	if len(space.Worktrees) > 0 && base == space.Worktrees[0].Branch {
		base = ""
	}
	created := base != "" && !space.HasBranch(branch)
	path, err := git.AddWorktree(space.Root, branch, base, dir)
	if err != nil {
		return Worktree{}, err
	}
	if created {
		if err := git.SetBranchBase(space.Root, branch, base); err != nil {
			return Worktree{}, fmt.Errorf("recording %s as the base of %s: %w", base, branch, err)
		}
	}
	return LinkedWorktree(space, branch, path), nil
}

// LinkedWorktree is the linked worktree of space at path on branch, as CreateWorktree makes it, its
// session named.
func LinkedWorktree(space Space, branch, path string) Worktree {
	return Worktree{Path: path, Branch: branch, Session: sessionName(space.Name, false, path)}
}

// Find is the space given by root or name, or, with an empty query, the space of the session of the
// window that has the keyboard, its file read as cfg's, see ReadSpace.
func Find(cfg config.Config, query string) (Space, error) {
	if query == "" {
		st, err := term.LoadState(term.FocusedPane)
		if err != nil {
			return Space{}, err
		}
		s, _, err := Current(cfg, st)
		return s, err
	}
	abs, _ := filepath.Abs(query)
	for _, root := range Repos() {
		if s := LoadSpace(root); root == abs || s.Name == query {
			s.readConfig(cfg)
			return s, s.Err
		}
	}
	return Space{}, fmt.Errorf("%s is no space here", query)
}

// ErrOtherHost is a command asked of another host's copy that it does not do for one.
var ErrOtherHost = errors.New("another host's worktree, which this does not support yet")

// Current is the space and worktree of st's current session, the space's file read as cfg's; ErrOtherHost
// for another host's copy.
func Current(cfg config.Config, st kitty.State) (Space, Worktree, error) {
	if isCopy(&cfg, st.Current) {
		return Space{}, Worktree{}, fmt.Errorf("%s is %w", st.Current, ErrOtherHost)
	}
	for _, root := range Repos() {
		s := LoadSpace(root)
		for _, wt := range s.Worktrees {
			if st.Current != "" && wt.Session == st.Current {
				s.readConfig(cfg)
				return s, wt, nil
			}
		}
	}
	return Space{}, Worktree{}, fmt.Errorf("the current window is not in a space")
}
