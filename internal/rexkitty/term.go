package rexkitty

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// Terminal is Rex as a term.Terminal.
var _ term.Terminal = (*Terminal)(nil)

// do runs f with a context bounded as one command is.
func do(f func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return f(ctx)
}

// block is the block of the pane id, false when there is none.
func (t *Terminal) block(ctx context.Context, id term.ID) (ref, bool, error) {
	l, err := t.current(ctx, id)
	if err != nil {
		return ref{}, false, err
	}
	r, ok := l.blocks[id]
	return r, ok, nil
}

// onBlock does f to the block of the pane id, nothing when there is none.
func (t *Terminal) onBlock(id term.ID, f func(ctx context.Context, r ref) error) error {
	return do(func(ctx context.Context) error {
		r, ok, err := t.block(ctx, id)
		if err != nil || !ok {
			return err
		}
		return f(ctx, r)
	})
}

func (t *Terminal) Focus(pane term.ID) error {
	t.acted.Store(true)
	return t.onBlock(pane, t.focus)
}

func (t *Terminal) CloseSession(session string) error {
	return do(func(ctx context.Context) error {
		l, err := t.list(ctx)
		if err != nil {
			return err
		}
		return t.destroySession(ctx, l, session)
	})
}

func (t *Terminal) CloseTab(tab term.ID) error {
	return do(func(ctx context.Context) error {
		l, err := t.current(ctx)
		if err != nil {
			return err
		}
		if r, ok := l.tabs[tab]; ok {
			return t.closeTab(ctx, r)
		}
		return nil
	})
}

func (t *Terminal) ClosePane(pane term.ID) error { return t.onBlock(pane, t.closeBlock) }

func (t *Terminal) MarkSession(session, key, value string) error {
	if value != "" {
		key += "=" + value
	}
	return do(func(ctx context.Context) error {
		l, err := t.list(ctx)
		if err != nil {
			return err
		}
		return setBlockVars(l.sessionBlocks(session), []string{key})
	})
}

func (t *Terminal) MarkPane(pane term.ID, vars ...string) error {
	return t.onBlock(pane, func(_ context.Context, r ref) error { return setBlockVars([]ref{r}, vars) })
}

func (t *Terminal) MoveSession(from, to string) error {
	return do(func(ctx context.Context) error {
		l, err := t.list(ctx)
		if err != nil {
			return err
		}
		return t.moveTabs(ctx, l.sessionBlocks(from), to)
	})
}

func (t *Terminal) MovePane(pane term.ID, session string) error {
	return t.onBlock(pane, func(ctx context.Context, r ref) error { return t.moveTabs(ctx, []ref{r}, session) })
}

func (t *Terminal) DetachPane(pane term.ID, keepFocus bool) error {
	return t.onBlock(pane, func(ctx context.Context, r ref) error { return t.detachBlock(ctx, r, keepFocus) })
}

func (t *Terminal) SendText(pane term.ID, text string, enter bool) error {
	if enter {
		text += "\r"
	}
	return t.onBlock(pane, func(ctx context.Context, r ref) error { return t.writeText(ctx, r, text) })
}

func (t *Terminal) ScreenText(pane term.ID) (string, error) {
	var text string
	err := do(func(ctx context.Context) error {
		r, ok, err := t.block(ctx, pane)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("rex: there is no pane %d", pane)
		}
		text, err = t.screenText(ctx, r, true)
		return err
	})
	return text, err
}

func (t *Terminal) ClearStatus(panes []term.ID, states ...string) error {
	return do(func(ctx context.Context) error { return t.clearStatuses(ctx, panes, states) })
}

// SetLayout does nothing: Rex lays out by splits alone, which is kitty's splits layout.
func (t *Terminal) SetLayout(term.ID, string) error { return nil }

func (t *Terminal) ShowError(title, msg string) error {
	t.acted.Store(true)
	return do(func(ctx context.Context) error { return t.showError(ctx, []string{title, msg}) })
}

func (t *Terminal) Launch(l term.Launch) (term.ID, error) {
	t.acted.Store(true)
	// From a popup, by the pane it is for, as kitty's action runs on it.
	at := cmp.Or(l.Anchor, t.From())
	var id term.ID
	err := do(func(ctx context.Context) (err error) {
		id, err = t.open(ctx, specOf(l), at)
		return err
	})
	return id, err
}

// specOf is l as open reads it. Via, kitty's launch action, is kitty's.
func specOf(l term.Launch) launchSpec {
	s := launchSpec{
		Type: places[l.Place], Location: sides[l.Side], Bias: l.Size, Cwd: l.Cwd, Session: l.Session,
		KeepFocus: l.KeepFocus, Hold: l.Hold, TabTitle: l.TabTitle, Argv: l.Argv,
	}
	for _, kv := range l.Vars {
		if s.Vars == nil {
			s.Vars = map[string]string{}
		}
		k, v, _ := strings.Cut(kv, "=")
		s.Vars[k] = v
	}
	// kitty's launch expands $VAR in its environment's values.
	for _, e := range l.Env {
		s.Env = append(s.Env, os.ExpandEnv(e))
	}
	return s
}

// places and sides are kitty's launch --type and --location for each place and side, which open reads.
var (
	places = map[term.Place]string{term.PlaceTab: "tab", term.PlaceSplit: "window", term.PlaceOverlay: "overlay", term.PlaceWindow: "os-window"}
	sides  = map[term.Side]string{term.SideRight: "vsplit", term.SideBelow: "hsplit"}
)

// Popup opens a panel as a float in the middle of from's tab, a float there too, and an overlay over from.
// One for no pane opens over kspaces' own.
func (t *Terminal) Popup(p term.Popup, from term.ID, mark string, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	t.acted.Store(true)
	return do(func(ctx context.Context) error {
		_, err := t.open(ctx, popupSpec(p, from, mark, append([]string{exe}, args...)), from)
		return err
	})
}

// popupSpec is the popup p running argv for the pane from, marked mark, as open reads it.
func popupSpec(p term.Popup, from term.ID, mark string, argv []string) launchSpec {
	s := launchSpec{Type: "overlay", Vars: map[string]string{mark: "1"}, Argv: argv}
	switch {
	case p.Panel && from != 0:
		s.Type, s.Columns, s.Lines = "os-panel", p.Columns, p.Lines
		s.Vars[kitty.PopupVar] = "1"
		s.Env = []string{fmt.Sprintf("%s=%d", kitty.FromEnv, from)}
	case p.Float && from != 0:
		s.Type, s.FloatSize = "float-tab", p.Size
	}
	return s
}

// ScreenSize is the size Rex gives the pane's terminal.
func (t *Terminal) ScreenSize(pane term.ID) (int, int, error) {
	var size struct {
		Columns int `json:"columns"`
		Rows    int `json:"rows"`
	}
	err := do(func(ctx context.Context) error {
		r, ok, err := t.block(ctx, pane)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("rex: there is no pane %d", pane)
		}
		return t.c.Call(ctx, "block.method", map[string]any{"session_id": r.Session, "block_id": r.Block, "method": "size"}, &size)
	})
	if err == nil && (size.Columns <= 0 || size.Rows <= 0) {
		err = fmt.Errorf("rex: pane %d has no size", pane)
	}
	return size.Columns, size.Rows, err
}

func (t *Terminal) Background(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return background(launchSpec{Type: "background", Argv: append([]string{exe}, args...)})
}

func (t *Terminal) Switch(_, file string) error {
	t.acted.Store(true)
	return do(func(ctx context.Context) error { return t.gotoSession(ctx, file) })
}

func (t *Terminal) Save(sessions ...string) error {
	dir, err := config.RexSessionsDir()
	if err != nil {
		return err
	}
	return do(func(ctx context.Context) error { return t.saveSessions(ctx, dir, sessions) })
}

// Snapshot is Rex's sessions as the daemon published them last, see latestSnapshot.
func (t *Terminal) Snapshot() (term.Snapshot, error) {
	var l listing
	err := do(func(ctx context.Context) (err error) {
		l, err = t.listLatest(ctx)
		return err
	})
	if err != nil {
		return term.Snapshot{}, err
	}
	data, err := json.Marshal(l.data)
	if err != nil {
		return term.Snapshot{}, err
	}
	var osws []kitty.OSWindow
	if err := json.Unmarshal(data, &osws); err != nil {
		return term.Snapshot{}, err
	}
	return kitty.SnapshotOf(osws), nil
}

// From is the pane the popup kspaces runs in is for, as Popup's panel says.
func (t *Terminal) From() term.ID {
	id, err := strconv.Atoi(os.Getenv(kitty.FromEnv))
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func (t *Terminal) Acted() bool { return t.acted.Load() }

// acted is whether this process focused a pane, launched one, opened a popup or switched sessions.
type acted = atomic.Bool
