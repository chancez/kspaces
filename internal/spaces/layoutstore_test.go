package spaces

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

// A host keeps its copies' layouts in a file, so a server started again has them, each at the revision
// its last save left it, and refuses a save behind it.
func TestLayoutStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	l := SharedLayout{Version: 1, Sessions: []string{"@a"}, Tabs: []SharedTab{{Panes: []SharedPane{{Session: 0}}}}}
	first := NewLocalHost("", path)
	for _, rev := range []int64{0, 1} {
		if _, err := first.SaveLayout("gr@dev", rev, l); err != nil {
			t.Fatal(err)
		}
	}
	again := NewLocalHost("", path)
	if _, err := again.SaveLayout("gr@dev", 1, l); !errors.Is(err, ErrLayoutConflict) {
		t.Errorf("a save behind = %v", err)
	}
	got, _ := again.LoadLayouts([]CopyLayout{{Key: "gr@dev", Revision: 1}, {Key: "gr"}})
	if want := []CopyLayout{{Key: "gr@dev", Revision: 2, Layout: &l}}; !reflect.DeepEqual(got, want) {
		t.Errorf("loaded %+v, want %+v", got, want)
	}
}

// The tabs a store's layouts have are each tab's title and the sessions its panes show, in order, by the
// copy's key; a layout of no tabs, as one saved empty, has none.
func TestLayoutStoreTabs(t *testing.T) {
	var s layoutStore
	two := SharedLayout{Sessions: []string{"@a", "@b", "@c"}, Tabs: []SharedTab{
		{Title: "logs", Panes: []SharedPane{{Session: 0}, {Session: 2, Split: "right", Of: 1}}},
		{Panes: []SharedPane{{Session: 1}}},
	}}
	if _, err := s.save("homelab", 0, two); err != nil {
		t.Fatal(err)
	}
	if _, err := s.save("default", 0, SharedLayout{}); err != nil {
		t.Fatal(err)
	}
	want := map[string][]KeptTab{"homelab": {{Title: "logs", Sessions: []string{"@a", "@c"}}, {Sessions: []string{"@b"}}}}
	if got := s.tabs(); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
