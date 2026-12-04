package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/spaces"
)

// failingHost is a spaces.Host that cannot be asked.
type failingHost struct {
	spaces.Host
}

func (failingHost) Load(bool) (spaces.HostData, error) {
	return spaces.HostData{}, errors.New("ssh: connect to host nas: Connection refused")
}

// list prints this machine's spaces, its ad hoc ones too; --host a host's instead, as its server has them,
// and --all this machine's and then every host's, one that does not answer saying why.
func TestListHosts(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	spaces.UseHost(nil)
	t.Cleanup(func() { spaces.UseHost(nil) })
	useHomelab(t)
	cfgFile := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "kspaces", "kspaces.toml")
	if err := os.WriteFile(cfgFile, []byte("[hosts.white]\n[hosts.nas]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var data spaces.HostData
	if err := jsonUnmarshal(`{"config": {}, "spaces": [{"name": "homelab", "root": "/home/me/homelab", "worktrees": [
		{"Path": "/home/me/homelab", "Branch": "main", "Session": "homelab"}]}], "ad_hoc": [{"id": "h4m9", "dir": "/home/me/homelab", "repo": true}, {"id": "w7z2", "name": "media", "dir": "/srv/media"}]}`, &data); err != nil {
		t.Fatal(err)
	}
	spaces.UseRemotes(func(name string, _ config.HostSettings) spaces.Host {
		if name == "nas" {
			return failingHost{}
		}
		return remoteHost{data: data}
	})
	notes := t.TempDir()
	if _, err := spaces.ThisHost().NewSpace(spaces.KeptSpace{Name: "notes", Dir: notes}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, args := range [][]string{{"list"}, {"list", "--host", "white"}, {"list", "--all"}, {"list", "--host", "gone"}} {
		var out bytes.Buffer
		cmd := (&app{stdout: &out, stderr: &bytes.Buffer{}}).rootCommand()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			got = append(got, err.Error())
			continue
		}
		got = append(got, out.String())
	}
	here := fmt.Sprintf("notes\t%s\t\tid:notes\n", notes)
	white := "white:homelab\t/home/me/homelab\tmain\th4m9\nwhite:media\t/srv/media\t\tw7z2\n"
	want := []string{
		here,
		white,
		here + "nas:\t\terror: ssh: connect to host nas: Connection refused\n" + white,
		"gone: no such host in [hosts]",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
