package owners

import (
	"reflect"
	"testing"
)

func TestClaims(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := ClaimFor("gr", Rex); err != nil {
		t.Fatal(err)
	}
	if err := ClaimFor("web", Kitty); err != nil {
		t.Fatal(err)
	}
	if err := PublishRex(map[string]Held{"gr": {CM: true}, "notes": {Rex: true}}); err != nil {
		t.Fatal(err)
	}
	o, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	got := []bool{o.ClaimedBy("gr", Rex), o.ClaimedBy("web", Rex), o.ClaimedBy("web", Kitty), o.InRex("gr"), o.InRex("notes"), o.InRex("web")}
	if want := []bool{true, false, true, false, true, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// Claiming again moves it.
	if err := ClaimFor("gr", Kitty); err != nil {
		t.Fatal(err)
	}
	if o, _ = Load(); !o.ClaimedBy("gr", Kitty) {
		t.Errorf("gr is not kitty's after kitty claimed it: %+v", o.Claims["gr"])
	}
}
