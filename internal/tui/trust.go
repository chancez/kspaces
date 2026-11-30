package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/look"
)

// trustForm shows what a space's own config would add, the commands it would run, and trusts the file's
// content when confirmed. It is meant for a kitty popup, like the forget session form.
type trustForm struct {
	th     *look.Theme
	global config.Config
	space  spaces.Space
	// data is the content shown, which is what trusting trusts, should the file change meanwhile.
	data []byte
	file config.SpaceFile
	// bad is what is wrong with the file, which cannot be trusted until fixed.
	bad error
	// host is the host whose copy's file it is, empty for this machine's, and path where the file is.
	host string
	path string
	// trusts trusts the content shown: here, or on the copy's host.
	trusts func(data []byte) error
	busy   bool
	err    error
	width  int
	// zones and buttons are where the last frame drew its buttons, and what each runs, for a click.
	zones   map[string][]look.Zone
	buttons controls[*trustForm]
}

type trustedMsg struct{ err error }

// newTrustForm is the form for trusting data, space's file, with global the config it merges with.
func newTrustForm(global config.Config, space spaces.Space, data []byte) *trustForm {
	path := space.ConfigPath()
	f := &trustForm{th: look.New(true), global: global, space: space, data: data, path: path,
		trusts: func(data []byte) error { return spaces.Trust(path, data) }}
	f.file, f.bad = config.ParseSpaceFile(string(data))
	if f.bad == nil {
		_, f.bad = global.WithSpace(space.Name, f.file)
	}
	return f
}

func (f *trustForm) Init() tea.Cmd { return nil }

// trust trusts the content shown and leaves.
func (f *trustForm) trust() tea.Cmd {
	f.busy, f.err = true, nil
	trusts, data := f.trusts, f.data
	return func() tea.Msg { return trustedMsg{trusts(data)} }
}

func (f *trustForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
	case trustedMsg:
		f.busy, f.err = false, msg.err
		if msg.err == nil {
			return f, tea.Quit
		}
	case tea.KeyPressMsg:
		if cmd, ok := runOn(f, msg, theTrustForm.Target(trustSubject{})); ok {
			return f, cmd
		}
	case tea.MouseClickMsg:
		if cmd, ok := f.buttons.click(f, f.zones, msg); ok {
			return f, cmd
		}
	}
	return f, nil
}

func (f *trustForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// adds are lines saying what the file adds, under headings: each command and the line it runs, each
// layout and what each of its panes runs, the defaults and the worktree settings it sets. One the global
// config has too says it takes that one's place.
func (f *trustForm) adds(width int) []string {
	th := f.th
	line := func(spans ...look.Span) string { return th.Render(look.Plain, th.Cut(width, spans...)...) }
	heading := func(s string) string { return line(look.Label(s)) }
	replaces := func(global bool) []look.Span {
		if global {
			return []look.Span{look.Muted("  in place of the global one")}
		}
		return nil
	}
	var out []string
	if cmds := f.file.Commands; len(cmds) > 0 {
		out = append(out, heading("Commands"))
		for _, c := range cmds {
			_, global := f.global.Command(c.Name)
			out = append(out, line(append([]look.Span{look.Text("  " + c.Name + ": " + spaces.JoinWords(c.Run))}, replaces(global)...)...))
		}
	}
	// The panes' commands as the space would have them, its own in place of the global ones.
	merged, _ := f.global.WithSpace(f.space.Name, f.file)
	if ls := f.file.Layouts; len(ls) > 0 {
		out = append(out, heading("Layouts"))
		for _, l := range ls {
			_, global := f.global.Layout(l.Name)
			out = append(out, line(append([]look.Span{look.Text("  " + l.Name)}, replaces(global)...)...))
			for t, tab := range l.Tabs {
				for p, pane := range tab.Panes {
					// Quoted as a shell would split it back, so what runs is what is shown.
					runs := "a shell"
					switch c, ok := merged.PaneCommand(l, pane); {
					case ok && pane.Command != "":
						runs = c.Name + ": " + spaces.JoinWords(c.Run)
					case ok:
						runs = spaces.JoinWords(c.Run)
					}
					out = append(out, line(look.Text(fmt.Sprintf("    tab %d, pane %d: %s", t+1, p+1, runs))))
				}
			}
		}
	}
	var settings []string
	for _, s := range []struct{ key, value string }{
		{"layout", f.file.Layout}, {"worktree_layout", f.file.WorktreeLayout}, {"pr_layout", f.file.PRLayout},
		{"issue_layout", f.file.IssueLayout},
	} {
		if s.value != "" {
			settings = append(settings, line(look.Text("  "+s.key+" = "+s.value)))
		}
	}
	for _, s := range []struct {
		key   string
		value *string
	}{{"worktrees.dir", f.file.Dir}, {"worktrees.branch_prefix", f.file.BranchPrefix}} {
		if s.value != nil {
			settings = append(settings, line(look.Text(fmt.Sprintf("  %s = %q", s.key, *s.value))))
		}
	}
	if len(settings) > 0 {
		out = append(append(out, heading("Settings")), settings...)
	}
	if len(out) == 0 {
		out = append(out, line(look.Muted("It adds nothing.")))
	}
	return out
}

func (f *trustForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	text := func(lines []string, s look.Span) []string {
		for _, row := range s.Wrapped(width) {
			lines = append(lines, line(row))
		}
		return lines
	}
	heading, path := "Trust "+f.space.Name+"'s config", config.Tilde(f.path)
	if f.host != "" {
		// Its home is not this machine's.
		heading, path = heading+" on "+f.host, f.host+":"+f.path
	}
	lines := []string{line(th.Cut(width, look.Heading(heading))...), ""}
	lines = append(lines, line(th.Cut(width, look.Muted(path))...), "")
	if f.bad != nil {
		lines = text(lines, look.Error(f.bad.Error()))
		lines = text(append(lines, ""), look.Text("Fix it, then trust it."))
	} else {
		lines = text(lines, look.Text("Its commands run in "+f.space.Name+"'s worktrees once trusted, until it changes:"))
		lines = append(append(lines, ""), f.adds(width)...)
	}
	lines = append(lines, "")
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy("Trusting...")), "")
	case f.err != nil:
		lines = append(text(lines, look.Error(f.err.Error())), "")
	}
	f.buttons = controls[*trustForm]{}
	lines = append(lines, line(f.buttons.draw(f, theTrustForm.Target(trustSubject{}),
		control{action: actTrust, label: "Trust", danger: true, off: f.bad != nil},
		control{action: actTrustCancel, label: "Cancel"})...))
	return boxed(lines)
}

// findSpace is the space whose file path is, or that the directory path is in, from any of its
// worktrees, with the config as cfg has it.
func findSpace(cfg config.Config, path string) (spaces.Space, error) {
	dir := path
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		dir = filepath.Dir(path)
	}
	top, err := git.TopLevel(dir)
	if err != nil {
		return spaces.Space{}, err
	}
	space, _, err := spaces.FindWorktree(cfg, top)
	return space, err
}

// RunTrust runs the trust form for the space file of the space path is in, or path names, meant for a
// kitty popup. With yes it trusts the file as it is without asking; with revoke it forgets it.
func RunTrust(ctx context.Context, cfg config.Config, path string, yes, revoke bool) error {
	space, err := findSpace(cfg, path)
	if err != nil {
		return err
	}
	if !revoke {
		return runTrustForm(ctx, readSpaceFile(cfg, space), yes)
	}
	return spaces.Revoke(space.ConfigPath())
}

// readSpaceFile is the trust form of space's file as it is now, here.
func readSpaceFile(cfg config.Config, space spaces.Space) func() (*trustForm, error) {
	return func() (*trustForm, error) {
		data, err := os.ReadFile(space.ConfigPath())
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s has no %s", space.Name, config.SpaceFileName)
		}
		if err != nil {
			return nil, err
		}
		return newTrustForm(cfg, space, data), nil
	}
}

// runTrustForm runs the form read makes, or with yes trusts its file as it is without asking.
func runTrustForm(ctx context.Context, read func() (*trustForm, error), yes bool) error {
	f, err := read()
	if err != nil {
		return err
	}
	if yes {
		if f.bad != nil {
			return fmt.Errorf("%s: %w", config.Tilde(f.path), f.bad)
		}
		return f.trusts(f.data)
	}
	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the trust form: %w", err)
	}
	return nil
}

// RunTrustCopy is RunTrust for host's copy of the space query names, its root or name there: its file
// as the host has it, which the host trusts or forgets.
func RunTrustCopy(ctx context.Context, cfg config.Config, host, query string, yes, revoke bool) error {
	h, hangUp, err := spaces.HostOf(cfg, host)
	if err != nil {
		return err
	}
	defer hangUp()
	space, err := copySpace(h, host, query)
	if err != nil {
		return err
	}
	if revoke {
		return h.Trust(space.Root, nil, true)
	}
	return runTrustForm(ctx, func() (*trustForm, error) { return copyTrustForm(cfg, h, host, space) }, yes)
}

// copyTrustForm is the trust form of space, host's copy, whose server is h: its file as the host has it,
// merged with the host's config, and trusted there.
func copyTrustForm(cfg config.Config, h spaces.Host, host string, space spaces.Space) (*trustForm, error) {
	file, err := h.SpaceFile(space.Root)
	if err != nil {
		return nil, fmt.Errorf("asking %s: %w", host, err)
	}
	if !file.Exists {
		return nil, fmt.Errorf("%s has no %s on %s", space.Name, config.SpaceFileName, host)
	}
	// An untrusted copy's config is the host's own, its file left out.
	f := newTrustForm(space.ConfigOf(cfg), space, file.Data)
	f.host, f.path = host, file.Path
	root := space.Root
	f.trusts = func(data []byte) error { return h.Trust(root, data, false) }
	return f, nil
}
