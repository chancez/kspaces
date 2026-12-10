package rexkitty

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/rex"
)

// fakeRex is a rex whose scripts return the snapshot of the one session id.
func fakeRex(t *testing.T, id string) rex.Client {
	bin := filepath.Join(t.TempDir(), "rex")
	script := "#!/bin/sh\ncat >/dev/null\necho '[{\"view\": {\"session_id\": \"" + id + "\"}}]'\n"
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
	if got, want := p, (published{PID: os.Getpid(), Snapshot: json.RawMessage(`[{"view":{"session_id":"server"}}]`)}); !reflect.DeepEqual(got, want) {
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
