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

type secretRule struct {
	anchor string
	re     *regexp.Regexp
}

var secretRules = []secretRule{
	{anchor: "AKIA", re: regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
	{anchor: "sk-", re: regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`)},
	{anchor: "ghp_", re: regexp.MustCompile(`ghp_[A-Za-z0-9]{36}`)},
	{anchor: "PRIVATE KEY-----", re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{anchor: "Bearer ", re: regexp.MustCompile(`Bearer [A-Za-z0-9._~+/-]{20,}`)},
}

// ContainsSecret checks Showcard 1.0 §7.3 minimum secret patterns without echoing matched text.
// Uses literal substring pre-filtering to avoid regex engine overhead on clean inputs.
func ContainsSecret(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range secretRules {
		if strings.Contains(text, r.anchor) && r.re.MatchString(text) {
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

const (
	walCompactOpsThreshold   = 64
	walCompactBytesThreshold = 256 * 1024
)

type walRecord struct {
	Op            string          `json:"op"` // "put" | "patch" | "del"
	ID            string          `json:"id"`
	Card          json.RawMessage `json:"card,omitempty"`
	State         json.RawMessage `json:"state,omitempty"`
	StateRevision int             `json:"rev,omitempty"`
	Detached      bool            `json:"detached"`
	DetachedAt    string          `json:"detachedAt,omitempty"`
	Pinned        bool            `json:"pinned"`
	UpdatedAt     string          `json:"updatedAt,omitempty"`
}

// Store manages all Showcard entities with amortized Delta-WAL atomic persistence and live subscriptions.
type Store struct {
	mu        sync.RWMutex
	path      string
	cards     map[string]*Card
	encoded   map[string][]byte
	walFile   *os.File
	walOps    int
	walBytes  int
	onChange  []func()
	onDetach  []func(cardID string)
	stateSubs map[string]map[chan StateEvent]struct{}
}

// Open loads persisted cards from path (replaying any uncommitted WAL records) or starts empty if absent.
func Open(path string) (*Store, error) {
	st := &Store{
		path:      path,
		cards:     map[string]*Card{},
		encoded:   map[string][]byte{},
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
	if path != "" {
		if walData, err := os.ReadFile(path + ".wal"); err == nil && len(walData) > 0 {
			applied := 0
			for _, line := range bytes.Split(walData, []byte{'\n'}) {
				line = bytes.TrimSpace(line)
				if len(line) == 0 {
					continue
				}
				var rec walRecord
				if err := json.Unmarshal(line, &rec); err != nil || rec.ID == "" {
					// Tolerate a truncated trailing line from a torn crash write.
					continue
				}
				switch rec.Op {
				case "put":
					if len(rec.Card) == 0 {
						continue
					}
					var c Card
					if err := json.Unmarshal(rec.Card, &c); err != nil {
						continue
					}
					if c.State == nil {
						c.State = map[string]any{}
					}
					st.cards[rec.ID] = &c
					st.encoded[rec.ID] = append([]byte(nil), rec.Card...)
					applied++
				case "patch":
					c := st.cards[rec.ID]
					if c == nil {
						continue
					}
					if len(rec.State) > 0 {
						var stMap map[string]any
						if err := json.Unmarshal(rec.State, &stMap); err == nil {
							if stMap == nil {
								stMap = map[string]any{}
							}
							c.State = stMap
						}
					}
					if rec.StateRevision > 0 {
						c.StateRevision = rec.StateRevision
					}
					c.Detached = rec.Detached
					c.DetachedAt = rec.DetachedAt
					c.Pinned = rec.Pinned
					if rec.UpdatedAt != "" {
						c.UpdatedAt = rec.UpdatedAt
					}
					delete(st.encoded, rec.ID)
					applied++
				case "del":
					delete(st.cards, rec.ID)
					delete(st.encoded, rec.ID)
					applied++
				}
			}
			if applied > 0 {
				_ = st.compactLocked()
			} else {
				_ = os.Remove(path + ".wal")
			}
		}
	}
	return st, nil
}

// Flush compacts any pending WAL records into cards.json and removes the WAL file.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" || (s.walOps == 0 && s.walFile == nil) {
		return nil
	}
	return s.compactLocked()
}

// Close flushes pending WAL records and closes any open WAL file descriptor.
func (s *Store) Close() error {
	return s.Flush()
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
	err = s.persistPutLocked(c)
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
	err := s.persistPutLocked(c)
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

// Count returns the total number of stored cards in O(1) with zero allocations.
func (s *Store) Count() int {
	s.mu.RLock()
	n := len(s.cards)
	s.mu.RUnlock()
	return n
}

// ListMeta returns all cards sorted by Pinned/UpdatedAt without copying HTML or cloning State maps.
func (s *Store) ListMeta() []Card {
	s.mu.RLock()
	out := make([]Card, 0, len(s.cards))
	for _, c := range s.cards {
		out = append(out, Card{
			ID:               c.ID,
			Title:            c.Title,
			StateRevision:    c.StateRevision,
			Ticket:           c.Ticket,
			PreferredWidthPx: c.PreferredWidthPx,
			Detached:         c.Detached,
			Pinned:           c.Pinned,
			ForkedFrom:       c.ForkedFrom,
			SourceClient:     c.SourceClient,
			RecipeID:         c.RecipeID,
			CreatedAt:        c.CreatedAt,
			UpdatedAt:        c.UpdatedAt,
			DetachedAt:       c.DetachedAt,
		})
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
			next[k] = cloneValue(v)
		}
	case key != "":
		next = cloneMap(c.State)
		next[key] = cloneValue(value)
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
	err = s.persistPatchLocked(c, serialized)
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
	err := s.persistPatchLocked(c, nil)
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
	err := s.persistPatchLocked(c, nil)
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
	err := s.persistPatchLocked(c, nil)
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
	case strings.Contains(s, "hana"):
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
	err := s.persistPutLocked(fork)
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
	delete(s.encoded, cardID)
	err := s.persistDeleteLocked(cardID)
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

func (s *Store) walPath() string {
	return s.path + ".wal"
}

func (s *Store) appendWALLocked(rec walRecord) error {
	if s.path == "" {
		return nil
	}
	if s.walFile == nil {
		if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(s.walPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		s.walFile = f
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	n, err := s.walFile.Write(line)
	if err != nil {
		_ = s.walFile.Close()
		s.walFile = nil
		return err
	}
	s.walOps++
	s.walBytes += n
	if s.walOps >= walCompactOpsThreshold || s.walBytes >= walCompactBytesThreshold {
		return s.compactLocked()
	}
	return nil
}

func (s *Store) persistPutLocked(c *Card) error {
	if s.path == "" {
		return nil
	}
	enc, err := json.Marshal(c)
	if err != nil {
		return err
	}
	s.encoded[c.ID] = enc
	return s.appendWALLocked(walRecord{
		Op:   "put",
		ID:   c.ID,
		Card: json.RawMessage(enc),
	})
}

func (s *Store) persistPatchLocked(c *Card, serializedState []byte) error {
	if s.path == "" {
		return nil
	}
	delete(s.encoded, c.ID)
	return s.appendWALLocked(walRecord{
		Op:            "patch",
		ID:            c.ID,
		State:         json.RawMessage(serializedState),
		StateRevision: c.StateRevision,
		Detached:      c.Detached,
		DetachedAt:    c.DetachedAt,
		Pinned:        c.Pinned,
		UpdatedAt:     c.UpdatedAt,
	})
}

func (s *Store) persistDeleteLocked(cardID string) error {
	if s.path == "" {
		return nil
	}
	return s.appendWALLocked(walRecord{
		Op: "del",
		ID: cardID,
	})
}

func (s *Store) compactLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	if s.walFile != nil {
		_ = s.walFile.Close()
		s.walFile = nil
	}

	// Assemble compact JSON object directly from per-card cached byte slices.
	est := 2
	for id, c := range s.cards {
		enc, ok := s.encoded[id]
		if !ok || len(enc) == 0 {
			b, err := json.Marshal(c)
			if err != nil {
				return err
			}
			enc = b
			s.encoded[id] = enc
		}
		est += len(id) + len(enc) + 6
	}
	var buf bytes.Buffer
	buf.Grow(est)
	buf.WriteByte('{')
	first := true
	for id := range s.cards {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		keyBytes, _ := json.Marshal(id)
		buf.Write(keyBytes)
		buf.WriteByte(':')
		buf.Write(s.encoded[id])
	}
	buf.WriteByte('}')

	tmp := fmt.Sprintf("%s.%s.tmp", s.path, randHex(4))
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(s.walPath())
	s.walOps = 0
	s.walBytes = 0
	return nil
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
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch val := v.(type) {
	case nil, bool, float64, string, json.Number:
		return val
	case int:
		return float64(val)
	case int8:
		return float64(val)
	case int16:
		return float64(val)
	case int32:
		return float64(val)
	case int64:
		return float64(val)
	case uint:
		return float64(val)
	case uint8:
		return float64(val)
	case uint16:
		return float64(val)
	case uint32:
		return float64(val)
	case uint64:
		return float64(val)
	case float32:
		return float64(val)
	case map[string]any:
		return cloneMap(val)
	case []any:
		cp := make([]any, len(val))
		for i, elem := range val {
			cp[i] = cloneValue(elem)
		}
		return cp
	case []string:
		cp := make([]any, len(val))
		for i, elem := range val {
			cp[i] = elem
		}
		return cp
	case []map[string]any:
		cp := make([]any, len(val))
		for i, elem := range val {
			cp[i] = cloneMap(elem)
		}
		return cp
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return val
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			return val
		}
		return out
	}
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
