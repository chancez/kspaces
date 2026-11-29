package spaces

import (
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/chancez/kspaces/internal/config"
)

// hangingHost is a Host whose loads wait until release is closed.
type hangingHost struct {
	fakeHost
	release chan struct{}
}

func (h *hangingHost) Load(bool) (HostData, error) {
	<-h.release
	return HostData{}, nil
}

// LoadRemotes loads every host the config names at once, a host that does not answer in remoteLoadWait
// saying so rather than holding up the others.
func TestLoadRemotes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		white := &fakeHost{data: HostData{AdHoc: []AdHocSpace{{Name: "scratch"}}}}
		UseRemotes(func(name string, _ config.HostSettings) Host {
			if name == "dune" {
				return &hangingHost{release: release}
			}
			return white
		})
		defer UseRemotes(nil)
		views, _ := LoadRemotes(config.Config{Hosts: map[string]config.HostSettings{"white": {}, "dune": {}}})
		got := map[string]any{"white": views["white"].Spaces, "dune": views["dune"].Err}
		want := map[string]any{
			"white": []Space{{Name: "scratch", Worktrees: []Worktree{{Session: "white:scratch", Host: "white"}}}},
			"dune":  "did not answer in 5s",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
	})
}
