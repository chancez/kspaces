package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
	"github.com/chancez/kspaces/internal/tui/look"
)

// editSpaceForm changes a space of host's, empty for this machine: its name, which takes its sessions and
// layouts along, see spaces.RenameSpace, and its directory, which its host checks, a repository's space
// for one in a repository. It is meant for a kitty popup, like the new worktree form.
type editSpaceForm struct {
	th   *look.Theme
	cfg  config.Config
	host string
	// old and oldDir are the space as it is, and taken the names of the host's other spaces.
	old, oldDir string
	taken       []string
	name        lineField
	dir         lineField
	completion  dirCompletion
	focus       int
	busy        bool
	err         error
	width       int
	zones       map[string][]look.Zone
	buttons     controls[*editSpaceForm]
	// apply changes the space to name, starting in dir, its host's but in tests.
	apply func(name, dir string) error
}

type spaceEditedMsg struct{ err error }

// newEditSpaceForm is the form for host's space old, starting in dir, among taken.
func newEditSpaceForm(cfg config.Config, host, old, dir string, taken []string) *editSpaceForm {
	th := look.New(true)
	f := &editSpaceForm{th: th, cfg: cfg, host: host, old: old, oldDir: dir,
		taken: slices.DeleteFunc(slices.Clone(taken), func(n string) bool { return n == old }),
		name:  newLineField(th, "the space's name"), dir: newLineField(th, "the home directory")}
	f.name.fill(old)
	f.dir.fill(dir)
	moveFocus(f.fields(), &f.focus, 0)
	return f
}

func (f *editSpaceForm) Init() tea.Cmd { return textinput.Blink }

func (f *editSpaceForm) fields() []field { return []field{&f.name, &f.dir} }

func (f *editSpaceForm) nextField() tea.Cmd { return f.moveTo(1) }
func (f *editSpaceForm) prevField() tea.Cmd { return f.moveTo(-1) }

// moveTo moves the focus by delta, asking for the directory field's directories when it lands there.
func (f *editSpaceForm) moveTo(delta int) tea.Cmd {
	cmd := moveFocus(f.fields(), &f.focus, delta)
	if f.focus == 1 {
		return tea.Batch(cmd, f.completion.ask(f.dir.Value()))
	}
	return cmd
}

func (f *editSpaceForm) typed() (name, dir string) {
	return strings.TrimSpace(f.name.Value()), strings.TrimSpace(f.dir.Value())
}

// problem is why the space cannot be changed as typed: a name that is none or another space's, or on
// this machine a directory that is none. Another host's are that host's to check.
func (f *editSpaceForm) problem() error {
	name, dir := f.typed()
	cfg := f.cfg
	if f.host != "" {
		cfg = config.Config{}
	}
	if name != f.old {
		if err := spaces.CheckAdHocName(cfg, name); err != nil {
			return err
		}
		if slices.Contains(f.taken, name) {
			return fmt.Errorf("there is a space %s", name)
		}
	}
	if f.host == "" && dir != f.oldDir {
		if _, err := spaces.AdHocDir(dir); err != nil {
			return err
		}
	}
	return nil
}

// ready says whether there is a change to make.
func (f *editSpaceForm) ready() bool {
	name, dir := f.typed()
	return (name != f.old || dir != f.oldDir) && f.problem() == nil
}

func (f *editSpaceForm) save() tea.Cmd {
	f.busy, f.err = true, nil
	apply := f.apply
	name, dir := f.typed()
	return func() tea.Msg { return spaceEditedMsg{apply(name, dir)} }
}

func (f *editSpaceForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
		for _, in := range []*lineField{&f.name, &f.dir} {
			in.SetWidth(max(f.width-4-labelWidth-1, 1))
		}
		return f, nil
	case dirsMsg:
		f.completion.heard(msg, &f.dir)
		return f, nil
	case spaceEditedMsg:
		f.busy, f.err = false, msg.err
		if msg.err == nil {
			return f, tea.Quit
		}
		return f, nil
	case tea.KeyPressMsg:
		if msg.String() == "tab" && f.focus == 1 {
			if cmd, ok := f.completion.fill(&f.dir); ok {
				return f, cmd
			}
		}
		on := f.fields()[f.focus]
		msg = formKey(f.th, on, msg)
		if keptBy(on, msg) {
			break
		}
		if cmd, ok := runOn(f, msg, theEditSpaceForm.Target(editSpaceSubject{})); ok {
			return f, cmd
		}
	case tea.MouseClickMsg:
		if cmd, ok := f.buttons.click(f, f.zones, msg); ok {
			return f, cmd
		}
		if i, ok := clickedField(f.fields(), f.zones, msg); ok {
			f.focus = i
			return f, moveFocus(f.fields(), &f.focus, 0)
		}
	}
	if f.busy {
		return f, nil
	}
	cmd := f.fields()[f.focus].update(msg)
	if f.focus == 1 {
		return f, tea.Batch(cmd, f.completion.ask(f.dir.Value()))
	}
	return f, cmd
}

func (f *editSpaceForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.Cursor = fieldCursor(f.fields()[f.focus], zones)
	return v
}

func (f *editSpaceForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	lines := []string{line(th.Cut(width, look.Heading("Edit space "+f.old+" on "+hostName(f.host)))...), ""}
	lines = append(lines, fieldLines(th, "name", &f.name, width)...)
	lines = append(lines, fieldLines(th, "directory", &f.dir, width)...)
	if f.focus == 1 {
		lines = append(lines, f.completion.lines(th, width, &f.dir)...)
	}
	lines = append(lines, "")
	name, dir := f.typed()
	var says []string
	if name != f.old {
		says = append(says, "Renames "+f.old+" to "+name+", with its sessions and their layouts; refused while it has windows open here")
	}
	if dir != f.oldDir {
		if repo, ok := spaces.RepoOf(dir); ok && f.host == "" && dir != "" {
			says = append(says, "Makes it the space of the repository "+config.Tilde(repo))
		} else {
			says = append(says, "Starts its new windows in "+cmp.Or(dir, "the home directory"))
		}
	}
	switch {
	case f.problem() != nil:
		lines = append(append(lines, wrappedLines(th, width, look.Error(f.problem().Error()))...), "")
	case len(says) == 0:
		lines = append(append(lines, wrappedLines(th, width, look.Muted("Change its name or the directory it starts in"))...), "")
	default:
		for _, s := range says {
			lines = append(lines, wrappedLines(th, width, look.Muted(s))...)
		}
		lines = append(lines, "")
	}
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy("Saving on "+hostName(f.host)+"...")), "")
	case f.err != nil:
		lines = append(append(lines, wrappedLines(th, width, look.Error(f.err.Error()))...), "")
	}
	f.buttons = controls[*editSpaceForm]{}
	buttons := f.buttons.draw(f, theEditSpaceForm.Target(editSpaceSubject{}),
		control{action: actEditSpaceSave, label: "Save", off: !f.ready()},
		control{action: actEditSpaceCancel, label: "Cancel"})
	buttons = append(buttons, look.Text("  "), look.Key("tab"), look.KeyDesc(" next field"))
	return boxed(append(lines, line(buttons...)))
}

// RunEditSpace runs the form that changes host's space name, "" for this machine's, meant for a
// kitty popup: the directory first, then the name, as the host knows the space by its name.
func RunEditSpace(ctx context.Context, cfg config.Config, host, name string) error {
	h, hangUp := spaces.ThisHost(), func() {}
	if host != "" {
		var err error
		if h, hangUp, err = spaces.HostOf(cfg, host); err != nil {
			return err
		}
	}
	defer hangUp()
	hd, err := h.Load(false)
	if err != nil {
		return err
	}
	var taken []string
	dir, found := "", false
	for _, a := range hd.AdHoc {
		taken = append(taken, a.Name)
		if a.Name == name {
			dir, found = config.Tilde(cmp.Or(a.Root, a.Dir)), true
		}
	}
	if !found {
		return fmt.Errorf("%s has no space %s", hostName(host), name)
	}
	f := newEditSpaceForm(cfg, host, name, dir, taken)
	f.completion.complete = h.CompleteDir
	f.apply = func(to, newDir string) error { return spaces.EditSpace(cfg, host, name, to, dir, newDir) }
	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the edit space form: %w", err)
	}
	return nil
}

// editSpaceSubject is the edit space form.
type editSpaceSubject struct{}

// The edit space form's actions.
var (
	actEditSpaceSave = &interact.Action[*editSpaceForm, editSpaceSubject]{
		Title:   "save",
		Applies: func(f *editSpaceForm, _ editSpaceSubject) bool { return !f.busy && f.ready() },
		Run:     cmd[*editSpaceForm, editSpaceSubject]((*editSpaceForm).save),
	}
	actEditSpaceCancel    = quit[*editSpaceForm, editSpaceSubject]()
	actEditSpaceNextField = &interact.Action[*editSpaceForm, editSpaceSubject]{
		Title: "next field",
		Run:   cmd[*editSpaceForm, editSpaceSubject]((*editSpaceForm).nextField),
	}
	actEditSpacePrevField = &interact.Action[*editSpaceForm, editSpaceSubject]{
		Title: "previous field",
		Run:   cmd[*editSpaceForm, editSpaceSubject]((*editSpaceForm).prevField),
	}
)

var theEditSpaceForm *interact.Place[*editSpaceForm, editSpaceSubject]

func init() {
	kind := interact.NewKind(func(editSpaceSubject) string { return "Edit space" },
		actEditSpaceNextField, actEditSpacePrevField, actEditSpaceSave, actEditSpaceCancel)
	kind.Bind(actEditSpaceNextField, "tab", "next field", "tab", "down")
	kind.Bind(actEditSpacePrevField, "shift+tab", "previous field", "shift+tab", "up")
	kind.Bind(actEditSpaceSave, "enter", "save", "enter")
	kind.Bind(actEditSpaceCancel, "esc", "cancel", "esc", "ctrl+c")
	theEditSpaceForm = interact.List(kind)
}

func (f *editSpaceForm) theme() *look.Theme { return f.th }
func (f *editSpaceForm) working() bool      { return f.busy }
func (f *editSpaceForm) failed() bool       { return f.err != nil }

func (f *editSpaceForm) keys() ([]interact.Section, bool) {
	return interact.Help(f, theEditSpaceForm.Target(editSpaceSubject{})), true
}
