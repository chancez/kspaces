package spaces

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/chancez/kspaces/internal/config"
)

// fakeGone is a kitty with windows in sessions, which moves sessions when it can, recording what it did.
type fakeGone struct {
	windows map[string]int
	moves   bool
	did     []string
}

func (k *fakeGone) Windows(session string) int { return k.windows[session] }

func (k *fakeGone) Move(session, to, space string) bool {
	if !k.moves {
		return false
	}
	k.did = append(k.did, fmt.Sprintf("move %s to %s, space %s", session, to, space))
	return true
}

func (k *fakeGone) Close(session string) error {
	k.did = append(k.did, "close "+session)
	return nil
}

// Every kitty session here of a space its host says went follows it: a removed one's closes and its saved
// file goes, a renamed one's moves to the new name, or closes when kitty cannot move it, and its saved
// file is renamed, a repository's linked worktrees' sessions with it; a name the host has a space of again
// is left alone.
func TestFollowGone(t *testing.T) {
	sessions := t.TempDir()
	for _, name := range []string{"old", "white:notes"} {
		if err := os.WriteFile(filepath.Join(sessions, name+".kitty-session"), []byte("launch --var=kspaces_space="+name[max(0, len(name)-5):]+" sh\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{SessionsDir: sessions}
	white := HostData{Gone: []SpaceGone{{Name: "notes", To: "journal"}, {Name: "media", To: "tv"}, {Name: "gr", To: "proj", Linked: []string{"dev"}}},
		AdHoc: []AdHocSpace{{Name: "journal"}, {Name: "tv"}, {Name: "proj", Root: "/src/gr"}}}
	sh := Shared{Config: &cfg,
		Gone:    []SpaceGone{{Name: "old"}, {Name: "back"}},
		AdHoc:   []AdHocSpace{{Name: "back"}},
		Remotes: map[string]RemoteHost{"white": {Data: &white}},
	}
	var got [][]string
	for _, moves := range []bool{true, false} {
		k := &fakeGone{windows: map[string]int{"old": 1, "back": 2, "white:notes": 1, "white:media": 1, "white:gr@dev": 1}, moves: moves}
		followGone(sh, k)
		slices.Sort(k.did)
		got = append(got, k.did)
	}
	files, _ := filepath.Glob(filepath.Join(sessions, "*.kitty-session"))
	for i := range files {
		files[i] = filepath.Base(files[i])
	}
	want := []any{[][]string{
		{"close old", "move white:gr@dev to white:proj@dev, space proj", "move white:media to white:tv, space tv", "move white:notes to white:journal, space journal"},
		{"close old", "close white:gr@dev", "close white:media", "close white:notes"},
	}, []string{"white:journal.kitty-session"}}
	if g := []any{got, files}; !reflect.DeepEqual(g, want) {
		t.Errorf("got  %q\nwant %q", g, want)
	}
}
