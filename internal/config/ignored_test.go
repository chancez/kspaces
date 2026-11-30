package config

import (
	"reflect"
	"testing"
)

// spaces, groups and a space's group, which each host's kspaces server keeps now, are read only to say they
// are ignored, so a config written before still loads, its other settings as they were.
func TestIgnoredSpacesAndGroups(t *testing.T) {
	cfg, err := Parse(`spaces = ["~/src/gr", { path = "~/src/kitty", group = "work", layout = "two" }]
groups = ["work"]
layout = "one"

[space.gr]
group = "work"
layout = "two"

[[layouts]]
name = "one"
tabs = [{ panes = [{}] }]

[[layouts]]
name = "two"
tabs = [{ panes = [{}] }]
`)
	if err != nil {
		t.Fatal(err)
	}
	got := []any{cfg.Ignored, cfg.Spaces, cfg.Space["gr"].Layout, cfg.DefaultLayout}
	want := []any{[]string{"spaces", "groups", "space.gr.group"}, []string(nil), "two", "one"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
