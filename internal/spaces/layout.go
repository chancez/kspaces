package spaces

import (
	"fmt"
	"slices"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// LayoutRun is a configured layout to open in a worktree.
type LayoutRun struct {
	Layout config.Layout
	// The inputs' values by name, as config.Layout.Values gives them.
	Inputs map[string]string
	// What the worktree is for, as far as known.
	Links Links
	// Stay leaves the focus where it is, as Run.Stay does: no goto_session, no focus-window, and each
	// launch is --keep-focus. Each tab is left on the pane opened last rather than its focus pane.
	Stay bool
}

// NewLayoutRun is l to open with inputs, the defaults filled in with vars, the built-ins. A required input
// left empty, or one l does not have, is an error.
func NewLayoutRun(l config.Layout, inputs, vars map[string]string) (LayoutRun, error) {
	values, err := l.Values(inputs, vars)
	if err != nil {
		return LayoutRun{}, err
	}
	return LayoutRun{Layout: l, Inputs: values}, nil
}

// sides are the side of each of config.Splits.
var sides = map[string]term.Side{"right": term.SideRight, "below": term.SideBelow}

// layoutKitty is what building a layout asks of kitty, a fake in tests.
type layoutKitty interface {
	// Launch opens a pane and says its id.
	Launch(l term.Launch) (term.ID, error)
	GotoLayout(id term.ID, layout string) error
	FocusWindow(id term.ID) error
	Switch(session, file string) error
}

// liveKitty is the terminal itself, for the windows of session. A terminal that cannot say which pane a
// launch opened, as kitty cannot of an action, nor a kitten that stands in for launch, has the one of the
// session that was not there before it.
type liveKitty struct {
	session string
	known   map[term.ID]bool
}

func (k *liveKitty) windows() ([]term.ID, error) {
	data, err := term.Current().Snapshot()
	if err != nil {
		return nil, err
	}
	return data.SessionPanes(k.session), nil
}

func (k *liveKitty) Launch(l term.Launch) (term.ID, error) {
	if k.known == nil {
		ids, err := k.windows()
		if err != nil {
			return "", err
		}
		k.known = map[term.ID]bool{}
		for _, id := range ids {
			k.known[id] = true
		}
	}
	id, err := term.Current().Launch(l)
	if err != nil {
		return "", err
	}
	if id != "" {
		k.known[id] = true
		return id, nil
	}
	ids, err := k.windows()
	if err != nil {
		return "", err
	}
	var opened []term.ID
	for _, id := range ids {
		if !k.known[id] {
			opened = append(opened, id)
			k.known[id] = true
		}
	}
	if len(opened) != 1 {
		return "", fmt.Errorf("launching a pane opened %d windows in %s, not one", len(opened), k.session)
	}
	return opened[0], nil
}

func (*liveKitty) GotoLayout(id term.ID, layout string) error {
	return term.Current().SetLayout(id, layout)
}
func (*liveKitty) FocusWindow(id term.ID) error { return term.Current().Focus(id) }
func (*liveKitty) Switch(session, file string) error {
	return term.Current().Switch(session, file)
}

// OpenLayout adds lr's tabs to wt's session, a worktree of space, and switches to it, see buildLayout; st
// says which sessions have windows. lr's links are looked up when not given.
func OpenLayout(cfg config.Config, st kitty.State, space Space, wt Worktree, lr LayoutRun) error {
	lr.Links = lr.Links.fill(space, wt)
	return buildLayout(cfg, st, space, wt, lr, &liveKitty{session: wt.Session})
}

// OpenShell adds one tab to wt's session, a shell in the worktree, and switches to it, as a layout of one
// plain tab would but in kitty's layout for a new tab: in a session with windows by the window switching
// to it focuses; in one with none as OpenWorktree's first tab, see OpenOptions.NoLayout. Another host's
// copy's shell is on that host, see remoteTab.
func OpenShell(cfg config.Config, st kitty.State, wt Worktree) error {
	tab := firstTab(cfg, wt.Path, wt.Session)
	if wt.Host != "" {
		var caps Capabilities
		if len(cfg.Provider) > 0 {
			caps = ProviderCapabilities(cfg.Provider)
		}
		var err error
		if tab, err = remoteTab(cfg, caps, wt); err != nil {
			return err
		}
	}
	goTo := goToStep(cfg, wt.Session)
	actions := []step{launchStep(tab), goTo}
	if anchor, open := st.Sessions[wt.Session]; open {
		tab.Anchor = anchor
		actions = []step{goTo, launchStep(tab)}
	}
	return doSteps(actions)
}

// buildLayout opens lr's tabs in wt's session with k. Each tab is a launch action of its first pane with
// --type=tab, set to its kitty layout, then one of each other pane with --type=window: in splits the
// --location for its side and --bias for its size, on the window of the pane it splits; in another layout
// --location=after, on the pane before it, so they keep their order. The action runs on that window, which
// a kitten acts on too, and --next-to names it. Each pane has its --cwd, and one running a command its
// --env options and --hold, as a command's tab does. In a session with windows the tabs go by the window
// switching to it focuses, as a command's do; in one with none the first opens as OpenWorktree's first tab
// would, and the rest by its window. Each tab's focus pane is focused, the first tab's last, so the session
// is left on it, unless lr.Stay.
func buildLayout(cfg config.Config, st kitty.State, space Space, wt Worktree, lr LayoutRun, k layoutKitty) error {
	vars := commandVars(space, wt, Run{Inputs: lr.Inputs, Links: lr.Links})
	anchor, open := st.Sessions[wt.Session]
	if open && !lr.Stay {
		if err := k.Switch(wt.Session, SessionFile(cfg, wt.Session)); err != nil {
			return err
		}
	}
	var focus []term.ID
	for t, tab := range lr.Layout.Tabs {
		layout := tab.KittyLayout()
		ids := make([]term.ID, len(tab.Panes))
		for i, p := range tab.Panes {
			l := inSessionOf(term.Launch{Cwd: p.CwdWith(vars), KeepFocus: lr.Stay, Via: cfg.Launch}, wt.Session)
			switch {
			case i == 0:
				l.Place, l.Anchor = term.PlaceTab, anchor
				if tab.Title != "" {
					l.TabTitle = tab.TitleWith(vars)
				}
			case layout == config.SplitsLayout:
				l.Place, l.Anchor, l.Side, l.Size = term.PlaceSplit, ids[p.Of-1], sides[p.Split], p.Size
			default:
				l.Place, l.Anchor, l.Side = term.PlaceSplit, ids[i-1], term.SideAfter
			}
			if cmd, ok := cfg.PaneCommand(lr.Layout, p); ok {
				env, argv, err := commandWords(cmd, vars)
				if err != nil {
					return err
				}
				l.Env, l.Hold, l.Argv = append(l.Env, env...), true, argv
			}
			id, err := k.Launch(l)
			if err != nil {
				return err
			}
			ids[i] = id
			if i > 0 {
				continue
			}
			if anchor == "" {
				anchor = id
			}
			if err := k.GotoLayout(id, layout); err != nil {
				return fmt.Errorf("tab %d: setting kitty's %s layout, which has to be in enabled_layouts: %w", t+1, layout, err)
			}
		}
		focus = append(focus, ids[max(slices.IndexFunc(tab.Panes, func(p config.Pane) bool { return p.Focus }), 0)])
	}
	if lr.Stay {
		return nil
	}
	for _, id := range slices.Backward(focus) {
		if err := k.FocusWindow(id); err != nil {
			return err
		}
	}
	if !open {
		// The tabs are the session's only windows, so going to it only records the switch, see gotoSession.
		if err := k.Switch(wt.Session, SessionFile(cfg, wt.Session)); err != nil {
			return err
		}
	}
	return nil
}

// freshLayout is the layout wt's session opens with afresh, its default, see config.LayoutFor, for a
// worktree of a repository's space, with that space, the worktree as git lists it and the config as the
// space sees it; ok false for none. A layout that needs an input it has no default for is not one to open
// without asking: err says so.
func freshLayout(global config.Config, wt Worktree) (cfg config.Config, space Space, found Worktree, lr LayoutRun, ok bool, err error) {
	if wt.Path == "" {
		return cfg, Space{}, Worktree{}, LayoutRun{}, false, nil
	}
	space, found, err = FindWorktree(global, wt.Path)
	if err != nil {
		// Not a worktree git lists, such as one being removed: the shell, as before layouts.
		return cfg, Space{}, Worktree{}, LayoutRun{}, false, nil
	}
	cfg = space.ConfigOf(global)
	name := cfg.LayoutFor(space.Name, space.Worktrees[0].Path != found.Path)
	l, ok := cfg.Layout(name)
	if !ok {
		return cfg, Space{}, Worktree{}, LayoutRun{}, false, nil
	}
	links := WorktreeLinks(space, found)
	lr, err = NewLayoutRun(l, nil, BuiltinVars(space, found, links))
	if err != nil {
		return cfg, Space{}, Worktree{}, LayoutRun{}, false, err
	}
	lr.Links = links
	return cfg, space, found, lr, true, nil
}

// OpenNew opens the session of wt, a worktree of space just created, so its session has no windows: with
// lr's tabs when lr is not nil, else with r as its first tab when r is not nil, else with one tab, a shell,
// whatever the default layout. It switches to the session, unless background, which leaves the focus
// where it is, see Run.Stay and LayoutRun.Stay.
func OpenNew(cfg config.Config, space Space, wt Worktree, lr *LayoutRun, r *Run, background bool) error {
	switch {
	case lr != nil:
		lr.Links, lr.Stay = lr.Links.fill(space, wt), background
		return buildLayout(cfg, kitty.State{}, space, wt, *lr, &liveKitty{session: wt.Session})
	case r != nil:
		r.Stay = background
		return RunCommand(cfg, kitty.State{}, space, wt, *r)
	case background:
		l := firstTab(cfg, wt.Path, wt.Session)
		l.KeepFocus = true
		_, err := term.Current().Launch(l)
		return err
	}
	return OpenShell(cfg, kitty.State{}, wt)
}
