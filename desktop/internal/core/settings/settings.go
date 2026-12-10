package settings

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	ThemeAuto      = "auto"
	ThemeWarmPaper = "warm-paper"
	ThemeMidnight  = "midnight"
)

// Grant records a per-card authorization memory entry (Showcard 1.0 §3.3 / §4.6).
type Grant struct {
	Kind      string    `json:"kind"`      // "network" | "tool" | "exec" | "file"
	Subject   string    `json:"subject"`   // host name, tool name, executable, or directory
	Scope     string    `json:"scope"`     // "once" | "session" | "always"
	Allowed   bool      `json:"allowed"`
	Epoch     int       `json:"epoch"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Settings holds persisted companion app preferences.
type Settings struct {
	Theme                 string             `json:"theme"`
	AlwaysOnTop           bool               `json:"alwaysOnTop"`
	RestorePinnedOnLaunch bool               `json:"restorePinnedOnLaunch"`
	AutoOpenOnDetach      bool               `json:"autoOpenOnDetach"`
	StoreRegistryURL      string             `json:"storeRegistryUrl"`
	HostGrants            map[string][]Grant `json:"hostGrants,omitempty"`
}

// Default returns sensible initial settings.
func Default() Settings {
	return Settings{
		Theme:                 ThemeAuto,
		AlwaysOnTop:           false,
		RestorePinnedOnLaunch: true,
		AutoOpenOnDetach:      true,
		StoreRegistryURL:      "",
		HostGrants:            map[string][]Grant{},
	}
}

// Patch holds optional partial updates to Settings.
type Patch struct {
	Theme                 *string `json:"theme,omitempty"`
	AlwaysOnTop           *bool   `json:"alwaysOnTop,omitempty"`
	RestorePinnedOnLaunch *bool   `json:"restorePinnedOnLaunch,omitempty"`
	AutoOpenOnDetach      *bool   `json:"autoOpenOnDetach,omitempty"`
	StoreRegistryURL      *string `json:"storeRegistryUrl,omitempty"`
}

// Store persists Settings atomically on disk.
type Store struct {
	mu       sync.RWMutex
	path     string
	cur      Settings
	onChange []func(Settings)
}

// Open loads settings from path (or initializes defaults if absent).
func Open(path string) (*Store, error) {
	st := &Store{
		path: path,
		cur:  Default(),
	}
	if data, err := os.ReadFile(path); err == nil {
		var loaded Settings
		if err := json.Unmarshal(data, &loaded); err == nil {
			st.cur = normalize(loaded)
		}
	}
	return st, nil
}

func normalize(s Settings) Settings {
	switch s.Theme {
	case ThemeAuto, ThemeWarmPaper, ThemeMidnight:
	default:
		s.Theme = ThemeAuto
	}
	if s.HostGrants == nil {
		s.HostGrants = map[string][]Grant{}
	}
	return s
}

// Get returns a defensive copy of current settings.
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneSettings(s.cur)
}

// Update applies a partial patch, persists atomically, and notifies subscribers.
func (s *Store) Update(p Patch) (Settings, error) {
	s.mu.Lock()
	next := cloneSettings(s.cur)
	if p.Theme != nil {
		next.Theme = *p.Theme
	}
	if p.AlwaysOnTop != nil {
		next.AlwaysOnTop = *p.AlwaysOnTop
	}
	if p.RestorePinnedOnLaunch != nil {
		next.RestorePinnedOnLaunch = *p.RestorePinnedOnLaunch
	}
	if p.AutoOpenOnDetach != nil {
		next.AutoOpenOnDetach = *p.AutoOpenOnDetach
	}
	if p.StoreRegistryURL != nil {
		next.StoreRegistryURL = *p.StoreRegistryURL
	}
	next = normalize(next)
	if err := atomicWriteJSON(s.path, next); err != nil {
		s.mu.Unlock()
		return Settings{}, err
	}
	s.cur = next
	cbs := append([]func(Settings){}, s.onChange...)
	s.mu.Unlock()

	for _, fn := range cbs {
		fn(cloneSettings(next))
	}
	return cloneSettings(next), nil
}

// RevokeGrant removes a single (kind, subject) grant from cardID.
func (s *Store) RevokeGrant(cardID, kind, subject string) (Settings, error) {
	s.mu.Lock()
	next := cloneSettings(s.cur)
	existing := next.HostGrants[cardID]
	filtered := make([]Grant, 0, len(existing))
	for _, g := range existing {
		if g.Kind == kind && g.Subject == subject {
			continue
		}
		filtered = append(filtered, g)
	}
	if len(filtered) == 0 {
		delete(next.HostGrants, cardID)
	} else {
		next.HostGrants[cardID] = filtered
	}
	if err := atomicWriteJSON(s.path, next); err != nil {
		s.mu.Unlock()
		return Settings{}, err
	}
	s.cur = next
	cbs := append([]func(Settings){}, s.onChange...)
	s.mu.Unlock()

	for _, fn := range cbs {
		fn(cloneSettings(next))
	}
	return cloneSettings(next), nil
}

// OnChange registers a listener fired after successful updates.
func (s *Store) OnChange(fn func(Settings)) {
	s.mu.Lock()
	s.onChange = append(s.onChange, fn)
	s.mu.Unlock()
}

func cloneSettings(in Settings) Settings {
	out := in
	out.HostGrants = make(map[string][]Grant, len(in.HostGrants))
	for k, v := range in.HostGrants {
		cp := make([]Grant, len(v))
		copy(cp, v)
		out.HostGrants[k] = cp
	}
	return out
}

func atomicWriteJSON(filePath string, v any) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	tmp := filePath + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filePath)
}
