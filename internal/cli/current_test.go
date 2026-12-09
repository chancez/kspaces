package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// current prints the space of the window it runs in, as kitty has it: its ID from the spaces file, or for
// a copy from the window's variable; --field one value alone. A window in no session, or none, is an error.
func TestCurrent(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	if err := os.MkdirAll(filepath.Join(state, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "kspaces", "spaces.json"), []byte(`{"spaces":[{"id":"k3x9","name":"gr"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ls := filepath.Join(dir, "ls.json")
	if err := os.WriteFile(ls, []byte(`[{"tabs": [{"windows": [
		{"id": 7, "session_name": "gr@fix"},
		{"id": 8, "session_name": "white:gr", "user_vars": {"kspaces_space_id": "w7z2"}},
		{"id": 9}]}]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kitten"), []byte("#!/bin/sh\n[ \"$2\" = ls ] && cat "+ls+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("KITTY_INSTALLATION_DIR", "")
	t.Setenv("KSPACES_FROM", "")
	var got []string
	for _, c := range []struct {
		window string
		args   []string
	}{
		{"7", nil},
		{"8", []string{"--field", "id"}},
		{"8", []string{"--field", "host"}},
		{"9", nil},
		{"", nil},
		{"7", []string{"--field", "nope"}},
	} {
		t.Setenv("KITTY_WINDOW_ID", c.window)
		var out bytes.Buffer
		cmd := (&app{stdout: &out, stderr: &bytes.Buffer{}}).rootCommand()
		cmd.SetArgs(append([]string{"current"}, c.args...))
		if err := cmd.Execute(); err != nil {
			got = append(got, "error: "+err.Error())
			continue
		}
		got = append(got, out.String())
	}
	want := []string{
		"id\tk3x9\nspace\tgr\nsession\tgr@fix\nhost\t\n",
		"w7z2\n",
		"white\n",
		"error: window 9 is in no session",
		"error: not in a terminal window",
		"error: --field is one of id, space, session, host",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
