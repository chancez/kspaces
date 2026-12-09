package rex

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A script runs with no block or session to target: the one kspaces runs in may have closed.
func TestScriptUntargeted(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '\"%s|%s\"' \"$REX_BLOCK\" \"$REX_SESSION\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BLOCK", "block:gone")
	t.Setenv("REX_SESSION", "session:gone")
	var got string
	if err := (Client{Bin: bin}).Script(context.Background(), "return 1", struct{}{}, &got); err != nil {
		t.Fatal(err)
	}
	if want := "|"; got != want {
		t.Errorf("rex saw %q, want %q", got, want)
	}
}
