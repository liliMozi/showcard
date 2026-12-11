package client

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
)

func BenchmarkClientDoJSON50Cards(b *testing.B) {
	dir := b.TempDir()
	cards, err := card.Open(filepath.Join(dir, "cards.json"))
	if err != nil {
		b.Fatalf("card.Open: %v", err)
	}
	recipes, _ := recipe.Open(filepath.Join(dir, "recipes.json"))
	sets, _ := settings.Open(filepath.Join(dir, "settings.json"))

	htmlBody := "<div class=\"sc-doc\"><h1>Card</h1><p>" + strings.Repeat("warm paper interactive generative ui content ", 190) + "</p></div>"
	var targetID string
	for i := 0; i < 50; i++ {
		c, err := cards.Mint(card.MintInput{
			Title:        fmt.Sprintf("Card %d", i),
			HTML:         htmlBody,
			State:        map[string]any{"count": i, "tags": []any{"piano", "ui"}},
			SourceClient: "claude",
		})
		if err != nil {
			b.Fatalf("Mint: %v", err)
		}
		if i == 0 {
			targetID = c.ID
		}
	}

	srv, err := server.Start(server.Options{
		DataDir:  dir,
		Cards:    cards,
		Recipes:  recipes,
		Settings: sets,
		HostsEnv: hosts.Env{HomeDir: b.TempDir(), DataDir: dir, ExePath: "/bin/showcard-desktop"},
	})
	if err != nil {
		b.Fatalf("server.Start: %v", err)
	}
	defer srv.Close()

	cli := New(dir, "")
	// Warm up once
	if status, _, err := cli.DoJSON(http.MethodGet, "/api/cards/"+targetID, nil); err != nil || status != http.StatusOK {
		b.Fatalf("warmup failed: status=%d err=%v", status, err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		status, _, err := cli.DoJSON(http.MethodGet, "/api/cards/"+targetID, nil)
		if err != nil || status != http.StatusOK {
			b.Fatalf("DoJSON failed: status=%d err=%v", status, err)
		}
	}
}
