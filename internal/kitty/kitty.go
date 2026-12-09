// Package kitty talks to kitty with remote control, `kitten @`.
package kitty

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/status"
)

// dockVar is the user variable that marks a sidebar dock, so it is never mistaken for one of the
// session's own windows.
const dockVar = "kspaces"

// LaunchVars are the user variables every window kspaces opens in a session carries for a launch wrapper,
// see spaces.inSession, which mark no window of kspaces' own, unlike every other kspaces* variable. A
// window of another host's copy carries kspaces_host and kspaces_dir too: the host, and its directory
// there; one of a space with an ID, kspaces_space_id.
var LaunchVars = []string{"kspaces_space", "kspaces_worktree", "kspaces_host", "kspaces_dir", "kspaces_space_id"}

// ownWindow reports whether w is one of kspaces' own, a dock, form or picker, which mark themselves with a
// user variable starting kspaces, as the saved sessions leave them out; a launch variable is not one.
func ownWindow(w Window) bool {
	for k := range w.UserVars {
		if strings.HasPrefix(k, dockVar) && !slices.Contains(LaunchVars, k) {
			return true
		}
	}
	return false
}

// KittenPath is the kitten to run, see kittenPath.
func KittenPath() string { return kittenPath() }

// kittenPath prefers the kitten next to the kitty that started us, so remote control talks to a kitten of
// the same version. That is only known on macOS, where the installation directory sits inside the app
// bundle; elsewhere kitty puts its own directory on PATH.
func kittenPath() string {
	if dir := os.Getenv("KITTY_INSTALLATION_DIR"); dir != "" {
		p := filepath.Join(dir, "..", "..", "MacOS", "kitten")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "kitten"
}

// Terminal stands in for kitty: it answers the remote control commands kspaces sends, as kitty would, for
// a terminal that is not kitty, such as Rex.
type Terminal interface {
	// Remote answers the `kitten @` command args.
	Remote(args ...string) ([]byte, error)
	// Self is the window kspaces runs in, zero for none, as KITTY_WINDOW_ID is kitty's.
	Self() int
}

// terminal is the Terminal UseTerminal set, nil for kitty itself.
var terminal Terminal

// UseTerminal has every remote control command go to t rather than kitty, for this process.
func UseTerminal(t Terminal) { terminal = t }

// Kitty reports whether kspaces runs on kitty itself, rather than a Terminal standing in for it.
func Kitty() bool { return terminal == nil }

func kitten(args ...string) ([]byte, error) {
	if terminal != nil {
		return terminal.Remote(args...)
	}
	cmd := exec.Command(kittenPath(), append([]string{"@"}, args...)...)
	out, err := logs.Output(cmd)
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("kitten @ %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("kitten @ %s: %w", args[0], err)
	}
	return out, nil
}

// Window is a window in `kitten @ ls`.
type Window struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	// The window kitty would focus in its tab: is_focused in `kitten @ ls` is true for that one in every
	// tab, so it does not say which window has the keyboard.
	IsActive      bool              `json:"is_active"`
	SessionName   string            `json:"session_name"`
	Cwd           string            `json:"cwd"`
	LastFocusedAt float64           `json:"last_focused_at"`
	UserVars      map[string]string `json:"user_vars"`
	ProgramStatus []status.Record   `json:"program_status"`
	// The program the window runs, as it was started.
	Cmdline []string `json:"cmdline,omitempty"`
	// The processes in the foreground of its terminal, such as a command its shell runs.
	ForegroundProcesses []Process `json:"foreground_processes,omitempty"`
	// PID is the window's own process, which a session provider may match a window to its session by.
	PID int `json:"pid,omitempty"`
}

// Process is a process in a window's terminal, as `kitten @ ls` lists it.
type Process struct {
	Cmdline []string `json:"cmdline"`
	Cwd     string   `json:"cwd"`
}

// Own reports whether w is one of kspaces' own windows, a dock, form or picker.
func Own(w Window) bool { return ownWindow(w) }

// Tab is a tab in `kitten @ ls`.
type Tab struct {
	ID       int      `json:"id"`
	IsActive bool     `json:"is_active"`
	Windows  []Window `json:"windows"`
	// The tab's window groups, kitty 0.51's docks among them.
	Groups []Group `json:"groups,omitempty"`
}

// Group is a group of windows in `kitten @ ls`: a dock when Dock is set.
type Group struct {
	ID      int   `json:"id"`
	Windows []int `json:"windows"`
	Dock    *Dock `json:"dock,omitempty"`
}

// Dock is how a group is docked: its edge, and its size, columns for a left or right dock, or a
// percentage of the OS window when it ends in %.
type Dock struct {
	Edge string `json:"edge"`
	Size string `json:"size"`
}

// OSWindow is an OS window in `kitten @ ls`.
type OSWindow struct {
	IsFocused   bool  `json:"is_focused"`
	LastFocused bool  `json:"last_focused"`
	Tabs        []Tab `json:"tabs"`
}

// State is the part of `kitten @ ls` kspaces needs.
type State struct {
	// For each session with windows, the one focused most recently. Switching to a session focuses it.
	Sessions map[string]int
	// How many windows each session with windows has, not counting docks.
	Windows map[string]int
	// For each session with windows, when one of them, not counting docks, was last focused: kitty's
	// last_focused_at, in seconds. Zero when kitty gives no times.
	Focused map[string]float64
	// The session of the tab the sidebar is in, empty when it belongs to none. The sidebar is an OS window
	// dock, which kitty keeps in the active tab.
	Current string
	// The window focused most recently in the sidebar's tab, not counting docks. Leaving the sidebar returns
	// focus to it. Zero when unknown.
	Home int
	// The working directory of Home, empty when unknown.
	HomeDir string
	// Every window that reports a program status, grouped by state, most urgent first.
	Statuses []status.Status
	// For each session with windows, the one whose screen shows what the session is up to: the one
	// switching to it focuses, as goto_session picks it, leaving out kspaces' own windows and the one
	// kspaces runs in.
	Screens map[string]int
	// kspaces' own windows, docks, forms and the picker, whose screens show nothing of a session.
	Own map[int]bool
	// Tabs are each session's tabs, in kitty's order, but those of kspaces' own windows alone.
	Tabs map[string][]SessionTab
}

// SessionTab is a tab of a session, as the window kitty would focus in it shows it: its title, what runs in
// its foreground, and its directory.
type SessionTab struct {
	ID      int
	Window  int
	Title   string
	Program string
	Cwd     string
}

// FocusedWindow stands for the window with keyboard focus, for a command run from a kitty mapping rather
// than from a window of its own.
const FocusedWindow = -1

// LoadState reads kitty's state as seen from the window selfWindowID, or from the focused window when that
// is FocusedWindow.
func LoadState(selfWindowID int) (State, error) {
	data, err := ListWindows()
	if err != nil {
		return State{}, err
	}
	return StateOf(data, selfWindowID), nil
}

// ListWindows is `kitten @ ls`, the part of it kspaces reads. It is the same for every window, so one
// process can read it for all the sidebars, each working out its own State with StateOf.
func ListWindows() ([]OSWindow, error) {
	out, err := kitten("ls")
	if err != nil {
		return nil, err
	}
	var data []OSWindow
	if err := json.Unmarshal(out, &data); err != nil {
		return nil, fmt.Errorf("parsing kitten @ ls: %w", err)
	}
	return data, nil
}

// StateOf is kitty's state in data as seen from the window selfWindowID, or from the focused window when
// that is FocusedWindow. In a panel its tab is the one of the window the panel was opened from, see
// PanelFrom: the panel's own is in no session.
func StateOf(data []OSWindow, selfWindowID int) State {
	if selfWindowID == FocusedWindow {
		selfWindowID = keyboardWindow(data)
	}
	return stateFrom(data, selfWindowID, PanelFrom())
}

// keyboardWindow is the window that has the keyboard: the active window of the active tab of the focused
// OS window, or of the one focused last when kitty itself does not have focus. Zero when there is none.
func keyboardWindow(data []OSWindow) int {
	var osw *OSWindow
	for i := range data {
		if data[i].IsFocused || (osw == nil && data[i].LastFocused) {
			osw = &data[i]
		}
	}
	if osw == nil {
		return 0
	}
	for _, tab := range osw.Tabs {
		if !tab.IsActive {
			continue
		}
		for _, w := range tab.Windows {
			if w.IsActive {
				return w.ID
			}
		}
	}
	return 0
}

// stateFrom is StateOf for the window self, its tab the one of the window from, or self's when from is
// zero.
func stateFrom(data []OSWindow, self, from int) State {
	if from == 0 {
		from = self
	}
	st := State{Sessions: map[string]int{}, Windows: map[string]int{}, Screens: map[string]int{}, Own: map[int]bool{}}
	lastFocused, screenAt, activeScreen := map[string]float64{}, map[string]float64{}, map[string]int{}
	st.Focused = lastFocused
	for _, osw := range data {
		for _, tab := range osw.Tabs {
			hasFrom, session := false, ""
			home, homeAt, homeDir := 0, 0.0, ""
			// The tab's window that shows it: the one kitty would focus, else the first.
			var shows *Window
			for _, w := range tab.Windows {
				if w.ID == from {
					hasFrom = true
				}
				own := ownWindow(w)
				if own {
					st.Own[w.ID] = true
				}
				// The menu float, as a dock, follows the active tab, keeping the session it started in.
				_, isDock := w.UserVars[dockVar]
				if _, isMenu := w.UserVars[MenuVar]; isDock || isMenu {
					continue
				}
				if home == 0 || w.LastFocusedAt > homeAt {
					home, homeAt, homeDir = w.ID, w.LastFocusedAt, w.Cwd
				}
				if s, ok := status.OfWindow(w.ID, w.SessionName, w.Title, w.UserVars, w.ProgramStatus); ok {
					st.Statuses = append(st.Statuses, s)
				}
				if w.SessionName == "" {
					continue
				}
				session = w.SessionName
				st.Windows[w.SessionName]++
				if t, seen := lastFocused[w.SessionName]; !seen || w.LastFocusedAt > t {
					lastFocused[w.SessionName] = w.LastFocusedAt
					st.Sessions[w.SessionName] = w.ID
				}
				if own || w.ID == self {
					continue
				}
				if shows == nil || w.IsActive && !shows.IsActive {
					shows = &tab.Windows[slices.IndexFunc(tab.Windows, func(o Window) bool { return o.ID == w.ID })]
				}
				// goto_session takes the most recently focused, the first of equals. A kitty that gives no
				// times leaves the active window of the session's active tab, else its first window.
				if _, seen := st.Screens[w.SessionName]; !seen || w.LastFocusedAt > screenAt[w.SessionName] {
					st.Screens[w.SessionName], screenAt[w.SessionName] = w.ID, w.LastFocusedAt
				}
				if _, seen := activeScreen[w.SessionName]; !seen && tab.IsActive && w.IsActive {
					activeScreen[w.SessionName] = w.ID
				}
			}
			if hasFrom {
				st.Current, st.Home, st.HomeDir = session, home, homeDir
			}
			if shows != nil {
				if st.Tabs == nil {
					st.Tabs = map[string][]SessionTab{}
				}
				st.Tabs[shows.SessionName] = append(st.Tabs[shows.SessionName], SessionTab{ID: tab.ID, Window: shows.ID, Title: shows.Title, Program: program(*shows), Cwd: shows.Cwd})
			}
		}
	}
	for session, id := range activeScreen {
		if screenAt[session] == 0 {
			st.Screens[session] = id
		}
	}
	status.Sort(st.Statuses)
	return st
}

// program is the name of what runs in w's foreground, as a shell running a command reports it, else of
// what w was started with; empty when neither is known.
func program(w Window) string {
	cmdline := w.Cmdline
	if n := len(w.ForegroundProcesses); n > 0 && len(w.ForegroundProcesses[n-1].Cmdline) > 0 {
		cmdline = w.ForegroundProcesses[n-1].Cmdline
	}
	if len(cmdline) == 0 {
		return ""
	}
	return strings.TrimPrefix(filepath.Base(cmdline[0]), "-")
}

// SelfWindowID is the kitty window kspaces runs in, zero when it runs in none.
func SelfWindowID() int {
	if terminal != nil {
		return terminal.Self()
	}
	id, err := strconv.Atoi(os.Getenv("KITTY_WINDOW_ID"))
	if err != nil {
		return 0
	}
	return id
}

// FromEnv tells kspaces in a panel which window it was opened from. A panel is an OS window of its own,
// its tab in no session, so it cannot learn the session it is for from its own tab as an overlay does.
const FromEnv = "KSPACES_FROM"

// PopupVar marks every panel kspaces opens, beside kspaces_form or kspaces_picker, so kitty.conf's watcher
// can hide its tab bar.
const PopupVar = "kspaces_popup"

// PanelFrom is the window the panel kspaces runs in was opened from, zero when it runs in no panel.
func PanelFrom() int {
	id, err := strconv.Atoi(os.Getenv(FromEnv))
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// ThisWindowID is the window kspaces works for: in a panel the one it was opened from, else the one it
// runs in.
func ThisWindowID() int {
	if from := PanelFrom(); from != 0 {
		return from
	}
	return SelfWindowID()
}

// Popup is where a form or the picker opens.
type Popup struct {
	// Panel opens it as a kitty panel, an OS window of its own centered on the screen, Columns by Lines
	// cells, rather than as an overlay over a window.
	Panel          bool
	Columns, Lines int
	// Float opens it as a modal window floating over the tab of the window it is for, Size big, as
	// --float-spec has it: COLUMNSxLINES, each in cells or a percentage of the tab.
	Float bool
	Size  string
}

// LaunchPopup runs this kspaces with args, such as `new ROOT`, in a popup for the window from, marked
// with the user variable v, kspaces_form or kspaces_picker, which keeps it out of saved sessions, whose
// match leaves out kspaces' own variables. An overlay goes over from, or over the active window when from is zero.
// A panel is told from in FromEnv; a float is in from's tab, as an overlay is. When kitty cannot open a
// panel, as on GNOME's Wayland or before kitty had them, or a float, before kitty had them, it opens as an
// overlay, and the error says so. The popup takes the keyboard, which counts as acting, see Acted.
func LaunchPopup(p Popup, from int, v string, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if (p.Panel || p.Float) && from != 0 {
		launch, kind := panelLaunch(p, from, v), "panel"
		if p.Float {
			launch, kind = floatLaunch(p, from, v), "floating window"
		}
		_, perr := kitten(append(append(launch, exe), args...)...)
		if perr == nil {
			acted.Store(true)
			return nil
		}
		if _, err := kitten(append(append(overlayLaunch(from, v), exe), args...)...); err != nil {
			return err
		}
		acted.Store(true)
		return &PopupRefused{Kind: kind, Err: perr}
	}
	if _, err = kitten(append(append(overlayLaunch(from, v), exe), args...)...); err != nil {
		return err
	}
	acted.Store(true)
	return nil
}

// PopupRefused is LaunchPopup's error when kitty could not open a panel or a float, the Kind, and the
// popup opened as an overlay instead.
type PopupRefused struct {
	Kind string
	Err  error
}

func (e *PopupRefused) Error() string {
	return "opened an overlay, as kitty could not open a " + e.Kind + ": " + e.Err.Error()
}

func (e *PopupRefused) Unwrap() error { return e.Err }

// overlayLaunch is the launch command of an overlay over from, see LaunchPopup.
func overlayLaunch(from int, v string) []string {
	launch := []string{"launch", "--type=overlay", "--var=" + v + "=1"}
	if from != 0 {
		launch = append(launch, "--next-to", fmt.Sprintf("id:%d", from))
	}
	return launch
}

// panelLaunch is the launch command of p's panel for from, see LaunchPopup. It takes the keyboard while
// it is open, and sits above other windows, over a full screen one too on Wayland. Nothing puts it in a
// session, so the watcher docks no sidebar in it, and it saves with none.
func panelLaunch(p Popup, from int, v string) []string {
	return []string{
		"launch", "--type=os-panel",
		"--os-panel", "edge=center-sized",
		"--os-panel", fmt.Sprintf("columns=%d", p.Columns),
		"--os-panel", fmt.Sprintf("lines=%d", p.Lines),
		"--os-panel", "focus-policy=exclusive",
		"--os-panel", "layer=overlay",
		"--var=" + v + "=1", "--var=" + PopupVar + "=1",
		"--env", fmt.Sprintf("%s=%d", FromEnv, from),
	}
}

// floatSpec is how a float popup looks, after its size: drawn as kitty draws its own popups, rounded and
// casting a shadow, but opaque, as a form's text is read against it.
const floatSpec = "modal=yes border-width=1pt border-radius=8pt shadow=24px shadow-color=#000000@0.6 shadow-offset=0,8"

// floatLaunch is the launch command of p's float over from's tab, see LaunchPopup: a tab --match finds,
// as --next-to does not choose a float's. It is modal, so it keeps the keyboard until it closes, which
// gives it back to the window below. A modal window is never saved in a session.
func floatLaunch(p Popup, from int, v string) []string {
	return []string{
		"launch", "--type=float-tab", "--match", fmt.Sprintf("window_id:%d", from),
		"--float-spec", "size=" + p.Size + " " + floatSpec,
		"--var=" + v + "=1",
	}
}

// MenuVar marks the window floating over an OS window that its sidebar shows its menus in.
const MenuVar = "kspaces_menu"

// menuFloatSpec is how a menu's float looks: rounded, casting a shadow, as kitty draws its own popups.
const menuFloatSpec = "anchor=top-left border-width=1pt border-radius=6pt shadow=16px shadow-color=#000000@0.5 shadow-offset=0,4"

// LaunchMenuFloat runs this kspaces with args in a hidden window floating over the OS window of the window
// sidebar, and says which window it is. The window shows itself when it has a menu to show, see
// SetFloatSpec. A kitty before floats refuses it.
func LaunchMenuFloat(sidebar int, args ...string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	launch := []string{
		"launch", "--type=float-os-window", "--match", fmt.Sprintf("window_id:%d", sidebar), "--keep-focus",
		"--float-spec", "hidden=yes size=20x4 " + menuFloatSpec, "--var=" + MenuVar + "=1",
	}
	// kitty starts it in its own environment, so it logs where the sidebar does.
	for _, name := range []string{"KSPACES_LOG", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR"} {
		if v, ok := os.LookupEnv(name); ok {
			launch = append(launch, "--env", name+"="+v)
		}
	}
	launch = append(launch, exe)
	out, err := kitten(append(launch, args...)...)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

// LaunchForm runs this kspaces with args, such as `new ROOT`, in a popup for the window of the sidebar's
// tab, for a form the sidebar is too narrow for, see LaunchPopup.
func LaunchForm(p Popup, st State, args ...string) error {
	return LaunchPopup(p, st.Home, "kspaces_form", args...)
}

// LaunchBackground runs this kspaces with args as a kitty background process, with no window, so it
// outlives the window that started it. It may use remote control.
func LaunchBackground(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	_, err = kitten(append([]string{"launch", "--type=background", "--allow-remote-control", exe}, args...)...)
	return err
}

// ShowError shows an error in kitty, for a process with no window of its own to show it in.
func ShowError(title, msg string) error {
	// kitty splits show_error's arguments as a shell would.
	return Action("show_error", Quote(title), Quote(msg))
}

// CloseSession closes every window of session, as closing them by hand would, so whatever kitty.conf runs
// when a window closes runs for each, such as ending a multiplexer session.
func CloseSession(session string) error {
	_, err := kitten("close-window", "--ignore-no-match", "--match", "session:^"+regexp.QuoteMeta(session)+"$")
	return err
}

// KeepVar marks the windows of a session kspaces closes to open again later, its value the way it keeps
// the session, see spaces.KeepSession. The session saver leaves the file of a session whose windows close
// with it, and a watcher that ends each window's multiplexer session as it closes can leave that too. As it
// starts with kspaces, the marked windows are no longer saved, nor counted as the session's own.
const KeepVar = "kspaces_keep"

// SetSessionVar sets the user variable key to value on every window of session, or unsets it when value
// is empty.
func SetSessionVar(session, key, value string) error {
	if value != "" {
		key += "=" + value
	}
	_, err := kitten("set-user-vars", "--match", "session:^"+regexp.QuoteMeta(session)+"$", key)
	return err
}

// SetSession moves the tabs match finds to the kitty session name, as kitty's set-session does; kitty
// before set-session refuses.
func SetSession(match, name string) error {
	_, err := kitten("set-session", "--match-tab", match, name)
	return err
}

// SetWindowSession moves the window id to the kitty session name, as kitty's set-session does: its tab
// goes too when no other window in it stays in another session, else the window stays in that tab. kitty
// before set-session refuses.
func SetWindowSession(id int, name string) error {
	_, err := kitten("set-session", "--match", fmt.Sprintf("id:%d", id), name)
	return err
}

// DetachWindow moves the window id to a new tab of its own, which has the window's session. The keyboard
// goes along unless keepFocus.
func DetachWindow(id int, keepFocus bool) error {
	args := []string{"detach-window", "--match", fmt.Sprintf("id:%d", id), "--target-tab", "new"}
	if keepFocus {
		args = append(args, "--stay-in-tab")
	}
	_, err := kitten(args...)
	return err
}

// SetWindowVars sets the user variables vars, each KEY=VALUE, or KEY to unset it, on the window id.
func SetWindowVars(id int, vars ...string) error {
	_, err := kitten(append([]string{"set-user-vars", "--match", fmt.Sprintf("id:%d", id)}, vars...)...)
	return err
}

// SaveSessions saves sessions to their files now, with the session saver's kspaces_save_sessions action.
// kitty runs it before answering.
func SaveSessions(sessions ...string) error {
	quoted := make([]string, len(sessions))
	for i, s := range sessions {
		quoted[i] = "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	_, err := kitten("action", "kspaces_save_sessions", strings.Join(quoted, " "))
	return err
}

// FocusWindow focuses the window id.
func FocusWindow(id int) error {
	acted.Store(true)
	_, err := kitten("focus-window", "--match", fmt.Sprintf("id:%d", id))
	return err
}

// ClearStatus removes the program status records of windows ids in states, or in any state with none, as
// focusing a window does for its done and error ones, but leaving the focus where it is. It runs
// kspaces.conf's kspaces_clear_status, which kspaces_clear_status.py installs.
func ClearStatus(ids []int, states ...string) error {
	args := []string{"action", "kspaces_clear_status"}
	if len(states) > 0 {
		args = append(args, "--state", strings.Join(states, ","))
	}
	for _, id := range ids {
		args = append(args, strconv.Itoa(id))
	}
	_, err := kitten(args...)
	return err
}

// acted is whether this process has run a kitty action, focused a window or opened a popup, each of which
// leaves the keyboard where it wants it.
var acted atomic.Bool

// Acted says whether this process has run an action, focused a window or opened a popup, see Action,
// FocusWindow and LaunchPopup.
func Acted() bool { return acted.Load() }

// leaveWait is how long LeavePanel waits for kitty to move its focus, a var for tests.
var leaveWait = time.Second

// left is whether LeavePanel has moved the focus out of the panel, which it does once.
var left atomic.Bool

// LeavePanel gives the keyboard back to the window the panel kspaces runs in was opened from, and waits
// until kitty has moved its focus to that window's OS window. Without it kitty acts on the panel's OS
// window, the focused one: goto_session loads a session with no windows into it whatever window the
// action runs on, and a kitten launcher's remote control launch places tabs and windows by the active tab,
// whatever --match or --next-to say, as kitty's own launch action does not. Once per process; nothing
// outside a panel.
func LeavePanel() error {
	from := PanelFrom()
	if from == 0 || left.Load() {
		return nil
	}
	if err := FocusWindow(from); err != nil {
		return err
	}
	for deadline := time.Now().Add(leaveWait); ; time.Sleep(20 * time.Millisecond) {
		data, err := ListWindows()
		if err != nil {
			return err
		}
		if osWindowFocused(data, from) {
			left.Store(true)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("kitty did not move its focus to window %d, so this panel would have taken the session", from)
		}
	}
}

// osWindowFocused says whether the OS window that has the window id has kitty's focus.
func osWindowFocused(data []OSWindow, id int) bool {
	for _, osw := range data {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if w.ID == id {
					return osw.IsFocused
				}
			}
		}
	}
	return false
}

// GotoLayout sets the layout of the tab window id is in. Remote control rather than the goto_layout
// action, which only logs a layout that is not in enabled_layouts.
func GotoLayout(id int, layout string) error {
	_, err := kitten("goto-layout", fmt.Sprintf("--match=window_id:%d", id), layout)
	return err
}

// SessionWindows are the ids of session's windows in data, leaving out kspaces' own.
func SessionWindows(data []OSWindow, session string) []int {
	var out []int
	for _, osw := range data {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if w.SessionName == session && !ownWindow(w) {
					out = append(out, w.ID)
				}
			}
		}
	}
	return out
}

// FindWindow is the window id in data, if it is there.
func FindWindow(data []OSWindow, id int) (Window, bool) {
	for _, osw := range data {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if w.ID == id {
					return w, true
				}
			}
		}
	}
	return Window{}, false
}

// SidebarWidths are the widths in columns of the sidebar docks in data, the groups docking a window marked
// with dockVar, each once however many tabs list it. A dock sized as a percentage is left out, as the
// config's width is in columns.
func SidebarWidths(data []OSWindow) []int {
	sidebar := map[int]bool{}
	for _, osw := range data {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if _, ok := w.UserVars[dockVar]; ok {
					sidebar[w.ID] = true
				}
			}
		}
	}
	var out []int
	seen := map[int]bool{}
	for _, osw := range data {
		for _, tab := range osw.Tabs {
			for _, g := range tab.Groups {
				if g.Dock == nil || seen[g.ID] || !slices.ContainsFunc(g.Windows, func(id int) bool { return sidebar[id] }) {
					continue
				}
				seen[g.ID] = true
				if n, err := strconv.Atoi(g.Dock.Size); err == nil {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// ScreenCells is how many columns and lines of window id's cells fit the work area of its monitor, as the
// kitten at path, kspaces_screen.py, says.
func ScreenCells(path string, id int) (int, int, error) {
	out, err := kitten("kitten", "--match", fmt.Sprintf("id:%d", id), path)
	if err != nil {
		return 0, 0, err
	}
	var screen struct {
		Columns int `json:"columns"`
		Lines   int `json:"lines"`
	}
	if err := json.Unmarshal(out, &screen); err != nil || screen.Columns <= 0 || screen.Lines <= 0 {
		return 0, 0, fmt.Errorf("%s gave no screen size for window %d: %q", filepath.Base(path), id, out)
	}
	return screen.Columns, screen.Lines, nil
}

// ScreenText is what window id has on its screen, its colors and styles as SGR sequences.
func ScreenText(id int) (string, error) {
	out, err := kitten("get-text", "--match", fmt.Sprintf("id:%d", id), "--ansi", "--extent", "screen")
	return string(out), err
}

// SendText writes text to the program in window id, as typing it would, then a carriage return, which is
// what Enter sends, with enter. kitten reads its text with bash's $'...' escapes, so a backslash is
// doubled to go as one; -- keeps text that starts with a dash from being taken for an option.
func SendText(id int, text string, enter bool) error {
	text = strings.ReplaceAll(text, `\`, `\\`)
	if enter {
		text += `\r`
	}
	_, err := kitten("send-text", "--match", fmt.Sprintf("id:%d", id), "--", text)
	return err
}

// Action runs a kitty action, such as goto_session PATH. In a panel it first leaves the panel, see
// LeavePanel, and runs on the window the panel was opened from, unless args start with a --match of their
// own, as it would run on an overlay over that window.
func Action(args ...string) error {
	if from := PanelFrom(); from != 0 {
		if err := LeavePanel(); err != nil {
			return err
		}
		if !strings.HasPrefix(args[0], "--match") {
			args = append([]string{fmt.Sprintf("--match=id:%d", from)}, args...)
		}
	}
	acted.Store(true)
	_, err := kitten(append([]string{"action"}, args...)...)
	return err
}

// KeyboardWindow is the window with the keyboard: the active window of the active tab of the focused OS
// window, else of the one focused last. Zero when none is.
func KeyboardWindow(data []OSWindow) int { return keyboardWindow(data) }

// OSWindowOf is the index in data of the OS window holding the window id, -1 when none does.
func OSWindowOf(data []OSWindow, id int) int {
	for i, osw := range data {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if w.ID == id {
					return i
				}
			}
		}
	}
	return -1
}

// SetWindowVar sets the user variable key to value on the window id.
func SetWindowVar(id int, key, value string) error {
	_, err := kitten("set-user-vars", "--match", fmt.Sprintf("id:%d", id), key+"="+value)
	return err
}

// CloseTab closes the tab id and its windows, as closing them by hand would, so a watcher on close runs
// for each.
func CloseTab(id int) error {
	_, err := kitten("close-tab", "--ignore-no-match", "--match", fmt.Sprintf("id:%d", id))
	return err
}

// CloseWindow closes the window id, as closing it by hand would, so a watcher on close runs for it.
func CloseWindow(id int) error {
	_, err := kitten("close-window", "--ignore-no-match", "--match", fmt.Sprintf("id:%d", id))
	return err
}
