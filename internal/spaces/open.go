package spaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/term"
)

// OpenOptions are how OpenWorktree opens a session with no windows.
type OpenOptions struct {
	// NoLayout opens one tab in the worktree in place of its default layout. A saved file that opens
	// windows still restores the session: the default layout only ever stands in for its first tab.
	NoLayout bool
}

// OpenWorktree switches to the worktree's session. When it has no windows, the session is restored from its
// saved file if that opens any, and otherwise opened with its default layout, see freshLayout, unless
// opts.NoLayout, or with one tab in the worktree, or in the home directory for a session in no space. A
// default layout that needs inputs is not opened: the tab is, and the error says so. A worktree another
// process is creating or removing is refused, see MarkPending. Opened from no windows, its provider
// sessions no window shows then open in tabs of their own, see AdoptOrphans.
func OpenWorktree(cfg config.Config, st term.State, wt Worktree, opts OpenOptions) error {
	// On Rex, another host's copy opens in that host's Rex, whose sessions the app shows beside this one's,
	// and is switched to from here, which records it as used, as a session of this machine's is.
	if wt.Host != "" && !kitty.Kitty() {
		if _, open := st.Sessions[wt.Session]; !open {
			if err := openOnHost(cfg, wt, opts); err != nil {
				return err
			}
		}
		return gotoSession(cfg, wt.Session)
	}
	err := openWorktree(cfg, st, wt, opts)
	if err == nil {
		adoptAfter(cfg, st, wt)
	}
	// Rex claims a session once it has it, see package owners: kitty gives up its windows then.
	if err == nil && !kitty.Kitty() {
		err = claim(wt.Session)
	}
	return err
}

// openOnHost has wt's host open its session in its Rex, see OpenOnHost.
func openOnHost(cfg config.Config, wt Worktree, opts OpenOptions) error {
	h, hangUp, err := HostOf(cfg, wt.Host)
	if err != nil {
		return err
	}
	defer hangUp()
	_, session := SplitCopy(wt.Session)
	return h.OpenSession(session, wt.Path, opts)
}

func openWorktree(cfg config.Config, st term.State, wt Worktree, opts OpenOptions) error {
	if wt.Path != "" && wt.Host == "" {
		if err := CheckPending(wt.Path); err != nil {
			return err
		}
	}
	// kitty claims a session before it opens it, and refuses one Rex has tabs of its own of.
	if kitty.Kitty() {
		if err := claim(wt.Session); err != nil {
			return err
		}
	}
	// On Rex, a session kitty has, open or saved, comes over in cm tabs of the cm sessions it shows.
	if _, open := st.Sessions[wt.Session]; !open {
		if took, err := takeOver(cfg, wt); took || err != nil {
			return err
		}
	}
	if st.Home != "" {
		// Hand this tab's focus back to its own window before leaving, so coming back to the tab lands
		// there rather than in the sidebar, which took focus when it was clicked or focused to pick.
		if err := term.Current().Focus(st.Home); err != nil {
			return err
		}
		// The sidebar's own session: stay in this tab rather than jumping to wherever it was last used.
		if wt.Session == st.Current {
			return nil
		}
	}
	actions, err := openActions(cfg, st, wt)
	if err != nil {
		return err
	}
	// More than the switch is a fresh session's first tab, which the layout its host keeps stands in for,
	// see openKept, else the default layout.
	if len(actions) > 1 && !opts.NoLayout && openKept(cfg, wt) {
		return gotoSession(cfg, wt.Session)
	}
	var skipped error
	if len(actions) > 1 && !opts.NoLayout && wt.Host == "" {
		spaceCfg, space, found, lr, ok, err := freshLayout(cfg, wt)
		if ok {
			return OpenLayout(spaceCfg, st, space, found, lr)
		}
		if err != nil {
			skipped = fmt.Errorf("opened %s with a shell, as %w", wt.Session, err)
		}
	}
	if err := doSteps(actions); err != nil {
		return err
	}
	return skipped
}

// openActions are the steps that switch to wt's session, see OpenWorktree. Another host's copy opens
// afresh with a tab on that host, see remoteTab.
func openActions(cfg config.Config, st term.State, wt Worktree) ([]step, error) {
	goTo := goToStep(cfg, wt.Session)
	if !opensAfresh(cfg, st, wt) {
		return []step{goTo}, nil
	}
	if wt.Host != "" {
		var caps Capabilities
		if len(cfg.Provider) > 0 {
			caps = ProviderCapabilities(cfg.Provider)
		}
		tab, err := remoteTab(cfg, caps, wt)
		if err != nil {
			return nil, err
		}
		return []step{launchStep(tab), goTo}, nil
	}
	cwd := wt.Path
	if cwd == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		cwd = home
	}
	// The new tab is the session's only window, so going to it only records the switch, see gotoSession.
	return []step{launchStep(firstTab(cfg, cwd, wt.Session)), goTo}, nil
}

// opensAfresh says whether wt's session has neither windows nor a saved file that opens any, so opening it
// makes its first tab, or its default layout.
func opensAfresh(cfg config.Config, st term.State, wt Worktree) bool {
	if _, open := st.Sessions[wt.Session]; open {
		return false
	}
	return cfg.SessionsDir == "" || !opensWindows(SessionFile(cfg, wt.Session))
}

// OpensDefaultLayout says whether OpenWorktree would open wt, a worktree of space as listed, with its
// default layout, so that OpenOptions.NoLayout changes what it opens. A default that needs inputs is not
// opened anyway. Its inputs' defaults are filled in without the worktree's PR, which git is not asked
// for here, as a menu asks this as it is drawn.
func OpensDefaultLayout(cfg config.Config, st term.State, space Space, wt Worktree) bool {
	if wt.Path == "" || len(space.Worktrees) == 0 || !opensAfresh(cfg, st, wt) {
		return false
	}
	cfg = space.ConfigOf(cfg)
	l, ok := cfg.Layout(cfg.LayoutFor(space.Name, space.Worktrees[0].Path != wt.Path))
	if !ok {
		return false
	}
	_, err := NewLayoutRun(l, nil, BuiltinVars(space, wt, Links{}))
	return err == nil
}

// firstTab is the launch of a session's first tab, in cwd.
func firstTab(cfg config.Config, cwd, session string) term.Launch {
	return inSessionOf(term.Launch{Place: term.PlaceTab, Cwd: cwd, Via: cfg.Launch}, session)
}

// opensWindows says whether goto_session opens any window from the session file at path. Windows come only
// from launch lines, and kitty opens nothing, silently, for a file without one, such as the empty file
// save_sessions.py leaves for the default session once its last window has closed.
func opensWindows(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) > 0 && f[0] == "launch" {
			return true
		}
	}
	return false
}

// SessionFile is where a session would be saved. kitty names a session after its file, so this is also how
// goto_session is told which open session to switch to; without a sessions directory the file need not
// exist, as kitty reads it only for a session with no windows.
func SessionFile(cfg config.Config, session string) string {
	if cfg.SessionsDir == "" {
		return session + ".kitty-session"
	}
	return filepath.Join(cfg.SessionsDir, session+".kitty-session")
}

// gotoSession switches to a session, restored from its file when it has no windows, which focuses its
// most recently used window. Not by focusing a window: switching is what kitty counts as switching
// sessions, so its tab bar's `session:~` keeps showing this session's tabs while a window in no session,
// such as another OS window, has focus.
func gotoSession(cfg config.Config, session string) error {
	return term.Current().Switch(session, SessionFile(cfg, session))
}

// OpenWindow focuses one window, handing this tab's focus back to its own window first, as OpenWorktree
// does, so coming back to the tab does not land in the sidebar. A window in a session is reached through
// its session first, for the same reason as gotoSession.
func OpenWindow(cfg config.Config, st term.State, id term.ID, session string) error {
	if st.Home != "" && st.Home != id {
		if err := term.Current().Focus(st.Home); err != nil {
			return err
		}
	}
	if _, open := st.Sessions[session]; open && session != st.Current {
		if err := gotoSession(cfg, session); err != nil {
			return err
		}
	}
	return term.Current().Focus(id)
}

// OpenKeptTab opens wt, another host's copy with no windows here, with all the tabs its host keeps of it,
// as opening it does, and focuses its tab at index among them, see KeptTabs: they open in their order. A
// tab it could not open leaves the copy as opened.
func OpenKeptTab(cfg config.Config, st term.State, wt Worktree, index int) error {
	if err := OpenWorktree(cfg, st, wt, OpenOptions{}); err != nil {
		return err
	}
	now, err := term.LoadState(term.Current().Self())
	if err != nil {
		return err
	}
	if tabs := now.Tabs[wt.Session]; index >= 0 && index < len(tabs) {
		return term.Current().Focus(tabs[index].Window)
	}
	return nil
}

// OpenFromOverlay switches to the worktree's session from an overlay that has focus, such as the new
// worktree form. There is no window of the tab to hand back to: the tab's own window gets focus again
// when the overlay closes.
func OpenFromOverlay(cfg config.Config, wt Worktree, opts OpenOptions) error {
	st, err := term.LoadState(term.Current().Self())
	if err != nil {
		return err
	}
	st.Home = ""
	return OpenWorktree(cfg, st, wt, opts)
}

// FindWorktree is the worktree at path and its space, from any of the repositories kept, its file read as
// cfg's, see ReadSpace.
func FindWorktree(cfg config.Config, path string) (Space, Worktree, error) {
	asked := path
	// git reports worktree paths with symlinks resolved, for example /private/tmp for /tmp on macOS.
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Space{}, Worktree{}, err
	}
	if path, err = filepath.Abs(path); err != nil {
		return Space{}, Worktree{}, err
	}
	// The deepest worktree holding path, so a directory in one finds it, and a linked worktree inside its
	// main one is its own.
	var found Space
	var best Worktree
	for _, root := range Repos() {
		s := LoadSpace(root)
		for _, wt := range s.Worktrees {
			if (wt.Path == path || strings.HasPrefix(path, strings.TrimSuffix(wt.Path, "/")+"/")) && len(wt.Path) > len(best.Path) {
				found, best = s, wt
			}
		}
	}
	if best.Path == "" {
		return Space{}, Worktree{}, fmt.Errorf("%s: %w", asked, ErrNoSpace)
	}
	found.readConfig(cfg)
	return found, best, nil
}

// adHocAt is this machine's ad hoc space starting in the directory path, as its server keeps it.
func adHocAt(path string) (KeptSpace, bool) {
	hd, err := ThisHost().Load(false)
	if err != nil {
		return KeptSpace{}, false
	}
	at := func(p string) string {
		if r, err := filepath.EvalSymlinks(expandHome(p)); err == nil {
			p = r
		}
		abs, _ := filepath.Abs(p)
		return abs
	}
	for _, a := range hd.AdHoc {
		if a.Root == "" && a.Dir != "" && at(a.Dir) == at(path) {
			return a, true
		}
	}
	return KeptSpace{}, false
}

// ErrNoSpace is a path in no worktree of any space.
var ErrNoSpace = errors.New("in no space")

// OpenPath switches to the session of the worktree at path, creating it if needed, as opts says, or of the
// ad hoc space starting there. A path in a repository that is no space yet adds it to this machine's
// spaces first, see KeptSpace; one in no repository says how to make an ad hoc space starting there.
func OpenPath(cfg config.Config, path string, opts OpenOptions) error {
	_, wt, err := FindWorktree(cfg, path)
	if errors.Is(err, ErrNoSpace) {
		if a, ok := adHocAt(path); ok {
			return OpenAdHoc(cfg, AdHocWorktree("", a.Name, a.Dir))
		}
		root, rerr := NewSpaceRoot(Repos(), path)
		if rerr != nil {
			return fmt.Errorf("%w, and %w: kspaces new-space NAME --dir %s makes a space starting there", err, rerr, path)
		}
		if _, err := ThisHost().NewSpace(KeptSpace{Root: root}); err != nil {
			return err
		}
		_, wt, err = FindWorktree(cfg, path)
	}
	if err != nil {
		return err
	}
	st, err := term.LoadState(term.Current().Self())
	if err != nil {
		return err
	}
	return OpenWorktree(cfg, st, wt, opts)
}

// Leave gives keyboard focus back to the window of the tab the sidebar took it from, if it is known.
func Leave(st term.State) error {
	if st.Home == "" {
		return nil
	}
	return term.Current().Focus(st.Home)
}

// From is the tab the new worktree form starts on: a branch, a PR to check out, or an issue to create
// a worktree for.
type From string

const (
	FromBranch From = ""
	FromPR     From = "pr"
	FromIssue  From = "issue"
)

// NewWorktree opens the form that creates a worktree in the space at root, on the tab from says, a new
// branch starting from base when not empty, in a popup for the sidebar's tab, as cfg says: the dock is too
// narrow to type a name in and read back where it goes. A panel is a list form's size, for the list of open
// PRs or issues.
func NewWorktree(cfg config.Config, st term.State, root string, from From, base string) error {
	args := []string{"new"}
	if from != FromBranch {
		args = append(args, "--from-"+string(from))
	}
	if base != "" {
		args = append(args, "--base", base)
	}
	return launchForm(cfg, st, listPanel, append(args, root)...)
}

// AskRemoveWorktree opens the form that confirms removing the worktree at path, in a popup as
// NewWorktree's.
func AskRemoveWorktree(cfg config.Config, st term.State, path string) error {
	return launchForm(cfg, st, formPanel, "remove", path)
}

// AskRunCommand opens the form that runs the command called name in the worktrees at paths, in a popup
// sized as AskCloseSession's. For several it offers the commands they all have, name or else the first.
func AskRunCommand(cfg config.Config, st term.State, name string, paths ...string) error {
	return launchForm(cfg, st, panelFor(len(paths)), append([]string{"run", name}, paths...)...)
}

// AskOpenLayout opens the form that opens the layout called name in the worktree at path, in a popup as
// NewWorktree's.
func AskOpenLayout(cfg config.Config, st term.State, name, path string) error {
	return launchForm(cfg, st, formPanel, "layout", name, path)
}

// AskSaveLayout opens the form that saves the session of the worktree at path as a layout, its name left
// to fill in, in a popup as NewWorktree's. The form is for the window of the tab st is seen from, the
// sidebar's, so that is this tab when the session is the sidebar's.
func AskSaveLayout(cfg config.Config, st term.State, path string) error {
	return launchForm(cfg, st, listPanel, "layout", "save", "", path)
}

// AskSaveLayoutCopy opens the save layout form of host's copy of the worktree at path there, or whose
// session there path is, in a popup as AskSaveLayout's.
func AskSaveLayoutCopy(cfg config.Config, st term.State, host, path string) error {
	return launchForm(cfg, st, listPanel, "layout", "save", "--host", host, "", path)
}

// AskCloseSession opens the form that confirms closing sessions, in a popup as NewWorktree's, or as
// AskCleanup's for several, which the form lists.
func AskCloseSession(cfg config.Config, st term.State, sessions ...string) error {
	return launchForm(cfg, st, panelFor(len(sessions)), append([]string{"close"}, sessions...)...)
}

// panelFor is the size of the popup of a form for n worktrees or sessions: a list's for more than one.
func panelFor(n int) panelSize {
	if n > 1 {
		return listPanel
	}
	return formPanel
}

// AskSuspendSession opens the form that confirms suspending sessions, in a popup sized as AskCloseSession's.
func AskSuspendSession(cfg config.Config, st term.State, sessions ...string) error {
	return launchForm(cfg, st, panelFor(len(sessions)), append([]string{"suspend"}, sessions...)...)
}

// AskForgetSession opens the form that confirms forgetting sessions, in a popup sized as AskCloseSession's.
func AskForgetSession(cfg config.Config, st term.State, sessions ...string) error {
	return launchForm(cfg, st, panelFor(len(sessions)), append([]string{"forget"}, sessions...)...)
}

// AskResumeSession opens the form that confirms resuming a suspended session, in a popup of a question's size.
func AskResumeSession(cfg config.Config, st term.State, session string) error {
	return launchForm(cfg, st, formPanel, "resume", session)
}

// AskTrust opens the form that trusts the own config of the space at root, in a popup as NewWorktree's.
func AskTrust(cfg config.Config, st term.State, root string) error {
	return launchForm(cfg, st, listPanel, "trust", root)
}

// AskTrustCopy opens the trust form of host's copy of the space at root, or of that name, there, in a
// popup as AskTrust's.
func AskTrustCopy(cfg config.Config, st term.State, host, root string) error {
	return launchForm(cfg, st, listPanel, "trust", "--host", host, root)
}

// AskReply opens the form that replies to window, in a popup as NewWorktree's, of a list's size, as it
// shows the window's screen.
func AskReply(cfg config.Config, st term.State, window term.ID) error {
	return launchForm(cfg, st, listPanel, "reply", window)
}

// AskShowError opens the form that shows text, an error, in full, in a popup as NewWorktree's, of a list's
// size, as the text can be long. The text goes in a temporary file the form reads and deletes, rather than
// on its command line, as an error can be long and run over several lines. A form kitty launched but that
// never started leaves the file to the temporary directory's cleaning.
func AskShowError(cfg config.Config, st term.State, text string) error {
	f, err := os.CreateTemp("", "kspaces-error-*.txt")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = launchForm(cfg, st, listPanel, "error", f.Name())
	}
	// A refused panel opened an overlay, whose form reads the file.
	var refused *term.PopupRefused
	if err != nil && !errors.As(err, &refused) {
		os.Remove(f.Name())
	}
	return err
}

// ForgetSession deletes the saved file of session, so kitty does not restore it: for a missing worktree,
// whose directory is gone, that is all that is left of it. The keeper forgets what it kept of a kept session, see Kept.
func ForgetSession(cfg config.Config, session string) error {
	if cfg.SessionsDir == "" {
		return fmt.Errorf("there is no sessions directory to forget %s from", session)
	}
	if err := unkeep(cfg, session); err != nil {
		return err
	}
	return os.Remove(SessionFile(cfg, session))
}

// closeWait is how long CloseSession waits for kitty to close a session's windows.
const closeWait = 10 * time.Second

// CloseSession closes every window of session and waits until kitty has: it closes them after answering,
// and what kitty.conf runs as each closes, such as ending a multiplexer session, runs then.
func CloseSession(session string) error {
	if err := term.Current().CloseSession(session); err != nil {
		return err
	}
	return WaitClosed(session)
}

// WaitClosed waits until kitty has closed every window of session, as CloseSession and KeepSession ask.
func WaitClosed(session string) error {
	for deadline := time.Now().Add(closeWait); ; time.Sleep(100 * time.Millisecond) {
		st, err := term.LoadState("")
		if err != nil {
			return err
		}
		if st.Windows[session] == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("kitty still has %d windows of %s open", st.Windows[session], session)
		}
	}
}

// EndSession closes every window of session, waiting as CloseSession does, and deletes its saved file, so
// it is not restored: all there is of a missing worktree, and what removing a worktree ends first. A
// session with no saved file is fine. The provider forgets what it kept of a kept session, see Kept.
//
// First the provider's sessions the windows show, and those tagged with the session's worktree, whose
// directory goes with it, are ended, see ApplyClosingFate: left to the windows closing, a multiplexer's
// close watcher would shelve or detach them, and a removed worktree's would come back as its space's
// detached sessions, with no directory to run in. A session the provider fails to end does not stop the
// rest: the windows still close, and the error is returned with what else failed.
func EndSession(cfg config.Config, session string) error {
	ended, err := endSession(cfg, session)
	return errors.Join(ended, err)
}

// endSession is EndSession, saying apart what the provider failed to do, which stops nothing, and what
// else failed, which stopped it.
func endSession(cfg config.Config, session string) (ended, err error) {
	ended = ApplyClosingFate(cfg.Provider, session, FateEnd, true)
	if err := CloseSession(session); err != nil {
		return ended, err
	}
	return ended, endFile(cfg, session)
}

// endFile deletes session's saved file and has the provider forget what it kept of it, see EndSession.
func endFile(cfg config.Config, session string) error {
	if cfg.SessionsDir == "" {
		return nil
	}
	if err := unkeep(cfg, session); err != nil {
		return err
	}
	if err := os.Remove(SessionFile(cfg, session)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// CanRemove says why git would refuse to remove wt, a worktree of space, or nil when it would not. Changes
// are not a reason: RemoveWorktree can force past them.
func CanRemove(space Space, wt Worktree) error {
	switch {
	case len(space.Worktrees) > 0 && space.Worktrees[0].Path == wt.Path:
		return fmt.Errorf("%s is the main worktree of %s, which cannot be removed", wt.Path, space.Name)
	case wt.Locked:
		return fmt.Errorf("%s is locked; git worktree unlock it first", wt.Path)
	}
	return nil
}

// RemoveWorktree ends the session of wt, a linked worktree of space, then removes the worktree, losing its
// changes if opts.Force. The session goes first so nothing still runs in the directory as it is deleted,
// and its saved file goes too, so it is not restored. With opts.DeleteBranch the branch goes last, with
// git branch -d when merged and -D only with opts.ForceBranch; a branch that cannot go keeps the worktree
// too, but one git refuses after the worktree is removed is a *BranchError. The worktree is marked pending
// throughout, see MarkPending.
func RemoveWorktree(cfg config.Config, space Space, wt Worktree, opts RemoveOptions) error {
	return removeWorktree(cfg, space, wt, opts, func() (ended, err error) { return endSession(cfg, wt.Session) })
}

// removeWorktree is RemoveWorktree, with end ending what runs in the worktree, see endSession.
func removeWorktree(cfg config.Config, space Space, wt Worktree, opts RemoveOptions, end func() (ended, err error)) (err error) {
	defer func(start time.Time) {
		logs.Action("remove worktree", start, err, "space", space.Name, "dir", wt.Path, "force", opts.Force, "delete_branch", opts.DeleteBranch)
	}(time.Now())
	if err := CanRemove(space, wt); err != nil {
		return err
	}
	unmark, err := MarkPending(PendingRemove, space.Root, wt.Path, wt.Branch)
	if err != nil {
		return err
	}
	defer unmark()
	var branch Branch
	if opts.DeleteBranch {
		var err error
		if branch, err = branchToDelete(space, wt, opts); err != nil {
			return err
		}
	}
	// The worktree goes even when the provider fails to end one of its sessions: the removal was confirmed,
	// and the error says which is left.
	ended, err := end()
	if err != nil {
		return errors.Join(ended, err)
	}
	if err := git.RemoveWorktree(space.Root, wt.Path, opts.Force); err != nil {
		return errors.Join(ended, err)
	}
	if !opts.DeleteBranch {
		return ended
	}
	if err := git.DeleteBranch(space.Root, branch.Name, branch.Unmerged > 0); err != nil {
		return errors.Join(ended, &BranchError{Branch: branch.Name, Err: err})
	}
	return ended
}

// RemoveInBackground runs `kspaces remove --yes` for the worktree at path as a kitty background process.
// Removing closes the worktree's windows, and the form that asked may be over one of them. The worktree
// is marked pending before the process starts, which takes the mark over, see MarkPending.
func RemoveInBackground(path string, opts RemoveOptions) error {
	unmark, err := markRemoving([]string{path})
	if err != nil {
		return err
	}
	args := []string{"remove", "--yes"}
	if opts.Force {
		args = append(args, "--force")
	}
	if opts.DeleteBranch {
		args = append(args, "--delete-branch")
	}
	if opts.DeleteBranch && opts.ForceBranch {
		args = append(args, "--force-branch")
	}
	if err := term.Current().Background(append(args, path)...); err != nil {
		unmark()
		return err
	}
	return nil
}

// markRemoving marks the worktrees at paths pending removal, see MarkPending, and returns what unmarks
// them all. When one cannot be marked none is.
func markRemoving(paths []string) (unmark func(), err error) {
	var unmarks []func()
	unmark = func() {
		for _, u := range unmarks {
			u()
		}
	}
	for _, path := range paths {
		u, err := MarkPending(PendingRemove, "", path, "")
		if err != nil {
			unmark()
			return nil, err
		}
		unmarks = append(unmarks, u)
	}
	return unmark, nil
}
