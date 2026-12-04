package spaces

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
	got := map[string][]string{}
	for _, session := range []string{"gr", "gr@fix", "default", "hubble-timescape@version-skew", "gr@a dir", "my space", ".hidden", "gr@", "white:gr@dev", "white:default"} {
		got[session] = inSession(session)
	}
	want := map[string][]string{
		"gr":                            {"--add-to-session=gr", "--var=kspaces_space=gr", "--var=kspaces_space_id=k3x9", "--env=KSPACES_SPACE_ID=k3x9"},
		"gr@fix":                        {"--add-to-session=gr@fix", "--var=kspaces_space=gr", "--var=kspaces_worktree=fix", "--var=kspaces_space_id=k3x9", "--env=KSPACES_SPACE_ID=k3x9"},
		"default":                       {"--add-to-session=default", "--var=kspaces_space=default"},
		"hubble-timescape@version-skew": {"--add-to-session=hubble-timescape@version-skew", "--var=kspaces_space=hubble-timescape", "--var=kspaces_worktree=version-skew"},
		"gr@a dir":                      {"--add-to-session=gr@a dir", "--var=kspaces_space=gr", "'--var=kspaces_worktree=a dir'", "--var=kspaces_space_id=k3x9", "--env=KSPACES_SPACE_ID=k3x9"},
		// Whatever the name, it is the provider's to take or refuse.
		"my space":      {"--add-to-session=my space", "'--var=kspaces_space=my space'"},
		".hidden":       {"--add-to-session=.hidden", "--var=kspaces_space=.hidden"},
		"gr@":           {"--add-to-session=gr@", "--var=kspaces_space=gr", "--var=kspaces_space_id=k3x9", "--env=KSPACES_SPACE_ID=k3x9"},
		"white:gr@dev":  {"--add-to-session=white:gr@dev", "--var=kspaces_space=gr", "--var=kspaces_worktree=dev", "--var=kspaces_host=white", "--var=kspaces_space_id=w7z2", "--env=KSPACES_SPACE_ID=w7z2"},
		"white:default": {"--add-to-session=white:default", "--var=kspaces_space=default", "--var=kspaces_host=white"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
