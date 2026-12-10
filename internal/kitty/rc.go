package kitty

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/term"
)

// rcVersion is the kitty version the commands sent by rcDirect are written for; kitty refuses a command
// from a newer one.
var rcVersion = []int{0, 51, 0}

// rcDirect sends the remote control command cmd, with payload, to kitty's socket in KITTY_LISTEN_ON itself,
// as kitten would, which saves starting kitten: tens of milliseconds a command. Only a unix socket without a
// password; anything else is an error, for the caller to run kitten instead.
func rcDirect(cmd string, payload any) error {
	addr, ok := strings.CutPrefix(os.Getenv("KITTY_LISTEN_ON"), "unix:")
	if !ok || addr == "" {
		return errors.New("kitty is not listening on a unix socket")
	}
	conn, err := net.DialTimeout("unix", addr, time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	body, err := json.Marshal(map[string]any{"cmd": cmd, "version": rcVersion, "no_response": false, "payload": payload})
	if err != nil {
		return err
	}
	if _, err := conn.Write(append(append([]byte("\x1bP@kitty-cmd"), body...), "\x1b\\"...)); err != nil {
		return err
	}
	raw, err := bufio.NewReader(conn).ReadBytes('\\')
	if err != nil {
		return err
	}
	raw = bytes.TrimSuffix(bytes.TrimPrefix(raw, []byte("\x1bP@kitty-cmd")), []byte("\x1b\\"))
	var resp struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("reading kitty's answer to %s: %w", cmd, err)
	}
	if !resp.OK {
		return fmt.Errorf("kitty @ %s: %s", cmd, resp.Error)
	}
	return nil
}

// ShowFloat changes the floating window id's settings, in --float-spec's syntax, and with focus gives it
// the keyboard, which shows it when hidden. It talks to kitty's socket itself, see rcDirect, and runs
// kitten where it cannot.
func ShowFloat(id term.ID, spec string, focus bool) error {
	match := "id:" + id
	if err := rcDirect("set-float-spec", map[string]any{"match": match, "settings": strings.Fields(spec)}); err != nil {
		logs.Debug("set-float-spec through kitten", "err", err)
		if err := SetFloatSpec(id, spec); err != nil {
			return err
		}
	}
	if !focus {
		return nil
	}
	acted.Store(true)
	if err := rcDirect("focus-window", map[string]any{"match": match}); err != nil {
		logs.Debug("focus-window through kitten", "err", err)
		return FocusWindow(id)
	}
	return nil
}

// FloatHidden reports whether kitty has the floating window id hidden. It runs kitten: rcDirect cannot read
// ls's answer.
func FloatHidden(id term.ID) (bool, error) {
	_, err := kitten("ls", "--match", "id:"+id+" and state:hidden")
	if err != nil && strings.Contains(err.Error(), "No matching windows") {
		return false, nil
	}
	return err == nil, err
}

// SetFloatSpec changes the floating window id's settings, in --float-spec's syntax, as set-float-spec does.
func SetFloatSpec(id term.ID, spec string) error {
	_, err := kitten("set-float-spec", "--match", "id:"+id, spec)
	return err
}

// Knows reports whether this kitty's remote control has the command name, as its kitten, kitty's own, says:
// set-float-spec for floating windows, set-session for moving windows between sessions. kitten answers for
// the command's help without asking kitty.
func Knows(name string) bool {
	return exec.Command(kittenPath(), "@", name, "--help").Run() == nil
}
