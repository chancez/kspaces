package rexkitty

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/rex"
	"golang.org/x/sys/unix"
)

//go:embed snapshot.lua
var snapshotLua string

// snapshot is every session of a Rex server, and what its terminals report.
type snapshot []snapSession

type snapSession struct {
	View   rex.View             `json:"view"`
	Blocks map[string]snapBlock `json:"blocks"`
}

// snapBlock is what a terminal reports: its directory, title, processes and program status.
type snapBlock struct {
	Pwd *struct {
		Pwd string `json:"pwd"`
	} `json:"pwd"`
	Title *struct {
		Title string `json:"title"`
	} `json:"title"`
	Process *struct {
		Child      *process `json:"child"`
		Foreground *process `json:"foreground"`
	} `json:"process"`
	Status *struct {
		Records []statusRecord `json:"records"`
	} `json:"status"`
}

type process struct {
	PID    int    `json:"pid"`
	Name   string `json:"name"`
	Argv0  string `json:"argv0"`
	Script string `json:"script"`
	Path   string `json:"path"`
	Cwd    string `json:"cwd"`
}

// statusRecord is a program status record as Rex reports it.
type statusRecord struct {
	ID        string    `json:"id"`
	State     string    `json:"state"`
	Kind      string    `json:"kind"`
	Progress  *int      `json:"progress"`
	App       string    `json:"effective_app"`
	Title     string    `json:"title"`
	Msg       string    `json:"msg"`
	UpdatedAt time.Time `json:"updated_at"`
}

// readSnapshot asks the server for a snapshot, in one script.
func readSnapshot(ctx context.Context, c rex.Client) (snapshot, error) {
	s, _, err := fetchSnapshot(ctx, c)
	return s, err
}

// fetchSnapshot is readSnapshot, and the snapshot as JSON, to publish.
func fetchSnapshot(ctx context.Context, c rex.Client) (snapshot, []byte, error) {
	var raw any
	if err := c.Script(ctx, snapshotLua, struct{}{}, &raw); err != nil {
		return nil, nil, err
	}
	data, err := json.Marshal(nullEmpty(raw))
	if err != nil {
		return nil, nil, err
	}
	var s snapshot
	err = json.Unmarshal(data, &s)
	return s, data, err
}

// decodeSnapshot reads what the script returned. Lua has one kind of table, so an empty list comes back as
// {}, which would not decode as a slice: every empty object goes as null first, which decodes as nothing
// into a slice, a map and a struct alike.
func decodeSnapshot(raw any) (snapshot, error) {
	data, err := json.Marshal(nullEmpty(raw))
	if err != nil {
		return nil, err
	}
	var s snapshot
	err = json.Unmarshal(data, &s)
	return s, err
}

// snapshotFile is the snapshot the daemon published last, see publishSnapshots.
const snapshotFile = "snapshot.json"

// published is the snapshot file: the daemon that wrote it, and its snapshot.
type published struct {
	PID      int             `json:"pid"`
	Snapshot json.RawMessage `json:"snapshot"`
}

// latestSnapshot is the snapshot the daemon published last, while that daemon runs, else one read now.
// Reading the server attaches to every session, which a phone showing one reads its screen again for: the
// sidebars, polling, read what the daemon reads once a change.
func latestSnapshot(ctx context.Context, c rex.Client) (snapshot, error) {
	var p published
	if err := readJSON(snapshotFile, &p); err == nil && p.PID > 0 && alive(p.PID) {
		var s snapshot
		if err := json.Unmarshal(p.Snapshot, &s); err == nil {
			return s, nil
		}
	}
	return readSnapshot(ctx, c)
}

// alive says whether the process pid runs.
func alive(pid int) bool {
	err := unix.Kill(pid, 0)
	return pid == os.Getpid() || err == nil || errors.Is(err, unix.EPERM)
}

// publishSnapshots publishes a snapshot now, then again after each change Rex reports, and every
// publishEvery, until ctx is done. One the same as the last is not written again, so the sidebars do not
// list it again.
func publishSnapshots(ctx context.Context, c rex.Client) {
	var mu sync.Mutex
	var last []byte
	publish := func() {
		mu.Lock()
		defer mu.Unlock()
		_, data, err := fetchSnapshot(ctx, c)
		if err == nil && bytes.Equal(data, last) {
			return
		}
		if err == nil {
			err = writeJSON(snapshotFile, published{PID: os.Getpid(), Snapshot: data})
		}
		if err != nil {
			if ctx.Err() == nil {
				logs.Error("publishing the snapshot", err)
			}
			return
		}
		last = data
	}
	publish()
	go func() {
		t := time.NewTicker(publishEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				publish()
			}
		}
	}()
	watchEvents(ctx, c, publish, nil)
}

// publishEvery is how often the daemon publishes a snapshot with no change reported, for what Rex reports
// no event of.
const publishEvery = 5 * time.Second

func nullEmpty(v any) any {
	switch v := v.(type) {
	case map[string]any:
		if len(v) == 0 {
			return nil
		}
		for k, e := range v {
			v[k] = nullEmpty(e)
		}
	case []any:
		for i, e := range v {
			v[i] = nullEmpty(e)
		}
	}
	return v
}
