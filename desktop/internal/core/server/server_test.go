package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/settings"
)

func TestServerEndpointsAndSecurity(t *testing.T) {
	dir := t.TempDir()
	cards, _ := card.Open(filepath.Join(dir, "cards.json"))
	recipes, _ := recipe.Open(filepath.Join(dir, "recipes.json"))
	sets, _ := settings.Open(filepath.Join(dir, "settings.json"))

	srv, err := Start(Options{
		DataDir:  dir,
		Cards:    cards,
		Recipes:  recipes,
		Settings: sets,
		HostsEnv: hosts.Env{HomeDir: t.TempDir(), DataDir: dir, ExePath: "/bin/showcard-desktop"},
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

	// Mint card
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
		OK      bool      `json:"ok"`
		Card    card.Card `json:"card"`
		ViewURL string    `json:"viewUrl"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&minted)
	resp.Body.Close()
	if !minted.OK || minted.Card.ID == "" {
		t.Fatalf("unexpected mint payload: %+v", minted)
	}

	// Ticketed HTML view + CSP
	vResp, err := http.Get(minted.ViewURL)
	if err != nil || vResp.StatusCode != http.StatusOK {
		t.Fatalf("view failed: err=%v", err)
	}
	csp := vResp.Header.Get("Content-Security-Policy")
	vBody, _ := io.ReadAll(vResp.Body)
	vResp.Body.Close()
	if !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("expected strict CSP, got %q", csp)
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
