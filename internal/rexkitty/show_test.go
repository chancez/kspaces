package rexkitty

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chancez/kspaces/internal/rex"
)

// fakeApp is a rex with the sessions gr, holding the sidebar side and the pane vim, and in another tab the
// pane notes, and web, holding the pane logs, and an app that logs each session it is told to show.
func fakeApp(t *testing.T) (rex.Client, func() []string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	log := filepath.Join(dir, "shown")
	snapshot := `[` +
		`{"view": {"session_id": "s:gr", "active_window_id": "w:gr", "windows": [{"window_id": "w:gr", "focused_block_id": "b:vim", "layers": [{"layer_id": "l:gr", "kind": "tiled", "blocks": [` +
		`{"block_id": "b:side", "creator_name": "com.superlogical.terminal", "label": "kspaces"}, {"block_id": "b:vim", "creator_name": "com.superlogical.terminal"}]}]},` +
		`{"window_id": "w:gr2", "focused_block_id": "b:notes", "layers": [{"layer_id": "l:gr2", "kind": "tiled", "blocks": [` +
		`{"block_id": "b:notes", "creator_name": "com.superlogical.terminal"}]}]}]}},` +
		`{"view": {"session_id": "s:web", "active_window_id": "w:web", "windows": [{"window_id": "w:web", "focused_block_id": "b:logs", "layers": [{"layer_id": "l:web", "kind": "tiled", "blocks": [` +
		`{"block_id": "b:logs", "creator_name": "com.superlogical.terminal"}]}]}]}}]`
	script := `#!/bin/sh
[ "$1" = --autostart=false ] && shift
cat >/dev/null
case "$1 $2" in
"do -") echo '` + snapshot + `' ;;
"api call")
	case "$3" in
	client.list) echo '{"clients": [{"client_id": "c:app", "info": {"kind": "app", "name": "Rex"}, "connection_state": "connected"}]}' ;;
	*) echo '{}' ;;
	esac ;;
"-C c:app") shift 4; echo "$@" >> ` + log + ` ;;
esac
`
	bin := filepath.Join(dir, "rex")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return rex.Client{Bin: bin}, func() []string {
		data, _ := os.ReadFile(log)
		os.Remove(log)
		return strings.Fields(string(data))
	}
}

// The app is told to show the tab of each pane focused, which it may have left since: a sidebar handing
// focus back to its own tab's pane, as it does before it switches, shows nothing, and going back to its
// session shows the session.
func TestShowOnce(t *testing.T) {
	c, shown := fakeApp(t)
	tr := New(c, "b:side")
	var got [][]string
	for _, pane := range []string{"b:vim", "b:logs", "b:logs", "b:vim", "b:notes"} {
		if err := tr.Focus(pane); err != nil {
			t.Fatal(err)
		}
		got = append(got, shown())
	}
	want := [][]string{{}, {"session_id=s:web", "window_id=w:web"}, {"session_id=s:web", "window_id=w:web"}, {"session_id=s:gr"}, {"session_id=s:gr", "window_id=w:gr2"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("shown %q, want %q", got, want)
	}
}
