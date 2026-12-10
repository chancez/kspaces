package rex

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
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

// No call starts a Rex server: the one the app runs is the one to talk to.
func TestNoAutostart(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '\"%s\"' \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range []Client{{Bin: bin}, {Bin: bin, Server: "white"}} {
		var args string
		if err := c.Script(context.Background(), "return 1", struct{}{}, &args); err != nil {
			t.Fatal(err)
		}
		got = append(got, args)
	}
	want := []string{`--autostart=false do - --json --args {}`, `--autostart=false -S white do - --json --args {}`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rex ran with %q, want %q", got, want)
	}
}
