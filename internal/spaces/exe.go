package spaces

import "os"

// ExeChanged is a check that kspaces' binary at path was replaced since now: another file there, or none.
// Nil when path is not there now. The server exits on it, and the sidebar offers to reload.
func ExeChanged(path string) func() bool {
	before, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return func() bool {
		now, err := os.Stat(path)
		return err != nil || !os.SameFile(before, now) || !now.ModTime().Equal(before.ModTime())
	}
}
