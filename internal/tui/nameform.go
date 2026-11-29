package tui

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/tui/interact"
	"github.com/chancez/kspaces/internal/tui/look"
)

// nameForm asks for a name, as for a new group or a space's new name, says what is wrong with it as it is
// typed, and has apply do what it names. It is meant for a kitty popup, like the new worktree form.
type nameForm struct {
	th      *look.Theme
	heading string
	label   string
	// does says what the button does with the name typed, as "Makes the group work".
	does  func(name string) string
	name  lineField
	check func(name string) error
	apply func(name string) error
	busy  bool
	err   error
	width int
	zones map[string][]look.Zone
	// verb is the button's label.
	verb    string
	buttons controls[*nameForm]
}

type namedMsg struct{ err error }

// newNameForm is the form headed heading, its field label filled in with name.
func newNameForm(heading, label, verb, name string, check, apply func(string) error, does func(string) string) *nameForm {
	th := look.New(true)
	f := &nameForm{th: th, heading: heading, label: label, verb: verb, check: check, apply: apply, does: does,
		name: newLineField(th, "the name")}
	f.name.fill(name)
	f.name.Focus()
	return f
}

func (f *nameForm) Init() tea.Cmd { return textinput.Blink }

func (f *nameForm) typed() string { return strings.TrimSpace(f.name.Value()) }

// problem is why the name typed cannot be used, nil when it can.
func (f *nameForm) problem() error {
	if f.typed() == "" {
		return nil
	}
	return f.check(f.typed())
}

func (f *nameForm) ready() bool { return f.typed() != "" && f.problem() == nil }

func (f *nameForm) submit() tea.Cmd {
	f.busy, f.err = true, nil
	apply, name := f.apply, f.typed()
	return func() tea.Msg { return namedMsg{apply(name)} }
}

func (f *nameForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
		f.name.SetWidth(max(f.width-4-labelWidth-1, 1))
		return f, nil
	case namedMsg:
		f.busy, f.err = false, msg.err
		if msg.err == nil {
			return f, tea.Quit
		}
		return f, nil
	case tea.KeyPressMsg:
		msg = formKey(f.th, &f.name, msg)
		if keptBy(&f.name, msg) {
			break
		}
		if cmd, ok := runOn(f, msg, theNameForm.Target(nameSubject{})); ok {
			return f, cmd
		}
	case tea.MouseClickMsg:
		if cmd, ok := f.buttons.click(f, f.zones, msg); ok {
			return f, cmd
		}
	}
	if f.busy {
		return f, nil
	}
	return f, f.name.update(msg)
}

func (f *nameForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.Cursor = fieldCursor(&f.name, zones)
	return v
}

func (f *nameForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	lines := []string{line(th.Cut(width, look.Heading(f.heading))...), ""}
	lines = append(lines, fieldLines(th, f.label, &f.name, width)...)
	lines = append(lines, "")
	switch {
	case f.typed() == "":
	case f.problem() != nil:
		lines = append(lines, line(th.Cut(width, look.Error(f.problem().Error()))...), "")
	default:
		lines = append(append(lines, wrappedLines(th, width, look.Muted(f.does(f.typed())))...), "")
	}
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy("Working...")), "")
	case f.err != nil:
		for _, row := range look.Error(f.err.Error()).Wrapped(width) {
			lines = append(lines, line(row))
		}
		lines = append(lines, "")
	}
	f.buttons = controls[*nameForm]{}
	lines = append(lines, line(f.buttons.draw(f, theNameForm.Target(nameSubject{}),
		control{action: actNameSubmit, label: f.verb, off: !f.ready()},
		control{action: actNameCancel, label: "Cancel"})...))
	return boxed(lines)
}

// wrappedLines are span's text wrapped to width, each a line in th, for what a form says, which a long
// directory or name would otherwise cut.
func wrappedLines(th *look.Theme, width int, span look.Span) []string {
	var out []string
	for _, row := range span.Wrapped(width) {
		out = append(out, th.Render(look.Plain, row))
	}
	return out
}

// runNameForm runs f, meant for a kitty popup, until it is done or left.
func runNameForm(ctx context.Context, f *nameForm) error {
	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the %s form: %w", strings.ToLower(f.heading), err)
	}
	return nil
}

// nameSubject is the name form.
type nameSubject struct{}

// The name form's actions.
var (
	actNameSubmit = &interact.Action[*nameForm, nameSubject]{
		Title:   "done",
		Applies: func(f *nameForm, _ nameSubject) bool { return !f.busy && f.ready() },
		Run:     cmd[*nameForm, nameSubject]((*nameForm).submit),
	}
	actNameCancel = quit[*nameForm, nameSubject]()
)

var theNameForm *interact.Place[*nameForm, nameSubject]

func init() {
	kind := interact.NewKind(func(nameSubject) string { return "Name" }, actNameSubmit, actNameCancel)
	kind.Bind(actNameSubmit, "enter", "done", "enter")
	kind.Bind(actNameCancel, "esc", "cancel", "esc", "ctrl+c")
	theNameForm = interact.List(kind)
}

func (f *nameForm) theme() *look.Theme { return f.th }
func (f *nameForm) working() bool      { return f.busy }
func (f *nameForm) failed() bool       { return f.err != nil }

func (f *nameForm) keys() ([]interact.Section, bool) {
	return interact.Help(f, theNameForm.Target(nameSubject{})), true
}
