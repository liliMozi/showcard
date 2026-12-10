package mcp

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"showcard-desktop/internal/control/client"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
)

func TestMCPServerRoundTripAndRecipeSync(t *testing.T) {
	dir := t.TempDir()
	cards, _ := card.Open(filepath.Join(dir, "cards.json"))
	recipes, _ := recipe.Open(filepath.Join(dir, "recipes.json"))
	sets, _ := settings.Open(filepath.Join(dir, "settings.json"))

	srv, err := server.Start(server.Options{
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

	// Install a store recipe and confirm MCP sees it live
	if _, err := recipes.Install("decision-matrix"); err != nil {
		t.Fatalf("Install recipe: %v", err)
	}

	var input strings.Builder
	write := func(v any) {
		b, _ := json.Marshal(v)
		input.Write(b)
		input.WriteByte('\n')
	}
	write(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "test-agent"}}})
	write(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	write(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	write(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "resources/read", "params": map[string]any{"uri": CardResourceURI}})
	write(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "list_recipes", "arguments": map[string]any{}}})
	write(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": map[string]any{"name": "show_card", "arguments": map[string]any{"title": "倍数阶梯", "html": "<div class=\"sc-doc\"><h1>倍数阶梯</h1></div>", "state": map[string]any{"n": 1}}}})

	var out bytes.Buffer
	mcpSrv := New(strings.NewReader(input.String()), &out, client.New(dir, ""))
	if err := mcpSrv.Serve(); err != nil {
		t.Fatalf("Serve: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 responses, got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[2], CardMIMEType) || !strings.Contains(lines[2], `"prefersBorder":false`) {
		t.Fatalf("resources/read missing MCP Apps MIME or prefersBorder:false")
	}
	if !strings.Contains(lines[3], "decision-matrix") {
		t.Fatalf("list_recipes did not reflect newly installed Store recipe")
	}
	if !strings.Contains(lines[4], "card-") || !strings.Contains(lines[4], "openai/outputTemplate") {
		t.Fatalf("show_card response missing cardId or outputTemplate: %s", lines[4])
	}
}
