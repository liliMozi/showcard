package board

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	ErrFolderNotFound = errors.New("BOARD_FOLDER_NOT_FOUND")
	ErrPageNotFound   = errors.New("BOARD_PAGE_NOT_FOUND")
	ErrLastPage       = errors.New("BOARD_CANNOT_DELETE_LAST_PAGE")
	ErrInvalidInput   = errors.New("BOARD_INVALID_INPUT")
)

const minSplitWeight = 0.12

var pageShapeRotation = []string{"circle", "triangle", "square", "diamond", "pentagon", "star"}

func nextPageShape(existing []Page) string {
	used := 0
	for _, p := range existing {
		if p.ID != "home" && p.Shape != "home" {
			used++
		}
	}
	return pageShapeRotation[used%len(pageShapeRotation)]
}

// LayoutNode represents a recursive Chalkboard tiling tree node ("row", "column", or "slot").
type LayoutNode struct {
	ID           string        `json:"id"`
	Kind         string        `json:"kind"` // "row" | "column" | "slot"
	Children     []*LayoutNode `json:"children,omitempty"`
	Weights      []float64     `json:"weights,omitempty"`
	CardIDs      []string      `json:"cardIds,omitempty"`
	ActiveCardID string        `json:"activeCardId,omitempty"`
}

// Page represents a single Infinity Chalkboard workspace page.
type Page struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Shape string      `json:"shape,omitempty"`
	Root  *LayoutNode `json:"root"`
}

// Folder is a user-organized collapsible stack in the Collection view.
type Folder struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Collapsed bool     `json:"collapsed"`
	CardIDs   []string `json:"cardIds"`
}

// Document stores multi-page Chalkboard layouts and Collection organization separately from card entities.
type Document struct {
	Version         int      `json:"version"`
	ActivePageID    string   `json:"activePageId"`
	Pages           []Page   `json:"pages"`
	CollectionOrder []string `json:"collectionOrder"`
	Folders         []Folder `json:"folders"`

	// Legacy v1/v2 fields accepted on read only for transparent migration.
	LegacyOrder []string    `json:"order,omitempty"`
	LegacyRoot  *LayoutNode `json:"root,omitempty"`
	LegacyShelf []string    `json:"shelfOrder,omitempty"`
}

// Store persists the Chalkboard layout atomically to board.json.
type Store struct {
	mu        sync.RWMutex
	path      string
	doc       Document
	onBoard   map[string]struct{}
	needsSeed bool
	onChange  []func()
}

// Open loads board.json (auto-migrating v1/v2 to v3 multi-page) or initializes a default Home page.
func Open(path string) (*Store, error) {
	st := &Store{
		path:      path,
		onBoard:   map[string]struct{}{},
		needsSeed: true,
		doc: Document{
			Version:         3,
			ActivePageID:    "home",
			Pages:           []Page{{ID: "home", Name: "主页", Shape: "home", Root: nil}},
			CollectionOrder: []string{},
			Folders:         []Folder{},
		},
	}
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		var loaded Document
		if err := json.Unmarshal(data, &loaded); err == nil {
			st.needsSeed = loaded.Version < 3
			st.doc = normalizeDoc(loaded)
		}
	}
	st.rebuildOnBoardLocked()
	return st, nil
}

func (s *Store) rebuildOnBoardLocked() {
	next := make(map[string]struct{})
	for _, p := range s.doc.Pages {
		for _, id := range collectTreeCardIDs(p.Root) {
			if id != "" {
				next[id] = struct{}{}
			}
		}
	}
	s.onBoard = next
}

// HasCardOnPages reports in O(1) whether cardID is currently placed on any Chalkboard page.
func (s *Store) HasCardOnPages(cardID string) bool {
	s.mu.RLock()
	_, ok := s.onBoard[cardID]
	s.mu.RUnlock()
	return ok
}

// OnBoardCardSet returns a shallow copy of all card IDs currently placed on any Chalkboard page.
func (s *Store) OnBoardCardSet() map[string]bool {
	s.mu.RLock()
	out := make(map[string]bool, len(s.onBoard))
	for id := range s.onBoard {
		out[id] = true
	}
	s.mu.RUnlock()
	return out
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

// Reconcile aligns every Chalkboard page and the Collection library with liveCardIDs.
// Collection always contains ALL live cards (each once across Folders and CollectionOrder).
// Chalkboard pages independently reference whichever cards are placed on them.
func (s *Store) Reconcile(liveCardIDs []string) Document {
	s.mu.Lock()
	liveSet := make(map[string]struct{}, len(liveCardIDs))
	for _, id := range liveCardIDs {
		if id != "" {
			liveSet[id] = struct{}{}
		}
	}

	changed := false

	// 1. Prune deleted cards from every Chalkboard page's layout tree.
	for i := range s.doc.Pages {
		pageSeen := map[string]struct{}{}
		pruned, pChanged := pruneNode(s.doc.Pages[i].Root, liveSet, pageSeen)
		if pChanged {
			changed = true
		}
		s.doc.Pages[i].Root = normalizeNode(pruned)
	}

	// 2. Reconcile Collection (Folders + CollectionOrder) to contain every live card exactly once.
	colSeen := make(map[string]struct{}, len(liveCardIDs))
	for i := range s.doc.Folders {
		orig := s.doc.Folders[i].CardIDs
		filtered := make([]string, 0, len(orig))
		for _, id := range orig {
			if _, ok := liveSet[id]; !ok {
				changed = true
				continue
			}
			if _, dup := colSeen[id]; dup {
				changed = true
				continue
			}
			colSeen[id] = struct{}{}
			filtered = append(filtered, id)
		}
		if len(filtered) != len(orig) {
			changed = true
		}
		s.doc.Folders[i].CardIDs = filtered
	}

	nextCol := make([]string, 0, len(liveCardIDs))
	for _, id := range s.doc.CollectionOrder {
		if _, ok := liveSet[id]; !ok {
			changed = true
			continue
		}
		if _, dup := colSeen[id]; dup {
			changed = true
			continue
		}
		colSeen[id] = struct{}{}
		nextCol = append(nextCol, id)
	}
	added := make([]string, 0)
	for _, id := range liveCardIDs {
		if id == "" {
			continue
		}
		if _, ok := colSeen[id]; !ok {
			colSeen[id] = struct{}{}
			added = append(added, id)
			changed = true
		}
	}
	if len(added) > 0 {
		s.doc.CollectionOrder = append(added, nextCol...)
	} else if len(nextCol) != len(s.doc.CollectionOrder) {
		s.doc.CollectionOrder = nextCol
		changed = true
	}

	// 3. First-time seed: if this is a brand-new or migrated store with empty Home page and existing live cards,
	// tile up to 3 cards onto Home so the user immediately sees live draggable cards on the Chalkboard.
	if s.needsSeed && len(s.doc.Pages) > 0 && s.doc.Pages[0].Root == nil && len(liveCardIDs) > 0 {
		limit := len(liveCardIDs)
		if limit > 3 {
			limit = 3
		}
		for i := 0; i < limit; i++ {
			if liveCardIDs[i] != "" {
				s.doc.Pages[0].Root = appendCardToTree(s.doc.Pages[0].Root, liveCardIDs[i])
			}
		}
		s.needsSeed = false
		changed = true
	} else if s.needsSeed && len(s.doc.Pages) > 0 && s.doc.Pages[0].Root != nil {
		s.needsSeed = false
	}

	if changed {
		s.rebuildOnBoardLocked()
		_ = s.persistLocked()
	}
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	return cp
}

// ─── Multi-Page Chalkboard Operations ────────────────────────────────────────

// CreatePage appends a new Chalkboard page and makes it active.
func (s *Store) CreatePage(name string) (Page, Document, error) {
	s.mu.Lock()
	label := strings.TrimSpace(name)
	if label == "" {
		label = fmt.Sprintf("页面 %d", len(s.doc.Pages)+1)
	}
	p := Page{
		ID:    "page-" + randHex(4),
		Name:  label,
		Shape: nextPageShape(s.doc.Pages),
		Root:  nil,
	}
	s.doc.Pages = append(s.doc.Pages, p)
	s.doc.ActivePageID = p.ID
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Page{}, Document{}, err
	}
	s.emitChange()
	return clonePage(p), cp, nil
}

// RenamePage renames a Chalkboard page.
func (s *Store) RenamePage(pageID, name string) (Document, error) {
	label := strings.TrimSpace(name)
	if label == "" {
		return Document{}, ErrInvalidInput
	}
	s.mu.Lock()
	idx := s.findPageLocked(pageID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrPageNotFound
	}
	s.doc.Pages[idx].Name = label
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// SetActivePage switches the active Chalkboard page.
func (s *Store) SetActivePage(pageID string) (Document, error) {
	s.mu.Lock()
	idx := s.findPageLocked(pageID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrPageNotFound
	}
	s.doc.ActivePageID = s.doc.Pages[idx].ID
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// DeletePage removes a Chalkboard page (refusing if it is the last remaining page).
func (s *Store) DeletePage(pageID string) (Document, error) {
	s.mu.Lock()
	if len(s.doc.Pages) <= 1 {
		s.mu.Unlock()
		return Document{}, ErrLastPage
	}
	idx := s.findPageLocked(pageID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrPageNotFound
	}
	s.doc.Pages = append(s.doc.Pages[:idx], s.doc.Pages[idx+1:]...)
	if s.doc.ActivePageID == pageID {
		nextIdx := idx
		if nextIdx >= len(s.doc.Pages) {
			nextIdx = len(s.doc.Pages) - 1
		}
		s.doc.ActivePageID = s.doc.Pages[nextIdx].ID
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

// SetPageLayout replaces and normalizes a page's tiling tree.
func (s *Store) SetPageLayout(pageID string, root *LayoutNode) (Document, error) {
	s.mu.Lock()
	idx := s.resolvePageIndexLocked(pageID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrPageNotFound
	}
	s.doc.Pages[idx].Root = normalizeNode(cloneNode(root))
	s.needsSeed = false
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// AddCardToPage tiles cardID onto pageID (or active page when empty) if not already on that page.
func (s *Store) AddCardToPage(pageID, cardID string) (Document, error) {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return Document{}, ErrInvalidInput
	}
	s.mu.Lock()
	idx := s.resolvePageIndexLocked(pageID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrPageNotFound
	}
	if !containsStr(collectTreeCardIDs(s.doc.Pages[idx].Root), cardID) {
		s.doc.Pages[idx].Root = appendCardToTree(s.doc.Pages[idx].Root, cardID)
	}
	s.needsSeed = false
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// RemoveCardFromPage removes cardID from a single Chalkboard page while preserving it in Collection.
func (s *Store) RemoveCardFromPage(pageID, cardID string) (Document, error) {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return Document{}, ErrInvalidInput
	}
	s.mu.Lock()
	idx := s.resolvePageIndexLocked(pageID)
	if idx < 0 {
		s.mu.Unlock()
		return Document{}, ErrPageNotFound
	}
	s.doc.Pages[idx].Root = removeCardFromNode(s.doc.Pages[idx].Root, cardID)
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// ReorderPages moves the page at fromIndex to toIndex.
func (s *Store) ReorderPages(fromIndex, toIndex int) (Document, error) {
	s.mu.Lock()
	n := len(s.doc.Pages)
	if fromIndex < 0 || fromIndex >= n || toIndex < 0 || toIndex >= n {
		s.mu.Unlock()
		return Document{}, ErrInvalidInput
	}
	if fromIndex == toIndex {
		cp := cloneDoc(s.doc)
		s.mu.Unlock()
		return cp, nil
	}
	page := s.doc.Pages[fromIndex]
	without := append(append([]Page{}, s.doc.Pages[:fromIndex]...), s.doc.Pages[fromIndex+1:]...)
	next := make([]Page, 0, n)
	next = append(next, without[:toIndex]...)
	next = append(next, page)
	next = append(next, without[toIndex:]...)
	s.doc.Pages = next
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// MoveCardToPage moves cardID from fromPageID (when non-empty and distinct) onto toPageID and activates toPageID.
func (s *Store) MoveCardToPage(cardID, fromPageID, toPageID string) (Document, error) {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return Document{}, ErrInvalidInput
	}
	s.mu.Lock()
	toIdx := s.findPageLocked(toPageID)
	if toIdx < 0 {
		s.mu.Unlock()
		return Document{}, ErrPageNotFound
	}
	if fromPageID != "" && fromPageID != toPageID {
		if fromIdx := s.findPageLocked(fromPageID); fromIdx >= 0 {
			s.doc.Pages[fromIdx].Root = removeCardFromNode(s.doc.Pages[fromIdx].Root, cardID)
		}
	}
	if !containsStr(collectTreeCardIDs(s.doc.Pages[toIdx].Root), cardID) {
		s.doc.Pages[toIdx].Root = appendCardToTree(s.doc.Pages[toIdx].Root, cardID)
	}
	s.doc.ActivePageID = s.doc.Pages[toIdx].ID
	s.needsSeed = false
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Document{}, err
	}
	s.emitChange()
	return cp, nil
}

// CreatePageWithCard creates a new page, moves cardID onto it, and activates the new page.
func (s *Store) CreatePageWithCard(cardID, fromPageID, name string) (Page, Document, error) {
	cardID = strings.TrimSpace(cardID)
	if cardID == "" {
		return Page{}, Document{}, ErrInvalidInput
	}
	s.mu.Lock()
	label := strings.TrimSpace(name)
	if label == "" {
		label = fmt.Sprintf("页面 %d", len(s.doc.Pages)+1)
	}
	if fromPageID != "" {
		if fromIdx := s.findPageLocked(fromPageID); fromIdx >= 0 {
			s.doc.Pages[fromIdx].Root = removeCardFromNode(s.doc.Pages[fromIdx].Root, cardID)
		}
	}
	p := Page{
		ID:    "page-" + randHex(4),
		Name:  label,
		Shape: nextPageShape(s.doc.Pages),
		Root:  newSlotNode(cardID),
	}
	s.doc.Pages = append(s.doc.Pages, p)
	s.doc.ActivePageID = p.ID
	s.needsSeed = false
	err := s.persistLocked()
	cp := cloneDoc(s.doc)
	s.mu.Unlock()
	if err != nil {
		return Page{}, Document{}, err
	}
	s.emitChange()
	return clonePage(p), cp, nil
}

// ─── Collection Messy-Stack Operations ────────────────────────────

// CreateFolder creates a new folder stack in Collection, moving initialCardIDs into it.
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
		s.removeFromCollectionLocked(id)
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

// RenameFolder updates a Collection folder's display name.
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

// SetFolderCollapsed sets whether a Collection folder stack is collapsed or expanded.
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

// DeleteFolder dissolves a Collection folder and returns all its cards to CollectionOrder.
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
		s.doc.CollectionOrder = append(released, s.doc.CollectionOrder...)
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

// MoveCard moves cardID inside Collection (targetFolderID == "" ungroups to CollectionOrder, else moves into folder).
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
	s.removeFromCollectionLocked(cardID)

	if targetFolderID == "" {
		s.doc.CollectionOrder = insertAt(s.doc.CollectionOrder, cardID, index)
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

// GroupCards merges sourceCardID with targetCardID into a Collection messy-stack folder.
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
				s.removeFromCollectionLocked(sourceCardID)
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

	s.removeFromCollectionLocked(sourceCardID)
	s.removeFromCollectionLocked(targetCardID)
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

// ─── Internal Helpers ────────────────────────────────────────────────────────

func (s *Store) findPageLocked(pageID string) int {
	for i := range s.doc.Pages {
		if s.doc.Pages[i].ID == pageID {
			return i
		}
	}
	return -1
}

func (s *Store) resolvePageIndexLocked(pageID string) int {
	if pageID == "" {
		pageID = s.doc.ActivePageID
	}
	if idx := s.findPageLocked(pageID); idx >= 0 {
		return idx
	}
	if len(s.doc.Pages) > 0 {
		return 0
	}
	return -1
}

func (s *Store) findFolderLocked(folderID string) int {
	for i := range s.doc.Folders {
		if s.doc.Folders[i].ID == folderID {
			return i
		}
	}
	return -1
}

func (s *Store) removeFromCollectionLocked(cardID string) {
	s.doc.CollectionOrder = removeItem(s.doc.CollectionOrder, cardID)
	for i := range s.doc.Folders {
		s.doc.Folders[i].CardIDs = removeItem(s.doc.Folders[i].CardIDs, cardID)
	}
}

func (s *Store) persistLocked() error {
	s.rebuildOnBoardLocked()
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	out := cloneDoc(s.doc)
	out.LegacyOrder = nil
	out.LegacyRoot = nil
	out.LegacyShelf = nil
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%s.tmp", s.path, randHex(4))
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func newSlotNode(cardID string) *LayoutNode {
	return &LayoutNode{
		ID:           "slot-" + randHex(4),
		Kind:         "slot",
		CardIDs:      []string{cardID},
		ActiveCardID: cardID,
	}
}

func appendCardToTree(root *LayoutNode, cardID string) *LayoutNode {
	if root == nil {
		return newSlotNode(cardID)
	}
	if root.Kind == "slot" {
		return normalizeNode(&LayoutNode{
			ID:       "split-" + randHex(4),
			Kind:     "row",
			Children: []*LayoutNode{root, newSlotNode(cardID)},
			Weights:  []float64{1, 1},
		})
	}
	if root.Kind == "row" && len(root.Children) < 3 {
		cp := cloneNode(root)
		cp.Children = append(cp.Children, newSlotNode(cardID))
		cp.Weights = append(cp.Weights, 1)
		return normalizeNode(cp)
	}
	if root.Kind == "row" && len(root.Children) > 0 {
		cp := cloneNode(root)
		lastIdx := len(cp.Children) - 1
		last := cp.Children[lastIdx]
		cp.Children[lastIdx] = &LayoutNode{
			ID:       "split-" + randHex(4),
			Kind:     "column",
			Children: []*LayoutNode{last, newSlotNode(cardID)},
			Weights:  []float64{1, 1},
		}
		return normalizeNode(cp)
	}
	return normalizeNode(&LayoutNode{
		ID:       "split-" + randHex(4),
		Kind:     "row",
		Children: []*LayoutNode{cloneNode(root), newSlotNode(cardID)},
		Weights:  []float64{1, 1},
	})
}

func removeCardFromNode(node *LayoutNode, cardID string) *LayoutNode {
	if node == nil {
		return nil
	}
	if node.Kind == "slot" {
		filtered := removeItem(node.CardIDs, cardID)
		if len(filtered) == 0 {
			return nil
		}
		cp := cloneNode(node)
		cp.CardIDs = filtered
		if cp.ActiveCardID == cardID {
			cp.ActiveCardID = filtered[0]
		}
		return cp
	}
	cp := cloneNode(node)
	nextChildren := make([]*LayoutNode, 0, len(cp.Children))
	nextWeights := make([]float64, 0, len(cp.Children))
	for i, ch := range cp.Children {
		rem := removeCardFromNode(ch, cardID)
		if rem != nil {
			nextChildren = append(nextChildren, rem)
			w := 1.0
			if i < len(cp.Weights) && cp.Weights[i] > 0 {
				w = cp.Weights[i]
			}
			nextWeights = append(nextWeights, w)
		}
	}
	cp.Children = nextChildren
	cp.Weights = nextWeights
	return normalizeNode(cp)
}

func pruneNode(node *LayoutNode, liveSet, seen map[string]struct{}) (*LayoutNode, bool) {
	if node == nil {
		return nil, false
	}
	if node.Kind == "slot" {
		changed := false
		kept := make([]string, 0, len(node.CardIDs))
		for _, id := range node.CardIDs {
			if _, ok := liveSet[id]; !ok {
				changed = true
				continue
			}
			if _, dup := seen[id]; dup {
				changed = true
				continue
			}
			seen[id] = struct{}{}
			kept = append(kept, id)
		}
		if len(kept) == 0 {
			return nil, true
		}
		cp := cloneNode(node)
		cp.CardIDs = kept
		if !containsStr(kept, cp.ActiveCardID) {
			cp.ActiveCardID = kept[0]
			changed = true
		}
		return cp, changed
	}

	changed := false
	nextChildren := make([]*LayoutNode, 0, len(node.Children))
	nextWeights := make([]float64, 0, len(node.Children))
	for i, ch := range node.Children {
		pruned, chChanged := pruneNode(ch, liveSet, seen)
		if chChanged {
			changed = true
		}
		if pruned != nil {
			nextChildren = append(nextChildren, pruned)
			w := 1.0
			if i < len(node.Weights) && node.Weights[i] > 0 {
				w = node.Weights[i]
			}
			nextWeights = append(nextWeights, w)
		} else {
			changed = true
		}
	}
	cp := cloneNode(node)
	cp.Children = nextChildren
	cp.Weights = nextWeights
	return cp, changed
}

func normalizeNode(node *LayoutNode) *LayoutNode {
	if node == nil {
		return nil
	}
	if node.ID == "" {
		if node.Kind == "slot" {
			node.ID = "slot-" + randHex(4)
		} else {
			node.ID = "split-" + randHex(4)
		}
	}
	switch node.Kind {
	case "slot":
		seen := map[string]struct{}{}
		clean := make([]string, 0, len(node.CardIDs))
		for _, id := range node.CardIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			clean = append(clean, id)
		}
		if len(clean) == 0 {
			return nil
		}
		active := node.ActiveCardID
		if !containsStr(clean, active) {
			active = clean[0]
		}
		return &LayoutNode{
			ID:           node.ID,
			Kind:         "slot",
			CardIDs:      clean,
			ActiveCardID: active,
		}

	case "row", "column":
		flatChildren := make([]*LayoutNode, 0, len(node.Children))
		flatWeights := make([]float64, 0, len(node.Children))
		for i, rawChild := range node.Children {
			ch := normalizeNode(rawChild)
			if ch == nil {
				continue
			}
			parentW := 1.0
			if i < len(node.Weights) && !math.IsNaN(node.Weights[i]) && !math.IsInf(node.Weights[i], 0) && node.Weights[i] > 0 {
				parentW = node.Weights[i]
			}
			if ch.Kind == node.Kind {
				subSum := 0.0
				for _, sw := range ch.Weights {
					subSum += sw
				}
				if subSum <= 0 {
					subSum = float64(len(ch.Children))
				}
				for j, grand := range ch.Children {
					gw := 1.0
					if j < len(ch.Weights) && ch.Weights[j] > 0 {
						gw = ch.Weights[j]
					}
					flatChildren = append(flatChildren, grand)
					flatWeights = append(flatWeights, math.Max(minSplitWeight, parentW*(gw/subSum)))
				}
			} else {
				flatChildren = append(flatChildren, ch)
				flatWeights = append(flatWeights, math.Max(minSplitWeight, parentW))
			}
		}
		if len(flatChildren) == 0 {
			return nil
		}
		if len(flatChildren) == 1 {
			return flatChildren[0]
		}
		return &LayoutNode{
			ID:       node.ID,
			Kind:     node.Kind,
			Children: flatChildren,
			Weights:  flatWeights,
		}

	default:
		return nil
	}
}

func collectTreeCardIDs(node *LayoutNode) []string {
	if node == nil {
		return nil
	}
	if node.Kind == "slot" {
		return append([]string{}, node.CardIDs...)
	}
	var out []string
	for _, ch := range node.Children {
		out = append(out, collectTreeCardIDs(ch)...)
	}
	return out
}

func normalizeDoc(d Document) Document {
	if d.Folders == nil {
		d.Folders = []Folder{}
	}
	for i := range d.Folders {
		if d.Folders[i].CardIDs == nil {
			d.Folders[i].CardIDs = []string{}
		}
	}

	colOrder := d.CollectionOrder
	if colOrder == nil {
		colOrder = []string{}
	}

	pages := make([]Page, 0, len(d.Pages))
	for _, p := range d.Pages {
		if strings.TrimSpace(p.ID) == "" {
			p.ID = "page-" + randHex(4)
		}
		if strings.TrimSpace(p.Name) == "" {
			p.Name = "主页"
		}
		if p.ID == "home" {
			p.Shape = "home"
		} else if strings.TrimSpace(p.Shape) == "" {
			p.Shape = nextPageShape(pages)
		}
		p.Root = normalizeNode(p.Root)
		pages = append(pages, p)
	}

	// Transparent migration from v1 (`order`) or v2 (`root` + `shelfOrder`).
	if len(pages) == 0 {
		var homeRoot *LayoutNode
		if d.LegacyRoot != nil {
			homeRoot = normalizeNode(d.LegacyRoot)
		} else if len(d.LegacyOrder) > 0 {
			for _, id := range d.LegacyOrder {
				if strings.TrimSpace(id) != "" {
					homeRoot = appendCardToTree(homeRoot, strings.TrimSpace(id))
				}
			}
		}
		pages = []Page{{ID: "home", Name: "主页", Shape: "home", Root: homeRoot}}
		if len(colOrder) == 0 {
			colOrder = append(colOrder, d.LegacyOrder...)
			colOrder = append(colOrder, d.LegacyShelf...)
			colOrder = append(colOrder, collectTreeCardIDs(homeRoot)...)
		}
	}

	activeID := d.ActivePageID
	found := false
	for _, p := range pages {
		if p.ID == activeID {
			found = true
			break
		}
	}
	if !found {
		activeID = pages[0].ID
	}

	return Document{
		Version:         3,
		ActivePageID:    activeID,
		Pages:           pages,
		CollectionOrder: colOrder,
		Folders:         d.Folders,
	}
}

func cloneNode(n *LayoutNode) *LayoutNode {
	if n == nil {
		return nil
	}
	cp := &LayoutNode{
		ID:           n.ID,
		Kind:         n.Kind,
		ActiveCardID: n.ActiveCardID,
	}
	if len(n.CardIDs) > 0 {
		cp.CardIDs = append([]string{}, n.CardIDs...)
	}
	if len(n.Weights) > 0 {
		cp.Weights = append([]float64{}, n.Weights...)
	}
	if len(n.Children) > 0 {
		cp.Children = make([]*LayoutNode, len(n.Children))
		for i, ch := range n.Children {
			cp.Children[i] = cloneNode(ch)
		}
	}
	return cp
}

func clonePage(p Page) Page {
	return Page{ID: p.ID, Name: p.Name, Shape: p.Shape, Root: cloneNode(p.Root)}
}

func cloneFolder(f Folder) Folder {
	cp := f
	cp.CardIDs = append([]string{}, f.CardIDs...)
	return cp
}

func cloneFolders(list []Folder) []Folder {
	out := make([]Folder, len(list))
	for i, f := range list {
		out[i] = cloneFolder(f)
	}
	return out
}

func cloneDoc(d Document) Document {
	pages := make([]Page, len(d.Pages))
	for i, p := range d.Pages {
		pages[i] = clonePage(p)
	}
	return Document{
		Version:         3,
		ActivePageID:    d.ActivePageID,
		Pages:           pages,
		CollectionOrder: append([]string{}, d.CollectionOrder...),
		Folders:         cloneFolders(d.Folders),
	}
}

func containsStr(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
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
