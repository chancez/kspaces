package server

import (
	"slices"
	"testing"
)

// A server started from a Rex or kitty window serves every terminal on the host, so it has nothing of the
// one it was started from.
func TestServerEnv(t *testing.T) {
	got := serverEnv([]string{"HOME=/home/me", "KSPACES_TERMINAL=rex", "REX_BLOCK=block:1", "REX_SERVER=unix:///rex.sock", "KITTY_WINDOW_ID=7", "KITTY_LISTEN_ON=unix:/tmp/kitty", "KSPACES_REX_FOCUS=block:2", "XDG_STATE_HOME=/state"})
	want := []string{"HOME=/home/me", "REX_SERVER=unix:///rex.sock", "KITTY_LISTEN_ON=unix:/tmp/kitty", "XDG_STATE_HOME=/state"}
	if !slices.Equal(got, want) {
		t.Errorf("serverEnv = %q, want %q", got, want)
	}
}
