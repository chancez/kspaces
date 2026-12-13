// Package mirror shows the sidebar of the machine you work from in another host's Rex sessions: that
// machine runs a sidebar in a pty for each one docked there and relays it, over a socket its own ssh
// forwards to the host. The host never connects to it. See docs/rex/mirror.md.
package mirror

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"

	"github.com/chancez/kspaces/internal/logs"
)

// Hello is what an attach says first: the size of its terminal and where it is shown, and what kspaces
// runs for it: the sidebar, else Argv, kspaces' arguments, such as a form's the mirrored sidebar opened,
// in Cwd with Env. Detached runs Argv with no terminal, its output sent back, as a key's action runs. A
// probe asks only whether a sidebar would be served, and is answered without one.
type Hello struct {
	Cols     int      `json:"cols"`
	Rows     int      `json:"rows"`
	Host     string   `json:"host,omitempty"`
	Block    string   `json:"block,omitempty"`
	Argv     []string `json:"argv,omitempty"`
	Cwd      string   `json:"cwd,omitempty"`
	Env      []string `json:"env,omitempty"`
	Detached bool     `json:"detached,omitempty"`
	Probe    bool     `json:"probe,omitempty"`
}

// MirroredEnv names the host a sidebar a front end serves is shown on. AfterEnv is the Unix time before
// which a sidebar does not attach again, after a front end hung up on it at once.
// BlockEnv is the host's block it is shown in, which its snapshot has, see rexkitty.PublishHosts.
const (
	MirroredEnv = "KSPACES_MIRRORED"
	AfterEnv    = "KSPACES_MIRROR_AFTER"
	BlockEnv    = "KSPACES_MIRROR_BLOCK"
)

// MayAttach reports whether this process's sidebar may attach to a front end's: it is none a front end
// serves, and no front end hung up on it lately.
func MayAttach() bool {
	if os.Getenv(MirroredEnv) != "" {
		return false
	}
	after, err := strconv.ParseInt(os.Getenv(AfterEnv), 10, 64)
	return err != nil || time.Now().Unix() >= after
}

// ready is the server's answer to a hello, before the sidebar's screen, so a socket the host's sshd
// accepts for a front end gone is told from one that serves.
const ready = "ready\n"

// The frames an attach sends: input for the pty, and its new size, as two uint16s, columns then rows.
// What the server sends back is the pty's output as it is.
const (
	frameInput  byte = 0
	frameResize byte = 1
)

// Dir is where a host's front ends forward their sockets, one each, by its name.
func Dir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "kspaces", "mirror")
	}
	return filepath.Join(os.TempDir(), "kspaces-"+strconv.Itoa(os.Getuid()), "mirror")
}

// LocalSocket is where a front end serves its sidebars, for its ssh to forward. Short, as macOS caps a
// socket's path at 104 bytes and its temporary directory takes most of them.
func LocalSocket() string {
	return filepath.Join("/tmp", "kspaces-"+strconv.Itoa(os.Getuid())+"-mirror.sock")
}

// Serve serves ln, running for each attach the command command gives in a pty of the attach's size, until
// ln is closed.
func Serve(ln net.Listener, command func(Hello) *exec.Cmd) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go func() {
			if err := serve(c, command); err != nil {
				logs.Error("serving a mirrored sidebar", err)
			}
		}()
	}
}

// serve relays one attach's pty until either side ends: the attach hanging up hangs up on the command.
func serve(c net.Conn, command func(Hello) *exec.Cmd) error {
	defer c.Close()
	r := bufio.NewReader(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		return err
	}
	var h Hello
	if err := json.Unmarshal(line, &h); err != nil {
		return err
	}
	if _, err := io.WriteString(c, ready); err != nil || h.Probe {
		return err
	}
	cmd := command(h)
	if h.Detached {
		cmd.Stdout, cmd.Stderr = c, c
		return cmd.Run()
	}
	f, err := pty.StartWithSize(cmd, size(h.Cols, h.Rows))
	if err != nil {
		return err
	}
	defer f.Close()
	go func() {
		io.Copy(c, f)
		// The command is done: hanging up ends the loop below.
		c.Close()
	}()
	for {
		typ, p, err := readFrame(r)
		if err != nil {
			break
		}
		switch typ {
		case frameInput:
			f.Write(p)
		case frameResize:
			if len(p) == 4 {
				pty.Setsize(f, size(int(binary.BigEndian.Uint16(p)), int(binary.BigEndian.Uint16(p[2:]))))
			}
		}
	}
	cmd.Process.Signal(syscall.SIGHUP)
	return cmd.Wait()
}

func size(cols, rows int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}
}

func readFrame(r *bufio.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	p := make([]byte, binary.BigEndian.Uint32(head[1:]))
	_, err := io.ReadFull(r, p)
	return head[0], p, err
}

func writeFrame(w io.Writer, typ byte, p []byte) error {
	buf := make([]byte, 5, 5+len(p))
	buf[0] = typ
	binary.BigEndian.PutUint32(buf[1:], uint32(len(p)))
	_, err := w.Write(append(buf, p...))
	return err
}

// dial connects to the socket at path, says h, and waits for the server's answer.
func dial(path string, h Hello) (net.Conn, error) {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(h)
	if err == nil {
		_, err = c.Write(append(data, '\n'))
	}
	if err == nil {
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		got := make([]byte, len(ready))
		if _, err = io.ReadFull(c, got); err == nil && string(got) != ready {
			err = fmt.Errorf("mirror at %s said %q", path, got)
		}
		c.SetReadDeadline(time.Time{})
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// Available is a socket in Dir whose front end serves, "" for none: the first by name.
func Available() string {
	entries, err := os.ReadDir(Dir())
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".sock" {
			continue
		}
		path := filepath.Join(Dir(), e.Name())
		if c, err := dial(path, Hello{Probe: true}); err == nil {
			c.Close()
			return path
		}
	}
	return ""
}

// Run has the front end at path run h's Argv detached, see Hello, its output written to out, until it is
// done.
func Run(path string, h Hello, out io.Writer) error {
	h.Detached = true
	c, err := dial(path, h)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = io.Copy(out, c)
	return err
}

// Attach relays this process's terminal to what the front end at path runs for h, until it hangs up. Its
// terminal is raw meanwhile, and its resizes go along.
func Attach(path string, h Hello) error {
	in, out := os.Stdin, os.Stdout
	cols, rows, err := term.GetSize(out.Fd())
	if err != nil {
		return err
	}
	h.Cols, h.Rows = cols, rows
	c, err := dial(path, h)
	if err != nil {
		return err
	}
	defer c.Close()
	if st, err := term.MakeRaw(in.Fd()); err == nil {
		defer term.Restore(in.Fd(), st)
	}
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)
	go func() {
		for range winch {
			if cols, rows, err := term.GetSize(out.Fd()); err == nil {
				p := binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, uint16(cols)), uint16(rows))
				writeFrame(c, frameResize, p)
			}
		}
	}()
	// Input goes on until this process ends: the reader it blocks in is not to be woken, so a sidebar
	// run here after the front end hangs up is run in a process of its own, see the sidebar command.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := in.Read(buf)
			if n > 0 && writeFrame(c, frameInput, slices.Clone(buf[:n])) != nil {
				return
			}
			if err != nil {
				return
			}
		}
	}()
	_, err = io.Copy(out, c)
	return err
}

// Name is this machine's name, up to its first dot: a front end's socket on a host is named after it, and
// an app labels its client with it.
func Name() string {
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	return host
}
