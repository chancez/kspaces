package spaces

import (
	"encoding/json"
	"reflect"
	"testing"
)

// A provider is told of kitty's windows by number, as before IDs were strings, and of another
// terminal's by its ID; a session it shows in no window says null.
func TestPaneIDJSON(t *testing.T) {
	out, err := json.Marshal([]any{ProviderWindow{ID: "7"}.ID, PaneID("block:a"), PaneIDs{"3", "block:b"}, PaneIDs(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), `[7,"block:a",[3,"block:b"],null]`; got != want {
		t.Errorf("marshaled %s, want %s", got, want)
	}
	var s ProviderSession
	if err := json.Unmarshal([]byte(`{"windows": [3, "block:b"]}`), &s); err != nil {
		t.Fatal(err)
	}
	var none ProviderSession
	if err := json.Unmarshal([]byte(`{"windows": null}`), &none); err != nil {
		t.Fatal(err)
	}
	if got, want := []PaneIDs{s.Windows, none.Windows}, []PaneIDs{{"3", "block:b"}, nil}; !reflect.DeepEqual(got, want) {
		t.Errorf("unmarshaled %q, want %q", got, want)
	}
}
