package server

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"showcard-desktop/internal/core/board"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/settings"
)

func TestMultiAgentEnsembleAndBoardDiscovery(t *testing.T) {
	dir := t.TempDir()
	cards, _ := card.Open(filepath.Join(dir, "cards.json"))
	brd, _ := board.Open(filepath.Join(dir, "board.json"))
	recipes, _ := recipe.Open(filepath.Join(dir, "recipes.json"))
	sets, _ := settings.Open(filepath.Join(dir, "settings.json"))

	srv, err := Start(Options{
		DataDir:  dir,
		Cards:    cards,
		Board:    brd,
		Recipes:  recipes,
		Settings: sets,
		HostsEnv: hosts.Env{HomeDir: t.TempDir(), DataDir: dir, ExePath: "/bin/showcard-desktop"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	c, err := cards.Mint(card.MintInput{Title: "四手联弹钢琴", HTML: "<button data-midi='60' aria-label='C4'></button>", State: map[string]any{"duet": true}})
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if _, err := brd.AddCardToPage("", c.ID); err != nil {
		t.Fatalf("AddCardToPage: %v", err)
	}

	// 1. Verify /api/board/cards exposes the shared card on Infinity Chalkboard.
	resp, err := http.Get(srv.BaseURL() + "/api/board/cards")
	if err != nil {
		t.Fatalf("GET /api/board/cards: %v", err)
	}
	defer resp.Body.Close()
	var boardDoc struct {
		OK    bool `json:"ok"`
		Pages []struct {
			ID    string `json:"id"`
			Cards []struct {
				CardID string `json:"cardId"`
				Title  string `json:"title"`
			} `json:"cards"`
		} `json:"pages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&boardDoc); err != nil || !boardDoc.OK {
		t.Fatalf("decode /api/board/cards failed: err=%v ok=%v", err, boardDoc.OK)
	}
	found := false
	for _, p := range boardDoc.Pages {
		for _, bc := range p.Cards {
			if bc.CardID == c.ID {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("expected card %s on /api/board/cards", c.ID)
	}

	// 2. Verify two distinct inline poll clients BOTH receive two overlapping concurrent actions (no poll theft, no head-of-line serialization).
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var client1Count, client2Count int
	var mu sync.Mutex
	startPoller := func(clientID string, counter *int) {
		go func() {
			for {
				req, has := srv.actions.Poll(ctx, c.ID, clientID, 500*time.Millisecond)
				if !has {
					if ctx.Err() != nil {
						return
					}
					continue
				}
				mu.Lock()
				*counter++
				mu.Unlock()
				reqID, _ := req["requestId"].(string)
				go func(id string) {
					time.Sleep(180 * time.Millisecond)
					srv.actions.Reply(id, map[string]any{"ok": true, "result": map[string]any{"status": "completed"}})
				}(reqID)
			}
		}()
	}
	startPoller("inline-antigravity", &client1Count)
	startPoller("inline-dsh", &client2Count)
	time.Sleep(40 * time.Millisecond)

	t0 := time.Now()
	var wg sync.WaitGroup
	wg.Add(2)
	for _, agent := range []string{"湘伦", "小雨"} {
		go func(name string) {
			defer wg.Done()
			out, derr := srv.actions.Dispatch(ctx, c.ID, map[string]any{"action": "click_sequence", "agentName": name}, nil)
			if derr != nil || out["ok"] != true {
				t.Errorf("Dispatch(%s) failed: err=%v out=%v", name, derr, out)
			}
		}(agent)
	}
	wg.Wait()
	elapsed := time.Since(t0)
	if elapsed > 340*time.Millisecond {
		t.Fatalf("expected overlapping concurrent dispatch (~180ms), got %v (serialized!)", elapsed)
	}
	time.Sleep(40 * time.Millisecond)
	mu.Lock()
	c1, c2 := client1Count, client2Count
	mu.Unlock()
	if c1 < 2 || c2 < 2 {
		t.Fatalf("expected both inline clients to receive both actions (fan-out), got client1=%d client2=%d", c1, c2)
	}
}
