package spaces

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/term"
)

// keepIDs has this machine keep gr as a space of ID k3x9, and the host white keep its gr as w7z2, until
// the test ends.
func keepIDs(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "kspaces"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kspaces", "spaces.json"), []byte(`{"spaces":[{"id":"k3x9","name":"gr"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	hostSpaceIDs("white", []KeptSpace{{ID: "w7z2", Name: "gr"}})
	t.Cleanup(func() { hostSpaceIDs("white", nil) })
}

// Every window kspaces opens in a session says the space and worktree its session is, for a launch
// wrapper, which cannot see the session, and a window of another host's copy says the host. One of a space
// with an ID says it, as a variable and in its environment.
func TestLaunchVars(t *testing.T) {
	keepIDs(t)
	got := map[string]term.Launch{}
	for _, session := range []string{"gr", "gr@fix", "default", "hubble-timescape@version-skew", "gr@a dir", "my space", ".hidden", "gr@", "white:gr@dev", "white:default"} {
		got[session] = inSessionOf(term.Launch{Vars: []string{"own=1"}, Env: []string{"OWN=1"}}, session)
	}
	in := func(session string, vars []string, env ...string) term.Launch {
		return term.Launch{Session: session, Vars: append(vars, "own=1"), Env: append(env, "OWN=1")}
	}
	want := map[string]term.Launch{
		"gr":                            in("gr", []string{"kspaces_space=gr", "kspaces_space_id=k3x9"}, "KSPACES_SPACE_ID=k3x9"),
		"gr@fix":                        in("gr@fix", []string{"kspaces_space=gr", "kspaces_worktree=fix", "kspaces_space_id=k3x9"}, "KSPACES_SPACE_ID=k3x9"),
		"default":                       in("default", []string{"kspaces_space=default"}),
		"hubble-timescape@version-skew": in("hubble-timescape@version-skew", []string{"kspaces_space=hubble-timescape", "kspaces_worktree=version-skew"}),
		"gr@a dir":                      in("gr@a dir", []string{"kspaces_space=gr", "kspaces_worktree=a dir", "kspaces_space_id=k3x9"}, "KSPACES_SPACE_ID=k3x9"),
		// Whatever the name, it is the provider's to take or refuse.
		"my space":      in("my space", []string{"kspaces_space=my space"}),
		".hidden":       in(".hidden", []string{"kspaces_space=.hidden"}),
		"gr@":           in("gr@", []string{"kspaces_space=gr", "kspaces_space_id=k3x9"}, "KSPACES_SPACE_ID=k3x9"),
		"white:gr@dev":  in("white:gr@dev", []string{"kspaces_space=gr", "kspaces_worktree=dev", "kspaces_host=white", "kspaces_space_id=w7z2"}, "KSPACES_SPACE_ID=w7z2"),
		"white:default": in("white:default", []string{"kspaces_space=default", "kspaces_host=white"}),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
