package rex

// SessionRef is a session as session.list names it.
type SessionRef struct {
	ID    string `json:"session_id"`
	Label string `json:"label"`
}

// View is a session as session.view shows it.
type View struct {
	SessionID      string   `json:"session_id"`
	Label          string   `json:"label"`
	ActiveWindowID string   `json:"active_window_id"`
	Windows        []Window `json:"windows"`
}

// Window is a tab of a session.
type Window struct {
	ID        string  `json:"window_id"`
	Label     string  `json:"label"`
	FocusedID string  `json:"focused_block_id"`
	Layers    []Layer `json:"layers"`
}

// Layer is a window's tiled layout, or a floating layer over it.
type Layer struct {
	ID     string  `json:"layer_id"`
	Kind   string  `json:"kind"`
	Layout *Node   `json:"layout"`
	Blocks []Block `json:"blocks"`
}

// Node is a block, or a split in two, of a layer's layout.
type Node struct {
	BlockID string     `json:"block_id"`
	Rect    [4]float64 `json:"rect"`
	Split   *Split     `json:"split"`
}

// Split divides a node in two, before on the left or top.
type Split struct {
	ID        string  `json:"split_id"`
	Direction string  `json:"direction"`
	Ratio     float64 `json:"ratio"`
	Before    *Node   `json:"before"`
	After     *Node   `json:"after"`
}

// Block is a block of a layer.
type Block struct {
	ID      string `json:"block_id"`
	Creator string `json:"creator_name"`
	Flavor  string `json:"flavor"`
	Label   string `json:"label"`
}

// Tiled is the window's tiled layer, nil when it has none.
func (w Window) Tiled() *Layer {
	for i := range w.Layers {
		if w.Layers[i].Kind == "tiled" {
			return &w.Layers[i]
		}
	}
	return nil
}

// Window is the window of the session with the ID, nil when none.
func (v View) Window(id string) *Window {
	for i := range v.Windows {
		if v.Windows[i].ID == id {
			return &v.Windows[i]
		}
	}
	return nil
}

// Find is the window holding the block labeled label, and the block's ID, nil and "" when none does.
func (v View) Find(label string) (*Window, string) {
	for i, w := range v.Windows {
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.Label == label {
					return &v.Windows[i], b.ID
				}
			}
		}
	}
	return nil, ""
}
