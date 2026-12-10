package board

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	ErrFolderNotFound = errors.New("BOARD_FOLDER_NOT_FOUND")
	ErrInvalidInput   = errors.New("BOARD_INVALID_INPUT")
)

// Folder is a user-organized collapsible stack on the Chalkboard.
type Folder struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Collapsed bool     `json:"collapsed"`
	CardIDs   []string `json:"cardIds"`
}

// Document stores Chalkboard layout separately from Showcard entities.
type Document struct {
	Version int      `json:"version"`
	Order   []string `json:"order"`
	Folders []Folder `json:"folders"`
}

// Store persists the Chalkboard layout atomically to board.json.
type Store struct {
	mu       sync.RWMutex
	path     string
	doc      Document
	onChange []func()
}

// Open loads board.json or initializes an empty Chalkboard document.
func Open(path string) (*Store, error) {
	st := &Store{
		path: path,
		doc: Document{
			Version: 1,
			Order:   []string{},
			Folders: []Folder{},
		},
	}
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		var loaded Document
		if err := json.Unmarshal(data, &loaded); err == nil {
			st.doc = normalizeDoc(loaded)
		}
	}
	return st, nil
}

// OnChange registers a listener invoked after any layout mutation.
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

// Get returns a defensive copy of the current Chalkboard layout.
func (s *Store) Get() Document {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneDoc(s.doc)
}

// Reconcile aligns the layout with liveCardIDs (pruning deleted IDs, prepending newly minted IDs).
func (s *Store) Reconcile(liveCardIDs []string) Document {
	s.mu.Lock()
	liveSet := make(map[string]struct{}, len(liveCardIDs))
	for _, id := range liveCardIDs {
		if id != "" {
			liveSet[id] = struct{}{}
		}
	}

	seen := make(map[string]struct{}, len(liveCardIDs))
	changed := false

	// Prune & deduplicate folders first.
	for i := range s.doc.Folders {
		orig := s.doc.Folders[i].CardIDs
		filtered := make([]string, 0, len(orig))
		for _, id := range orig {
			if _, ok := liveSet[id]; !ok {
				changed = true
				continue
			}
			if _, dup := seen[id]; dup {
				changed = true
				continue
			}
			seen[id] = struct{}{}
			filtered = append(filtered, id)
		}
		if len(filtered) != len(orig) {
			changed = true
		}
		s.doc.Folders[i].CardIDs = filtered
	}

	// Prune & deduplicate root order.
	nextOrder := make([]string, 0, len(liveCardIDs))
	for _, id := range s.doc.Order {
		if _, ok := liveSet[id]; !ok {
			changed = true
			continue
		}
		if _, dup := seen[id]; dup {
			changed = true
			continue
		}
		seen[id] = struct{}{}
		nextOrder = append(nextOrder, id)
	}

	// Prepend newly discovered live cards so freshly minted cards appear at the front.
	added := make([]string, 0)
	for _, id := range liveCardIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			added = append(added, id)
			changed = true
		}
	}
	if len(added) > 0 {
		s.doc.Order = append(added, nextOrder...)
	} else {
		s.doc.Order = nextOrder
	}

	if changed {
		_ = s.persistLocked()
	}
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	return cp
}

// CreateFolder creates a new folder stack, optionally moving initialCardIDs into it.
func (s *Store) CreateFolder(name string, initialCardIDs []string) (Folder, Document, error) {
	label := strings.TrimSpace(name)
	if label == "" {
		label = "新分组"
	}

	s.mu.Lock()
	cleanIDs := make([]string, 0, len(initialCardIDs))
	seen := map[string]struct{}{}
	for _, id := range initialCardIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		s.removeCardLocked(id)
		cleanIDs = append(cleanIDs, id)
	}

	f := Folder{
		ID:        "folder-" + randHex(5),
		Name:      label,
		Collapsed: len(cleanIDs) > 0,
		CardIDs:   cleanIDs,
	}
	s.doc.Folders = append([]Folder{f}, s.doc.Folders...)
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Folder{}, Document{}, err
	}
	s.emitChange()
	return cloneFolder(f), cp, nil
}

// RenameFolder updates a folder's display name.
func (s *Store) RenameFolder(folderID, name string) (Document, error) {
	label := strings.TrimSpace(name)
	if label == "" {
		return Document{}, ErrInvalidInput
	}
	s.mu.Lock()
	idx := s.findFolderLocked(folderID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrFolderNotFound
	}
	s.doc.Folders[idx].Name = label
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// SetFolderCollapsed sets whether a folder stack is collapsed or expanded.
func (s *Store) SetFolderCollapsed(folderID string, collapsed bool) (Document, error) {
	s.mu.Lock()
	idx := s.findFolderLocked(folderID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrFolderNotFound
	}
	s.doc.Folders[idx].Collapsed = collapsed
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// DeleteFolder ungroups a folder and returns all its cards to the root Chalkboard.
func (s *Store) DeleteFolder(folderID string) (Document, error) {
	s.mu.Lock()
	idx := s.findFolderLocked(folderID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrFolderNotFound
	}
	released := append([]string{}, s.doc.Folders[idx].CardIDs...)
	s.doc.Folders = append(s.doc.Folders[:idx], s.doc.Folders[idx+1:]...)
	if len(released) > 0 {
		s.doc.Order = append(released, s.doc.Order...)
	}
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// MoveCard moves cardID into targetFolderID (or root Order when empty) at index.
func (s *Store) MoveCard(cardID, targetFolderID string, index int) (Document, error) {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return Document{}, ErrInvalidInput
	}
	s.mu.Lock()
	if targetFolderID != "" && s.findFolderLocked(targetFolderID) < 0 {
		s.mu.Unlock()
		return Document{}, ErrFolderNotFound
	}
	s.removeCardLocked(cardID)

	if targetFolderID == "" {
		s.doc.Order = insertAt(s.doc.Order, cardID, index)
	} else {
		fIdx := s.findFolderLocked(targetFolderID)
		s.doc.Folders[fIdx].CardIDs = insertAt(s.doc.Folders[fIdx].CardIDs, cardID, index)
	}
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// GroupCards merges sourceCardID with targetCardID into a folder stack.
// If targetCardID is already inside a folder, sourceCardID joins that folder.
func (s *Store) GroupCards(sourceCardID, targetCardID, defaultName string) (Folder, Document, error) {
	sourceCardID = strings.TrimSpace(sourceCardID)
	targetCardID = strings.TrimSpace(targetCardID)
	if sourceCardID == "" || targetCardID == "" || sourceCardID == targetCardID {
		return Folder{}, Document{}, ErrInvalidInput
	}

	s.mu.Lock()
	for i := range s.doc.Folders {
		for _, id := range s.doc.Folders[i].CardIDs {
			if id == targetCardID {
				s.removeCardLocked(sourceCardID)
				s.doc.Folders[i].CardIDs = append(s.doc.Folders[i].CardIDs, sourceCardID)
				err := s.persistLocked()
				f := cloneFolder(s.doc.Folders[i])
				cp := cloneDoc(s.doc)
				s.mu.Unlock()
				if err != nil {
					return Folder{}, Document{}, err
				}
				s.emitChange()
				return f, cp, nil
			}
		}
	}

	s.removeCardLocked(sourceCardID)
	s.removeCardLocked(targetCardID)
	label := strings.TrimSpace(defaultName)
	if label == "" {
		label = "新分组"
	}
	f := Folder{
		ID:        "folder-" + randHex(5),
		Name:      label,
		Collapsed: true,
		CardIDs:   []string{targetCardID, sourceCardID},
	}
	s.doc.Folders = append([]Folder{f}, s.doc.Folders...)
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Folder{}, Document{}, err
	}
	s.emitChange()
	return cloneFolder(f), cp, nil
}

func (s *Store) findFolderLocked(folderID string) int {
	for i := range s.doc.Folders {
		if s.doc.Folders[i].ID == folderID {
			return i
		}
	}
	return -1
}

func (s *Store) removeCardLocked(cardID string) {
	s.doc.Order = removeItem(s.doc.Order, cardID)
	for i := range s.doc.Folders {
		s.doc.Folders[i].CardIDs = removeItem(s.doc.Folders[i].CardIDs, cardID)
	}
}

func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%s.tmp", s.path, randHex(4))
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func normalizeDoc(d Document) Document {
	if d.Version <= 0 {
		d.Version = 1
	}
	if d.Order == nil {
		d.Order = []string{}
	}
	if d.Folders == nil {
		d.Folders = []Folder{}
	}
	for i := range d.Folders {
		if d.Folders[i].CardIDs == nil {
			d.Folders[i].CardIDs = []string{}
		}
	}
	return d
}

func cloneFolder(f Folder) Folder {
	cp := f
	cp.CardIDs = append([]string{}, f.CardIDs...)
	return cp
}

func cloneDoc(d Document) Document {
	out := Document{
		Version: d.Version,
		Order:   append([]string{}, d.Order...),
		Folders: make([]Folder, len(d.Folders)),
	}
	for i, f := range d.Folders {
		out.Folders[i] = cloneFolder(f)
	}
	return out
}

func removeItem(list []string, target string) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		if item != target {
			out = append(out, item)
		}
	}
	return out
}

func insertAt(list []string, item string, index int) []string {
	if index < 0 || index > len(list) {
		index = len(list)
	}
	out := make([]string, 0, len(list)+1)
	out = append(out, list[:index]...)
	out = append(out, item)
	out = append(out, list[index:]...)
	return out
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
