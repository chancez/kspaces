package spaces

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// A provider's capabilities are asked once and kept: asked again when its program changes, once capsTTL
// has passed, or when the poller asks afresh. A failure is not kept.
func TestCachedCapabilities(t *testing.T) {
	dir, calls := fakeProvider(t, nil, map[string]string{"capabilities": "down"})
	prov := []string{"prov"}
	got := []Capabilities{ProviderCapabilities(prov)}
	if err := os.Remove(filepath.Join(dir, "capabilities.err")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "capabilities.out"), []byte(`{"capabilities": ["list"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got = append(got, ProviderCapabilities(prov), ProviderCapabilities(prov))
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(dir, "prov"), later, later); err != nil {
		t.Fatal(err)
	}
	got = append(got, ProviderCapabilities(prov), ProviderCapabilities(prov))
	if err := keepCapabilities(prov, []string{"kill"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	got = append(got, ProviderCapabilities(prov), freshCapabilities(prov), ProviderCapabilities(prov))
	if err := keepCapabilities(prov, []string{"kill"}, time.Now().Add(-capsTTL)); err != nil {
		t.Fatal(err)
	}
	got = append(got, ProviderCapabilities(prov))
	want := []Capabilities{
		{CapKeep: true},
		{CapList: true}, {CapList: true},
		{CapList: true}, {CapList: true},
		{CapKill: true}, {CapList: true}, {CapList: true},
		{CapList: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	wantCalls := []string{"capabilities", "capabilities", "capabilities", "capabilities", "capabilities"}
	if c := calls(); !reflect.DeepEqual(c, wantCalls) {
		t.Errorf("calls %v\nwant  %v", c, wantCalls)
	}
}
