package card

import (
	"archive/zip"
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestCardLifecycleAndInvariants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cards.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Secret rejection (§7.3)
	if _, err := st.Mint(MintInput{Title: "Bad", HTML: `<div>AKIAIOSFODNN7EXAMPLE</div>`}); !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected, got %v", err)
	}

	// Mint valid card
	c, err := st.Mint(MintInput{
		Title:        "倍数阶梯",
		HTML:         `<div class="sc-doc"><h1>倍数阶梯</h1></div>`,
		State:        map[string]any{"count": 1},
		SourceClient: "codex",
	})
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if !strings.HasPrefix(c.ID, "card-") || c.StateRevision != 1 {
		t.Fatalf("unexpected minted card: %+v", c)
	}

	// State budget enforcement (64 KiB)
	big := strings.Repeat("a", StateBudgetBytes+10)
	if _, err := st.SetState(c.ID, "blob", big, nil, false); !errors.Is(err, ErrStateTooLarge) {
		t.Fatalf("expected ErrStateTooLarge, got %v", err)
	}

	// State update + SSE notification
	ch, cancel := st.SubscribeState(c.ID)
	defer cancel()
	updated, err := st.SetState(c.ID, "count", 42, nil, false)
	if err != nil {
		t.Fatalf("SetState: %v", err)
	}
	if updated.StateRevision != 2 {
		t.Fatalf("expected rev 2, got %d", updated.StateRevision)
	}
	select {
	case ev := <-ch:
		if ev.StateRevision != 2 {
			t.Fatalf("unexpected sse rev: %d", ev.StateRevision)
		}
	default:
		t.Fatalf("expected SSE event")
	}

	// Hot update preserves ID and state (§5.5)
	hot, err := st.UpdateHTML(c.ID, "倍数阶梯 v2", `<div class="sc-doc"><h1>v2</h1></div>`)
	if err != nil {
		t.Fatalf("UpdateHTML: %v", err)
	}
	if hot.ID != c.ID || hot.State["count"] != float64(42) {
		t.Fatalf("hot update broke identity or state: %+v", hot)
	}

	// Detach (same entity)
	detachedCalled := ""
	st.OnDetachRequested(func(id string) { detachedCalled = id })
	det, err := st.Detach(c.ID)
	if err != nil || !det.Detached || detachedCalled != c.ID {
		t.Fatalf("Detach failed: det=%+v called=%q err=%v", det, detachedCalled, err)
	}

	// Pin/Fork produces independent entity (§3.2)
	fork, err := st.PinFork(c.ID)
	if err != nil {
		t.Fatalf("PinFork: %v", err)
	}
	if fork.ID == c.ID || !fork.Pinned || fork.ForkedFrom != c.ID {
		t.Fatalf("unexpected fork: %+v", fork)
	}
	if _, err := st.SetState(fork.ID, "count", 99, nil, false); err != nil {
		t.Fatalf("fork SetState: %v", err)
	}
	origAfter, _ := st.Get(c.ID)
	if origAfter.State["count"] != float64(42) {
		t.Fatalf("fork mutated original card state!")
	}

	// Export .card.zip (§6.3/§6.4)
	zipBytes, fname, err := st.ExportZip(c.ID)
	if err != nil {
		t.Fatalf("ExportZip: %v", err)
	}
	if !strings.HasSuffix(fname, ".card.zip") {
		t.Fatalf("unexpected export filename: %s", fname)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "index.html" {
		t.Fatalf("zip must contain index.html at root, got %d files", len(zr.File))
	}

	// Persistence reload
	reloaded, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if len(reloaded.List()) != 2 {
		t.Fatalf("expected 2 persisted cards, got %d", len(reloaded.List()))
	}

	// Showcard 2.0 in-place Keep (SetPinned) preserves entity ID
	kept, err := reloaded.SetPinned(c.ID, true)
	if err != nil || !kept.Pinned || kept.ID != c.ID {
		t.Fatalf("SetPinned(true) failed: kept=%+v err=%v", kept, err)
	}
	unkept, err := reloaded.SetPinned(c.ID, false)
	if err != nil || unkept.Pinned || unkept.ID != c.ID {
		t.Fatalf("SetPinned(false) failed: unkept=%+v err=%v", unkept, err)
	}
	reloaded2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen2: %v", err)
	}
	got, ok := reloaded2.Get(c.ID)
	if !ok || got.Pinned {
		t.Fatalf("expected persisted unpinned card, got ok=%v card=%+v", ok, got)
	}
}
