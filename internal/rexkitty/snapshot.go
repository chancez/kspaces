package rexkitty

import (
	"context"
	_ "embed"
	"encoding/json"
	"time"

	"github.com/chancez/kspaces/internal/rex"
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
	var raw any
	if err := c.Script(ctx, snapshotLua, struct{}{}, &raw); err != nil {
		return nil, err
	}
	return decodeSnapshot(raw)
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
