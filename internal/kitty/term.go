package kitty

import (
	"path/filepath"
	"regexp"

	"github.com/chancez/kspaces/internal/kittyglue"
	"github.com/chancez/kspaces/internal/term"
)

// Term is kitty as a term.Terminal, driven by remote control.
type Term struct{}

// kitty is the terminal kspaces drives unless told otherwise, see term.Use.
func init() { term.Use(Term{}) }

func (Term) Focus(pane term.ID) error           { return FocusWindow(pane) }
func (Term) CloseSession(session string) error  { return CloseSession(session) }
func (Term) CloseTab(tab term.ID) error         { return CloseTab(tab) }
func (Term) ClosePane(pane term.ID) error       { return CloseWindow(pane) }
func (Term) MarkSession(s, key, v string) error { return SetSessionVar(s, key, v) }
func (Term) MarkPane(pane term.ID, vars ...string) error {
	return SetWindowVars(pane, vars...)
}
func (Term) MoveSession(from, to string) error {
	return SetSession("session:^"+regexp.QuoteMeta(from)+"$", to)
}
func (Term) MovePane(pane term.ID, session string) error   { return SetWindowSession(pane, session) }
func (Term) DetachPane(pane term.ID, keepFocus bool) error { return DetachWindow(pane, keepFocus) }
func (Term) SendText(pane term.ID, text string, enter bool) error {
	return SendText(pane, text, enter)
}
func (Term) ScreenText(pane term.ID) (string, error) { return ScreenText(pane) }
func (Term) ClearStatus(panes []term.ID, states ...string) error {
	return ClearStatus(panes, states...)
}
func (Term) ShowError(title, msg string) error { return ShowError(title, msg) }

func (Term) SetLayout(pane term.ID, layout string) error { return GotoLayout(pane, layout) }

func (Term) Popup(p term.Popup, from term.ID, mark string, args ...string) error {
	return LaunchPopup(p, from, mark, args...)
}

// ScreenSize asks the kspaces_screen.py kitten installed with kspaces' kitty files.
func (Term) ScreenSize(pane term.ID) (int, int, error) {
	dir, err := kittyglue.DefaultDir()
	if err != nil {
		return 0, 0, err
	}
	return ScreenCells(filepath.Join(dir, kittyglue.ScreenScript), pane)
}

func (Term) Background(args ...string) error { return LaunchBackground(args...) }

// Switch is goto_session, which kitty counts as switching sessions, so the tab bar's session:~ keeps
// showing this session's tabs while a window in no session, such as another OS window, has focus.
func (Term) Switch(_, file string) error { return Action("goto_session", file) }

func (Term) Save(sessions ...string) error { return SaveSessions(sessions...) }

func (Term) Snapshot() (term.Snapshot, error) {
	data, err := ListWindows()
	if err != nil {
		return term.Snapshot{}, err
	}
	return SnapshotOf(data), nil
}

func (Term) Self() term.ID { return SelfWindowID() }
func (Term) From() term.ID { return PanelFrom() }
func (Term) Acted() bool   { return Acted() }
