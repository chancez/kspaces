package server

import (
	"os"
	"testing"
)

// TestMain keeps the tests out of the user's state directory: the servers they start lock a temporary
// one, see Listen.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kspaces-server-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_STATE_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
