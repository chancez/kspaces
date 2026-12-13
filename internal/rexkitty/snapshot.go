package rexkitty

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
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
	// Server is the host whose Rex server has the session, "" for this machine's, see hostServers, and
	// Name its kspaces name there, see UseHostNames.
	Server string `json:"server,omitempty"`
	Name   string `json:"name,omitempty"`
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

// readSnapshot asks the server for a snapshot, in one script. The other hosts' sessions are the ones the
// daemon published last, while it runs: it publishes again on each change they report, and asking them
// takes longer than this machine's.
func readSnapshot(ctx context.Context, c rex.Client) (snapshot, error) {
	var p published
	if err := readJSON(snapshotFile, &p); err != nil || p.PID <= 0 || !alive(p.PID) || c.Server != "" {
		s, _, err := fetchSnapshot(ctx, c)
		return s, err
	}
	s, err := serverSnapshot(ctx, c)
	if err != nil {
		return nil, err
	}
	var last snapshot
	if err := json.Unmarshal(p.Snapshot, &last); err == nil {
		for _, hs := range last {
			if hs.Server != "" {
				s = append(s, hs)
			}
		}
	}
	return s, nil
}

// fetchSnapshot is readSnapshot, and the snapshot as JSON, to publish. On the machine you work from it has
// the sessions of the hosts it mirrors its sidebar to too, see hostServers; a host that does not answer is
// left out.
func fetchSnapshot(ctx context.Context, c rex.Client) (snapshot, []byte, error) {
	s, err := serverSnapshot(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	if c.Server == "" {
		servers := hostServers()
		hosts := slices.Sorted(maps.Keys(servers))
		got := make([]snapshot, len(hosts))
		var wg sync.WaitGroup
		for i, host := range hosts {
			wg.Go(func() {
				hc := c
				hc.Server = servers[host]
				ctx, cancel := context.WithTimeout(ctx, hostWait)
				defer cancel()
				hs, err := serverSnapshot(ctx, hc)
				if err != nil {
					logs.Debug("reading the sessions of "+host, "err", err)
				}
				names := hostNames.of(host, hs)
				for j := range hs {
					hs[j].Server, hs[j].Name = host, names[hs[j].View.SessionID]
				}
				got[i] = hs
			})
		}
		wg.Wait()
		for _, hs := range got {
			s = append(s, hs...)
		}
	}
	data, err := json.Marshal(s)
	return s, data, err
}

// hostWait is how long a snapshot waits for another host's server.
const hostWait = 3 * time.Second

// serverSnapshot is the snapshot of c's server alone.
func serverSnapshot(ctx context.Context, c rex.Client) (snapshot, error) {
	var raw any
	if err := c.Script(ctx, snapshotLua, struct{}{}, &raw); err != nil {
		return nil, err
	}
	return decodeSnapshot(raw)
}

// hostNames are the kspaces names of the hosts' Rex sessions, as UseHostNames asks for them.
var hostNames = &namesCache{byHost: map[string]map[string]string{}, seen: map[string]map[string]bool{}, at: map[string]time.Time{}}

// namesCache keeps the names of each host's sessions, asking again once a session it has not seen is
// there, or every namesEvery, as a session is named once it is made, and renamed seldom.
type namesCache struct {
	mu     sync.Mutex
	ask    func(host string) (map[string]string, error)
	byHost map[string]map[string]string
	seen   map[string]map[string]bool
	at     map[string]time.Time
}

const namesEvery = 30 * time.Second

// UseHostNames has the machine you work from ask ask for the kspaces names of a host's Rex sessions, which
// the host keeps: a label is what `rex session rename` changes.
func UseHostNames(ask func(host string) (map[string]string, error)) {
	hostNames.mu.Lock()
	defer hostNames.mu.Unlock()
	hostNames.ask = ask
}

func (c *namesCache) of(host string, snap snapshot) map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ask == nil {
		return nil
	}
	names := c.byHost[host]
	stale := time.Since(c.at[host]) > namesEvery
	for _, s := range snap {
		if !c.seen[host][s.View.SessionID] {
			stale = true
		}
	}
	if !stale {
		return names
	}
	got, err := c.ask(host)
	if err != nil {
		logs.Debug("asking "+host+" for its sessions' names", "err", err)
		return names
	}
	seen := map[string]bool{}
	for _, s := range snap {
		seen[s.View.SessionID] = true
	}
	c.byHost[host], c.seen[host], c.at[host] = got, seen, time.Now()
	return got
}

// hostsFile names the hosts whose Rex servers the snapshot has, see PublishHosts.
const hostsFile = "hosts.json"

// PublishHosts has the snapshot of each kspaces process here have the sessions of hosts' Rex servers too,
// each server's address by its host's name, as the machine you work from does with the hosts it mirrors
// its sidebar to; nil for none.
func PublishHosts(hosts map[string]string) error {
	return writeJSON(hostsFile, hosts)
}

// hostServers are the hosts PublishHosts named, and their servers' addresses.
func hostServers() map[string]string {
	var hosts map[string]string
	_ = readJSON(hostsFile, &hosts)
	return hosts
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
	// The block each host's session last had focused: the daemon records this machine's, see Daemon.Run.
	focused := map[string]string{}
	publish := func() {
		mu.Lock()
		defer mu.Unlock()
		snap, data, err := fetchSnapshot(ctx, c)
		if err == nil {
			touchHosts(snap, focused)
		}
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
	// Each host's events too, once it is named.
	go func() {
		watching := map[string]bool{}
		for {
			for host, addr := range hostServers() {
				if !watching[host] {
					watching[host] = true
					hc := c
					hc.Server = addr
					go watchEvents(ctx, hc, publish, nil)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(publishEvery):
			}
		}
	}()
	watchEvents(ctx, c, publish, nil)
}

// touchHosts records as focused now each block of another host's session in snap that the session has
// newly focused, as the daemon does for this machine's, by its session in focused.
func touchHosts(snap snapshot, focused map[string]string) {
	var touched []string
	for _, s := range snap {
		if s.Server == "" {
			continue
		}
		w := s.View.Window(s.View.ActiveWindowID)
		if w == nil || w.FocusedID == "" || focused[s.View.SessionID] == w.FocusedID {
			continue
		}
		focused[s.View.SessionID] = w.FocusedID
		touched = append(touched, w.FocusedID)
	}
	if len(touched) == 0 {
		return
	}
	if err := updateFocus(func(t focusTimes) {
		for _, b := range touched {
			t[b] = now()
		}
	}); err != nil {
		logs.Error("writing focus times", err)
	}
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
