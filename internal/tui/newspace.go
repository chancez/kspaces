package tui

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
	"github.com/chancez/kspaces/internal/tui/look"
)

// newSpaceForm makes a space on host, empty for this machine, see spaces.AdHocSpace: from a directory in a
// repository, that repository's space, and from any other, or none, an ad hoc space starting there, the
// host's home directory for none, named as typed or after the directory. It then opens the space. It is
// meant for a kitty popup, like the new worktree form.
type newSpaceForm struct {
	th   *look.Theme
	cfg  config.Config
	host string
	name lineField
	dir  lineField
	// focus is the index in fields of the field that has focus.
	focus   int
	busy    bool
	err     error
	width   int
	zones   map[string][]look.Zone
	buttons controls[*newSpaceForm]
	// group is the group it goes in, empty for none, and groups the host's, which the field lists: a name
	// of none of them makes a new group.
	group  lineField
	groups []string
	// made is the space made, its host's but not yet opened, so trying again only opens it.
	made *spaces.AdHocSpace
	// complete are the host's directories a path typed can be completed to, see spaces.CompleteDir, nil
	// for none; dirs are those of what the directory field has, asked for asked.
	complete func(prefix string) ([]string, error)
	dirs     []string
	asked    string
	// newSpace makes it on the host, and is what it made, and open opens what it made for the directory
	// typed, the host's and kitty's but in tests.
	newSpace func(a spaces.AdHocSpace) (spaces.AdHocSpace, error)
	open     func(made spaces.AdHocSpace, dir string) error
}

// dirsMsg are the directories the path typed, prefix, can be completed to.
type dirsMsg struct {
	prefix string
	dirs   []string
}

// completeDirs asks the host for the directories what the directory field has can be completed to, when
// it has not been asked about it yet: in the background, as another host's server is over ssh.
func (f *newSpaceForm) completeDirs() tea.Cmd {
	prefix := f.dir.Value()
	if f.complete == nil || prefix == f.asked {
		return nil
	}
	f.asked = prefix
	complete := f.complete
	return func() tea.Msg {
		dirs, _ := complete(prefix)
		return dirsMsg{prefix: prefix, dirs: dirs}
	}
}

// completeDir completes the directory field as far as its directories agree, and is false when that adds
// nothing, as tab then goes to the next field.
func (f *newSpaceForm) completeDir() (tea.Cmd, bool) {
	value := f.dir.Value()
	if f.focus != 1 || len(f.dirs) == 0 || f.asked != value {
		return nil, false
	}
	done := spaces.CompletedDir(value, f.dirs)
	if done == value {
		return nil, false
	}
	f.dir.fill(done)
	return f.completeDirs(), true
}

// spaceMadeMsg is what making the space and opening it came to: made when the host made it.
type spaceMadeMsg struct {
	made *spaces.AdHocSpace
	err  error
}

// newNewSpaceForm is the form for an ad hoc space on host, its directory filled in with dir.
func newNewSpaceForm(cfg config.Config, host, dir string) *newSpaceForm {
	th := look.New(true)
	f := &newSpaceForm{th: th, cfg: cfg, host: host,
		name: newLineField(th, "the space's name"), dir: newLineField(th, "the home directory"), group: newLineField(th, "no group")}
	f.dir.fill(dir)
	moveFocus(f.fields(), &f.focus, 0)
	return f
}

func (f *newSpaceForm) Init() tea.Cmd { return textinput.Blink }

func (f *newSpaceForm) fields() []field { return []field{&f.name, &f.dir, &f.group} }

// chosenGroup is the group typed, empty for none.
func (f *newSpaceForm) chosenGroup() string { return strings.TrimSpace(f.group.Value()) }

// setGroup fills the group in, and is f.
func (f *newSpaceForm) setGroup(group string, groups []string) *newSpaceForm {
	f.group.fill(group)
	f.groups = groups
	return f
}

func (f *newSpaceForm) nextField() tea.Cmd { return f.moveTo(1) }
func (f *newSpaceForm) prevField() tea.Cmd { return f.moveTo(-1) }

// moveTo moves the focus by delta, asking for the directory field's directories when it lands there.
func (f *newSpaceForm) moveTo(delta int) tea.Cmd {
	cmd := moveFocus(f.fields(), &f.focus, delta)
	if f.focus == 1 {
		return tea.Batch(cmd, f.completeDirs())
	}
	return cmd
}

// problem is why the space cannot be made as typed, nil when it can: a name that is none, or, on this
// machine, a configured space's, or a directory that is none. Another host's spaces and directories are
// the host's to check, as this machine's config is not its.
func (f *newSpaceForm) problem() error {
	if g := f.chosenGroup(); g != "" {
		if err := spaces.CheckGroupName(g); err != nil {
			return err
		}
	}
	name, dir := strings.TrimSpace(f.name.Value()), strings.TrimSpace(f.dir.Value())
	if name == "" && dir == "" {
		return nil
	}
	if f.host == "" {
		if _, err := spaces.AdHocDir(dir); err != nil {
			return err
		}
		if _, repo := f.repo(); repo {
			// The repository's space, named after it.
			return nil
		}
		if name == "" {
			name = filepath.Base(f.adHocDir())
		}
	}
	if name != "" {
		return spaces.CheckAdHocName(f.configOf(), name)
	}
	return nil
}

// repo is the repository the directory typed is in, on this machine, ok false for none or another host's,
// which that host finds.
func (f *newSpaceForm) repo() (string, bool) {
	dir := strings.TrimSpace(f.dir.Value())
	if f.host != "" || dir == "" {
		return "", false
	}
	return spaces.RepoOf(dir)
}

// adHocDir is the directory typed as this machine's, absolute.
func (f *newSpaceForm) adHocDir() string {
	dir, _ := spaces.AdHocDir(f.dir.Value())
	return dir
}

// configOf is the config the space's name is checked against: this machine's for its own, none for
// another host's.
func (f *newSpaceForm) configOf() config.Config {
	if f.host != "" {
		return config.Config{}
	}
	return f.cfg
}

// ready says whether there is a space to make.
func (f *newSpaceForm) ready() bool {
	return (strings.TrimSpace(f.name.Value()) != "" || strings.TrimSpace(f.dir.Value()) != "") && f.problem() == nil
}

// create has the host make the space, then opens it.
func (f *newSpaceForm) create() tea.Cmd {
	f.busy, f.err = true, nil
	newSpace, open, host, group := f.newSpace, f.open, f.host, f.chosenGroup()
	name, dir := strings.TrimSpace(f.name.Value()), strings.TrimSpace(f.dir.Value())
	if host == "" {
		dir, _ = spaces.AdHocDir(dir)
	}
	made := f.made
	return func() tea.Msg {
		if made == nil {
			a, err := newSpace(spaces.AdHocSpace{Name: name, Dir: dir, Group: group})
			if err != nil {
				return spaceMadeMsg{err: err}
			}
			made = &a
		}
		return spaceMadeMsg{made: made, err: open(*made, dir)}
	}
}

func (f *newSpaceForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
		for _, in := range []*lineField{&f.name, &f.dir, &f.group} {
			in.SetWidth(max(f.width-4-labelWidth-1, 1))
		}
		return f, nil
	case dirsMsg:
		if msg.prefix == f.dir.Value() {
			f.dirs = msg.dirs
		}
		return f, nil
	case spaceMadeMsg:
		f.busy, f.err, f.made = false, msg.err, msg.made
		if msg.err == nil {
			return f, tea.Quit
		}
		return f, nil
	case tea.KeyPressMsg:
		if msg.String() == "tab" {
			if cmd, ok := f.completeDir(); ok {
				return f, cmd
			}
		}
		on := f.fields()[f.focus]
		msg = formKey(f.th, on, msg)
		if keptBy(on, msg) {
			break
		}
		if cmd, ok := runOn(f, msg, theNewSpaceForm.Target(newSpaceSubject{})); ok {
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
		return f, tea.Batch(cmd, f.completeDirs())
	}
	return f, cmd
}

func (f *newSpaceForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.Cursor = fieldCursor(f.fields()[f.focus], zones)
	return v
}

func (f *newSpaceForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	host := hostName(f.host)
	lines := []string{line(th.Cut(width, look.Heading("New space on "+host))...), ""}
	lines = append(lines, fieldLines(th, "name", &f.name, width)...)
	lines = append(lines, fieldLines(th, "directory", &f.dir, width)...)
	if f.focus == 1 && len(f.dirs) > 0 && f.asked == f.dir.Value() {
		var names []string
		for _, d := range f.dirs {
			names = append(names, filepath.Base(d)+"/")
		}
		lines = append(lines, strings.Repeat(" ", labelWidth)+line(th.Cut(max(width-labelWidth, 1), look.Muted(strings.Join(names, "  ")))...))
	}
	lines = append(lines, fieldLines(th, "group", &f.group, width)...)
	if len(f.groups) > 0 {
		for _, row := range wrappedLines(th, max(width-labelWidth, 1), look.Muted("groups: "+strings.Join(f.groups, ", "))) {
			lines = append(lines, strings.Repeat(" ", labelWidth)+row)
		}
	}
	lines = append(lines, "")
	name, typed := strings.TrimSpace(f.name.Value()), strings.TrimSpace(f.dir.Value())
	in := ""
	switch g := f.chosenGroup(); {
	case g == "":
	case slices.Contains(f.groups, g):
		in = ", in " + g
	default:
		in = ", in a new group " + g
	}
	repo, isRepo := f.repo()
	switch {
	case name == "" && typed == "":
		lines = append(append(lines, wrappedLines(th, width, look.Muted("Name the space, or a directory: one in a repository adds the repository"))...), "")
	case f.problem() != nil:
		lines = append(lines, line(th.Cut(width, look.Error(f.problem().Error()))...), "")
	case isRepo:
		says := "Adds the repository " + config.Tilde(repo) + " as the space " + filepath.Base(repo) + in + ", and opens it"
		lines = append(append(lines, wrappedLines(th, width, look.Muted(says))...), "")
	case f.host != "" && name == "":
		says := "Adds the repository " + typed + " is in on " + host + in + ", else makes a space starting there, and opens it"
		lines = append(append(lines, wrappedLines(th, width, look.Muted(says))...), "")
	default:
		if name == "" {
			name = filepath.Base(f.adHocDir())
		}
		lines = append(append(lines, wrappedLines(th, width, look.Muted("Makes "+name+" on "+host+in+", starting in "+cmp.Or(typed, "the home directory")+", and opens it"))...), "")
	}
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy("Making on "+host+"...")), "")
	case f.err != nil:
		for _, row := range look.Error(f.err.Error()).Wrapped(width) {
			lines = append(lines, line(row))
		}
		lines = append(lines, "")
	}
	f.buttons = controls[*newSpaceForm]{}
	buttons := f.buttons.draw(f, theNewSpaceForm.Target(newSpaceSubject{}),
		control{action: actNewSpaceMake, label: "Make", off: !f.ready()},
		control{action: actNewSpaceCancel, label: "Cancel"})
	buttons = append(buttons, look.Text("  "), look.Key("tab"), look.KeyDesc(" next field"))
	return boxed(append(lines, line(buttons...)))
}

// RunNewSpace runs the form that makes an ad hoc space on host, empty for this machine, in group, with
// dir filled in, meant for a kitty popup.
func RunNewSpace(ctx context.Context, cfg config.Config, host, dir, group string) error {
	h, hangUp := spaces.ThisHost(), func() {}
	if host != "" {
		var err error
		if h, hangUp, err = spaces.HostOf(cfg, host); err != nil {
			return err
		}
	}
	defer hangUp()
	f := newNewSpaceForm(cfg, host, dir)
	f.setGroup(group, groupsOn(cfg, host))
	f.newSpace, f.complete = h.NewSpace, h.CompleteDir
	f.open = func(made spaces.AdHocSpace, dir string) error {
		wt, err := spaces.MadeWorktree(cfg, host, made, dir)
		if err != nil {
			return err
		}
		return spaces.OpenFromOverlay(cfg, wt, spaces.OpenOptions{})
	}

	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the new space form: %w", err)
	}
	return nil
}

// newSpaceSubject is the new space form.
type newSpaceSubject struct{}

// The new space form's actions.
var (
	actNewSpaceMake = &interact.Action[*newSpaceForm, newSpaceSubject]{
		Title:   "make",
		Applies: func(f *newSpaceForm, _ newSpaceSubject) bool { return !f.busy && f.ready() },
		Run:     cmd[*newSpaceForm, newSpaceSubject]((*newSpaceForm).create),
	}
	actNewSpaceCancel    = quit[*newSpaceForm, newSpaceSubject]()
	actNewSpaceNextField = &interact.Action[*newSpaceForm, newSpaceSubject]{
		Title: "next field",
		Run:   cmd[*newSpaceForm, newSpaceSubject]((*newSpaceForm).nextField),
	}
	actNewSpacePrevField = &interact.Action[*newSpaceForm, newSpaceSubject]{
		Title: "previous field",
		Run:   cmd[*newSpaceForm, newSpaceSubject]((*newSpaceForm).prevField),
	}
)

var theNewSpaceForm *interact.Place[*newSpaceForm, newSpaceSubject]

func init() {
	kind := interact.NewKind(func(newSpaceSubject) string { return "New space" },
		actNewSpaceNextField, actNewSpacePrevField, actNewSpaceMake, actNewSpaceCancel)
	kind.Bind(actNewSpaceNextField, "tab", "next field", "tab", "down")
	kind.Bind(actNewSpacePrevField, "shift+tab", "previous field", "shift+tab", "up")
	kind.Bind(actNewSpaceMake, "enter", "make", "enter")
	kind.Bind(actNewSpaceCancel, "esc", "cancel", "esc", "ctrl+c")
	theNewSpaceForm = interact.List(kind)
}

func (f *newSpaceForm) theme() *look.Theme { return f.th }
func (f *newSpaceForm) working() bool      { return f.busy }
func (f *newSpaceForm) failed() bool       { return f.err != nil }

func (f *newSpaceForm) keys() ([]interact.Section, bool) {
	return interact.Help(f, theNewSpaceForm.Target(newSpaceSubject{})), true
}
