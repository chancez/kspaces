package rexkitty

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/rex"
)

// fakeRex is a rex whose scripts return the snapshot of the one session id.
func fakeRex(t *testing.T, id string) rex.Client {
	bin := filepath.Join(t.TempDir(), "rex")
	// Another host's server, -S HOST, has a session of the host's name.
	script := "#!/bin/sh\nid=" + id + "\nwhile [ $# -gt 0 ]; do [ \"$1\" = -S ] && id=$2; shift; done\ncat >/dev/null\n" +
		"echo \"[{\\\"view\\\": {\\\"session_id\\\": \\\"$id\\\", \\\"label\\\": \\\"$id\\\"}}]\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return rex.Client{Bin: bin}
}

// A poll reads the snapshot the daemon published while it runs, and reads the server when none runs.
func TestLatestSnapshot(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	c := fakeRex(t, "server")
	publish := func(pid int) {
		if err := writeJSON(snapshotFile, published{PID: pid, Snapshot: json.RawMessage(`[{"view": {"session_id": "published"}}]`)}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	read := func() {
		s, err := latestSnapshot(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, s[0].View.SessionID)
	}
	read()
	publish(os.Getpid())
	read()
	// A pid no process has: the daemon that published it is gone.
	publish(1 << 22)
	read()
	if want := []string{"server", "published", "server"}; !reflect.DeepEqual(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}

// The daemon publishes what the server has, as its own.
func TestPublishSnapshots(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go publishSnapshots(ctx, fakeRex(t, "server"))
	deadline := time.Now().Add(5 * time.Second)
	var p published
	for p.PID == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		_ = readJSON(snapshotFile, &p)
	}
	if got, want := p, (published{PID: os.Getpid(), Snapshot: json.RawMessage(`[{"view":{"session_id":"server","label":"server","active_window_id":"","windows":null},"blocks":null}]`)}); !reflect.DeepEqual(got, want) {
		t.Errorf("published %s, want %s", got.Snapshot, want.Snapshot)
	}
}

// A sidebar hears of each snapshot the daemon publishes.
func TestWatchPublished(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	write := func(id string) {
		if err := writeJSON(snapshotFile, published{PID: os.Getpid(), Snapshot: json.RawMessage(`[{"view": {"session_id": "` + id + `"}}]`)}); err != nil {
			t.Fatal(err)
		}
	}
	write("a")
	changed := make(chan struct{}, 10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchPublished(ctx, func() { changed <- struct{}{} })
	time.Sleep(150 * time.Millisecond)
	select {
	case <-changed:
		t.Fatal("changed before anything was published")
	default:
	}
	write("b")
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("no change heard of the new snapshot")
	}
}

// On the machine you work from, the snapshot has the sessions of the hosts it mirrors to, each its copy,
// by its kspaces name there when the host has one, else by its label.
func TestHostSessions(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := PublishHosts(map[string]string{"white": "white"}); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	UseHostNames(func(host string) (map[string]string, error) { return names, nil })
	t.Cleanup(func() { UseHostNames(nil) })
	snap, err := readSnapshot(context.Background(), fakeRex(t, "server"))
	if err != nil {
		t.Fatal(err)
	}
	want := snapshot{
		{View: rex.View{SessionID: "server", Label: "server"}},
		{View: rex.View{SessionID: "white", Label: "white"}, Server: "white"},
	}
	if !reflect.DeepEqual(snap, want) {
		t.Errorf("snapshot %+v, want %+v", snap, want)
	}
	l := listingOf(snap, store{}, focusTimes{}, "")
	if want := map[string]string{"server": "server", "white": "white:white"}; !reflect.DeepEqual(l.names, want) {
		t.Errorf("names %q, want %q", l.names, want)
	}
	// Named there since, which is asked about again every little while.
	names["white"] = "homelab"
	hostNames.at["white"] = time.Time{}
	if snap, err = readSnapshot(context.Background(), fakeRex(t, "server")); err != nil {
		t.Fatal(err)
	}
	if got := listingOf(snap, store{}, focusTimes{}, "").names["white"]; got != "white:homelab" {
		t.Errorf("named %q, want white:homelab", got)
	}
	if want := map[string]string{"server": "", "white": "white"}; !reflect.DeepEqual(l.servers, want) {
		t.Errorf("servers %q, want %q", l.servers, want)
	}
}

// While the daemon runs, a fresh snapshot reads this machine's server, and has the other hosts' sessions
// the daemon published last.
func TestReadSnapshotPublishedHosts(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := PublishHosts(map[string]string{"white": "white"}); err != nil {
		t.Fatal(err)
	}
	last := `[{"view": {"session_id": "old"}}, {"view": {"session_id": "w1", "label": "notes"}, "server": "white"}]`
	if err := writeJSON(snapshotFile, published{PID: os.Getpid(), Snapshot: json.RawMessage(last)}); err != nil {
		t.Fatal(err)
	}
	snap, err := readSnapshot(context.Background(), fakeRex(t, "server"))
	if err != nil {
		t.Fatal(err)
	}
	want := snapshot{
		{View: rex.View{SessionID: "server", Label: "server"}},
		{View: rex.View{SessionID: "w1", Label: "notes"}, Server: "white"},
	}
	if !reflect.DeepEqual(snap, want) {
		t.Errorf("snapshot %+v, want %+v", snap, want)
	}
}

// Hiding the sidebar closes this machine's, and leaves another host's to that host's daemon.
func TestToggleLeavesHosts(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := PublishHosts(map[string]string{"white": "white"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	bin := filepath.Join(dir, "rex")
	// A snapshot of one session with a sidebar, on whichever server, and each call logged.
	script := `#!/bin/sh
id=server
for a in "$@"; do [ "$prev" = -S ] && id=$a; prev=$a; done
echo "$*" >> ` + log + `
cat >/dev/null
echo "[{\"view\": {\"session_id\": \"$id\", \"windows\": [{\"window_id\": \"w\", \"layers\": [{\"kind\": \"tiled\", \"blocks\": [{\"block_id\": \"b-$id\", \"label\": \"kspaces\"}]}]}]}}]"
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (Daemon{Client: rex.Client{Bin: bin}}).Toggle(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var closed []string
	for l := range strings.Lines(string(data)) {
		if strings.Contains(l, "block.close") {
			closed = append(closed, strings.TrimSpace(l))
		}
	}
	if want := []string{"--autostart=false api call block.close -"}; !reflect.DeepEqual(closed, want) {
		t.Errorf("closed %q, want %q", closed, want)
	}
}
