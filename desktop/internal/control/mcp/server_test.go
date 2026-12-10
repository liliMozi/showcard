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
	write(map[string]any{"jsonrpc": "2.0", "id": 31, "method": "resources/read", "params": map[string]any{"uri": LegacyCardResourceURI}})
	write(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{"name": "list_recipes", "arguments": map[string]any{}}})
	write(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/call", "params": map[string]any{"name": "show_card", "arguments": map[string]any{"title": "倍数阶梯", "html": "<div class=\"sc-doc\"><h1>倍数阶梯</h1></div>", "state": map[string]any{"n": 1}}}})
	write(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "tools/call", "params": map[string]any{"name": "get_card_recipe", "arguments": map[string]any{"recipeId": "hana-folio-slides"}}})
	write(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": map[string]any{"name": "show_card", "arguments": map[string]any{
		"title":    "方案对比",
		"recipeId": "hana-folio-comparison",
		"state": map[string]any{
			"uiLanguage": "zh",
			"title":      "方案对比",
			"comparison": map[string]any{
				"columns": []string{"A", "B"},
				"rows":    []map[string]any{{"label": "速度", "cells": []string{"快", "中"}}},
			},
		},
	}}})

	var out bytes.Buffer
	mcpSrv := New(strings.NewReader(input.String()), &out, client.New(dir, ""))
	if err := mcpSrv.Serve(); err != nil {
		t.Fatalf("Serve: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 8 {
		t.Fatalf("expected 8 responses, got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[2], CardMIMEType) || !strings.Contains(lines[2], `"prefersBorder":false`) || strings.Contains(lines[2], "聚焦窗口") {
		t.Fatalf("resources/read v2 missing MCP Apps MIME / prefersBorder:false or contains stale text button")
	}
	if !strings.Contains(lines[3], LegacyCardResourceURI) || !strings.Contains(lines[3], CardMIMEType) {
		t.Fatalf("resources/read legacy URI failed: %s", lines[3])
	}
	if !strings.Contains(lines[4], "decision-matrix") || !strings.Contains(lines[4], "hana-folio-comparison") {
		t.Fatalf("list_recipes did not include installed recipes")
	}
	if strings.Contains(lines[4], "templateHtml") || len(lines[4]) > 8192 {
		t.Fatalf("list_recipes should stay compact without templateHtml, got len=%d", len(lines[4]))
	}
	if !strings.Contains(lines[5], "card-") || !strings.Contains(lines[5], CardResourceURI) {
		t.Fatalf("show_card response missing cardId or v2 resourceUri: %s", lines[5])
	}
	if strings.Contains(lines[6], "<!DOCTYPE html>") || !strings.Contains(lines[6], "do NOT pass") {
		t.Fatalf("get_card_recipe for state-driven template should omit raw template HTML")
	}
	if !strings.Contains(lines[7], "card-") || !strings.Contains(lines[7], "pc-root") {
		t.Fatalf("state-driven show_card did not mint official hana-folio-comparison template")
	}

	// Verify both card_fork_to_board and legacy card_pin_fork place the forked card onto the active Chalkboard page.
	minted := cards.List()
	if len(minted) == 0 {
		t.Fatalf("expected minted cards")
	}
	var forkIn strings.Builder
	writeFork := func(v any) {
		b, _ := json.Marshal(v)
		forkIn.Write(b)
		forkIn.WriteByte('\n')
	}
	writeFork(map[string]any{"jsonrpc": "2.0", "id": 10, "method": "tools/call", "params": map[string]any{"name": "card_fork_to_board", "arguments": map[string]any{"cardId": minted[0].ID}}})
	writeFork(map[string]any{"jsonrpc": "2.0", "id": 11, "method": "tools/call", "params": map[string]any{"name": "card_pin_fork", "arguments": map[string]any{"cardId": minted[0].ID}}})
	var forkOut bytes.Buffer
	mcpSrv2 := New(strings.NewReader(forkIn.String()), &forkOut, client.New(dir, ""))
	if err := mcpSrv2.Serve(); err != nil {
		t.Fatalf("Serve fork: %v", err)
	}
	forkLines := strings.Split(strings.TrimSpace(forkOut.String()), "\n")
	if len(forkLines) != 2 || !strings.Contains(forkLines[0], "Forked ") || !strings.Contains(forkLines[1], "Forked ") {
		t.Fatalf("expected both card_fork_to_board and card_pin_fork to fork to Chalkboard: %s", forkOut.String())
	}
}
