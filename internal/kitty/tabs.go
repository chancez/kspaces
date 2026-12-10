package kitty

import (
	"encoding/json"
	"fmt"
)

// How `kitten @ ls` lays out a tab's windows, which a layout saved from a session reads, see term.Tab.

// LayoutState is how a tab's windows are laid out: its window groups in order, a window and the overlays
// over it each, and in the splits layout the tree of splits between them.
type LayoutState struct {
	// The splits layout's tree, nil in any other layout.
	Pairs *Split `json:"pairs"`
	// The biases a maximized window's splits had before, which unmaximizing it puts back.
	Maximized []struct {
		SavedBiases []struct {
			// From the tree's root, "one" or "two" at each pair.
			Path []string `json:"path"`
			Bias float64  `json:"bias"`
		} `json:"saved_biases"`
	} `json:"maximized"`
	AllWindows struct {
		ActiveGroupIdx int           `json:"active_group_idx"`
		WindowGroups   []WindowGroup `json:"window_groups"`
	} `json:"all_windows"`
}

// WindowGroup is a window and the overlays over it, by their ids.
type WindowGroup struct {
	ID        int   `json:"id"`
	WindowIDs []int `json:"window_ids"`
}

// Split is a node of the splits layout's tree: a window group, by its id, or a pair of nodes side by side
// when Horizontal, else One above Two, One taking Bias of the room.
type Split struct {
	Group      int
	Horizontal bool
	Bias       float64
	// Nil for a group; a pair with one window has no Two.
	One, Two *Split
}

// IsGroup says whether s is a window group rather than a pair.
func (s *Split) IsGroup() bool { return s.One == nil && s.Two == nil }

// UnmarshalJSON reads a group's id or a pair, which leaves out horizontal when true and bias when 0.5.
func (s *Split) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] != '{' {
		return json.Unmarshal(data, &s.Group)
	}
	pair := struct {
		Horizontal *bool    `json:"horizontal"`
		Bias       *float64 `json:"bias"`
		One        *Split   `json:"one"`
		Two        *Split   `json:"two"`
	}{}
	if err := json.Unmarshal(data, &pair); err != nil {
		return err
	}
	*s = Split{Horizontal: pair.Horizontal == nil || *pair.Horizontal, Bias: 0.5, One: pair.One, Two: pair.Two}
	if pair.Bias != nil {
		s.Bias = *pair.Bias
	}
	if s.IsGroup() {
		return fmt.Errorf("a split with neither one nor two")
	}
	return nil
}
