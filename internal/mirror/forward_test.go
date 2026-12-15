package mirror

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Ending a forward ends what its ssh started, as its ProxyCommand: ssh, killed, cannot hang it up.
func TestForwardEndsProxy(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	script := "#!/bin/sh\ncase \"$*\" in *prepare*) echo /remote.sock; exit ;; esac\n" +
		"sleep 300 </dev/null >/dev/null 2>&1 & echo $! > " + pidFile + "\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- forward(ctx, "front", "white", "white", "kspaces", filepath.Join(dir, "local.sock")) }()
	var pid int
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		var err error
		if pid, err = strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the fake ssh did not start its proxy")
		}
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	cancel()
	<-done
	// Once dead the proxy is reparented and reaped, which takes a moment.
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the proxy outlived ssh")
		}
	}
}
