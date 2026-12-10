package settings

import (
	"path/filepath"
	"testing"
)

func TestSettingsRoundTripAndDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got := st.Get()
	if got.Theme != ThemeAuto || !got.RestorePinnedOnLaunch || !got.AutoOpenOnDetach {
		t.Fatalf("unexpected defaults: %+v", got)
	}

	theme := ThemeMidnight
	top := true
	url := "https://example.com/registry.json"
	updated, err := st.Update(Patch{
		Theme:            &theme,
		AlwaysOnTop:      &top,
		StoreRegistryURL: &url,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Theme != ThemeMidnight || !updated.AlwaysOnTop || updated.StoreRegistryURL != url {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}

	reloaded, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if r := reloaded.Get(); r.Theme != ThemeMidnight || !r.AlwaysOnTop || r.StoreRegistryURL != url {
		t.Fatalf("reloaded mismatch: %+v", r)
	}
}
