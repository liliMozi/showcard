package board

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestBoardStoreLifecycleAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	changes := 0
	st.OnChange(func() { changes++ })

	// Reconcile adds live cards in order.
	doc := st.Reconcile([]string{"c1", "c2", "c3"})
	if !reflect.DeepEqual(doc.Order, []string{"c1", "c2", "c3"}) {
		t.Fatalf("Order = %v, want [c1 c2 c3]", doc.Order)
	}

	// Group c2 onto c1 -> creates collapsed folder with [c1, c2], leaves c3 in root.
	f, doc, err := st.GroupCards("c2", "c1", "阅读卡片")
	if err != nil {
		t.Fatalf("GroupCards: %v", err)
	}
	if !f.Collapsed || f.Name != "阅读卡片" || !reflect.DeepEqual(f.CardIDs, []string{"c1", "c2"}) {
		t.Fatalf("unexpected folder: %+v", f)
	}
	if !reflect.DeepEqual(doc.Order, []string{"c3"}) {
		t.Fatalf("Order after group = %v, want [c3]", doc.Order)
	}

	// Rename & expand folder.
	doc, err = st.RenameFolder(f.ID, "精选")
	if err != nil {
		t.Fatalf("RenameFolder: %v", err)
	}
	doc, err = st.SetFolderCollapsed(f.ID, false)
	if err != nil {
		t.Fatalf("SetFolderCollapsed: %v", err)
	}
	if doc.Folders[0].Name != "精选" || doc.Folders[0].Collapsed {
		t.Fatalf("unexpected folder state: %+v", doc.Folders[0])
	}

	// Move c3 into folder at index 0.
	doc, err = st.MoveCard("c3", f.ID, 0)
	if err != nil {
		t.Fatalf("MoveCard: %v", err)
	}
	if !reflect.DeepEqual(doc.Folders[0].CardIDs, []string{"c3", "c1", "c2"}) || len(doc.Order) != 0 {
		t.Fatalf("unexpected move result: %+v", doc)
	}

	// Reopen verifies disk persistence.
	st2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	reloaded := st2.Get()
	if len(reloaded.Folders) != 1 || !reflect.DeepEqual(reloaded.Folders[0].CardIDs, []string{"c3", "c1", "c2"}) {
		t.Fatalf("reloaded doc mismatch: %+v", reloaded)
	}

	// Reconcile prunes deleted c1 and prepends new c4.
	reconciled := st2.Reconcile([]string{"c4", "c3", "c2"})
	if !reflect.DeepEqual(reconciled.Folders[0].CardIDs, []string{"c3", "c2"}) {
		t.Fatalf("reconciled folder cards = %v, want [c3 c2]", reconciled.Folders[0].CardIDs)
	}
	if !reflect.DeepEqual(reconciled.Order, []string{"c4"}) {
		t.Fatalf("reconciled order = %v, want [c4]", reconciled.Order)
	}

	// DeleteFolder ungroups cards back to root without losing them.
	ungrouped, err := st2.DeleteFolder(f.ID)
	if err != nil {
		t.Fatalf("DeleteFolder: %v", err)
	}
	if len(ungrouped.Folders) != 0 || !reflect.DeepEqual(ungrouped.Order, []string{"c3", "c2", "c4"}) {
		t.Fatalf("ungrouped doc = %+v", ungrouped)
	}
	if changes < 4 {
		t.Fatalf("expected >=4 change notifications, got %d", changes)
	}
}
