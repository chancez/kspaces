package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/state"
)

// startWait is how long a client waits for the server it started to listen.
const startWait = 5 * time.Second

// SocketPath is where this host's server listens: in the runtime directory, named after what decides the
// host data, the config's file, the environments it reads and the state directory, so a sandbox with its
// own config or state has a server of its own.
func SocketPath() (string, error) {
	cfg, err := config.FilePath()
	if err != nil {
		return "", err
	}
	st, err := state.Dir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(cfg + "\x00" + os.Getenv("KSPACES_ENV") + "\x00" + st))
	return filepath.Join(state.RuntimeDir(), "server-"+hex.EncodeToString(sum[:8])+".sock"), nil
}

// Listen listens on the socket at path, once it holds the lock beside it, so one server listens there at a
// time, and the state directory's, so one server keeps a state directory's spaces and layouts at a time,
// see Holder. ErrRunning when another holds the socket's, an OtherServer the state directory's. unlock
// releases both, after the listener is closed.
func Listen(path string) (ln net.Listener, unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, nil, err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil, ErrRunning
		}
		return nil, nil, err
	}
	held, err := holdState(path)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	// A socket left by a server that did not get to remove it.
	os.Remove(path)
	ln, err = net.Listen("unix", path)
	if err != nil {
		held.Close()
		lock.Close()
		return nil, nil, err
	}
	return ln, func() { held.Close(); lock.Close() }, nil
}

// Holder is the server that holds a state directory: the socket it listens at, and the environment it
// was started in, which decide the socket, see SocketPath.
type Holder struct {
	Socket string `json:"socket"`
	Env    string `json:"env,omitempty"`
	Config string `json:"config,omitempty"`
	PID    int    `json:"pid"`
}

// OtherServer is a state directory another server holds, listening at another socket than this kspaces
// would: started in another environment, so the two would each keep the directory's spaces as their own.
type OtherServer struct{ Holder Holder }

func (e *OtherServer) Error() string {
	return fmt.Sprintf("a kspaces server already keeps this state directory, pid %d at %s, started with KSPACES_ENV=%q and config %s: "+
		"run kspaces with the same, or stop that server", e.Holder.PID, e.Holder.Socket, e.Holder.Env, e.Holder.Config)
}

// stateLock is the state directory's lock, which the server holding it writes itself into.
func stateLock() (string, error) {
	dir, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "server.lock"), nil
}

// holdState takes the state directory's lock for the server listening at socket, and says so in it; an
// OtherServer when another holds it.
func holdState(socket string) (*os.File, error) {
	path, err := stateLock()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			h, _ := stateHolder()
			return nil, &OtherServer{Holder: h}
		}
		return nil, err
	}
	cfg, _ := config.FilePath()
	b, _ := json.Marshal(Holder{Socket: socket, Env: os.Getenv("KSPACES_ENV"), Config: cfg, PID: os.Getpid()})
	if err := f.Truncate(0); err == nil {
		f.WriteAt(b, 0)
	}
	return f, nil
}

// stateHolder is the server holding the state directory, ok false when none does.
func stateHolder() (Holder, bool) {
	path, err := stateLock()
	if err != nil {
		return Holder{}, false
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0o600)
	if err != nil {
		return Holder{}, false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		// Nobody holds it.
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return Holder{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Holder{}, false
	}
	var h Holder
	if json.Unmarshal(b, &h) != nil {
		return Holder{}, false
	}
	return h, true
}

// ErrRunning is another server listening.
var ErrRunning = errors.New("a kspaces server is already running")

// NewLocal is a client of this host's server, at the socket path, which it starts with kspaces' binary
// exe when it is not running, and replaces when it speaks an older protocol.
func NewLocal(path, exe, version string) *Client {
	c := NewClient(func() (io.ReadWriteCloser, error) { return DialLocal(path, exe) }, version)
	c.replace = func(_ *Client, cn *clientConn) error {
		if err := cn.call(methodExit, struct{}{}, nil); err != nil {
			return err
		}
		cn.close(errGone)
		return waitUnlocked(path)
	}
	return c
}

// DialLocal connects to the socket at path, starting the server with exe first when nothing listens.
func DialLocal(path, exe string) (io.ReadWriteCloser, error) {
	if conn, err := net.Dial("unix", path); err == nil {
		return conn, nil
	}
	// Another server keeps the state directory, at another socket: a second would undo its edits.
	if h, ok := stateHolder(); ok && h.Socket != path {
		return nil, &OtherServer{Holder: h}
	}
	if err := start(exe); err != nil {
		return nil, fmt.Errorf("starting the kspaces server: %w", err)
	}
	deadline := time.Now().Add(startWait)
	for {
		conn, err := net.Dial("unix", path)
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("the kspaces server did not start: %w", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// start runs `exe server` in a session of its own, so it outlives the process that started it and the
// terminal it runs in. Its output goes to the log, through logs.
func start(exe string) error {
	devnull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer devnull.Close()
	cmd := exec.Command(exe, "server")
	cmd.Env = serverEnv(os.Environ())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devnull, devnull, devnull
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Reaped by whoever adopts it once this process exits; until then, in the background.
	go cmd.Wait()
	return nil
}

// terminalVars are what says which terminal a process runs in, and where in it: the server is every
// terminal's, so it has none of them, whichever terminal's process starts it.
var terminalVars = []string{"KSPACES_TERMINAL", "KSPACES_REX_FOCUS", "KSPACES_REX_NOSHOW", "REX_BLOCK", "REX_SESSION", "KITTY_WINDOW_ID"}

// serverEnv is environ without terminalVars.
func serverEnv(environ []string) []string {
	return slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(terminalVars, name)
	})
}

// waitUnlocked waits until no server holds the lock beside the socket at path.
func waitUnlocked(path string) error {
	deadline := time.Now().Add(startWait)
	for {
		lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return err
		}
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		lock.Close()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("the old kspaces server did not exit")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
