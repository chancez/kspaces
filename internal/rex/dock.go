package rex

import (
	"context"
	"fmt"
)

// shellFlavor is the flavor of Rex's terminal blocks.
const shellFlavor = "com.superlogical.terminal.shell"

// Dock is a block pinned to the left of each window of a session, the whole height of its tiled layout:
// Rex has no docked panes, so it is an ordinary block in each window, which Place starts where there is
// none. Each window keeps its own, so switching tabs moves nothing, which would have Rex's autobalance
// even the tab out each time.
type Dock struct {
	// Label finds the block among the session's.
	Label string
	// Command starts it in a window that has none.
	Command []string
	// Columns is how wide to make it, and Ratio its share of the window when its width is not known.
	Columns int
	Ratio   float64
}

// Place starts the dock in each window of the session that has none, and says whether each is Columns
// wide: not one in a window the app does not show, which Fit is for once it does.
func (d Dock) Place(ctx context.Context, c Client, session string) (bool, error) {
	v, err := c.View(ctx, session)
	if err != nil {
		return false, err
	}
	fitted := true
	for _, w := range v.Windows {
		tiled := w.Tiled()
		if tiled == nil || tiled.Layout == nil || docked(*tiled, d.Label) {
			continue
		}
		root := tiled.Layout
		// Measured now: the dock going in resizes the blocks it is measured from.
		width := d.width(ctx, c, session, root)
		id, err := d.split(ctx, c, session, root, d.Label, d.Command)
		if err != nil {
			return false, err
		}
		if width == 0 {
			fitted = false
			continue
		}
		if err := d.fit(ctx, c, session, w.ID, id, width); err != nil {
			return false, err
		}
	}
	return fitted, nil
}

// docked says whether the layer has the dock, labeled label.
func docked(l Layer, label string) bool {
	for _, b := range l.Blocks {
		if b.Label == label {
			return true
		}
	}
	return false
}

// Fit sizes the dock of each window of the session to Columns, by its own width in the app, and says
// whether it could: not for a window the app does not show.
func (d Dock) Fit(ctx context.Context, c Client, session string) (bool, error) {
	v, err := c.View(ctx, session)
	if err != nil {
		return false, err
	}
	fitted := true
	for _, w := range v.Windows {
		tiled := w.Tiled()
		if tiled == nil || tiled.Layout == nil || tiled.Layout.Split == nil {
			continue
		}
		dock := tiled.Layout.Split.Before
		if dock.Split != nil || !docked(*tiled, d.Label) || dock.Rect[2] == 0 {
			continue
		}
		cols := appColumns(ctx, c, session, dock.BlockID)
		switch {
		case cols == 0:
			fitted = false
			continue
		case d.Columns == 0 || cols >= d.Columns-1 && cols <= d.Columns+1:
			continue
		}
		if err := d.fit(ctx, c, session, w.ID, dock.BlockID, float64(cols)/dock.Rect[2]); err != nil {
			return false, err
		}
	}
	return fitted, nil
}

// appColumns is how many columns the Rex app shows the block in, 0 when it shows it nowhere. Not its
// size alone: another client, such as a phone, may have sized it last.
func appColumns(ctx context.Context, c Client, session, block string) int {
	app, err := c.AppClient(ctx)
	if err != nil || app == "" {
		return 0
	}
	var size struct {
		Desired []struct {
			Client  string `json:"client_id"`
			Columns int    `json:"columns"`
		} `json:"desired"`
	}
	if err := c.Call(ctx, "block.method", map[string]any{"session_id": session, "block_id": block, "method": "size"}, &size); err != nil {
		return 0
	}
	for _, s := range size.Desired {
		if s.Client == app {
			return s.Columns
		}
	}
	return 0
}

// split makes a block running command, labeled label, to the left of root, and is its ID.
func (d Dock) split(ctx context.Context, c Client, session string, root *Node, label string, command []string) (string, error) {
	anchor := root.BlockID
	if root.Split != nil {
		anchor = root.Split.ID
	}
	in := map[string]any{
		"session_id": session, "anchor_id": anchor, "direction": "horizontal", "side": "before", "ratio": d.ratio(), "focus": false,
		"layout": map[string]any{"block": map[string]any{"flavor": shellFlavor, "label": label, "options": map[string]any{"command": command}}},
	}
	var res struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := c.Call(ctx, "session.new_split", in, &res); err != nil {
		return "", err
	}
	if len(res.BlockIDs) == 0 {
		return "", fmt.Errorf("rex made no block")
	}
	return res.BlockIDs[0], nil
}

// width is how many columns wide the app shows the window with the layout root: a block's columns over its
// share of the window, 0 for a window the app does not show.
func (d Dock) width(ctx context.Context, c Client, session string, root *Node) float64 {
	first := root
	for first.Split != nil {
		first = first.Split.Before
	}
	cols := appColumns(ctx, c, session, first.BlockID)
	if cols == 0 || first.Rect[2] == 0 {
		return 0
	}
	return float64(cols) / first.Rect[2]
}

// fit sizes the dock, the block in the window, to Columns of a window width columns wide.
func (d Dock) fit(ctx context.Context, c Client, session, window, dock string, width float64) error {
	if d.Columns == 0 || width == 0 {
		return nil
	}
	ratio := float64(d.Columns) / width
	if ratio <= 0.02 || ratio >= 0.6 {
		return nil
	}
	v, err := c.View(ctx, session)
	if err != nil {
		return err
	}
	w := v.Window(window)
	if w == nil || w.Tiled() == nil || w.Tiled().Layout == nil || w.Tiled().Layout.Split == nil {
		return nil
	}
	after := w.Tiled().Layout.Split.After
	for after.Split != nil {
		after = after.Split.Before
	}
	in := map[string]any{"session_id": session, "before_block_id": dock, "after_block_id": after.BlockID, "direction": "horizontal", "ratio": ratio}
	return c.Call(ctx, "session.resize_pane", in, nil)
}

func (d Dock) ratio() float64 {
	if d.Ratio <= 0 || d.Ratio >= 1 {
		return 0.2
	}
	return d.Ratio
}
