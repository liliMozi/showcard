package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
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
	for _, agent := range []string{"Codex", "Hana"} {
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

func TestPerAppPrivacyUntilPlacedOnBoard(t *testing.T) {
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

	// 1. Mint a private off-board card from codex.
	priv, err := cards.Mint(card.MintInput{
		Title:        "Codex 私密草稿卡",
		HTML:         "<p>private</p>",
		State:        map[string]any{"secret": "draft"},
		SourceClient: "codex",
	})
	if err != nil {
		t.Fatalf("Mint private card: %v", err)
	}

	// 2. GET /api/board/cards must NOT expose off-board private cards or any offBoardCards field.
	resp, err := http.Get(srv.BaseURL() + "/api/board/cards")
	if err != nil {
		t.Fatalf("GET /api/board/cards: %v", err)
	}
	var rawBoard map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&rawBoard)
	resp.Body.Close()
	if _, hasOffBoard := rawBoard["offBoardCards"]; hasOffBoard {
		t.Fatalf("GET /api/board/cards must not expose offBoardCards: %+v", rawBoard)
	}
	rawBytes, _ := json.Marshal(rawBoard)
	if strings.Contains(string(rawBytes), priv.ID) {
		t.Fatalf("off-board card %s leaked into /api/board/cards", priv.ID)
	}

	// 3. Cross-app action dispatch from antigravity on codex's off-board card must return 403.
	req, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/cards/"+priv.ID+"/actions/dispatch", bytes.NewReader([]byte(`{"action":"read_state"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Showcard-Client", "antigravity")
	denyResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("cross-app dispatch: %v", err)
	}
	var denyBody map[string]any
	_ = json.NewDecoder(denyResp.Body).Decode(&denyBody)
	denyResp.Body.Close()
	if denyResp.StatusCode != http.StatusForbidden || denyBody["code"] != "CARD_PRIVATE_TO_SOURCE_APP" {
		t.Fatalf("expected 403 CARD_PRIVATE_TO_SOURCE_APP, got status=%d body=%+v", denyResp.StatusCode, denyBody)
	}

	// 4. Same-app dispatch from codex succeeds.
	sameReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/cards/"+priv.ID+"/actions/dispatch", bytes.NewReader([]byte(`{"action":"read_state"}`)))
	sameReq.Header.Set("Content-Type", "application/json")
	sameReq.Header.Set("X-Showcard-Client", "codex")
	sameResp, err := http.DefaultClient.Do(sameReq)
	if err != nil || sameResp.StatusCode != http.StatusOK {
		t.Fatalf("expected same-app codex dispatch 200, got err=%v status=%v", err, sameResp.StatusCode)
	}
	sameResp.Body.Close()

	// 5. Forking onto Infinity Chalkboard preserves sourceClient ("codex") and opens access to hana & antigravity.
	forkResp, err := http.Post(srv.BaseURL()+"/api/cards/"+priv.ID+"/fork-to-board", "application/json", nil)
	if err != nil || forkResp.StatusCode != http.StatusCreated {
		t.Fatalf("fork-to-board failed: err=%v status=%v", err, forkResp.StatusCode)
	}
	var forked struct {
		OK           bool      `json:"ok"`
		ForkedCardID string    `json:"forkedCardId"`
		Card         card.Card `json:"card"`
	}
	_ = json.NewDecoder(forkResp.Body).Decode(&forked)
	forkResp.Body.Close()
	if forked.Card.SourceClient != "codex" {
		t.Fatalf("expected forked card to preserve sourceClient=codex, got %q", forked.Card.SourceClient)
	}

	for _, caller := range []string{"antigravity", "hana"} {
		aReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/cards/"+forked.ForkedCardID+"/actions/dispatch", bytes.NewReader([]byte(`{"action":"read_state"}`)))
		aReq.Header.Set("Content-Type", "application/json")
		aReq.Header.Set("X-Showcard-Client", caller)
		aResp, err := http.DefaultClient.Do(aReq)
		if err != nil || aResp.StatusCode != http.StatusOK {
			t.Fatalf("expected board card dispatch from %s to return 200, got err=%v status=%v", caller, err, aResp.StatusCode)
		}
		aResp.Body.Close()
	}
}
