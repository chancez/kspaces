package kitty

import (
	"regexp"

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
