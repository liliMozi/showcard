package recipe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"showcard-desktop/internal/core/card"
)

const (
	CategoryReading     = "reading"
	CategoryDev         = "dev"
	CategoryInteractive = "interactive"
	CategoryTemplate    = "template"

	maxRegistryBytes = 2 * 1024 * 1024
)

var (
	ErrNotFound       = errors.New("RECIPE_NOT_FOUND")
	ErrSecretDetected = errors.New("RECIPE_SECRET_DETECTED")
	ErrInvalidRecipe  = errors.New("RECIPE_INVALID")
)

// Recipe describes an installable Showcard Recipe / Card Skill.
type Recipe struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Summary      string         `json:"summary"`
	Category     string         `json:"category"`
	Author       string         `json:"author"`
	Version      string         `json:"version"`
	Icon         string         `json:"icon"`
	Builtin      bool           `json:"builtin"`
	DefaultOn    bool           `json:"defaultOn,omitempty"`
	Installed    bool           `json:"installed"`
	CastMode     string         `json:"castMode,omitempty"` // "state" (official template-backed) | "html" (custom HTML starter)
	Tags         []string       `json:"tags,omitempty"`
	Instructions string         `json:"instructions"`
	TemplateHTML string         `json:"templateHtml"`
	SampleState  map[string]any `json:"sampleState,omitempty"`
}

type persistedState struct {
	Installed map[string]bool   `json:"installed"`
	Custom    map[string]Recipe `json:"custom,omitempty"`
}

type registryDoc struct {
	Recipes []Recipe `json:"recipes"`
}

// Store manages the Recipe Store catalog, installed recipes, and optional remote registry.
type Store struct {
	mu       sync.RWMutex
	path     string
	catalog  map[string]Recipe
	state    persistedState
	onChange []func()
}

// Open initializes the recipe store with the built-in curated catalog and persisted install state.
func Open(path string) (*Store, error) {
	st := &Store{
		path:    path,
		catalog: map[string]Recipe{},
		state: persistedState{
			Installed: map[string]bool{},
			Custom:    map[string]Recipe{},
		},
	}
	for _, r := range BuiltinCatalog() {
		st.catalog[r.ID] = r
		if r.DefaultOn {
			st.state.Installed[r.ID] = true
		}
	}
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		var loaded persistedState
		if err := json.Unmarshal(data, &loaded); err == nil {
			for id, v := range loaded.Installed {
				st.state.Installed[id] = v
			}
			if loaded.Custom != nil {
				st.state.Custom = loaded.Custom
			}
		}
	}
	return st, nil
}

// OnChange registers a listener fired when recipes are installed, uninstalled, or refreshed.
func (s *Store) OnChange(fn func()) {
	s.mu.Lock()
	s.onChange = append(s.onChange, fn)
	s.mu.Unlock()
}

func (s *Store) emitChange() {
	s.mu.RLock()
	cbs := append([]func(){}, s.onChange...)
	s.mu.RUnlock()
	for _, fn := range cbs {
		fn()
	}
}

// Catalog returns all recipes (built-in + remote + custom) with up-to-date Installed flags.
func (s *Store) Catalog() []Recipe {
	s.mu.RLock()
	merged := make(map[string]Recipe, len(s.catalog)+len(s.state.Custom))
	for id, r := range s.catalog {
		r.Installed = s.state.Installed[id]
		merged[id] = r
	}
	for id, r := range s.state.Custom {
		r.Installed = s.state.Installed[id]
		merged[id] = r
	}
	s.mu.RUnlock()

	out := make([]Recipe, 0, len(merged))
	for _, r := range merged {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Installed != out[j].Installed {
			return out[i].Installed
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// InstalledCount returns the count of currently installed recipes in O(N_recipes) with zero allocations.
func (s *Store) InstalledCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	count := 0
	for id := range s.catalog {
		if s.state.Installed[id] {
			count++
		}
	}
	for id := range s.state.Custom {
		if _, inCatalog := s.catalog[id]; !inCatalog && s.state.Installed[id] {
			count++
		}
	}
	return count
}

// Installed returns only currently installed recipes (served to all Coding Agents via MCP).
func (s *Store) Installed() []Recipe {
	all := s.Catalog()
	out := make([]Recipe, 0, len(all))
	for _, r := range all {
		if r.Installed {
			out = append(out, r)
		}
	}
	return out
}

// Get looks up a single recipe by ID.
func (s *Store) Get(id string) (Recipe, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if r, ok := s.state.Custom[id]; ok {
		r.Installed = s.state.Installed[id]
		return r, true
	}
	if r, ok := s.catalog[id]; ok {
		r.Installed = s.state.Installed[id]
		return r, true
	}
	return Recipe{}, false
}

// Install validates and enables a recipe from the catalog so all connected Coding Agents can use it.
func (s *Store) Install(id string) (Recipe, error) {
	s.mu.Lock()
	r, ok := s.state.Custom[id]
	if !ok {
		r, ok = s.catalog[id]
	}
	if !ok {
		s.mu.Unlock()
		return Recipe{}, ErrNotFound
	}
	if err := validateRecipe(r); err != nil {
		s.mu.Unlock()
		return Recipe{}, err
	}
	s.state.Installed[id] = true
	err := s.persistLocked()
	r.Installed = true
	s.mu.Unlock()
	if err != nil {
		return Recipe{}, err
	}
	s.emitChange()
	return r, nil
}

// Uninstall disables a recipe.
func (s *Store) Uninstall(id string) error {
	s.mu.Lock()
	if _, ok := s.catalog[id]; !ok {
		if _, ok2 := s.state.Custom[id]; !ok2 {
			s.mu.Unlock()
			return ErrNotFound
		}
	}
	s.state.Installed[id] = false
	err := s.persistLocked()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.emitChange()
	return nil
}

// InstallLocal validates and installs a user-authored or imported local recipe.
func (s *Store) InstallLocal(r Recipe) (Recipe, error) {
	if err := validateRecipe(r); err != nil {
		return Recipe{}, err
	}
	r.Builtin = false
	r.Installed = true
	s.mu.Lock()
	s.state.Custom[r.ID] = r
	s.state.Installed[r.ID] = true
	err := s.persistLocked()
	s.mu.Unlock()
	if err != nil {
		return Recipe{}, err
	}
	s.emitChange()
	return r, nil
}

// FetchRegistry loads additional recipes from an https:// (or loopback http://127.0.0.1) registry.json.
func (s *Store) FetchRegistry(ctx context.Context, rawURL string) (int, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return 0, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return 0, fmt.Errorf("invalid registry url: %w", err)
	}
	isLoopback := u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")
	if u.Scheme != "https" && !isLoopback {
		return 0, fmt.Errorf("registry url must use https://")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	cli := &http.Client{Timeout: 10 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("registry HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRegistryBytes))
	if err != nil {
		return 0, err
	}
	var doc registryDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return 0, fmt.Errorf("decode registry: %w", err)
	}

	added := 0
	s.mu.Lock()
	for _, r := range doc.Recipes {
		if validateRecipe(r) != nil {
			continue
		}
		r.Builtin = false
		s.catalog[r.ID] = r
		added++
	}
	s.mu.Unlock()
	if added > 0 {
		s.emitChange()
	}
	return added, nil
}

func validateRecipe(r Recipe) error {
	if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Name) == "" {
		return ErrInvalidRecipe
	}
	if card.ContainsSecret(r.Instructions) || card.ContainsSecret(r.TemplateHTML) {
		return ErrSecretDetected
	}
	return nil
}

func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	tmp := s.path + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
