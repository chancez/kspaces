package cli

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/mirror"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/rexkitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui"
)

func (a *app) mirrorCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "mirror",
		Short:  "Show the sidebar of the machine you work from in this host's Rex sessions, see docs/rex/mirror.md",
		Hidden: true,
	}
	var front, cwd string
	var env []string
	run := &cobra.Command{
		Use:   "run --front NAME [--cwd DIR] [--env K=V]... -- ARGS...",
		Short: "Run kspaces ARGS on the front end NAME, relayed to this terminal, as a form its mirrored sidebar opens",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := filepath.Join(mirror.Dir(), front+".sock")
			err := mirror.Attach(path, mirror.Hello{Host: mirror.Name(), Block: os.Getenv("REX_BLOCK"), Argv: args, Cwd: cwd, Env: env})
			if err != nil {
				// The float closes with this process: say why before it does.
				fmt.Fprintf(a.stdout, "kspaces on %s: %v\n\n[press enter]", front, err)
				bufio.NewReader(os.Stdin).ReadString('\n')
			}
			return err
		},
	}
	run.Flags().StringVar(&front, "front", "", "the front end's `NAME`")
	run.Flags().StringVar(&cwd, "cwd", "", "the directory there to run in")
	run.Flags().StringArrayVar(&env, "env", nil, "a variable to run with, `K=V`")
	cmd.AddCommand(run)
	cmd.AddCommand(&cobra.Command{
		Use:   "prepare NAME",
		Short: "Ready the socket the front end NAME forwards here, and print its path, then the Rex server's",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := mirror.Prepare(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintln(a.stdout, path)
			fmt.Fprintln(a.stdout, mirror.RexSocket())
			return nil
		},
	})
	return cmd
}

// runSidebar runs the sidebar: on Rex, the front end's, mirrored, while one forwards a socket here, else
// this host's own. Once the front end hangs up, this host's runs in a new process, as the attach's input
// reader cannot be stopped; a front end that hung up at once is not attached to again for a while.
func runSidebar(ctx context.Context) error {
	if !rexkitty.Active() || !mirror.MayAttach() {
		return tui.RunSidebar(ctx)
	}
	path := mirror.Available()
	if path == "" {
		return tui.RunSidebar(ctx)
	}
	start := time.Now()
	if err := mirror.Attach(path, mirror.Hello{Host: mirror.Name(), Block: os.Getenv("REX_BLOCK")}); err != nil {
		logs.Error("attaching to the mirrored sidebar", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, mirror.AfterEnv+"=") })
	if time.Since(start) < 10*time.Second {
		env = append(env, mirror.AfterEnv+"="+strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10))
	}
	return syscall.Exec(exe, os.Args, env)
}

// serveMirror has this machine, once an app runs on it, serve its sidebar to each host the config names, see
// mirror, until ctx is done.
func serveMirror(ctx context.Context, exe string) {
	name := mirror.Name()
	// What a daemon before this one published, which may have been a front end then.
	if err := rexkitty.PublishHosts(nil); err != nil {
		logs.Error("publishing the hosts mirrored to", err)
	}
	for !runsApp(ctx, name) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
	cfg, err := config.Load()
	if err != nil {
		logs.Error("loading the config to mirror the sidebar", err)
		return
	}
	path := mirror.LocalSocket()
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		logs.Error("serving the mirrored sidebar", err)
		return
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	go mirror.Serve(ln, func(h mirror.Hello) *exec.Cmd {
		args := []string{"sidebar"}
		if len(h.Argv) > 0 {
			args = h.Argv
		}
		cmd := exec.Command(exe, args...)
		cmd.Dir = h.Cwd
		cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
			return strings.HasPrefix(kv, "REX_BLOCK=") || strings.HasPrefix(kv, "REX_SESSION=")
		}), config.TerminalEnv+"=rex", mirror.MirroredEnv+"="+h.Host, mirror.BlockEnv+"="+h.Block, "TERM=xterm-256color")
		cmd.Env = append(cmd.Env, h.Env...)
		return cmd
	})
	// The names of their sessions, which they keep, through their kspaces servers, one link each.
	servers := map[string]spaces.Host{}
	for host := range cfg.Hosts {
		if host == name {
			continue
		}
		h, hangUp, err := spaces.HostOf(cfg, host)
		if err != nil {
			logs.Error("reaching "+host+" for its sessions' names", err)
			continue
		}
		defer hangUp()
		servers[host] = h
	}
	rexkitty.UseHostNames(func(host string) (map[string]string, error) {
		h, ok := servers[host]
		if !ok {
			return nil, fmt.Errorf("no server of %s", host)
		}
		return h.RexNames()
	})
	hosts := map[string]string{}
	for host, h := range cfg.Hosts {
		if host != name {
			hosts[host] = "unix://" + mirror.LocalRexSocket(host)
			go mirror.Forward(ctx, name, host, h.Destination(host), h.Command(), path)
		}
	}
	// Their sessions are listed here too, as their copies, through the Rex servers forwarded here, see
	// rexkitty.PublishHosts.
	if err := rexkitty.PublishHosts(hosts); err != nil {
		logs.Error("publishing the hosts mirrored to", err)
	}
	<-ctx.Done()
	if err := rexkitty.PublishHosts(nil); err != nil {
		logs.Error("publishing the hosts mirrored to", err)
	}
}

// runsApp reports whether a Rex app runs on this machine, name: one whose client this host's server has,
// labeled with it. Another machine's app, as a host's server has one, is labeled with its own.
func runsApp(ctx context.Context, name string) bool {
	apps, err := rex.Client{}.Apps(ctx)
	return err == nil && slices.ContainsFunc(apps, func(a rex.App) bool { return a.Label == name })
}
