package spaces

import (
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/term"
)

// listOf is a fake list of kitty's windows as one of the terminal's snapshots.
func listOf(list func() ([]kitty.OSWindow, error)) func() (term.Snapshot, error) {
	return func() (term.Snapshot, error) {
		data, err := list()
		return kitty.SnapshotOf(data), err
	}
}

// stepArgs are steps as the words of kitty's actions.
func stepArgs(steps []step) [][]string {
	var out [][]string
	for _, s := range steps {
		out = append(out, s.args())
	}
	return out
}

// stepArgsOf is stepArgs of what returned steps, and its error.
func stepArgsOf(steps []step, err error) ([][]string, error) {
	return stepArgs(steps), err
}
