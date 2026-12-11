package card

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWALTornWriteRecoveryAndCompaction(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cards.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	c, err := st.Mint(MintInput{
		Title:        "WAL Recovery",
		HTML:         `<div class="sc-doc"><h1>WAL</h1></div>`,
		State:        map[string]any{"count": 0},
		SourceClient: "claude",
	})
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}

	// Trigger > 64 mutations so automatic compaction runs at least once, leaving ~36 ops in WAL.
	for i := 1; i <= 100; i++ {
		if _, err := st.SetState(c.ID, "count", i, nil, false); err != nil {
			t.Fatalf("SetState %d: %v", i, err)
		}
	}

	// Simulate an abrupt crash leaving a truncated torn JSON fragment at the end of cards.json.wal.
	walPath := path + ".wal"
	f, err := os.OpenFile(walPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open wal: %v", err)
	}
	_, _ = f.WriteString(`{"op":"patch","id":"` + c.ID + `","state":{"count":999`)
	_ = f.Close()

	// Re-open must recover all 100 committed revisions cleanly and remove the WAL after compaction.
	reloaded, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok := reloaded.Get(c.ID)
	if !ok {
		t.Fatalf("card missing after WAL recovery")
	}
	if got.State["count"] != float64(100) || got.StateRevision != 101 {
		t.Fatalf("expected count=100 rev=101, got count=%v rev=%d", got.State["count"], got.StateRevision)
	}
	if _, err := os.Stat(walPath); !os.IsNotExist(err) {
		t.Fatalf("expected WAL file removed after Open compaction, stat err=%v", err)
	}
}

func BenchmarkSetState50Cards(b *testing.B) {
	dir := b.TempDir()
	st, err := Open(filepath.Join(dir, "cards.json"))
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	htmlBody := "<div class=\"sc-doc\"><h1>Card</h1><p>" + strings.Repeat("warm paper interactive generative ui content ", 190) + "</p></div>"
	var targetID string
	for i := 0; i < 50; i++ {
		c, err := st.Mint(MintInput{
			Title:        fmt.Sprintf("Card %d", i),
			HTML:         htmlBody,
			State:        map[string]any{"count": i, "items": []any{"alpha", "beta", "gamma"}, "active": true},
			SourceClient: "claude",
		})
		if err != nil {
			b.Fatalf("Mint %d: %v", i, err)
		}
		if i == 0 {
			targetID = c.ID
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := st.SetState(targetID, "count", i, nil, false); err != nil {
			b.Fatalf("SetState: %v", err)
		}
	}
}
