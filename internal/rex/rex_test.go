package rex

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A script runs with no block or session to target: the one kspaces runs in may have closed.
func TestScriptUntargeted(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '\"%s|%s\"' \"$REX_BLOCK\" \"$REX_SESSION\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BLOCK", "block:gone")
	t.Setenv("REX_SESSION", "session:gone")
	var got string
	if err := (Client{Bin: bin}).Script(context.Background(), "return 1", struct{}{}, &got); err != nil {
		t.Fatal(err)
	}
	if want := "|"; got != want {
		t.Errorf("rex saw %q, want %q", got, want)
	}
}

// No call starts a Rex server: the one the app runs is the one to talk to.
func TestNoAutostart(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "rex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '\"%s\"' \"$*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range []Client{{Bin: bin}, {Bin: bin, Server: "white"}} {
		var args string
		if err := c.Script(context.Background(), "return 1", struct{}{}, &args); err != nil {
			t.Fatal(err)
		}
		got = append(got, args)
	}
	want := []string{`--autostart=false do - --json --args {}`, `--autostart=false -S white do - --json --args {}`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rex ran with %q, want %q", got, want)
	}
}

// A report is the spec's own example, Neovim's, signed with the spec's example token.
func TestResumeReport(t *testing.T) {
	got := resumeReport("dummy-token-replace-me", 74877, time.Unix(1795543200, 0), []string{"nvim", "-S", "/home/user/.local/state/nvim/sessions/8f2c1d.vim"})
	want := "\x1b]7577;pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b\x1b\\"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// A process the terminal handed no token reports nothing, and one it did reports once and keeps no token
// for what it starts.
func TestReportResume(t *testing.T) {
	var none, some strings.Builder
	t.Setenv(ResumeTokenEnv, "")
	if err := ReportResume(&none, []string{"kspaces", "sidebar"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(ResumeTokenEnv, "tok")
	if err := ReportResume(&some, []string{"kspaces", "sidebar"}); err != nil {
		t.Fatal(err)
	}
	_, left := os.LookupEnv(ResumeTokenEnv)
	got := []any{none.String(), strings.HasPrefix(some.String(), "\x1b]7577;pid="), strings.Contains(some.String(), ":argv=a3NwYWNlcw==,c2lkZWJhcg==:mac="), left}
	if want := []any{"", true, true, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
