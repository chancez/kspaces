package mirror

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A front end runs the command for each attach in a pty of its size, relaying input, resizes and output,
// and answers a probe without running it.
func TestServe(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "km")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var hellos []Hello
	go Serve(ln, func(h Hello) *exec.Cmd {
		hellos = append(hellos, h)
		return exec.Command("/bin/sh", "-c", `stty size; read line; stty size; echo "got $line"`)
	})

	probe, err := dial(path, Hello{Probe: true})
	if err != nil {
		t.Fatal(err)
	}
	if rest, _ := io.ReadAll(probe); len(rest) != 0 {
		t.Errorf("a probe got %q", rest)
	}
	probe.Close()

	c, err := dial(path, Hello{Cols: 30, Rows: 40, Host: "white", Block: "block:1"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(c)
	first, err := r.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(c, frameResize, binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, 50), 20)); err != nil {
		t.Fatal(err)
	}
	if err := writeFrame(c, frameInput, []byte("hi\r")); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(r)
	var lines []string
	for l := range strings.Lines(first + string(rest)) {
		lines = append(lines, strings.TrimSpace(l))
	}
	// The pty echoes the line typed before the command reads it.
	if want := []string{"40 30", "hi", "20 50", "got hi"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("output %q, want %q", lines, want)
	}
	if want := []Hello{{Cols: 30, Rows: 40, Host: "white", Block: "block:1"}}; !reflect.DeepEqual(hellos, want) {
		t.Errorf("hellos %+v, want %+v", hellos, want)
	}
}

// A socket left by an ssh that did not end cleanly is removed; one that answers is not. Each front end is
// recorded.
func TestPrepare(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "km")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stale := filepath.Join(Dir(), "dune.sock")
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	live, err := net.Listen("unix", filepath.Join(Dir(), "other.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	got, err := Prepare("dune")
	if err != nil || got != stale {
		t.Errorf("Prepare(dune) = %q, %v, want %q", got, err, stale)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the stale socket is still there: %v", err)
	}
	if _, err := Prepare("other"); err == nil {
		t.Error("Prepare(other) took a socket that answers")
	}
	if got, want := Fronts(), map[string]bool{"dune": true, "other": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("Fronts() = %v, want %v", got, want)
	}
}

// A detached run has no terminal: the command's output comes back as it is, and it ends with the command.
func TestRun(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "km")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go Serve(ln, func(h Hello) *exec.Cmd {
		return exec.Command("/bin/sh", append([]string{"-c", `[ -t 1 ] && echo tty; echo "$0 $*"`}, h.Argv...)...)
	})
	var out strings.Builder
	if err := Run(path, Hello{Argv: []string{"rex", "run", "--", "recent"}}, &out); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "rex run -- recent\n"; got != want {
		t.Errorf("output %q, want %q", got, want)
	}
}
