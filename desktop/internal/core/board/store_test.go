package board

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBoardStoreMultiPageAndCollectionV3(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// First Reconcile populates Collection AND seeds Home page with live cards.
	doc := st.Reconcile([]string{"c1", "c2"})
	if doc.Version != 3 || doc.ActivePageID != "home" || len(doc.Pages) != 1 {
		t.Fatalf("unexpected initial doc: %+v", doc)
	}
	if !reflect.DeepEqual(doc.CollectionOrder, []string{"c1", "c2"}) {
		t.Fatalf("CollectionOrder = %v, want [c1 c2]", doc.CollectionOrder)
	}
	if doc.Pages[0].Root == nil || doc.Pages[0].Root.Kind != "row" {
		t.Fatalf("expected seeded Home row, got %+v", doc.Pages[0].Root)
	}

	// CreatePage & RenamePage & SetActivePage
	p2, doc, err := st.CreatePage("研究")
	if err != nil || p2.Name != "研究" || doc.ActivePageID != p2.ID || len(doc.Pages) != 2 {
		t.Fatalf("CreatePage failed: p2=%+v doc=%+v err=%v", p2, doc, err)
	}
	doc, err = st.AddCardToPage(p2.ID, "c1")
	if err != nil {
		t.Fatalf("AddCardToPage: %v", err)
	}
	// Removing c1 from p2 leaves c1 intact in Collection and on Home.
	doc, err = st.RemoveCardFromPage(p2.ID, "c1")
	if err != nil {
		t.Fatalf("RemoveCardFromPage: %v", err)
	}
	if doc.Pages[1].Root != nil || !containsStr(doc.CollectionOrder, "c1") {
		t.Fatalf("RemoveCardFromPage should keep card in Collection: %+v", doc)
	}

	// SetPageLayout normalizes nested same-axis splits.
	nested := &LayoutNode{
		ID:   "r1",
		Kind: "row",
		Children: []*LayoutNode{
			{ID: "s1", Kind: "slot", CardIDs: []string{"c1"}, ActiveCardID: "c1"},
			{ID: "r2", Kind: "row", Children: []*LayoutNode{{ID: "s2", Kind: "slot", CardIDs: []string{"c2"}, ActiveCardID: "c2"}}, Weights: []float64{1}},
		},
		Weights: []float64{1.3, 0.7},
	}
	doc, err = st.SetPageLayout("home", nested)
	if err != nil || doc.Pages[0].Root == nil || len(doc.Pages[0].Root.Children) != 2 {
		t.Fatalf("SetPageLayout failed: %+v err=%v", doc, err)
	}

	// Collection GroupCards does NOT remove cards from Home Chalkboard!
	f, doc, err := st.GroupCards("c2", "c1", "合集")
	if err != nil || !f.Collapsed || !reflect.DeepEqual(f.CardIDs, []string{"c1", "c2"}) {
		t.Fatalf("GroupCards failed: f=%+v err=%v", f, err)
	}
	if len(collectTreeCardIDs(doc.Pages[0].Root)) != 2 {
		t.Fatalf("GroupCards must not remove cards from Chalkboard page")
	}

	// DeletePage works for p2, refuses deleting last remaining page.
	doc, err = st.DeletePage(p2.ID)
	if err != nil || len(doc.Pages) != 1 || doc.ActivePageID != "home" {
		t.Fatalf("DeletePage failed: doc=%+v err=%v", doc, err)
	}
	if _, err := st.DeletePage("home"); !errors.Is(err, ErrLastPage) {
		t.Fatalf("expected ErrLastPage, got %v", err)
	}

	// Reopen verifies disk persistence.
	st2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	reloaded := st2.Get()
	if reloaded.Version != 3 || len(reloaded.Folders) != 1 || len(reloaded.Pages) != 1 {
		t.Fatalf("reloaded mismatch: %+v", reloaded)
	}

	// v1 board.json migration
	v1Path := filepath.Join(t.TempDir(), "v1.json")
	_ = os.WriteFile(v1Path, []byte(`{"version":1,"order":["a","b"],"folders":[]}`), 0o600)
	stV1, err := Open(v1Path)
	if err != nil {
		t.Fatalf("Open v1: %v", err)
	}
	v1Doc := stV1.Get()
	if v1Doc.Version != 3 || len(v1Doc.Pages) != 1 || v1Doc.Pages[0].Shape != "home" || !reflect.DeepEqual(collectTreeCardIDs(v1Doc.Pages[0].Root), []string{"a", "b"}) {
		t.Fatalf("v1 migration failed: %+v", v1Doc)
	}

	// Page shapes, ReorderPages, MoveCardToPage, CreatePageWithCard
	pageA, doc, err := stV1.CreatePage("研究")
	if err != nil || pageA.Shape != "circle" {
		t.Fatalf("CreatePage shape mismatch: %+v err=%v", pageA, err)
	}
	pageB, doc, err := stV1.CreatePageWithCard("a", "home", "新页")
	if err != nil || pageB.Shape != "triangle" || doc.ActivePageID != pageB.ID {
		t.Fatalf("CreatePageWithCard failed: %+v err=%v", pageB, err)
	}
	if !reflect.DeepEqual(collectTreeCardIDs(doc.Pages[0].Root), []string{"b"}) || !reflect.DeepEqual(collectTreeCardIDs(doc.Pages[2].Root), []string{"a"}) {
		t.Fatalf("card move on CreatePageWithCard failed: %+v", doc.Pages)
	}
	doc, err = stV1.MoveCardToPage("a", pageB.ID, pageA.ID)
	if err != nil || doc.ActivePageID != pageA.ID || !reflect.DeepEqual(collectTreeCardIDs(doc.Pages[1].Root), []string{"a"}) {
		t.Fatalf("MoveCardToPage failed: %+v err=%v", doc, err)
	}
	doc, err = stV1.ReorderPages(2, 1)
	if err != nil || doc.Pages[1].ID != pageB.ID || doc.Pages[2].ID != pageA.ID {
		t.Fatalf("ReorderPages failed: %+v err=%v", doc.Pages, err)
	}
}
