package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/spaces"
)

// What creates a worktree without the form needs --yes, and a command line after -- a word.
func TestNewNeedsYes(t *testing.T) {
	var got []string
	for _, args := range [][]string{
		{"new", "--branch", "fix"},
		{"new", "--background"},
		{"new", "--", "ls"},
		{"new", "--yes", "--"},
		{"new", "--yes", "--command", "claude", "--", "ls"},
	} {
		var out bytes.Buffer
		cmd := (&app{stdout: &out, stderr: &out}).rootCommand()
		cmd.SetArgs(args)
		got = append(got, cmd.ExecuteContext(context.Background()).Error())
	}
	want := []string{
		"--branch, --dir, --layout, --command, --input and --background need --yes",
		"--branch, --dir, --layout, --command, --input and --background need --yes",
		"a command after -- needs --yes, and a word",
		"a command after -- needs --yes, and a word",
		"a command after -- takes no --layout or --command",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// recordingHost is a remoteHost that records the worktrees it is asked to create and remove.
type recordingHost struct {
	remoteHost
	asked *[]string
}

func (h recordingHost) RemoveWorktree(path string, opts spaces.RemoveOptions) error {
	*h.asked = append(*h.asked, fmt.Sprintf("remove %s %+v", path, opts))
	return nil
}

func (h recordingHost) LookUpPR(root string, ref spaces.Ref, _ *gh.PRView) (spaces.PR, error) {
	return spaces.PR{Number: ref.Number, Title: "Fix", HeadRef: "fix", Remote: "origin", Branch: "fix"}, nil
}

func (h recordingHost) LookUpIssue(root string, ref spaces.Ref) (gh.IssueView, error) {
	return gh.IssueView{Number: ref.Number, Title: "Crash on start"}, nil
}

func (h recordingHost) NewPRWorktree(root string, pr spaces.PR) (spaces.Worktree, error) {
	*h.asked = append(*h.asked, fmt.Sprintf("%s PR %d %s", root, pr.Number, pr.Branch))
	return spaces.Worktree{Path: root + "/.worktrees/" + pr.Branch, Branch: pr.Branch, Session: "homelab@" + pr.Branch}, nil
}

func (h recordingHost) NewIssueWorktree(root string, issue int, branch, base string) (spaces.Worktree, error) {
	*h.asked = append(*h.asked, fmt.Sprintf("%s issue %d %s %s", root, issue, branch, base))
	return spaces.Worktree{Path: root + "/.worktrees/issue", Branch: branch, Session: "homelab@issue"}, nil
}

func (h recordingHost) SpaceFile(root string) (spaces.SpaceFile, error) {
	return spaces.SpaceFile{Path: root + "/.kspaces.toml", Exists: true, Data: []byte("[worktrees]\nbranch_prefix = \"cz\"\n")}, nil
}

func (h recordingHost) Trust(root string, data []byte, revoke bool) error {
	*h.asked = append(*h.asked, fmt.Sprintf("trust %s %q %v", root, data, revoke))
	return nil
}

func (h recordingHost) NewWorktree(root, branch, base string) (spaces.Worktree, error) {
	*h.asked = append(*h.asked, root+" "+branch+" "+base)
	return spaces.Worktree{Path: root + "/.worktrees/dns", Branch: branch, Session: "homelab@dns"}, nil
}

// useHomelab writes a config naming the host white, whose server has the space homelab, its branch
// prefix me, and is where what white is asked to do is recorded.
func useHomelab(t *testing.T) *[]string {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "kspaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kspaces", "kspaces.toml"), []byte("[hosts.white]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var data spaces.HostData
	if err := jsonUnmarshal(`{"config": {"Worktrees": {"Dir": ".worktrees", "BranchPrefix": "me"}}, "spaces": [{"name": "homelab", "root": "/home/me/homelab", "worktrees": [
		{"Path": "/home/me/homelab", "Branch": "main", "Session": "homelab"},
		{"Path": "/home/me/homelab/.worktrees/dhcp", "Branch": "me/dhcp", "Session": "homelab@dhcp"}]}]}`, &data); err != nil {
		t.Fatal(err)
	}
	asked := new([]string)
	spaces.UseRemotes(func(string, config.HostSettings) spaces.Host { return recordingHost{remoteHost{data: data}, asked} })
	t.Cleanup(func() { spaces.UseRemotes(nil) })
	return asked
}

// new --host --yes has the host create the worktree on --branch, after its prefix, from --base, in the
// space given by name or root there, or check out --pr, or create a branch for --issue, named after it but
// for a --branch given, and prints its path; what the host cannot do is refused.
func TestNewOnHost(t *testing.T) {
	asked := useHomelab(t)
	type result struct {
		Out string
		Err string
	}
	var got []result
	for _, args := range [][]string{
		{"new", "--host", "white", "--yes", "--background", "--branch", "dns", "--base", "dev", "homelab"},
		{"new", "--host", "white", "--yes", "--background", "--branch", "me/dns", "/home/me/homelab"},
		{"new", "--host", "white", "--yes", "--background", "--branch", "dns", "gr"},
		{"new", "--host", "white", "--yes", "--background", "homelab"},
		{"new", "--host", "white", "--yes", "--background", "--pr", "#7", "homelab"},
		{"new", "--host", "white", "--yes", "--background", "--issue", "3", "--base", "dev", "homelab"},
		{"new", "--host", "white", "--yes", "--background", "--issue", "3", "--branch", "crash", "homelab"},
		{"new", "--host", "white", "--yes", "--background", "--pr", "fix", "homelab"},
		{"new", "--host", "white", "--branch", "dns", "homelab"},
		{"new", "--host", "white", "--yes", "--branch", "dns", "--layout", "claude", "homelab"},
	} {
		var out bytes.Buffer
		cmd := (&app{stdout: &out, stderr: &out}).rootCommand()
		cmd.SetArgs(args)
		r := result{}
		if err := cmd.ExecuteContext(context.Background()); err != nil {
			r.Err = err.Error()
		} else {
			r.Out = out.String()
		}
		got = append(got, r)
	}
	want := []result{
		{Out: "/home/me/homelab/.worktrees/dns\n"},
		{Out: "/home/me/homelab/.worktrees/dns\n"},
		{Err: "white has no space gr"},
		{Err: "give a branch, a PR or an issue"},
		{Out: "/home/me/homelab/.worktrees/fix\n"},
		{Out: "/home/me/homelab/.worktrees/issue\n"},
		{Out: "/home/me/homelab/.worktrees/issue\n"},
		{Err: `"fix" is not a PR's number or URL`},
		{Err: "--branch and --background need --yes"},
		{Err: "if any flags in the group [host layout] are set none of the others can be; [host layout] were all set"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if want := []string{"/home/me/homelab me/dns dev", "/home/me/homelab me/dns ", "/home/me/homelab PR 7 fix",
		"/home/me/homelab issue 3 me/3-crash-on-start dev", "/home/me/homelab issue 3 me/crash "}; !reflect.DeepEqual(*asked, want) {
		t.Errorf("asked %q, want %q", *asked, want)
	}
}
