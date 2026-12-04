package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/look"
)

// closeSessionForm shows what closing sessions does and closes them when confirmed, keeping them as mode
// says, see spaces.KeepSession, or only closing their windows when mode is empty. It is meant for a kitty
// overlay, like the new worktree form.
type closeSessionForm struct {
	th       *look.Theme
	cfg      config.Config
	mode     spaces.KeepMode
	sessions []string
	// windows is how many windows each session has open, which closing it closes.
	windows []int
	// closing are the provider's sessions each session's windows show, and fate what becomes of them, see
	// fateChoice; no choice for suspending, which is shelving them.
	closing map[string][]spaces.ProviderSession
	fate    fateChoice
	// ask asks the provider for closing and fate once the form is up, as it can be slow, choosing
	// want when it allows it; nil once it has answered, or when it was asked before the form. confirmed is closing
	// asked for before it answered, which waits for it.
	ask       func() spaces.Closing
	want      spaces.Fate
	confirmed bool
	busy      bool
	err       error
	width     int
	// zones and buttons are where the last frame drew its buttons, and what each runs, for a click.
	zones   map[string][]look.Zone
	buttons controls[*closeSessionForm]
	// ends are the sessions of other hosts' copies with no window here, by session, each closed by its
	// host doing the fate chosen to the provider's sessions there that are its.
	ends map[string]func(fate spaces.Fate) error
}

type closedMsg struct{ err error }

// closeClosingMsg is what the provider said of the sessions, see closeSessionForm.ask.
type closeClosingMsg struct{ closing spaces.Closing }

func (f *closeSessionForm) Init() tea.Cmd {
	if f.ask == nil {
		return nil
	}
	ask := f.ask
	return func() tea.Msg { return closeClosingMsg{ask()} }
}

// closeSession closes the sessions' windows, keeping the sessions as the form's mode says, and leaves. This
// form may be over one of them, so it does not wait for kitty to have closed them. One failing does not stop
// the rest.
func (f *closeSessionForm) closeSession() tea.Cmd {
	f.busy, f.err = true, nil
	if f.ask != nil {
		f.confirmed = true
		return nil
	}
	cfg, mode, sessions, fate, shown, ends := f.cfg, f.mode, f.sessions, f.fate.chosen(), f.fate.is(), f.ends
	return func() tea.Msg {
		var errs []error
		for _, s := range sessions {
			var err error
			if end, ok := ends[s]; ok {
				err = end(shown)
			} else {
				err = spaces.CloseSessionAs(cfg, s, mode, fate)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", s, err))
			}
		}
		return closedMsg{errors.Join(errs...)}
	}
}

func (f *closeSessionForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
	case closeClosingMsg:
		f.ask = nil
		f.closing, f.fate = msg.closing.Sessions, chooseFate(msg.closing.Fates, f.want)
		logs.Debug("closing sessions", "sessions", f.sessions, "caps", msg.closing.Caps, "fates", msg.closing.Fates)
		if f.confirmed {
			return f, f.closeSession()
		}
	case closedMsg:
		f.busy, f.err = false, msg.err
		if msg.err == nil {
			return f, tea.Quit
		}
	case tea.KeyPressMsg:
		if cmd, ok := runOn(f, msg, theCloseForm.Target(closeSubject{})); ok {
			return f, cmd
		}
	case tea.MouseClickMsg:
		if cmd, ok := f.buttons.click(f, f.zones, msg); ok {
			return f, cmd
		}
		if f.fate.click(f.zones, msg) {
			return f, nil
		}
	}
	return f, nil
}

func (f *closeSessionForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (f *closeSessionForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	verb, busy := "Close", "Closing..."
	if f.mode == spaces.KeepSuspended {
		verb, busy = "Suspend", "Suspending..."
	}
	var lines []string
	text := func(s string) {
		for _, row := range look.Text(s).Wrapped(width) {
			lines = append(lines, line(row))
		}
	}
	kept, mode := len(f.cfg.Provider) > 0, f.mode
	if f.fate.offered() {
		kept = f.fate.chosen() == spaces.FateShelve
	}
	// Shelving a session kept to open again suspends it, see spaces.CloseSessionAs, and says so.
	if f.fate.chosen() == spaces.FateShelve && mode != "" {
		mode = spaces.KeepSuspended
	}
	// The choice goes above what it changes, so its row stays put as the words below it change length.
	choice := func() {
		if f.ask != nil {
			lines = append(lines, th.Draw(look.Plain, labelWidth, look.Label("sessions"))+line(look.Muted("asking the session provider...")), "")
			return
		}
		if !f.fate.shown() {
			return
		}
		var sessions []spaces.ProviderSession
		for _, s := range f.sessions {
			sessions = append(sessions, f.closing[s]...)
		}
		lines = append(append(lines, f.fate.lines(th, width, sessions)...), "")
	}
	if len(f.sessions) == 1 {
		lines = []string{line(look.Heading(verb + " session " + f.sessions[0])), ""}
		choice()
		does := closesWhat(mode, f.windows[0], kept)
		if f.fate.chosen() == spaces.FateLeave {
			does = fmt.Sprintf("Closes %s, leaving what runs in them running.", plural(f.windows[0], "window"))
		}
		text(does)
		lines = append(lines, "")
	} else {
		lines = []string{line(look.Heading(fmt.Sprintf("%s %d sessions", verb, len(f.sessions)))), ""}
		names := 0
		for _, s := range f.sessions {
			names = max(names, len(s))
		}
		for i, s := range f.sessions {
			lines = append(lines, line(th.Cut(width, look.Text(s), look.Default(strings.Repeat(" ", names-len(s)+2)), look.Muted(plural(f.windows[i], "window")))...))
		}
		lines = append(lines, "")
		choice()
		does := closeTheirs(mode, kept)
		if f.fate.chosen() == spaces.FateLeave {
			does = "Closes their windows, leaving what runs in them running."
		}
		text(does)
		lines = append(lines, "")
	}
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy(busy)), "")
	case f.err != nil:
		for _, l := range strings.Split(f.err.Error(), "\n") {
			for _, row := range look.Error(l).Wrapped(width) {
				lines = append(lines, line(row))
			}
		}
		lines = append(lines, "")
	}
	f.buttons = controls[*closeSessionForm]{}
	lines = append(lines, line(f.buttons.draw(f, theCloseForm.Target(closeSubject{}),
		control{action: actClose, label: verb, danger: true},
		control{action: actCloseCancel, label: "Cancel"})...))
	return boxed(lines)
}

// closesWhat says what closing a session with n windows does, keeping it as mode says, what runs in them
// too when kept says a keeper keeps it.
func closesWhat(mode spaces.KeepMode, n int, kept bool) string {
	if n == 0 {
		return "It has no windows open: closing it is what becomes of what runs in it."
	}
	windows, them, asWas := "its window", "it", "as it was"
	if n != 1 {
		windows, them, asWas = fmt.Sprintf("its %d windows", n), "them", "as they were"
	}
	switch {
	case mode == "":
		return fmt.Sprintf("Closes %s, and what runs in %s.", windows, them)
	case kept && mode == spaces.KeepSuspended:
		return fmt.Sprintf("Stops what runs in %s and closes %s. Opening it again brings %s back %s.", windows, them, them, asWas)
	case kept:
		return fmt.Sprintf("Closes %s, keeping what runs in %s. Opening it again brings %s back.", windows, them, them)
	}
	return fmt.Sprintf("Closes %s, and what runs in %s. Opening it again restores its layout, with fresh programs.", windows, them)
}

// closeTheirs says what closing several sessions does, keeping them as mode says, what runs in them too
// when kept says a keeper keeps it.
func closeTheirs(mode spaces.KeepMode, kept bool) string {
	switch {
	case mode == "":
		return "Closes their windows, and what runs in them."
	case kept && mode == spaces.KeepSuspended:
		return "Stops what runs in their windows and closes them. Opening one again brings it back as it was."
	case kept:
		return "Closes their windows, keeping what runs in them. Opening one again brings its windows back."
	}
	return "Closes their windows, and what runs in them. Opening one again restores its layout, with fresh programs."
}

// RunCloseSession runs the close session form for sessions, or for the session of the window with the
// keyboard when there are none, meant for a kitty popup. A session with no windows is refused. Closing keeps
// the sessions to open again when cfg's session saver can, see spaces.KeepClosed; with suspend they are
// suspended instead, see spaces.KeepSuspended, which needs the saver. With yes it closes them without
// asking, each waiting for kitty, one failing not stopping the rest. fate is what becomes of the provider's
// sessions the windows show when the provider offers a choice, see spaces.Fates; the first it allows
// when it allows none named.
func RunCloseSession(ctx context.Context, cfg config.Config, sessions []string, yes, suspend bool, fate spaces.Fate) error {
	var mode spaces.KeepMode
	switch {
	case suspend && !spaces.CanKeep(cfg):
		return errors.New("suspending a session needs [kitty] save_sessions and a sessions directory")
	case suspend:
		mode = spaces.KeepSuspended
	case spaces.CanKeep(cfg):
		mode = spaces.KeepClosed
	}
	self := kitty.SelfWindowID()
	if len(sessions) == 0 {
		self = kitty.FocusedWindow
	}
	st, err := kitty.LoadState(self)
	if err != nil {
		return err
	}
	if len(sessions) == 0 {
		if st.Current == "" {
			return fmt.Errorf("the current window is not in a session")
		}
		sessions = []string{st.Current}
	}
	windows := make([]int, len(sessions))
	here := true
	for i, s := range sessions {
		windows[i] = st.Windows[s]
		here = here && windows[i] > 0
	}
	// Sessions all with windows here need nothing of the provider to be offered: the form asks it once up.
	if !suspend && !yes && here && len(cfg.Provider) > 0 {
		ask := func() spaces.Closing { return spaces.ClosingNow(cfg, sessions, mode != "", false) }
		f := &closeSessionForm{th: look.New(true), cfg: cfg, mode: mode, sessions: sessions, windows: windows, ask: ask, want: fate}
		if err := runPopup(ctx, f); err != nil {
			return fmt.Errorf("running the close session form: %w", err)
		}
		return nil
	}
	var closing spaces.Closing
	hosts := copyHosts{cfg: cfg, open: map[string]spaces.Host{}}
	defer hosts.hangUp()
	ends := map[string]func(spaces.Fate) error{}
	if !suspend {
		closing = spaces.ClosingNow(cfg, sessions, mode != "", false)
		// Another host's copy with no window here: its host says what runs of it there, and ends it.
		var err error
		if ends, err = hosts.closing(&closing, sessions, st.Windows); err != nil {
			return err
		}
	}
	// A running session, with no windows, is closed by ending or shelving its sessions: leaving them
	// running would leave it as it is.
	running := false
	for i, s := range sessions {
		if windows[i] == 0 {
			if len(closing.Sessions[s]) == 0 {
				return fmt.Errorf("session %s has no windows open", s)
			}
			running = true
		}
	}
	if running {
		closing.Fates = slices.DeleteFunc(closing.Fates, func(f spaces.Fate) bool { return f == spaces.FateLeave })
		if len(closing.Fates) == 0 {
			return fmt.Errorf("the session provider can neither end nor shelve the sessions of %s", strings.Join(sessions, ", "))
		}
	}
	choice := chooseFate(closing.Fates, fate)
	logs.Debug("closing sessions", "sessions", sessions, "caps", closing.Caps, "fates", closing.Fates)
	if yes {
		var errs []error
		for _, s := range sessions {
			var err error
			if end, ok := ends[s]; ok {
				err = end(choice.is())
			} else if err = spaces.CloseSessionAs(cfg, s, mode, choice.chosen()); err == nil {
				err = spaces.WaitClosed(s)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", s, err))
			}
		}
		return errors.Join(errs...)
	}
	f := &closeSessionForm{th: look.New(true), cfg: cfg, mode: mode, sessions: sessions, windows: windows, closing: closing.Sessions, fate: choice, ends: ends}
	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the close session form: %w", err)
	}
	return nil
}

// closing puts in c, Closing of sessions, what their hosts say closing those of other hosts' copies with no
// window here, by windows, comes to: the provider's sessions there that are theirs, and the fates the hosts
// allow, which this machine's provider, for the rest, has to allow too when it offers any. They are what
// the hosts end, by session.
func (h *copyHosts) closing(c *spaces.Closing, sessions []string, windows map[string]int) (map[string]func(spaces.Fate) error, error) {
	ends := map[string]func(spaces.Fate) error{}
	var allowed [][]spaces.Fate
	here := false
	for _, s := range sessions {
		host, there, ok := spaces.HostCopy(h.cfg, s)
		if !ok || windows[s] > 0 {
			here = true
			continue
		}
		server, err := h.of(host)
		if err != nil {
			return nil, err
		}
		theirs, err := server.Closing(there)
		if err != nil {
			return nil, fmt.Errorf("asking %s: %w", host, err)
		}
		if c.Sessions == nil {
			c.Sessions = map[string][]spaces.ProviderSession{}
		}
		c.Sessions[s] = theirs.Sessions[there]
		allowed = append(allowed, theirs.Fates)
		ends[s] = func(fate spaces.Fate) error { return server.EndSessions(there, fate) }
	}
	if len(ends) == 0 {
		return ends, nil
	}
	if here && len(c.Fates) > 0 {
		allowed = append(allowed, c.Fates)
	}
	fates := slices.Clone(allowed[0])
	for _, a := range allowed[1:] {
		fates = slices.DeleteFunc(fates, func(f spaces.Fate) bool { return !slices.Contains(a, f) })
	}
	c.Fates = fates
	return ends, nil
}

// chooseFate is the choice of fates, want chosen when it is one of them, else the first.
func chooseFate(fates []spaces.Fate, want spaces.Fate) fateChoice {
	choice := fateChoice{fates: fates}
	if i := slices.Index(fates, want); i >= 0 {
		choice.at = i
	}
	return choice
}
