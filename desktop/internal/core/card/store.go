package card

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"showcard-desktop/internal/core/shell"
)

const StateBudgetBytes = 64 * 1024

var (
	ErrNotFound       = errors.New("CARD_NOT_FOUND")
	ErrStateTooLarge  = errors.New("CARD_HOST_STATE_TOO_LARGE")
	ErrSecretDetected = errors.New("CARD_SECRET_DETECTED")
	ErrInvalidInput   = errors.New("CARD_INVALID_INPUT")
)

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`ghp_[A-Za-z0-9]{36}`),
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`Bearer [A-Za-z0-9._~+/-]{20,}`),
}

// ContainsSecret checks Showcard 1.0 §7.3 minimum secret patterns without echoing matched text.
func ContainsSecret(text string) bool {
	if text == "" {
		return false
	}
	for _, re := range secretPatterns {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}

// Card is a persisted Showcard entity owned by the companion host.
type Card struct {
	ID               string         `json:"cardId"`
	Title            string         `json:"title"`
	HTML             string         `json:"html"`
	State            map[string]any `json:"state"`
	StateRevision    int            `json:"stateRevision"`
	Ticket           string         `json:"ticket"`
	PreferredWidthPx int            `json:"preferredWidthPx"`
	Detached         bool           `json:"detached"`
	Pinned           bool           `json:"pinned"`
	ForkedFrom       string         `json:"forkedFrom,omitempty"`
	SourceClient     string         `json:"sourceClient"`
	RecipeID         string         `json:"recipeId,omitempty"`
	CreatedAt        string         `json:"createdAt"`
	UpdatedAt        string         `json:"updatedAt"`
	DetachedAt       string         `json:"detachedAt,omitempty"`
}

// StateEvent is pushed to SSE subscribers and UI listeners on state/detach changes.
type StateEvent struct {
	CardID        string         `json:"cardId"`
	State         map[string]any `json:"state"`
	StateRevision int            `json:"stateRevision"`
	Detached      bool           `json:"detached"`
}

// MintInput specifies parameters for creating a new card entity.
type MintInput struct {
	Title            string
	HTML             string
	State            map[string]any
	PreferredWidthPx int
	SourceClient     string
	RecipeID         string
}

// Store manages all Showcard entities with atomic JSON persistence and live subscriptions.
type Store struct {
	mu           sync.RWMutex
	path         string
	cards        map[string]*Card
	onChange     []func()
	onDetach     []func(cardID string)
	stateSubs    map[string]map[chan StateEvent]struct{}
}

// Open loads persisted cards from path (or starts empty if absent).
func Open(path string) (*Store, error) {
	st := &Store{
		path:      path,
		cards:     map[string]*Card{},
		stateSubs: map[string]map[chan StateEvent]struct{}{},
	}
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		var loaded map[string]*Card
		if err := json.Unmarshal(data, &loaded); err == nil && loaded != nil {
			for id, c := range loaded {
				if c == nil {
					continue
				}
				if c.State == nil {
					c.State = map[string]any{}
				}
				st.cards[id] = c
			}
		}
	}
	return st, nil
}

// OnChange registers a callback invoked whenever cards are created, updated, detached, pinned, or deleted.
func (s *Store) OnChange(fn func()) {
	s.mu.Lock()
	s.onChange = append(s.onChange, fn)
	s.mu.Unlock()
}

// OnDetachRequested registers a callback invoked when Detach(cardID) is requested (used by GUI to open/focus window).
func (s *Store) OnDetachRequested(fn func(cardID string)) {
	s.mu.Lock()
	s.onDetach = append(s.onDetach, fn)
	s.mu.Unlock()
}

// SubscribeState subscribes to state/detach updates for a single cardID.
func (s *Store) SubscribeState(cardID string) (<-chan StateEvent, func()) {
	ch := make(chan StateEvent, 16)
	s.mu.Lock()
	if s.stateSubs[cardID] == nil {
		s.stateSubs[cardID] = map[chan StateEvent]struct{}{}
	}
	s.stateSubs[cardID][ch] = struct{}{}
	s.mu.Unlock()
	cancel := func() {
		s.mu.Lock()
		if subs := s.stateSubs[cardID]; subs != nil {
			delete(subs, ch)
		}
		s.mu.Unlock()
	}
	return ch, cancel
}

func (s *Store) emitChange() {
	s.mu.RLock()
	cbs := append([]func(){}, s.onChange...)
	s.mu.RUnlock()
	for _, fn := range cbs {
		fn()
	}
}

func (s *Store) broadcastStateLocked(c *Card) {
	subs := s.stateSubs[c.ID]
	if len(subs) == 0 {
		return
	}
	ev := StateEvent{
		CardID:        c.ID,
		State:         cloneMap(c.State),
		StateRevision: c.StateRevision,
		Detached:      c.Detached,
	}
	for ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Mint validates and creates a new Showcard entity.
func (s *Store) Mint(in MintInput) (Card, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Untitled Card"
	}
	state := cloneMap(in.State)
	stateBytes, err := json.Marshal(state)
	if err != nil {
		return Card{}, ErrInvalidInput
	}
	if len(stateBytes) > StateBudgetBytes {
		return Card{}, ErrStateTooLarge
	}
	if ContainsSecret(in.HTML) || ContainsSecret(string(stateBytes)) {
		return Card{}, ErrSecretDetected
	}
	width := in.PreferredWidthPx
	if width <= 0 {
		width = 640
	} else if width < 240 {
		width = 240
	} else if width > 1200 {
		width = 1200
	}
	src := strings.TrimSpace(in.SourceClient)
	if src == "" {
		src = "mcp"
	}

	now := time.Now().UTC().Format(time.RFC3339)
	c := &Card{
		ID:               "card-" + randHex(6),
		Title:            title,
		HTML:             in.HTML,
		State:            state,
		StateRevision:    1,
		Ticket:           randHex(12),
		PreferredWidthPx: width,
		SourceClient:     src,
		RecipeID:         in.RecipeID,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	s.mu.Lock()
	s.cards[c.ID] = c
	err = s.persistLocked()
	cp := cloneCard(c)
	s.mu.Unlock()
	if err != nil {
		return Card{}, err
	}
	s.emitChange()
	return cp, nil
}

// UpdateHTML performs a hot update on an existing card entity, preserving its identity and state (Showcard §5.5).
func (s *Store) UpdateHTML(cardID, title, html string) (Card, error) {
	if ContainsSecret(html) {
		return Card{}, ErrSecretDetected
	}
	s.mu.Lock()
	c := s.cards[cardID]
	if c == nil {
		s.mu.Unlock()
		return Card{}, ErrNotFound
	}
	if strings.TrimSpace(title) != "" {
		c.Title = strings.TrimSpace(title)
	}
	if html != "" {
		c.HTML = html
	}
	c.StateRevision++
	c.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	err := s.persistLocked()
	s.broadcastStateLocked(c)
	cp := cloneCard(c)
	s.mu.Unlock()
	if err != nil {
		return Card{}, err
	}
	s.emitChange()
	return cp, nil
}

// Get returns a defensive copy of a card by ID.
func (s *Store) Get(cardID string) (Card, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c := s.cards[cardID]
	if c == nil {
		return Card{}, false
	}
	return cloneCard(c), true
}

// List returns all cards sorted by UpdatedAt descending.
func (s *Store) List() []Card {
	s.mu.RLock()
	out := make([]Card, 0, len(s.cards))
	for _, c := range s.cards {
		out = append(out, cloneCard(c))
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out
}

// SetState updates either a single key or the full/merged state object, enforcing the 64 KiB budget.
func (s *Store) SetState(cardID, key string, value any, stateObj map[string]any, replace bool) (Card, error) {
	s.mu.Lock()
	c := s.cards[cardID]
	if c == nil {
		s.mu.Unlock()
		return Card{}, ErrNotFound
	}
	var next map[string]any
	switch {
	case replace && stateObj != nil:
		next = cloneMap(stateObj)
	case stateObj != nil:
		next = cloneMap(c.State)
		for k, v := range stateObj {
			next[k] = v
		}
	case key != "":
		next = cloneMap(c.State)
		next[key] = value
	default:
		s.mu.Unlock()
		return Card{}, ErrInvalidInput
	}
	serialized, err := json.Marshal(next)
	if err != nil {
		s.mu.Unlock()
		return Card{}, ErrInvalidInput
	}
	if len(serialized) > StateBudgetBytes {
		s.mu.Unlock()
		return Card{}, ErrStateTooLarge
	}
	if ContainsSecret(string(serialized)) {
		s.mu.Unlock()
		return Card{}, ErrSecretDetected
	}
	c.State = next
	c.StateRevision++
	c.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	err = s.persistLocked()
	s.broadcastStateLocked(c)
	cp := cloneCard(c)
	s.mu.Unlock()
	if err != nil {
		return Card{}, err
	}
	s.emitChange()
	return cp, nil
}

// Detach marks the card as detached (same-entity pop-out) and triggers GUI window listeners.
func (s *Store) Detach(cardID string) (Card, error) {
	s.mu.Lock()
	c := s.cards[cardID]
	if c == nil {
		s.mu.Unlock()
		return Card{}, ErrNotFound
	}
	now := time.Now().UTC().Format(time.RFC3339)
	c.Detached = true
	c.DetachedAt = now
	c.UpdatedAt = now
	err := s.persistLocked()
	s.broadcastStateLocked(c)
	cp := cloneCard(c)
	detachCbs := append([]func(string){}, s.onDetach...)
	s.mu.Unlock()
	if err != nil {
		return Card{}, err
	}
	for _, fn := range detachCbs {
		fn(cardID)
	}
	s.emitChange()
	return cp, nil
}

// SetDetached updates detached state without triggering new window opens (e.g. when user closes window).
func (s *Store) SetDetached(cardID string, detached bool) error {
	s.mu.Lock()
	c := s.cards[cardID]
	if c == nil {
		s.mu.Unlock()
		return ErrNotFound
	}
	c.Detached = detached
	c.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	err := s.persistLocked()
	s.broadcastStateLocked(c)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.emitChange()
	return nil
}

// SetPinned marks or unmarks a card entity as kept/favorited in place (Showcard 2.0 Keep semantics).
func (s *Store) SetPinned(cardID string, pinned bool) (Card, error) {
	s.mu.Lock()
	c := s.cards[cardID]
	if c == nil {
		s.mu.Unlock()
		return Card{}, ErrNotFound
	}
	c.Pinned = pinned
	c.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	err := s.persistLocked()
	s.broadcastStateLocked(c)
	cp := cloneCard(c)
	s.mu.Unlock()
	if err != nil {
		return Card{}, err
	}
	s.emitChange()
	return cp, nil
}

// CanonicalSourceAgent normalizes a raw sourceClient or host identifier into a
// canonical agent family ("antigravity" | "codex" | "claude" | "dsh" | "hana"),
// or "" when the card was minted locally without a known external host.
func CanonicalSourceAgent(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "mcp" {
		return ""
	}
	switch {
	case strings.Contains(s, "antigravity") || strings.Contains(s, "exa-"):
		return "antigravity"
	case strings.Contains(s, "codex") || strings.Contains(s, "chatgpt") || strings.Contains(s, "openai"):
		return "codex"
	case strings.Contains(s, "claude"):
		return "claude"
	case strings.Contains(s, "dsh") || strings.Contains(s, "deepseek"):
		return "dsh"
	case strings.Contains(s, "hana") || strings.Contains(s, "小花"):
		return "hana"
	default:
		return ""
	}
}

// PinFork forks the card's current state into an independent resident entity (Showcard 1.0 §3.2).
func (s *Store) PinFork(cardID string) (Card, error) {
	s.mu.Lock()
	orig := s.cards[cardID]
	if orig == nil {
		s.mu.Unlock()
		return Card{}, ErrNotFound
	}
	now := time.Now().UTC().Format(time.RFC3339)
	fork := &Card{
		ID:               "card-" + randHex(6),
		Title:            orig.Title,
		HTML:             orig.HTML,
		State:            cloneMap(orig.State),
		StateRevision:    1,
		Ticket:           randHex(12),
		PreferredWidthPx: orig.PreferredWidthPx,
		Detached:         false,
		Pinned:           true,
		ForkedFrom:       orig.ID,
		SourceClient:     orig.SourceClient,
		RecipeID:         orig.RecipeID,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	s.cards[fork.ID] = fork
	err := s.persistLocked()
	cp := cloneCard(fork)
	s.mu.Unlock()
	if err != nil {
		return Card{}, err
	}
	s.emitChange()
	return cp, nil
}

// Delete removes a card entity permanently.
func (s *Store) Delete(cardID string) error {
	s.mu.Lock()
	if s.cards[cardID] == nil {
		s.mu.Unlock()
		return ErrNotFound
	}
	delete(s.cards, cardID)
	err := s.persistLocked()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.emitChange()
	return nil
}

// ExportZip packages the card into a Showcard 1.0 §6.3/§6.4 compliant .card.zip with index.html at root.
func (s *Store) ExportZip(cardID string) ([]byte, string, error) {
	c, ok := s.Get(cardID)
	if !ok {
		return nil, "", ErrNotFound
	}
	htmlDoc := shell.BuildStandaloneExportHTML(shell.CardSnapshot{
		ID:            c.ID,
		Title:         c.Title,
		HTML:          c.HTML,
		State:         c.State,
		StateRevision: c.StateRevision,
		Pinned:        c.Pinned,
	})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("index.html")
	if err != nil {
		return nil, "", err
	}
	if _, err := w.Write([]byte(htmlDoc)); err != nil {
		return nil, "", err
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), slugify(c.Title) + ".card.zip", nil
}

func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.cards, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%s.tmp", s.path, randHex(4))
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func cloneMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	b, err := json.Marshal(in)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func cloneCard(c *Card) Card {
	cp := *c
	cp.State = cloneMap(c.State)
	return cp
}

var nonSlug = regexp.MustCompile(`[^\p{L}\p{N}-]+`)

func slugify(title string) string {
	s := strings.ToLower(strings.TrimSpace(title))
	s = strings.ReplaceAll(s, " ", "-")
	s = nonSlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "showcard"
	}
	return s
}
