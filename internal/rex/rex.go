// Package rex has kspaces run on the Rex terminal. Its Client talks to Rex's server through its command
// line, `rex api call` for its control API and `rex events` for what happens in its sessions; its Terminal
// is Rex as a term.Terminal, its sessions, tabs and blocks as kspaces' sessions, tabs and panes; its Daemon
// docks the sidebar and keeps what Rex does not. See docs/rex/port.md.
package rex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// Client runs the rex command line.
type Client struct {
	// Bin is the rex program, "rex" when empty.
	Bin string
	// Server is the server to connect to, by label or address, "" for this machine's.
	Server string
}

func (c Client) cmd(ctx context.Context, args ...string) *exec.Cmd {
	if c.Server != "" {
		args = append([]string{"-S", c.Server}, args...)
	}
	// rex starts a server when none runs, which a daemon outliving its server would do with whatever
	// rex it found, an older one than the app's after an update.
	args = append([]string{"--autostart=false"}, args...)
	bin := c.Bin
	if bin == "" {
		bin = "rex"
	}
	return exec.CommandContext(ctx, bin, args...)
}

// untargeted is cmd without the block and session it would inherit: `rex do` targets those, and fails on
// a block that has closed, as the sidebar that started a remove has once the remove closes its session.
func untargeted(cmd *exec.Cmd) *exec.Cmd {
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "REX_BLOCK=") || strings.HasPrefix(kv, "REX_SESSION=")
	})
	return cmd
}

// Call calls method with in as its arguments, and decodes its result into out unless out is nil.
func (c Client) Call(ctx context.Context, method string, in, out any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	cmd := c.cmd(ctx, "api", "call", method, "-")
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	res, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("rex %s: %w: %s", method, err, strings.TrimSpace(stderr.String()))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(res, out)
}

// Do has the app client perform its action name with args, as `rex -C client do`. It needs Remote Control
// on in the app.
func (c Client) Do(ctx context.Context, client, name string, args map[string]string) error {
	argv := []string{"-C", client, "do", name}
	for _, k := range slices.Sorted(maps.Keys(args)) {
		argv = append(argv, k+"="+args[k])
	}
	out, err := untargeted(c.cmd(ctx, argv...)).CombinedOutput()
	if err != nil {
		return fmt.Errorf("rex do %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Script runs the Lua script src in the server, as `rex do -`, with args as rex.args, and decodes what it
// returns into out.
func (c Client) Script(ctx context.Context, src string, args, out any) error {
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	cmd := untargeted(c.cmd(ctx, "do", "-", "--json", "--args", string(data)))
	cmd.Stdin = strings.NewReader(src)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	res, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("rex do: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return json.Unmarshal(res, out)
}

// Sessions lists the server's sessions.
func (c Client) Sessions(ctx context.Context) ([]SessionRef, error) {
	var res struct {
		Sessions []SessionRef `json:"sessions"`
	}
	err := c.Call(ctx, "session.list", struct{}{}, &res)
	return res.Sessions, err
}

// View is the session's windows and their layouts.
func (c Client) View(ctx context.Context, session string) (View, error) {
	var v View
	err := c.Call(ctx, "session.view", map[string]string{"session_id": session}, &v)
	return v, err
}

// AppClient is the ID of the first connected Rex app, the one Do should ask, "" for none.
func (c Client) AppClient(ctx context.Context) (string, error) {
	apps, err := c.Apps(ctx)
	if err != nil || len(apps) == 0 {
		return "", err
	}
	return apps[0].ID, nil
}

// App is a connected Rex app's client: its ID, and its label, the name of the machine the app runs on.
type App struct {
	ID    string
	Label string
}

// Apps are the connected Rex apps' clients, in the order they connected.
func (c Client) Apps(ctx context.Context) ([]App, error) {
	var res struct {
		Clients []struct {
			ID   string `json:"client_id"`
			Info struct {
				Kind  string `json:"kind"`
				Name  string `json:"name"`
				Label string `json:"label"`
			} `json:"info"`
			State string `json:"connection_state"`
		} `json:"clients"`
	}
	if err := c.Call(ctx, "client.list", struct{}{}, &res); err != nil {
		return nil, err
	}
	var apps []App
	for _, cl := range res.Clients {
		if cl.Info.Kind == "app" && cl.Info.Name == "Rex" && cl.State == "connected" {
			apps = append(apps, App{ID: cl.ID, Label: cl.Info.Label})
		}
	}
	return apps, nil
}

// Event is one line of `rex events --json`: a session's event, or a block's inside one.
type Event struct {
	Type    string `json:"type"`
	Payload struct {
		SessionID string `json:"session_id"`
		Event     struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		} `json:"event"`
	} `json:"payload"`
	// Raw is the payload undecoded, for a server event's own fields, such as session_created's session.
	Raw json.RawMessage `json:"-"`
}

// Name is the event's own type: a session event's, such as active_window_changed, or a block event's name,
// such as program_status_changed.
func (e Event) Name() string {
	if e.Payload.Event.Type == "block_event" {
		var b BlockEvent
		if json.Unmarshal(e.Payload.Event.Payload, &b) == nil {
			return b.Name
		}
	}
	if e.Payload.Event.Type != "" {
		return e.Payload.Event.Type
	}
	return e.Type
}

// BlockEvent is the payload of a block_event.
type BlockEvent struct {
	BlockID string          `json:"block_id"`
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload"`
}

// Events streams every session's events until ctx is done or the stream ends, when the channel closes.
func (c Client) Events(ctx context.Context) (<-chan Event, error) {
	cmd := c.cmd(ctx, "events", "--all", "--json")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ch := make(chan Event, 64)
	go func() {
		defer close(ch)
		defer cmd.Wait()
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			var e Event
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue
			}
			var raw struct {
				Payload json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(sc.Bytes(), &raw) == nil {
				e.Raw = raw.Payload
			}
			select {
			case ch <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch, nil
}
