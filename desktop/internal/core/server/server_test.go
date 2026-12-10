package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"showcard-desktop/internal/core/board"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/settings"
)

func TestServerEndpointsAndSecurity(t *testing.T) {
	dir := t.TempDir()
	cards, _ := card.Open(filepath.Join(dir, "cards.json"))
	brd, _ := board.Open(filepath.Join(dir, "board.json"))
	recipes, _ := recipe.Open(filepath.Join(dir, "recipes.json"))
	sets, _ := settings.Open(filepath.Join(dir, "settings.json"))

	fakeUI := fstest.MapFS{
		"dist/board.html": &fstest.MapFile{Data: []byte("<!doctype html><html><head><title>Board</title></head><body></body></html>")},
	}
	winActionCalled := ""
	srv, err := Start(Options{
		DataDir:  dir,
		Cards:    cards,
		Board:    brd,
		Recipes:  recipes,
		Settings: sets,
		HostsEnv: hosts.Env{HomeDir: t.TempDir(), DataDir: dir, ExePath: "/bin/showcard-desktop"},
		UIFS:     fakeUI,
		OnWindowAction: func(cardID, action string, _ map[string]any) (map[string]any, error) {
			winActionCalled = cardID + ":" + action
			return map[string]any{"ok": true, "action": action}, nil
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	// Health
	resp, err := http.Get(srv.BaseURL() + "/api/health")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("health failed: err=%v resp=%v", err, resp)
	}
	resp.Body.Close()

	// Mint card + verify visualizePath fragment written cleanly
	body, _ := json.Marshal(map[string]any{
		"title": "倍数阶梯",
		"html":  `<div class="sc-doc"><h1>倍数阶梯</h1></div>`,
		"state": map[string]any{"n": 1},
	})
	resp, err = http.Post(srv.BaseURL()+"/api/cards", "application/json", bytes.NewReader(body))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("mint failed: err=%v status=%d", err, resp.StatusCode)
	}
	var minted struct {
		OK            bool      `json:"ok"`
		Card          card.Card `json:"card"`
		ViewURL       string    `json:"viewUrl"`
		VisualizePath string    `json:"visualizePath"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&minted)
	resp.Body.Close()
	if !minted.OK || minted.Card.ID == "" || minted.VisualizePath == "" {
		t.Fatalf("unexpected mint payload: %+v", minted)
	}
	vizBytes, err := os.ReadFile(minted.VisualizePath)
	if err != nil || strings.Contains(strings.ToLower(string(vizBytes)), "<!doctype") {
		t.Fatalf("invalid visualize fragment at %s: err=%v", minted.VisualizePath, err)
	}

	// Ticketed HTML view + CSP (both standalone and embed=1)
	vResp, err := http.Get(minted.ViewURL + "?embed=1")
	if err != nil || vResp.StatusCode != http.StatusOK {
		t.Fatalf("view failed: err=%v", err)
	}
	csp := vResp.Header.Get("Content-Security-Policy")
	vBody, _ := io.ReadAll(vResp.Body)
	vResp.Body.Close()
	if !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "connect-src") {
		t.Fatalf("expected strict embed CSP without connect-src, got %q", csp)
	}
	if !strings.Contains(string(vBody), `data-card-sizing="viewport"`) {
		t.Fatalf("expected viewport sizing")
	}

	// Wrong ticket -> 404
	badURL := strings.Replace(minted.ViewURL, minted.Card.Ticket, "wrongticket", 1)
	badResp, err := http.Get(badURL)
	if err != nil || badResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on wrong ticket, got %v", badResp.StatusCode)
	}
	badResp.Body.Close()

	// UI HTML injects token meta; /api/board & /api/windows reject missing token and accept valid token
	uiResp, err := http.Get(srv.UIURL("/ui/board.html"))
	if err != nil || uiResp.StatusCode != http.StatusOK {
		t.Fatalf("ui board failed: %v", err)
	}
	uiHTML, _ := io.ReadAll(uiResp.Body)
	uiResp.Body.Close()
	if !strings.Contains(string(uiHTML), srv.Token()) {
		t.Fatalf("expected injected showcard-token in /ui/board.html")
	}

	unauthResp, _ := http.Get(srv.BaseURL() + "/api/board")
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /api/board without token, got %d", unauthResp.StatusCode)
	}
	unauthResp.Body.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.BaseURL()+"/api/board", nil)
	req.Header.Set("X-Showcard-Token", srv.Token())
	authResp, err := http.DefaultClient.Do(req)
	if err != nil || authResp.StatusCode != http.StatusOK {
		t.Fatalf("authorized /api/board failed: err=%v status=%d", err, authResp.StatusCode)
	}
	authResp.Body.Close()

	// PUT /api/board/pages/home/layout + POST /api/cards/{id}/fork-to-board
	layoutBody := `{"root":{"id":"s1","kind":"slot","cardIds":["` + minted.Card.ID + `"],"activeCardId":"` + minted.Card.ID + `"}}`
	lReq, _ := http.NewRequest(http.MethodPut, srv.BaseURL()+"/api/board/pages/home/layout", strings.NewReader(layoutBody))
	lReq.Header.Set("X-Showcard-Token", srv.Token())
	lResp, err := http.DefaultClient.Do(lReq)
	if err != nil || lResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/board/pages/home/layout failed: err=%v status=%d", err, lResp.StatusCode)
	}
	lResp.Body.Close()

	fResp, err := http.Post(srv.BaseURL()+"/api/cards/"+minted.Card.ID+"/fork-to-board", "application/json", nil)
	if err != nil || fResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/cards/{id}/fork-to-board failed: err=%v status=%d", err, fResp.StatusCode)
	}
	fResp.Body.Close()

	// Window action with token
	wReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/windows/"+minted.Card.ID+"/minimize", nil)
	wReq.Header.Set("X-Showcard-Token", srv.Token())
	wResp, err := http.DefaultClient.Do(wReq)
	if err != nil || wResp.StatusCode != http.StatusOK || winActionCalled != minted.Card.ID+":minimize" {
		t.Fatalf("window action failed: err=%v called=%q", err, winActionCalled)
	}
	wResp.Body.Close()

	// Keep (Showcard 2.0 in-place pinned toggle)
	kReq, _ := http.NewRequest(http.MethodPost, srv.BaseURL()+"/api/cards/"+minted.Card.ID+"/keep", strings.NewReader(`{"pinned":true}`))
	kReq.Header.Set("X-Showcard-Token", srv.Token())
	kResp, err := http.DefaultClient.Do(kReq)
	if err != nil || kResp.StatusCode != http.StatusOK {
		t.Fatalf("keep failed: err=%v status=%d", err, kResp.StatusCode)
	}
	kResp.Body.Close()
	if c, ok := cards.Get(minted.Card.ID); !ok || !c.Pinned {
		t.Fatalf("expected card pinned=true, got %+v", c)
	}

	// Recipe live preview
	pResp, err := http.Get(srv.RecipePreviewURL("hana-folio-comparison", false))
	if err != nil || pResp.StatusCode != http.StatusOK {
		t.Fatalf("recipe preview failed: err=%v", err)
	}
	pResp.Body.Close()

	// Export .card.zip
	eResp, err := http.Get(srv.BaseURL() + "/api/cards/" + minted.Card.ID + "/export")
	if err != nil || eResp.StatusCode != http.StatusOK || eResp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("export failed: status=%d ct=%s", eResp.StatusCode, eResp.Header.Get("Content-Type"))
	}
	eResp.Body.Close()
}
