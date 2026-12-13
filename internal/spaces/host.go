package spaces

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/gitstate"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/rexkitty"
	"github.com/chancez/kspaces/internal/state"
)

// HostData is what a host's server holds of the host, see docs/server.md: its config, or why it could not
// be read, its spaces and their worktrees, those being created or removed, and what git and gh say of each.
type HostData struct {
	Config  *config.Config            `json:"config,omitempty"`
	Err     string                    `json:"err,omitempty"`
	Spaces  []sharedSpace             `json:"spaces,omitempty"`
	Pending []Pending                 `json:"pending,omitempty"`
	Git     map[string]gitstate.State `json:"git,omitempty"`
	// AdHoc are the spaces the host keeps, in order, see KeptSpace, and Groups its groups, in order.
	AdHoc  []KeptSpace `json:"ad_hoc,omitempty"`
	Groups []string    `json:"groups,omitempty"`
	// Gone are its ad hoc spaces renamed or removed lately, see SpaceGone.
	Gone []SpaceGone `json:"gone,omitempty"`
	// Layouts are the tabs of the layouts it keeps of copies, by the copy's key, see KeptTab.
	Layouts map[string][]KeptTab `json:"layouts,omitempty"`
}

// Host is where this host's data comes from: its server, or LocalHost in the server itself.
type Host interface {
	// Load is the host data, loaded now when fresh, else the latest.
	Load(fresh bool) (HostData, error)
	// Refresh has git and gh asked again about every worktree at the next load.
	Refresh() error
	// Subscribe calls f with the host data whenever a load changes it, until stop.
	Subscribe(f func(HostData)) (stop func())
	// NewWorktree creates a worktree in the space at root on branch, from base when not empty, see
	// CreateOnHost, and is it.
	NewWorktree(root, branch, base string) (Worktree, error)
	// NewPRWorktree creates a worktree in the space at root checking out pr, as LookUpPR worked it out, see
	// CreatePROnHost.
	NewPRWorktree(root string, pr PR) (Worktree, error)
	// NewIssueWorktree creates a worktree in the space at root on branch for issue, from base when not
	// empty, see CreateIssueOnHost.
	NewIssueWorktree(root string, issue int, branch, base string) (Worktree, error)
	// RemoveWorktree removes the worktree at path, see RemoveOnHost.
	RemoveWorktree(path string, opts RemoveOptions) error
	// Branches are the local branches of the space at root, the last committed to first.
	Branches(root string) ([]string, error)
	// OpenPRs and OpenIssues are the open PRs and issues of the space at root, as gh lists them there.
	OpenPRs(root string) ([]gh.PRView, error)
	OpenIssues(root string) ([]gh.IssueView, error)
	// LookUpPR is how the space at root checks out the PR ref names, or view, one OpenPRs listed, when not
	// nil, see LookUpPROnHost.
	LookUpPR(root string, ref Ref, view *gh.PRView) (PR, error)
	// LookUpIssue is the issue ref names, of the space at root, see ResolveIssue.
	LookUpIssue(root string, ref Ref) (gh.IssueView, error)
	// Cleanups are the worktrees of the space at root that look done with, or of the host's sessions when
	// given, see CleanupsOnHost.
	Cleanups(root string, sessions []string) ([]Cleanup, error)
	// SpaceFile is the own file of the space at root, see ReadSpaceFileOnHost, and Trust trusts data as its
	// content, or with revoke forgets it, see TrustOnHost.
	SpaceFile(root string) (SpaceFile, error)
	Trust(root string, data []byte, revoke bool) error
	// SaveSpaceLayout saves l to the own file of the space at root, see SaveSpaceLayoutOnHost.
	SaveSpaceLayout(root string, l config.Layout, replace, exclude bool) error
	// Closing is what closing session, the kitty session of one of the host's worktrees or spaces, with no
	// window here, comes to there, see ClosingOnHost, and EndSessions does fate to them, see EndOnHost.
	Closing(session string) (Closing, error)
	EndSessions(session string, fate Fate) error
	// OpenSession opens session, the host's session of the worktree at path, or of no worktree for "", in
	// the host's Rex, and shows it in the Rex app, see OpenOnHost.
	OpenSession(session, path string, opts OpenOptions) error
	// RexNames are the kspaces names of the host's Rex sessions, by session ID, see rexkitty.SessionNames.
	RexNames() (map[string]string, error)
	// LoadLayouts are the layouts of the host's copies known names at another revision than it gives, see
	// CopyLayout.
	LoadLayouts(known []CopyLayout) ([]CopyLayout, error)
	// SaveLayout saves l as the layout of the copy key names, if it is still at revision, and is its new
	// revision; ErrLayoutConflict when it is not.
	SaveLayout(key string, revision int64, l SharedLayout) (int64, error)
	// NewSpace keeps a, an ad hoc space or a repository, on the host, last, see KeptSpace, and is what it
	// kept: a directory in a repository there is that repository's space.
	NewSpace(a KeptSpace) (KeptSpace, error)
	// RemoveSpace removes the host's ad hoc space name, ending the provider's sessions in it there.
	RemoveSpace(name string) error
	// EditSpaces changes the spaces and groups the host keeps, see SpaceEdit.
	EditSpaces(e SpaceEdit) error
	// CompleteDir are the host's directories prefix can be completed to, see CompleteDir.
	CompleteDir(prefix string) ([]string, error)
}

var (
	hostMu   sync.Mutex
	thisHost Host
)

// UseHost makes h the host data's source for this process, as the command line does with the server.
func UseHost(h Host) {
	hostMu.Lock()
	defer hostMu.Unlock()
	thisHost = h
}

// ThisHost is the host data's source UseHost set, else a LocalHost of the process's own that leaves git
// and gh alone, as in tests, keeping its spaces where a server would.
func ThisHost() Host {
	hostMu.Lock()
	defer hostMu.Unlock()
	if thisHost == nil {
		h := &LocalHost{load: loadHost}
		// Its spaces where a server's are, so every command finds the repositories it keeps, see Repos.
		if dir, err := state.Dir(); err == nil {
			h.adHoc.path = filepath.Join(dir, "spaces.json")
		}
		thisHost = h
	}
	return thisHost
}

// LocalHost loads the host data in this process, asking git and gh in the background, see
// gitstate.Watcher. It writes their states to a file, which a LocalHost started again carries on from, so
// gh is not asked about every branch again at once. It is safe to call from several goroutines.
type LocalHost struct {
	// mu is held through a load.
	mu sync.Mutex
	// path is the git states' file, "" for none.
	path string
	// load is the host data but git's states, read now.
	load func() HostData
	// newWatcher makes the watcher of the worktrees' git states, nil for none.
	newWatcher func() *gitstate.Watcher
	git        *gitstate.Watcher
	// written is what was last written, so unchanged states are not written again.
	written []byte
	last    HostData
	have    bool
	// sent is the last host data the subscribers were called with, as JSON.
	sent   []byte
	subsMu sync.Mutex
	subs   map[int]func(HostData)
	nextID int
	// layouts are the layouts of the host's copies it keeps, and adHoc its ad hoc spaces.
	layouts layoutStore
	adHoc   adHocStore
}

// NewLocalHost is the host of the machine kspaces runs on, keeping git's states in path, and in dir its
// copies' layouts and its spaces, its spaces file rewritten as this kspaces writes it, see migrate; ""
// keeps either in memory alone.
func NewLocalHost(path, dir string) *LocalHost {
	h := &LocalHost{path: path, load: loadHost, newWatcher: gitstate.NewWatcher}
	if dir != "" {
		h.layouts.path, h.adHoc.path = filepath.Join(dir, "layouts.json"), filepath.Join(dir, "spaces.json")
		if err := h.adHoc.migrate(); err != nil {
			logs.Error("rewriting the spaces file", err)
		}
	}
	return h
}

// loadHost reads the config, every space's worktrees and own file, and the worktrees being created or
// removed. Each read of a space's file is a stat while it has not changed, see statCache.
func loadHost() HostData {
	cfg, err := config.Load()
	if err != nil {
		return HostData{Err: err.Error()}
	}
	// Each load, so the host follows an edit.
	git.SetTimeouts(cfg.Git.Timeout, cfg.Git.FetchTimeout)
	hd := HostData{Config: &cfg}
	for _, root := range Repos() {
		s := ReadSpace(cfg, root)
		ss := sharedSpace{Name: s.Name, Root: s.Root, Worktrees: s.Worktrees, Config: s.Config, Untrusted: s.Untrusted}
		if s.Err != nil {
			ss.Err = s.Err.Error()
		}
		if s.ConfigErr != nil {
			ss.ConfigErr = s.ConfigErr.Error()
		}
		hd.Spaces = append(hd.Spaces, ss)
	}
	hd.Pending = pendingList()
	return hd
}

// Load loads, unless it is not fresh and has loaded before, and asks git and gh about what is due.
func (h *LocalHost) Load(fresh bool) (HostData, error) {
	h.mu.Lock()
	if h.have && !fresh {
		defer h.mu.Unlock()
		return h.last, nil
	}
	start := time.Now()
	hd := h.load()
	hd.AdHoc, hd.Groups, hd.Gone = h.adHoc.list(), h.adHoc.groups(), h.adHoc.goneList()
	hd.Layouts = h.layouts.tabs()
	if w := h.watcher(); w != nil {
		hd.Git = w.Update(hostTargets(hd))
		h.write(hd.Git)
	}
	logs.Took("load", start)
	h.last, h.have = hd, true
	h.mu.Unlock()
	h.publish(hd)
	return hd, nil
}

// Refresh has git and gh asked again at the next load.
func (h *LocalHost) Refresh() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if w := h.watcher(); w != nil {
		w.Refresh()
	}
	return nil
}

// NewWorktree creates the worktree on this host, see CreateOnHost, and loads.
func (h *LocalHost) NewWorktree(root, branch, base string) (Worktree, error) {
	cfg, err := config.Load()
	if err != nil {
		return Worktree{}, err
	}
	wt, err := CreateOnHost(cfg, root, branch, base)
	h.Load(true)
	return wt, err
}

// NewPRWorktree creates the PR's worktree on this host, see CreatePROnHost, and loads.
func (h *LocalHost) NewPRWorktree(root string, pr PR) (Worktree, error) {
	cfg, err := config.Load()
	if err != nil {
		return Worktree{}, err
	}
	wt, err := CreatePROnHost(cfg, root, pr)
	h.Load(true)
	return wt, err
}

// NewIssueWorktree creates the issue's worktree on this host, see CreateIssueOnHost, and loads.
func (h *LocalHost) NewIssueWorktree(root string, issue int, branch, base string) (Worktree, error) {
	cfg, err := config.Load()
	if err != nil {
		return Worktree{}, err
	}
	wt, err := CreateIssueOnHost(cfg, root, issue, branch, base)
	h.Load(true)
	return wt, err
}

// Branches are the local branches of the space at root here.
func (h *LocalHost) Branches(root string) ([]string, error) {
	space, err := spaceHere(root)
	if err != nil {
		return nil, err
	}
	return git.LocalBranches(space.Root)
}

// OpenPRs are the open PRs of the space at root here.
func (h *LocalHost) OpenPRs(root string) ([]gh.PRView, error) {
	space, err := spaceHere(root)
	if err != nil {
		return nil, err
	}
	return gh.OpenPRs(space.Root)
}

// OpenIssues are the open issues of the space at root here.
func (h *LocalHost) OpenIssues(root string) ([]gh.IssueView, error) {
	space, err := spaceHere(root)
	if err != nil {
		return nil, err
	}
	return gh.OpenIssues(space.Root)
}

// LookUpPR is how the space at root here checks out a PR, see LookUpPROnHost.
func (h *LocalHost) LookUpPR(root string, ref Ref, view *gh.PRView) (PR, error) {
	cfg, err := config.Load()
	if err != nil {
		return PR{}, err
	}
	return LookUpPROnHost(cfg, root, ref, view)
}

// LookUpIssue is the issue ref names, of the space at root here.
func (h *LocalHost) LookUpIssue(root string, ref Ref) (gh.IssueView, error) {
	space, err := spaceHere(root)
	if err != nil {
		return gh.IssueView{}, err
	}
	return ResolveIssue(space, ref)
}

// Cleanups are the cleanups of the space at root here, or of sessions, by the git states last loaded.
func (h *LocalHost) Cleanups(root string, sessions []string) ([]Cleanup, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	hd, err := h.Load(false)
	if err != nil {
		return nil, err
	}
	return CleanupsOnHost(cfg, root, sessions, hd.Git)
}

// SpaceFile is the file of the space at root here.
func (h *LocalHost) SpaceFile(root string) (SpaceFile, error) {
	cfg, err := config.Load()
	if err != nil {
		return SpaceFile{}, err
	}
	return ReadSpaceFileOnHost(cfg, root)
}

// Trust trusts data as the file of the space at root here, or forgets it, and loads, so the space reads
// it at once.
func (h *LocalHost) Trust(root string, data []byte, revoke bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	err = TrustOnHost(cfg, root, data, revoke)
	h.Load(true)
	return err
}

// SaveSpaceLayout saves l to the file of the space at root here, and loads, so the space reads it at once.
func (h *LocalHost) SaveSpaceLayout(root string, l config.Layout, replace, exclude bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	err = SaveSpaceLayoutOnHost(cfg, root, l, replace, exclude)
	h.Load(true)
	return err
}

// Closing is what closing session comes to here, see ClosingOnHost.
func (h *LocalHost) Closing(session string) (Closing, error) {
	cfg, err := config.Load()
	if err != nil {
		return Closing{}, err
	}
	return ClosingOnHost(cfg, session)
}

// EndSessions does fate to the provider's sessions here that session's are, see EndOnHost.
func (h *LocalHost) EndSessions(session string, fate Fate) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	return EndOnHost(cfg, session, fate)
}

// OpenSession opens session, of the worktree at path, in this host's Rex, see OpenOnHost.
func (h *LocalHost) OpenSession(session, path string, opts OpenOptions) error {
	return OpenOnHost(session, path, opts)
}

// RexNames are the kspaces names of this host's Rex sessions, by session ID.
func (h *LocalHost) RexNames() (map[string]string, error) {
	return rexkitty.SessionNames()
}

// spaceHere is the space at root, one this host's config has.
func spaceHere(root string) (Space, error) {
	cfg, err := config.Load()
	if err != nil {
		return Space{}, err
	}
	return Find(cfg, root)
}

// RemoveWorktree removes the worktree from this host, see RemoveOnHost, and loads.
func (h *LocalHost) RemoveWorktree(path string, opts RemoveOptions) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	err = RemoveOnHost(cfg, path, opts)
	h.Load(true)
	return err
}

// LoadLayouts are the layouts of known kept here at another revision, see CopyLayout.
func (h *LocalHost) LoadLayouts(known []CopyLayout) ([]CopyLayout, error) {
	return h.layouts.changed(known), nil
}

// SaveLayout keeps l as the layout of key, if it is still at revision.
func (h *LocalHost) SaveLayout(key string, revision int64, l SharedLayout) (int64, error) {
	return h.layouts.save(key, revision, l)
}

// NewSpace keeps a, an ad hoc space by its name or a repository by its root, which no other space here
// may be, and loads, so it shows at once. Both are checked here, on the host they are of: the directory an
// ad hoc space starts in must be one, ~/ for this host's home, and a root is the top of the repository a
// path is in, as git reports it.
func (h *LocalHost) NewSpace(a KeptSpace) (KeptSpace, error) {
	var err error
	if a.Group != "" {
		if err := CheckGroupName(a.Group); err != nil {
			return KeptSpace{}, err
		}
	}
	// A directory to start in that is in a repository makes that repository's space, as one would mean
	// it, named after its directory but for a name given; any other, an ad hoc space starting there, named
	// after it but for a name given.
	if a.Root == "" && a.Dir != "" {
		dir, err := AdHocDir(a.Dir)
		if err != nil {
			return KeptSpace{}, err
		}
		if top, err := repoRoot(dir); err == nil {
			if slices.Contains(Repos(), top) {
				// A space already, which the caller opens.
				return KeptSpace{Name: SpaceName(top), Root: top, Group: a.Group}, nil
			}
			a.Root = top
		} else {
			a.Dir, a.Name = dir, cmp.Or(a.Name, filepath.Base(dir))
		}
	}
	if a.Root != "" {
		root, err := NewSpaceRoot(Repos(), a.Root)
		if err != nil {
			return KeptSpace{}, err
		}
		a.Root, a.Name, a.Dir = root, cmp.Or(a.Name, filepath.Base(root)), ""
	} else if a.Dir, err = AdHocDir(a.Dir); err != nil {
		return KeptSpace{}, err
	}
	if err := CheckSpaceName(a.Name, true); err != nil {
		return KeptSpace{}, err
	}
	if err := h.adHoc.add(a); err != nil {
		return KeptSpace{}, err
	}
	h.Load(true)
	return a, nil
}

// RemoveSpace ends the provider's sessions in the ad hoc space name here, has the provider remove its
// space, and forgets it, and loads.
func (h *LocalHost) RemoveSpace(name string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// A repository's space is not one of its sessions in no space: refused before anything ends.
	for _, root := range Repos() {
		if SpaceName(root) == name {
			return fmt.Errorf("%s is a repository's space here, removed where it is kept, not as a space of its sessions", name)
		}
	}
	err = endSpaceOnHost(cfg, name)
	had, ferr := h.adHoc.remove(name)
	if ferr != nil {
		err = errors.Join(err, ferr)
	}
	// Its kitty session's file here, which its own windows here would open again.
	if had {
		err = errors.Join(err, endFile(cfg, name))
	}
	h.Load(true)
	return err
}

// EditSpaces does e to the spaces and groups kept here, and loads.
func (h *LocalHost) EditSpaces(e SpaceEdit) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	switch e.Op {
	case EditRename:
		if err := CheckSpaceName(e.Name, true); err != nil {
			return err
		}
	case EditSetDir:
		// A directory here, as the space's windows start in it here, and the repository it is in.
		if e.Dir, err = AdHocDir(e.Dir); err != nil {
			return err
		}
		if top, err := repoRoot(e.Dir); e.Dir != "" && err == nil {
			e.root = top
		}
	}
	var old string
	var sessions []string
	err = h.adHoc.edit(func(k *spacesFile) error {
		e = e.byName(k)
		if i := slices.IndexFunc(k.Spaces, func(a KeptSpace) bool { return a.Key() == e.Key }); i >= 0 && e.Op == EditRename {
			old, sessions = k.Spaces[i].Name, keptSessions(cfg, k.Spaces[i])
			for _, s := range sessions[1:] {
				e.linked = append(e.linked, strings.TrimPrefix(s, old+"@"))
			}
		}
		return e.apply(k)
	})
	if err == nil && e.Op == EditRename && old != e.Name {
		// Its sessions, its layouts and its kitty sessions' files here follow it.
		err = moveSpaceOnHost(cfg, old, e.Name)
		for _, s := range sessions {
			to := renamedSession(s, old, e.Name)
			err = errors.Join(err, h.layouts.rename(s, to), renameSavedSession(cfg.SessionsDir, s, to, old, e.Name))
		}
	}
	h.Load(true)
	return err
}

// keptSessions are the kitty sessions of a's worktrees here, the main one's first: an ad hoc space's one,
// named after it.
func keptSessions(cfg config.Config, a KeptSpace) []string {
	if a.Root == "" {
		return []string{a.Name}
	}
	sessions := []string{a.Name}
	s := LoadSpace(a.Root)
	for _, wt := range s.Worktrees[min(1, len(s.Worktrees)):] {
		sessions = append(sessions, sessionName(a.Name, false, wt.Path))
	}
	return sessions
}

// renamedSession is session, of the space old, as it is named once the space is new.
func renamedSession(session, old, new string) string {
	return new + strings.TrimPrefix(session, old)
}

// CompleteDir are this host's directories prefix can be completed to.
func (h *LocalHost) CompleteDir(prefix string) ([]string, error) { return CompleteDir(prefix), nil }

// Subscribe calls f with every load that changes the host data.
func (h *LocalHost) Subscribe(f func(HostData)) (stop func()) {
	h.subsMu.Lock()
	defer h.subsMu.Unlock()
	if h.subs == nil {
		h.subs = map[int]func(HostData){}
	}
	id := h.nextID
	h.nextID++
	h.subs[id] = f
	return func() {
		h.subsMu.Lock()
		defer h.subsMu.Unlock()
		delete(h.subs, id)
	}
}

// publish calls the subscribers with hd, unless it is what they were last called with.
func (h *LocalHost) publish(hd HostData) {
	data, err := json.Marshal(hd)
	if err != nil {
		return
	}
	h.subsMu.Lock()
	defer h.subsMu.Unlock()
	if bytes.Equal(data, h.sent) {
		return
	}
	h.sent = data
	for _, f := range h.subs {
		f(hd)
	}
}

// watcher is the git states' watcher, made at the first load, nil for none.
func (h *LocalHost) watcher() *gitstate.Watcher {
	if h.git == nil && h.newWatcher != nil {
		h.git = h.newWatcher()
		if prev, ok := readGit(h.path); ok {
			h.git.Seed(prev)
		}
	}
	return h.git
}

// hostTargets are the worktrees of the spaces in hd.
func hostTargets(hd HostData) []gitstate.Target {
	var ans []gitstate.Target
	for _, s := range hd.Spaces {
		for _, wt := range s.Worktrees {
			ans = append(ans, gitstate.Target{Root: s.Root, Path: wt.Path, Branch: wt.Branch})
		}
	}
	return ans
}

// write replaces the file with states, unless it already holds them. A rename, so a reader sees all of
// one load's or all of the next's.
func (h *LocalHost) write(states map[string]gitstate.State) {
	if h.path == "" {
		return
	}
	data, err := json.Marshal(states)
	if err != nil {
		return
	}
	if bytes.Equal(data, h.written) {
		if _, err := os.Stat(h.path); err == nil {
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return
	}
	tmp := fmt.Sprintf("%s.%d.tmp", h.path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, h.path); err != nil {
		os.Remove(tmp)
		return
	}
	h.written = data
}

func readGit(path string) (map[string]gitstate.State, bool) {
	if path == "" {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var states map[string]gitstate.State
	if err := json.Unmarshal(data, &states); err != nil {
		return nil, false
	}
	return states, true
}
