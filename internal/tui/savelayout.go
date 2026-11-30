package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/look"
)

// saveLayoutForm saves a session's tabs, as kitty has them, as a layout in the config: a name, this tab or
// every tab, where to save it, the space's own file or the global config, and for each pane what the
// layout runs there, prefilled from what runs there now. It is meant for a kitty popup, like the run
// form.
type saveLayoutForm struct {
	th *look.Theme
	// cfg is the config as the space sees it, whose commands the panes choose from; global is the
	// global config.
	cfg    config.Config
	global config.Config
	space  spaces.Space
	wt     spaces.Worktree
	tabs   []spaces.CapturedTab
	// this is the index in tabs of this tab, the one saved alone.
	this   int
	name   lineField
	scope  choiceFields[string]
	target choiceFields[string]
	// own is the space's file as it was when the form opened: whether it is there, and the layouts it has.
	own struct {
		exists  bool
		layouts []string
	}
	// exclude adds a space file the save creates to the repository's info/exclude.
	exclude bool
	// panes choose what each pane of each tab runs, by tab and pane.
	panes [][]choiceFields[paneChoice]
	// focus is the index in fields of the field that has focus.
	focus int
	// confirm asks to replace the layout of the name, which exists.
	confirm bool
	busy    bool
	err     error
	width   int
	height  int
	// zones and buttons are where the last frame drew its buttons, and what each runs, for a click.
	zones   map[string][]look.Zone
	buttons controls[*saveLayoutForm]
	kept    drafts
	// path is where the space's own file is, on the copy's host for another host's copy, whose host
	// saves to it; saveSpace saves the layout there, as SaveSpaceLayout says.
	path      string
	saveSpace func(l config.Layout, replace, exclude bool) error
}

// paneChoice is what a saved pane can run: a configured command by name, its command line as run, or the
// shell.
type paneChoice struct {
	command string
	run     bool
}

const (
	runChoice   = "run"
	shellChoice = "shell"
	// The scopes.
	thisTab   = "this tab"
	everyTab  = "every tab"
	scopeZone = "save"
	// Where a layout is saved, besides the space's own file, and the zones of that choice and the box
	// that keeps a new file out of git.
	globalTarget = "the global config"
	targetZone   = "save to"
	excludeZone  = "exclude"
)

func (c paneChoice) name() string {
	switch {
	case c.command != "":
		return c.command
	case c.run:
		return runChoice
	}
	return shellChoice
}

type layoutSavedMsg struct{ err error }

// newSaveLayoutForm is the form for saving tabs, wt's session's, a worktree of space, as the layout called
// name, this tab alone when only says so, with global the global config. For another host's copy the
// layout goes to the space's own file there alone, which the caller reads and saves to, see
// SaveCopyLayoutForm.
func newSaveLayoutForm(global config.Config, space spaces.Space, wt spaces.Worktree, tabs []spaces.CapturedTab, this int, name string, only bool) *saveLayoutForm {
	th, cfg := look.New(true), space.ConfigOf(global)
	f := &saveLayoutForm{th: th, cfg: cfg, global: global, space: space, wt: wt, tabs: tabs, this: this, name: newLineField(th, "required"), exclude: true,
		path: space.ConfigPath()}
	f.saveSpace = func(l config.Layout, replace, exclude bool) error {
		return spaces.SaveSpaceLayout(global, space, l, replace, exclude)
	}
	f.name.fill(name)
	scope := everyTab
	if only {
		scope = thisTab
	}
	plain := func(s string) string { return s }
	none := func(string) []config.Input { return nil }
	f.scope = newChoiceFields(th, scopeZone, []string{thisTab, everyTab}, plain, none, nil, false, nil, scope, nil, nil)
	// The space's file first, so a layout of one repository stays out of the global config. This
	// machine's global config is no other host's.
	targets := []string{space.Name + "'s " + config.SpaceFileName, globalTarget}
	if wt.Host != "" {
		targets = []string{space.Name + "'s " + config.SpaceFileName + " on " + wt.Host}
	} else if data, err := os.ReadFile(space.ConfigPath()); err == nil {
		f.setOwn(data)
	}
	f.target = newChoiceFields(th, targetZone, targets, plain, none, nil, false, nil, "", nil, nil)
	choices := make([]paneChoice, 0, len(cfg.Commands)+2)
	for _, c := range cfg.Commands {
		choices = append(choices, paneChoice{command: c.Name})
	}
	choices = append(choices, paneChoice{run: true}, paneChoice{})
	runInput := []config.Input{{Name: runChoice, Label: runChoice}}
	for t, tab := range tabs {
		var row []choiceFields[paneChoice]
		for p, prog := range tab.Programs {
			c := newChoiceFields(th, "runs", choices, paneChoice.name, func(c paneChoice) []config.Input {
				if c.run {
					return runInput
				}
				return nil
			}, nil, false, nil, prefill(cfg, prog), nil, nil)
			c.zone = fmt.Sprintf("pane:%d:%d", t, p)
			// The run box has the command line whatever is chosen, for switching to it. It is one line, as
			// the line is split into words.
			c.inputs[len(choices)-2][0].fill(strings.NewReplacer("{", "{{", "}", "}}").Replace(prog))
			row = append(row, c)
		}
		f.panes = append(f.panes, row)
	}
	moveFocus(f.boxes(), &f.focus, 0)
	return f
}

// setOwn has the space's file be there, with data, the layouts it has by name.
func (f *saveLayoutForm) setOwn(data []byte) {
	f.own.exists, f.own.layouts = true, nil
	if file, err := config.ParseSpaceFile(string(data)); err == nil {
		for _, l := range file.Layouts {
			f.own.layouts = append(f.own.layouts, l.Name)
		}
	}
}

// prefill is the choice for a pane running prog: the shell at a prompt; the first configured command
// whose program is prog's, by name, as claude --resume X is the claude command; else prog as run.
func prefill(cfg config.Config, prog string) string {
	if prog == "" {
		return shellChoice
	}
	words, err := spaces.SplitWords(prog)
	if err == nil && len(words) > 0 {
		for _, c := range cfg.Commands {
			if filepath.Base(c.Run[0]) == filepath.Base(words[0]) {
				return c.Name
			}
		}
	}
	return runChoice
}

func (f *saveLayoutForm) Init() tea.Cmd { return textinput.Blink }

// saved are the indexes of the tabs to save.
func (f *saveLayoutForm) saved() []int {
	if s, _ := f.scope.chosen(); s == thisTab {
		return []int{f.this}
	}
	out := make([]int, len(f.tabs))
	for i := range f.tabs {
		out[i] = i
	}
	return out
}

// saveField is a field of the form: a text box, a choice, or a box to tick.
type saveField struct {
	in     field
	choice interface {
		cycle(int)
		zoneName() string
		openList()
		listOpen() bool
		updateList(tea.Msg, map[string][]look.Zone) (tea.Cmd, bool)
	}
	tick *bool
}

// toSpace says whether the layout goes to the space's own file.
func (f *saveLayoutForm) toSpace() bool {
	t, _ := f.target.chosen()
	return t != globalTarget
}

// untrusted says whether the layout would go to a space file that is there but not trusted, which saving
// to is refused.
func (f *saveLayoutForm) untrusted() bool { return f.toSpace() && f.space.Untrusted }

// creates says whether saving makes the space's file, which can be kept out of git.
func (f *saveLayoutForm) creates() bool { return f.toSpace() && !f.own.exists }

// fields are the form's fields in order: the name, the scope, where to save, the box that keeps a new
// space file out of git, and each saved pane's choice, with its run box when it runs that.
func (f *saveLayoutForm) fields() []saveField {
	out := []saveField{{in: &f.name}, {choice: &f.scope}, {choice: &f.target}}
	if f.creates() {
		out = append(out, saveField{tick: &f.exclude})
	}
	for _, t := range f.saved() {
		for p := range f.panes[t] {
			c := &f.panes[t][p]
			out = append(out, saveField{choice: c})
			for _, in := range c.fields() {
				out = append(out, saveField{in: in})
			}
		}
	}
	return out
}

// boxes are the fields as moveFocus takes them, nil for a choice.
func (f *saveLayoutForm) boxes() []field {
	fields := f.fields()
	out := make([]field, len(fields))
	for i, fl := range fields {
		out[i] = fl.in
	}
	return out
}

func (f *saveLayoutForm) focused() saveField {
	fields := f.fields()
	return fields[min(f.focus, len(fields)-1)]
}

func (f *saveLayoutForm) nextField() tea.Cmd { return moveFocus(f.boxes(), &f.focus, 1) }
func (f *saveLayoutForm) prevField() tea.Cmd { return moveFocus(f.boxes(), &f.focus, -1) }

// onChoice says whether a choice has focus, onTick a box to tick.
func (f *saveLayoutForm) onChoice() bool { return f.focused().choice != nil }
func (f *saveLayoutForm) onTick() bool   { return f.focused().tick != nil }

// tick ticks the focused box, or clears it.
func (f *saveLayoutForm) tick() { *f.focused().tick = !*f.focused().tick }

// cycleChoice chooses the next, or the one before, of the focused choice, which keeps focus.
func (f *saveLayoutForm) cycleChoice(delta int) tea.Cmd {
	f.focused().choice.cycle(delta)
	return moveFocus(f.boxes(), &f.focus, 0)
}

// layout is the layout the form saves, or what is wrong with it.
func (f *saveLayoutForm) layout() (config.Layout, error) {
	l := config.Layout{Name: strings.TrimSpace(f.name.Value())}
	if l.Name == "" {
		return config.Layout{}, fmt.Errorf("the layout needs a name")
	}
	for n, t := range f.saved() {
		tab := f.tabs[t].Tab
		tab.Panes = slices.Clone(tab.Panes)
		for p := range tab.Panes {
			c := &f.panes[t][p]
			ch, _ := c.chosen()
			switch {
			case ch.command != "":
				tab.Panes[p].Command = ch.command
			case ch.run:
				line := c.values()[runChoice]
				words, err := spaces.SplitWords(line)
				if err == nil && len(words) == 0 {
					err = fmt.Errorf("run is empty")
				}
				if err != nil {
					return config.Layout{}, fmt.Errorf("tab %d, pane %d: %w", n+1, p+1, err)
				}
				tab.Panes[p].Run = words
			}
		}
		l.Tabs = append(l.Tabs, tab)
	}
	return l, nil
}

// save saves the layout and leaves, or says why it cannot; a name where it goes has already asks to
// replace it first, unless replace says to.
func (f *saveLayoutForm) save(replace bool) tea.Cmd {
	l, err := f.layout()
	if err == nil && f.untrusted() {
		path := config.Tilde(f.path)
		if f.wt.Host != "" {
			path = f.wt.Host + ":" + f.path
		}
		err = fmt.Errorf("%s is not trusted: trust it before saving to it", path)
	}
	f.err = err
	if err != nil {
		return nil
	}
	exists := slices.Contains(f.own.layouts, l.Name)
	if !f.toSpace() {
		_, exists = f.global.Layout(l.Name)
	}
	if exists && !replace {
		f.confirm = true
		return nil
	}
	f.busy, f.confirm = true, false
	if !f.toSpace() {
		return func() tea.Msg { return layoutSavedMsg{config.SaveLayout(l, replace)} }
	}
	saveSpace, exclude := f.saveSpace, f.creates() && f.exclude
	return func() tea.Msg { return layoutSavedMsg{saveSpace(l, replace, exclude)} }
}

func (f *saveLayoutForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// While a list is open, keys and the mouse are its. Only the focused choice opens one.
	if on := f.focused().choice; on != nil && on.listOpen() && isInput(msg) {
		cmd, picked := on.updateList(msg, f.zones)
		if picked {
			return f, tea.Batch(cmd, f.cycleChoice(0))
		}
		return f, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width, f.height = msg.Width, msg.Height
		w := max(f.width-4-labelWidth-1, 1)
		f.name.SetWidth(w)
		for t := range f.panes {
			for p := range f.panes[t] {
				f.panes[t][p].setWidth(w)
			}
		}
		return f, nil
	case layoutSavedMsg:
		f.busy, f.err = false, msg.err
		if msg.err == nil {
			f.kept.done = true
			return f, tea.Quit
		}
		return f, nil
	case tea.KeyPressMsg:
		msg = formKey(f.th, f.focused().in, msg)
		if in := f.focused().in; in != nil && !f.confirm && keptBy(in, msg) {
			break
		}
		cmd, ok := runOn(f, msg, theSaveForm.Target(saveSubject{}))
		if ok || f.confirm {
			return f, cmd
		}
	case tea.MouseClickMsg:
		if cmd, ok := f.buttons.click(f, f.zones, msg); ok || f.confirm {
			return f, cmd
		}
		for i, fl := range f.fields() {
			if fl.choice != nil && clickedChoice(f.zones, fl.choice.zoneName(), msg) {
				f.focus = i
				fl.choice.openList()
				return f, f.cycleChoice(0)
			}
			if fl.tick != nil && clickedChoice(f.zones, excludeZone, msg) {
				f.focus = i
				f.tick()
				return f, moveFocus(f.boxes(), &f.focus, 0)
			}
		}
		if i, ok := clickedField(f.boxes(), f.zones, msg); ok {
			f.focus = i
			return f, moveFocus(f.boxes(), &f.focus, 0)
		}
	}
	in := f.focused().in
	if in == nil {
		return f, nil
	}
	return f, in.update(msg)
}

func (f *saveLayoutForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.Cursor = fieldCursor(f.focused().in, zones)
	return v
}

func (f *saveLayoutForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	muted := func(s string) string { return line(th.Cut(width, look.Muted(s))...) }
	on := f.focused().choice
	lines := append([]string{line(look.Heading("Save " + f.wt.Session + " as a layout")), ""}, fieldLines(th, "name", &f.name, width)...)
	// list draws the open list, if any, over the lines once they are all there.
	list := func(lines []string) []string { return lines }
	if f.scope.listOpen() {
		at := len(lines)
		list = func(lines []string) []string { return f.scope.drawList(lines, at, width, f.height) }
	}
	lines = append(lines, f.scope.lines(on == &f.scope, width)...)
	if f.target.listOpen() {
		at := len(lines)
		list = func(lines []string) []string { return f.target.drawList(lines, at, width, f.height) }
	}
	lines = append(lines, f.target.lines(on == &f.target, width)...)
	indent := look.Default(strings.Repeat(" ", labelWidth))
	if f.untrusted() {
		for _, row := range look.Error("not trusted: trust it before saving to it").Wrapped(width - labelWidth) {
			lines = append(lines, line(indent, row))
		}
	}
	if f.creates() {
		spans := append(append([]look.Span{indent}, look.BoxOf(f.exclude, false)...), look.Text("keep out of git (adds it to .git/info/exclude)"))
		lines = append(lines, th.DrawZone(excludeZone, look.Plain, width, th.Cut(width, spans...)...))
	}
	saved := f.saved()
	for n, t := range saved {
		for p, prog := range f.tabs[t].Programs {
			if prog == "" {
				prog = "a shell"
			}
			c := &f.panes[t][p]
			lines = append(lines, line(th.Cut(width, look.Text(fmt.Sprintf("tab %d, pane %d: %s", n+1, p+1, prog)))...))
			if c.listOpen() {
				at := len(lines)
				list = func(lines []string) []string { return c.drawList(lines, at, width, f.height) }
			}
			lines = append(lines, c.lines(on == c, width)...)
		}
	}
	target, _ := f.target.chosen()
	adds := fmt.Sprintf("Adds %s to %s", plural(len(saved), "tab"), target)
	if f.creates() {
		adds += ", which it makes"
	}
	lines = append(lines, "", muted(adds), "")
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy("Saving...")), "")
	case f.err != nil:
		for _, row := range look.Error(f.err.Error()).Wrapped(width) {
			lines = append(lines, line(row))
		}
		lines = append(lines, "")
	}
	f.buttons = controls[*saveLayoutForm]{}
	if on != nil && on.listOpen() {
		return boxed(append(list(lines), line(listHints()...)))
	}
	t := theSaveForm.Target(saveSubject{})
	if f.confirm {
		lines = append(lines, line(th.Cut(width, look.Text("A layout called "+strings.TrimSpace(f.name.Value())+" exists. Replace it?"))...), "")
		return boxed(append(lines, line(f.buttons.draw(f, t,
			control{action: actSaveReplace, label: "Replace", danger: true},
			control{action: actSaveKeep, label: "Keep it"})...)))
	}
	spans := f.buttons.draw(f, t,
		control{action: actSaveLayout, label: "Save"},
		control{action: actSaveCancel, label: "Cancel"},
		control{action: actSaveClear, label: "Clear"})
	spans = append(spans, look.Text("  "), look.Key("tab"), look.KeyDesc(" next field"))
	switch {
	case on != nil:
		spans = append(spans, choiceHints("choose")...)
	case f.onTick():
		spans = append(spans, look.Text("  "), look.Key("space"), look.KeyDesc(" tick"))
	}
	return boxed(append(lines, line(spans...)))
}

// openSaveLayoutForm is newSaveLayoutForm with the draft kept for wt, name and only restored.
func openSaveLayoutForm(global config.Config, space spaces.Space, wt spaces.Worktree, tabs []spaces.CapturedTab, this int, name string, only bool) *saveLayoutForm {
	// By host too: another host's worktree can be at a path of this machine's.
	f, _ := withDraft(draftKey("save layout", []string{spaces.GitKey(wt), name, strconv.FormatBool(only)}, nil), func(saved map[string]string) (*saveLayoutForm, error) {
		f := newSaveLayoutForm(global, space, wt, tabs, this, name, only)
		f.restore(saved)
		return f, nil
	})
	return f
}

func (f *saveLayoutForm) drafts() *drafts { return &f.kept }

// programs are what runs in each pane of each tab, which a draft's choices for the panes are for.
func (f *saveLayoutForm) programs() string {
	var tabs []string
	for _, t := range f.tabs {
		tabs = append(tabs, strings.Join(t.Programs, "\t"))
	}
	return strings.Join(tabs, "\n")
}

// draft is the name, the choices, the box and each pane's choice, with what the panes run.
func (f *saveLayoutForm) draft() map[string]string {
	d := map[string]string{"name": f.name.Value(), "exclude": strconv.FormatBool(f.exclude), "programs": f.programs()}
	f.scope.draftInto(d, "scope")
	f.target.draftInto(d, "target")
	for t := range f.panes {
		for p := range f.panes[t] {
			f.panes[t][p].draftInto(d, fmt.Sprintf("pane:%d:%d", t, p))
		}
	}
	return d
}

// restore fills the form in from d, its panes' choices only while the panes run what they did, focus on
// the name.
func (f *saveLayoutForm) restore(d map[string]string) tea.Cmd {
	if v, ok := d["name"]; ok {
		f.name.fill(v)
	}
	if v, err := strconv.ParseBool(d["exclude"]); err == nil {
		f.exclude = v
	}
	f.scope.restore(d, "scope")
	f.target.restore(d, "target")
	if d["programs"] == f.programs() {
		for t := range f.panes {
			for p := range f.panes[t] {
				f.panes[t][p].restore(d, fmt.Sprintf("pane:%d:%d", t, p))
			}
		}
	}
	f.focus, f.confirm = 0, false
	return moveFocus(f.boxes(), &f.focus, 0)
}

// SaveLayoutForm runs the save form for the session of the worktree dir is in, its name filled in with
// name, saving this tab alone at first when only says so, meant for a kitty popup, until the layout is
// saved or the form is left.
func SaveLayoutForm(ctx context.Context, cfg config.Config, dir, name string, only bool) error {
	top, err := git.TopLevel(dir)
	if err != nil {
		return err
	}
	space, wt, err := spaces.FindWorktree(cfg, top)
	if err != nil {
		return err
	}
	tabs, this, err := spaces.CaptureSession(cfg, wt, kitty.ThisWindowID())
	if err != nil {
		return err
	}
	if err := runPopup(ctx, openSaveLayoutForm(cfg, space, wt, tabs, this, name, only)); err != nil {
		return fmt.Errorf("running the save layout form: %w", err)
	}
	return nil
}

// SaveCopyLayoutForm runs the save form for the session of host's worktree query names, its path or its
// session there, as SaveLayoutForm does, saving to its space's own file on the host, which the host
// writes.
func SaveCopyLayoutForm(ctx context.Context, cfg config.Config, host, query, name string, only bool) error {
	h, hangUp, err := spaces.HostOf(cfg, host)
	if err != nil {
		return err
	}
	defer hangUp()
	space, wt, err := findCopy(h, host, query)
	if err != nil {
		return err
	}
	file, err := h.SpaceFile(space.Root)
	if err != nil {
		return fmt.Errorf("asking %s: %w", host, err)
	}
	tabs, this, err := spaces.CaptureSession(cfg, wt, kitty.ThisWindowID())
	if err != nil {
		return err
	}
	f := openSaveLayoutForm(cfg, space, wt, tabs, this, name, only)
	copySaveTarget(f, h, file)
	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the save layout form: %w", err)
	}
	return nil
}

// copySaveTarget has f, the save form of another host's copy, whose server is h, save to its space's own
// file there, file as the host has it.
func copySaveTarget(f *saveLayoutForm, h spaces.Host, file spaces.SpaceFile) {
	f.path, f.own.exists, f.own.layouts = file.Path, false, nil
	if file.Exists {
		f.setOwn(file.Data)
	}
	root := f.space.Root
	f.saveSpace = func(l config.Layout, replace, exclude bool) error {
		return h.SaveSpaceLayout(root, l, replace, exclude)
	}
}
