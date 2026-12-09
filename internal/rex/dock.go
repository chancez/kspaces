package rex

import (
	"context"
	"fmt"
)

// shellFlavor is the flavor of Rex's terminal blocks.
const shellFlavor = "com.superlogical.terminal.shell"

// Dock is a block pinned to the left of a session's active window, the whole height of its tiled layout,
// and kept there as tabs change: Rex has no docked panes, so it is an ordinary block that Dock moves.
type Dock struct {
	// Label finds the block among the session's.
	Label string
	// Command starts it when the session has none.
	Command []string
	// Columns is how wide to make it, and Ratio its share of the window when its width is not known.
	Columns int
	Ratio   float64
}

// Place puts the dock in the session's active window, starting it when the session has none, and is its
// block's ID. A window that already has it is left as it is.
func (d Dock) Place(ctx context.Context, c Client, session string) (string, error) {
	v, err := c.View(ctx, session)
	if err != nil {
		return "", err
	}
	active := v.Window(v.ActiveWindowID)
	if active == nil || active.Tiled() == nil || active.Tiled().Layout == nil {
		return "", nil
	}
	root := active.Tiled().Layout
	// Measured now: the dock going in resizes the blocks it is measured from.
	width := d.width(ctx, c, session, root)
	in, id := v.Find(d.Label)
	switch {
	case in != nil && in.ID == active.ID:
		return id, nil
	case id == "":
		ids, err := d.split(ctx, c, session, root, d.Label, d.Command)
		if err != nil {
			return "", err
		}
		return ids, d.fit(ctx, c, session, ids, width)
	case root.Split == nil:
		// One block: moving beside it spans the window already.
		in := map[string]any{"session_id": session, "block_id": id, "anchor_block_id": root.BlockID, "direction": "horizontal", "side": "before", "ratio": d.ratio()}
		if err := c.Call(ctx, "session.move_block", in, nil); err != nil {
			return "", err
		}
		return id, d.fit(ctx, c, session, id, width)
	}
	// move_block only goes beside a block, which in a window of several would give the dock that block's
	// height alone. So a placeholder is split off beside the whole layout, swapped with the dock, and closed
	// where the dock was, which closes the gap it leaves there.
	hold, err := d.split(ctx, c, session, root, d.Label+"-placeholder", []string{"sleep", "30"})
	if err != nil {
		return "", err
	}
	if err := c.Call(ctx, "session.swap_blocks", map[string]any{"session_id": session, "block_id": id, "other_block_id": hold}, nil); err != nil {
		return "", err
	}
	if err := c.Call(ctx, "block.close", map[string]any{"session_id": session, "block_id": hold}, nil); err != nil {
		return "", err
	}
	return id, d.fit(ctx, c, session, id, width)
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

// width is how many columns wide the window with the layout root is: a block's columns over its share of
// the window. Rex only sizes a terminal some app shows, so it is 0 for a window none does.
func (d Dock) width(ctx context.Context, c Client, session string, root *Node) float64 {
	first := root
	for first.Split != nil {
		first = first.Split.Before
	}
	var size struct {
		Columns int `json:"columns"`
		Owner   any `json:"owner"`
	}
	if err := c.Call(ctx, "block.method", map[string]any{"session_id": session, "block_id": first.BlockID, "method": "size"}, &size); err != nil {
		return 0
	}
	if size.Owner == nil || first.Rect[2] == 0 {
		return 0
	}
	return float64(size.Columns) / first.Rect[2]
}

// fit sizes the dock to Columns of a window width columns wide, leaving Ratio when the width is not known.
func (d Dock) fit(ctx context.Context, c Client, session, dock string, width float64) error {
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
	w, _ := v.Find(d.Label)
	if w == nil || w.Tiled() == nil || w.Tiled().Layout.Split == nil {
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
