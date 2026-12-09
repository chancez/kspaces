package spaces

import (
	"errors"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/owners"
)

// kitty refuses a session Rex has tabs of its own of, and claims one Rex has only cm tabs of, which Rex
// then gives back.
func TestClaimOnKitty(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := owners.PublishRex(map[string]owners.Held{"gr": {Rex: true, CM: true}, "web": {CM: true}}); err != nil {
		t.Fatal(err)
	}
	var elsewhere *ElsewhereError
	if err := claim("gr"); !errors.As(err, &elsewhere) || elsewhere.Session != "gr" {
		t.Errorf("claiming gr: %v, want an ElsewhereError", err)
	}
	if err := claim("web"); err != nil {
		t.Fatal(err)
	}
	o, err := owners.Load()
	if err != nil {
		t.Fatal(err)
	}
	got := []bool{o.ClaimedBy("gr", owners.Kitty), o.ClaimedBy("web", owners.Kitty)}
	if want := []bool{false, true}; !reflect.DeepEqual(got, want) {
		t.Errorf("claimed by kitty: %v, want %v", got, want)
	}
	if got, want := elsewhereFor(o), map[string]bool{"gr": true, "web": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("elsewhere = %v, want %v", got, want)
	}
}
