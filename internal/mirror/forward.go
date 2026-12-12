package mirror

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/chancez/kspaces/internal/logs"
)

// Prepare readies Dir for the front end name and is the path its ssh forwards to: a socket of name's left
// by an ssh that did not end cleanly is removed, as the host's sshd would refuse to bind over it.
func Prepare(name string) (string, error) {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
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

// Forward keeps local, a socket this machine serves, forwarded to host, as dest reaches it with ssh, under
// name, until ctx is done: once the link goes, as when this machine sleeps, it is made again. kspaces is the
// kspaces to run there, for Prepare.
func Forward(ctx context.Context, name, dest, kspaces, local string) {
	wait := 5 * time.Second
	for ctx.Err() == nil {
		start := time.Now()
		if err := forward(ctx, name, dest, kspaces, local); err != nil && ctx.Err() == nil {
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

func forward(ctx context.Context, name, dest, kspaces, local string) error {
	opts := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=3"}
	var stderr bytes.Buffer
	prep := exec.CommandContext(ctx, "ssh", append(opts, dest, kspaces, "mirror", "prepare", name)...)
	prep.Stderr = &stderr
	out, err := prep.Output()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	remote := strings.TrimSpace(string(out))
	stderr.Reset()
	cmd := exec.CommandContext(ctx, "ssh", append(opts, "-N", "-o", "ExitOnForwardFailure=yes", "-R", remote+":"+local, dest)...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
