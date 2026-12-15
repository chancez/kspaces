package mirror

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/state"
)

// RexSocket is where this host's Rex server listens, as its rex finds it.
func RexSocket() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "rex", "server.sock")
	}
	return ""
}

// LocalRexSocket is where a front end forwards host's Rex server to, over the ssh it forwards its sidebar
// with: rex's own ssh to a host, made again for each call, takes half a second.
func LocalRexSocket(host string) string {
	return filepath.Join("/tmp", "kspaces-"+strconv.Itoa(os.Getuid())+"-rex-"+host+".sock")
}

// Prepare readies Dir for the front end name and is the path its ssh forwards to: a socket of name's left
// by an ssh that did not end cleanly is removed, as the host's sshd would refuse to bind over it. name is
// recorded as a front end of this host's, see Fronts.
func Prepare(name string) (string, error) {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return "", err
	}
	if err := markFront(name); err != nil {
		return "", err
	}
	path := filepath.Join(Dir(), name+".sock")
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return "", fmt.Errorf("%s is forwarded already", path)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return path, nil
}

// frontsDir is where a host records the front ends that mirror their sidebars to it, one empty file each.
func frontsDir() (string, error) {
	dir, err := state.Dir()
	return filepath.Join(dir, "mirror-fronts"), err
}

func markFront(name string) error {
	dir, err := frontsDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), nil, 0o600)
}

// Fronts are the front ends that have mirrored their sidebars to this host: it does not reach them, as
// they reach it, and are what it would be reached from, see docs/rex/mirror.md.
func Fronts() map[string]bool {
	dir, err := frontsDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	fronts := map[string]bool{}
	for _, e := range entries {
		fronts[e.Name()] = true
	}
	return fronts
}

// Forward keeps local, a socket this machine serves, forwarded to host, as dest reaches it with ssh, under
// name, and host's Rex server forwarded here, to LocalRexSocket, until ctx is done: once the link goes, as
// when this machine sleeps, it is made again. kspaces is the kspaces to run there, for Prepare.
func Forward(ctx context.Context, name, host, dest, kspaces, local string) {
	wait := 5 * time.Second
	for ctx.Err() == nil {
		start := time.Now()
		if err := forward(ctx, name, host, dest, kspaces, local); err != nil && ctx.Err() == nil {
			logs.Error("forwarding the sidebar to "+dest, err)
		}
		if time.Since(start) > time.Minute {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		wait = min(2*wait, 2*time.Minute)
	}
}

func forward(ctx context.Context, name, host, dest, kspaces, local string) error {
	opts := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=3"}
	var stderr bytes.Buffer
	prep := sshCommand(ctx, append(opts, dest, kspaces, "mirror", "prepare", name)...)
	prep.Stderr = &stderr
	out, err := prep.Output()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	// The mirror's socket there, then its Rex server's.
	remote, rexSocket, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	args := append(opts, "-N", "-o", "ExitOnForwardFailure=yes", "-o", "StreamLocalBindUnlink=yes", "-R", remote+":"+local)
	if rexSocket != "" {
		args = append(args, "-L", LocalRexSocket(host)+":"+rexSocket)
	}
	stderr.Reset()
	cmd := sshCommand(ctx, append(args, dest)...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// sshCommand runs ssh with args until ctx is done, in a process group of its own, which ctx's end kills: ssh
// hangs up what it starts, such as a ProxyCommand, when it exits, but killed it cannot.
func sshCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return cmd
}
