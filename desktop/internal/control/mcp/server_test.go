package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	byID := map[int]string{}
	for _, ln := range lines {
		var env struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal([]byte(ln), &env); err == nil {
			byID[env.ID] = ln
		}
	}
	if !strings.Contains(byID[3], CardMIMEType) || !strings.Contains(byID[3], `"prefersBorder":false`) || strings.Contains(byID[3], "聚焦窗口") {
		t.Fatalf("resources/read v2 missing MCP Apps MIME / prefersBorder:false or contains stale text button")
	}
	if !strings.Contains(byID[31], LegacyCardResourceURI) || !strings.Contains(byID[31], CardMIMEType) {
		t.Fatalf("resources/read legacy URI failed: %s", byID[31])
	}
	if !strings.Contains(byID[4], "decision-matrix") || !strings.Contains(byID[4], "hana-folio-comparison") {
		t.Fatalf("list_recipes did not include installed recipes")
	}
	if strings.Contains(byID[4], "templateHtml") || len(byID[4]) > 8192 {
		t.Fatalf("list_recipes should stay compact without templateHtml, got len=%d", len(byID[4]))
	}
	if !strings.Contains(byID[5], "card-") || !strings.Contains(byID[5], CardResourceURI) {
		t.Fatalf("show_card response missing cardId or v2 resourceUri: %s", byID[5])
	}
	if strings.Contains(byID[6], "<!DOCTYPE html>") || !strings.Contains(byID[6], "do NOT pass") {
		t.Fatalf("get_card_recipe for state-driven template should omit raw template HTML")
	}
	if !strings.Contains(byID[7], "card-") || !strings.Contains(byID[7], "pc-root") {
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

func TestConcurrentCardActionAndInlinePollReply(t *testing.T) {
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

	minted, err := cards.Mint(card.MintInput{Title: "共享钢琴", HTML: "<button>C4</button>"})
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	mcpSrv := New(inR, outW, client.New(dir, ""))
	done := make(chan error, 1)
	go func() {
		done <- mcpSrv.Serve()
		_ = outW.Close()
	}()

	send := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = inW.Write(append(b, '\n'))
	}

	resCh := make(chan map[string]any, 16)
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				resCh <- m
			}
		}
	}()

	// 1. Initialize
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2025-06-18", "clientInfo": map[string]any{"name": "antigravity"}}})
	<-resCh

	// 2. Start inline card_action_poll AND model card_action simultaneously on the SAME stdio stream!
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "card_action_poll", "arguments": map[string]any{"cardId": minted.ID, "clientId": "inline-1", "waitMs": 2000}}})
	time.Sleep(40 * time.Millisecond)
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "card_action", "arguments": map[string]any{"cardId": minted.ID, "action": "describe_elements", "agentName": "Antigravity"}}})

	// 3. Receive poll result (id=2) while id=3 is still in-flight, then reply with id=4!
	var gotActionResp bool
	deadline := time.After(4 * time.Second)
	for !gotActionResp {
		select {
		case msg := <-resCh:
			id := int(msg["id"].(float64))
			if id == 2 {
				res := msg["result"].(map[string]any)
				sc := res["structuredContent"].(map[string]any)
				req := sc["request"].(map[string]any)
				reqID := req["requestId"].(string)
				send(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/call", "params": map[string]any{
					"name": "card_action_reply",
					"arguments": map[string]any{
						"cardId":    minted.ID,
						"requestId": reqID,
						"ok":        true,
						"result":    map[string]any{"count": 25, "audioLocked": true},
					},
				}})
			} else if id == 3 {
				res := msg["result"].(map[string]any)
				if res["isError"] == true {
					t.Fatalf("card_action returned error: %v", res)
				}
				gotActionResp = true
			}
		case <-deadline:
			t.Fatal("deadlock: concurrent card_action and inline card_action_poll/reply timed out")
		}
	}
	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error: %v", err)
	}
}

type failingPollCaller struct{}

func (failingPollCaller) DoJSON(method, path string, reqBody any) (int, map[string]any, error) {
	return 0, nil, io.ErrUnexpectedEOF
}

func TestInstantShutdownOnEOFWithInFlightPolls(t *testing.T) {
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

	minted, err := cards.Mint(card.MintInput{Title: "Poll Card", HTML: "<div>ok</div>"})
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}

	inR, inW := io.Pipe()
	mcpSrv := New(inR, io.Discard, client.New(dir, ""))
	done := make(chan error, 1)
	go func() {
		done <- mcpSrv.Serve()
	}()

	// Launch 32 concurrent 8-second long-polls.
	for i := 1; i <= 32; i++ {
		b, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      i,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      "card_action_poll",
				"arguments": map[string]any{"cardId": minted.ID, "clientId": "c", "waitMs": 8000},
			},
		})
		_, _ = inW.Write(append(b, '\n'))
	}
	time.Sleep(40 * time.Millisecond)

	start := time.Now()
	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve error: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 200*time.Millisecond {
		t.Fatalf("expected instant shutdown on EOF (<200ms), took %v", elapsed)
	}
	t.Logf("EOF shutdown with 32 in-flight 8s long-polls completed in %v", elapsed)
}

func TestRequestCancellationAndDaemonTransientResilience(t *testing.T) {
	// 1. Transient daemon error during card_action_poll must return non-error idle result (never markStale).
	inR1, inW1 := io.Pipe()
	outR1, outW1 := io.Pipe()
	mcpSrv := New(inR1, outW1, failingPollCaller{})
	done1 := make(chan error, 1)
	go func() {
		done1 <- mcpSrv.Serve()
		_ = outW1.Close()
	}()
	reqLine, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      99,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "card_action_poll",
			"arguments": map[string]any{"cardId": "card-abc", "clientId": "c1", "waitMs": 1000},
		},
	})
	_, _ = inW1.Write(append(reqLine, '\n'))
	line, err := bufio.NewReader(outR1).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	_ = inW1.Close()
	if err := <-done1; err != nil {
		t.Fatalf("Serve: %v", err)
	}
	var resp map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(line), &resp); err != nil {
		t.Fatalf("unmarshal response: %v (%s)", err, string(line))
	}
	if _, hasErr := resp["error"]; hasErr {
		t.Fatalf("card_action_poll must not emit JSON-RPC protocol error on transient failure: %s", string(line))
	}
	res := resp["result"].(map[string]any)
	if res["isError"] == true {
		t.Fatalf("card_action_poll must return calm non-error idle response on transient failure: %s", string(line))
	}
	sc := res["structuredContent"].(map[string]any)
	if sc["transient"] != true || sc["pending"] != false {
		t.Fatalf("expected transient=true pending=false, got: %v", sc)
	}

	// 2. notifications/cancelled must abort an in-flight long-poll immediately.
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
	minted, _ := cards.Mint(card.MintInput{Title: "Cancel Card", HTML: "<div>ok</div>"})

	inR, inW := io.Pipe()
	var cancelOut bytes.Buffer
	mcpSrv2 := New(inR, &cancelOut, client.New(dir, ""))
	done := make(chan error, 1)
	go func() { done <- mcpSrv2.Serve() }()

	pollReq, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      77,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "card_action_poll",
			"arguments": map[string]any{"cardId": minted.ID, "clientId": "cancel-1", "waitMs": 8000},
		},
	})
	_, _ = inW.Write(append(pollReq, '\n'))
	time.Sleep(30 * time.Millisecond)

	cancelNotif, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/cancelled",
		"params":  map[string]any{"requestId": 77},
	})
	_, _ = inW.Write(append(cancelNotif, '\n'))
	time.Sleep(40 * time.Millisecond)

	_ = inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("Serve cancel: %v", err)
	}
	if strings.Contains(cancelOut.String(), `"id":77`) {
		t.Fatalf("cancelled request 77 should not emit stale response: %s", cancelOut.String())
	}
}

func BenchmarkMCPToolsListAndResourceRead(b *testing.B) {
	reqList := rpcRequest{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "tools/list"}
	reqRead := rpcRequest{JSONRPC: "2.0", ID: json.RawMessage("2"), Method: "resources/read", Params: json.RawMessage(`{"uri":"ui://showcard/card-v2.html"}`)}
	srv := New(strings.NewReader(""), io.Discard, nil)

	b.Run("tools_list", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			srv.handle(reqList)
		}
	})
	b.Run("resources_read", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			srv.handle(reqRead)
		}
	})
}
