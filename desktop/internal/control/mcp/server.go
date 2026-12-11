package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"showcard-desktop/internal/core/shell"
)

const (
	CardResourceURI       = "ui://showcard/card-v2.html"
	LegacyCardResourceURI = "ui://showcard/card.html"
	CardMIMEType          = "text/html;profile=mcp-app"
)

// Caller abstracts HTTP JSON calls to the local Showcard companion daemon.
type Caller interface {
	DoJSON(method, path string, reqBody any) (status int, data map[string]any, err error)
}

// TimeoutCaller is optionally implemented by callers supporting per-request timeouts (e.g. long click_sequence).
type TimeoutCaller interface {
	DoJSONTimeout(method, path string, reqBody any, timeout time.Duration) (status int, data map[string]any, err error)
}

// ContextCaller is optionally implemented by callers supporting context cancellation and per-request timeouts.
type ContextCaller interface {
	DoJSONContext(ctx context.Context, method, path string, reqBody any, timeout time.Duration) (status int, data map[string]any, err error)
}

func (s *Server) doJSONContext(ctx context.Context, method, path string, reqBody any, timeout time.Duration) (int, map[string]any, error) {
	if cc, ok := s.caller.(ContextCaller); ok {
		return cc.DoJSONContext(ctx, method, path, reqBody, timeout)
	}
	if tc, ok := s.caller.(TimeoutCaller); ok {
		return tc.DoJSONTimeout(method, path, reqBody, timeout)
	}
	return s.caller.DoJSON(method, path, reqBody)
}

var (
	staticPayloadOnce     sync.Once
	cachedToolsListJSON   []byte
	cachedResourceV2JSON  []byte
	cachedResourceLegJSON []byte
)

func initStaticPayloads() {
	staticPayloadOnce.Do(func() {
		cachedToolsListJSON, _ = json.Marshal(map[string]any{"tools": toolDefinitions()})
		shellHTML := shell.BuildMCPAppShellHTML()
		cachedResourceV2JSON, _ = json.Marshal(map[string]any{
			"contents": []map[string]any{{
				"uri":      CardResourceURI,
				"mimeType": CardMIMEType,
				"text":     shellHTML,
				"_meta":    map[string]any{"ui": map[string]any{"prefersBorder": false}},
			}},
		})
		cachedResourceLegJSON, _ = json.Marshal(map[string]any{
			"contents": []map[string]any{{
				"uri":      LegacyCardResourceURI,
				"mimeType": CardMIMEType,
				"text":     shellHTML,
				"_meta":    map[string]any{"ui": map[string]any{"prefersBorder": false}},
			}},
		})
	})
}

// Server implements a pure-stdlib stdio JSON-RPC 2.0 MCP Apps server.
type Server struct {
	in         io.Reader
	out        io.Writer
	outMu      sync.Mutex
	mu         sync.RWMutex
	caller     Caller
	clientName string

	inFlightMu sync.Mutex
	inFlight   map[string]context.CancelFunc
}

func (s *Server) setClientName(name string) {
	s.mu.Lock()
	s.clientName = name
	s.mu.Unlock()
}

func (s *Server) getClientName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.clientName
}

func (s *Server) effectiveSourceClient() string {
	if envHost := strings.TrimSpace(os.Getenv("SHOWCARD_HOST_ID")); envHost != "" {
		return envHost
	}
	return strings.TrimSpace(s.getClientName())
}

// New creates a stdio MCP Apps server.
func New(in io.Reader, out io.Writer, caller Caller) *Server {
	initStaticPayloads()
	return &Server{
		in:       in,
		out:      out,
		caller:   caller,
		inFlight: map[string]context.CancelFunc{},
	}
}

func (s *Server) registerInFlight(id json.RawMessage, cancel context.CancelFunc) string {
	if len(id) == 0 {
		return ""
	}
	key := strings.TrimSpace(string(id))
	if key == "" || key == "null" {
		return ""
	}
	s.inFlightMu.Lock()
	if s.inFlight == nil {
		s.inFlight = map[string]context.CancelFunc{}
	}
	s.inFlight[key] = cancel
	s.inFlightMu.Unlock()
	return key
}

func (s *Server) unregisterInFlight(key string) {
	if key == "" {
		return
	}
	s.inFlightMu.Lock()
	delete(s.inFlight, key)
	s.inFlightMu.Unlock()
}

func (s *Server) cancelInFlight(id json.RawMessage) {
	key := strings.TrimSpace(string(id))
	if key == "" || key == "null" {
		return
	}
	s.inFlightMu.Lock()
	cancel, ok := s.inFlight[key]
	if ok {
		delete(s.inFlight, key)
	}
	s.inFlightMu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Serve reads newline-delimited JSON-RPC messages until EOF.
// Non-initialize requests run concurrently under a bounded semaphore with full context cancellation:
// when stdin closes (EOF), all in-flight card_action_poll long-polls abort immediately while short
// batch tool calls get a brief drain window before hard cancellation so piped callers never lose replies.
func (s *Server) Serve() error {
	initStaticPayloads()
	srvCtx, srvCancel := context.WithCancel(context.Background())
	pollCtx, pollCancel := context.WithCancel(srvCtx)
	defer srvCancel()
	defer pollCancel()

	br := bufio.NewReaderSize(s.in, 256*1024)
	sem := make(chan struct{}, 64)
	var wg sync.WaitGroup

	shutdown := func() {
		// Abort all long-running card_action_poll calls immediately on EOF.
		pollCancel()
		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()
		select {
		case <-done:
			srvCancel()
		case <-time.After(500 * time.Millisecond):
			srvCancel()
			select {
			case <-done:
			case <-time.After(150 * time.Millisecond):
			}
		}
	}

	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var req rpcRequest
				if jerr := json.Unmarshal(trimmed, &req); jerr != nil {
					s.writeError(nil, -32700, "parse error: "+jerr.Error())
				} else if req.Method == "initialize" || req.Method == "notifications/cancelled" || req.Method == "notifications/initialized" {
					s.handleContext(srvCtx, pollCtx, req)
				} else {
					sem <- struct{}{}
					wg.Add(1)
					go func(r rpcRequest) {
						defer func() {
							if rec := recover(); rec != nil {
								if len(r.ID) > 0 && string(r.ID) != "null" && srvCtx.Err() == nil {
									s.writeResult(r.ID, map[string]any{
										"isError": true,
										"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("internal error: %v", rec)}},
									})
								}
							}
							<-sem
							wg.Done()
						}()
						reqCtx, reqCancel := context.WithCancel(srvCtx)
						key := s.registerInFlight(r.ID, reqCancel)
						defer func() {
							s.unregisterInFlight(key)
							reqCancel()
						}()
						s.handleContext(reqCtx, pollCtx, r)
					}(req)
				}
			}
		}
		if err != nil {
			shutdown()
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (s *Server) writeRaw(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, _ = s.out.Write(append(b, '\n'))
}

func (s *Server) writePreMarshaledResult(id json.RawMessage, resultJSON []byte) {
	var buf bytes.Buffer
	buf.Grow(len(id) + len(resultJSON) + 32)
	buf.WriteString(`{"jsonrpc":"2.0","id":`)
	if len(id) > 0 {
		buf.Write(bytes.TrimSpace(id))
	} else {
		buf.WriteString("null")
	}
	buf.WriteString(`,"result":`)
	buf.Write(resultJSON)
	buf.WriteString("}\n")
	s.outMu.Lock()
	_, _ = s.out.Write(buf.Bytes())
	s.outMu.Unlock()
}

func (s *Server) writeResult(id json.RawMessage, result any) {
	s.writeRaw(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (s *Server) writeError(id json.RawMessage, code int, msg string) {
	m := map[string]any{"jsonrpc": "2.0", "error": map[string]any{"code": code, "message": msg}}
	if len(id) > 0 {
		m["id"] = id
	}
	s.writeRaw(m)
}

func (s *Server) handle(req rpcRequest) {
	s.handleContext(context.Background(), context.Background(), req)
}

func (s *Server) handleContext(ctx, pollCtx context.Context, req rpcRequest) {
	isNotif := len(req.ID) == 0 || string(req.ID) == "null"

	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &p)
		if p.ClientInfo.Name != "" {
			s.setClientName(p.ClientInfo.Name)
		}
		ver := p.ProtocolVersion
		switch ver {
		case "2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05":
		default:
			ver = "2025-06-18"
		}
		s.writeResult(req.ID, map[string]any{
			"protocolVersion": ver,
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "showcard",
				"version": "0.1.1",
			},
			"instructions": "When presenting structured comparisons, reading digests, timelines, slide decks (PPT), or interactive mini-tools as a visual card, call list_recipes or get_card_recipe first. For installed official Hana templates (castMode: 'state', e.g. hana-folio-comparison, hana-folio-overview, hana-folio-timeline, hana-folio-slides, hana-magic-todo, hana-magic-pomodoro, hana-magic-piano, hana-magic-note), call show_card({ title, recipeId, state }) directly without passing html. Cards minted by show_card stay private to this app until the user docks them onto the shared Infinity Chalkboard (无限黑板) via card_fork_to_board / 收到黑板. Call list_board_cards to inspect shared live cards on Infinity Chalkboard across agents. To operate any live card (e.g. play melodies/chords or multi-agent duets on hana-magic-piano, click buttons, type text), call card_action({ cardId, action: 'describe_elements', agentName }) then card_action({ cardId, action: 'click_sequence', agentName, startAtUnixMs, steps: [...] }) or click_element/type_text.",
		})

	case "notifications/initialized":
		return

	case "notifications/cancelled":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(req.Params, &p) == nil && len(p.RequestID) > 0 {
			s.cancelInFlight(p.RequestID)
		}
		return

	case "ping":
		if !isNotif {
			s.writeResult(req.ID, map[string]any{})
		}

	case "tools/list":
		initStaticPayloads()
		s.writePreMarshaledResult(req.ID, cachedToolsListJSON)

	case "resources/list":
		s.writeResult(req.ID, map[string]any{
			"resources": []map[string]any{
				{
					"uri":         CardResourceURI,
					"name":        "Showcard Inline Shell",
					"description": "Warm-paper Showcard inline renderer with fold/expand and same-entity Detach",
					"mimeType":    CardMIMEType,
					"_meta":       map[string]any{"ui": map[string]any{"prefersBorder": false}},
				},
			},
		})

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		_ = json.Unmarshal(req.Params, &p)
		initStaticPayloads()
		switch p.URI {
		case CardResourceURI:
			s.writePreMarshaledResult(req.ID, cachedResourceV2JSON)
		case LegacyCardResourceURI:
			s.writePreMarshaledResult(req.ID, cachedResourceLegJSON)
		default:
			s.writeError(req.ID, -32602, "unknown resource uri: "+p.URI)
		}

	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			s.writeError(req.ID, -32602, "invalid tool call params")
			return
		}
		callCtx := ctx
		if p.Name == "card_action_poll" {
			var stop context.CancelFunc
			callCtx, stop = context.WithCancel(ctx)
			defer stop()
			go func() {
				select {
				case <-pollCtx.Done():
					stop()
				case <-callCtx.Done():
				}
			}()
		}
		res, rpcCode, err := s.callTool(callCtx, p.Name, p.Arguments)
		if callCtx.Err() != nil {
			// Request was cancelled (notifications/cancelled) or stdin closed (EOF): avoid writing stale/orphan frames.
			return
		}
		if err != nil {
			if rpcCode != 0 {
				s.writeError(req.ID, rpcCode, err.Error())
				return
			}
			s.writeResult(req.ID, map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			})
			return
		}
		s.writeResult(req.ID, res)

	default:
		if !isNotif {
			s.writeError(req.ID, -32601, "method not found: "+req.Method)
		}
	}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]any) (map[string]any, int, error) {
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "list_recipes":
		status, data, err := s.doJSONContext(ctx, http.MethodGet, "/api/recipes?installed=true", nil, 8*time.Second)
		if err != nil || status >= 400 {
			return nil, 0, fmt.Errorf("failed to list recipes: %v", err)
		}
		compact := compactRecipeSummaries(data["recipes"])
		b, _ := json.MarshalIndent(compact, "", "  ")
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": string(b)}},
			"structuredContent": map[string]any{"ok": true, "recipes": compact},
		}, 0, nil

	case "get_card_recipe":
		recipeID, _ := args["recipeId"].(string)
		var out strings.Builder
		out.WriteString(shell.HouseStyleGuide)
		sc := map[string]any{"houseStyle": shell.HouseStyleGuide}
		if strings.TrimSpace(recipeID) != "" {
			status, data, err := s.doJSONContext(ctx, http.MethodGet, "/api/recipes/"+url.PathEscape(recipeID), nil, 8*time.Second)
			if err == nil && status == http.StatusOK {
				if rec, ok := data["recipe"].(map[string]any); ok {
					out.WriteString("\n\n## Recipe: ")
					out.WriteString(fmt.Sprint(rec["name"]))
					out.WriteString("\n")
					out.WriteString(fmt.Sprint(rec["instructions"]))
					castMode, _ := rec["castMode"].(string)
					if castMode == "state" {
						out.WriteString("\n\n### How to Cast\nCall `show_card` with `{ \"title\": \"...\", \"recipeId\": \"")
						out.WriteString(fmt.Sprint(rec["id"]))
						out.WriteString("\", \"state\": { ... } }` — do NOT pass `html`; the host injects the official template automatically.\n")
						if sample, ok := rec["sampleState"]; ok && sample != nil {
							if sb, err := json.MarshalIndent(sample, "", "  "); err == nil {
								out.WriteString("\n### Example State JSON\n```json\n")
								out.Write(sb)
								out.WriteString("\n```\n")
							}
						}
						recCopy := map[string]any{}
						for k, v := range rec {
							if k == "templateHtml" {
								continue
							}
							recCopy[k] = v
						}
						sc["recipe"] = recCopy
					} else {
						out.WriteString("\n\n### Reference Template HTML\n```html\n")
						out.WriteString(fmt.Sprint(rec["templateHtml"]))
						out.WriteString("\n```\n")
						sc["recipe"] = rec
					}
				}
			}
		} else {
			status, data, err := s.doJSONContext(ctx, http.MethodGet, "/api/recipes?installed=true", nil, 8*time.Second)
			if err == nil && status == http.StatusOK {
				compact := compactRecipeSummaries(data["recipes"])
				if len(compact) > 0 {
					out.WriteString("\n\n## Installed Recipes\n")
					for _, rec := range compact {
						out.WriteString(fmt.Sprintf("- %s (%s, castMode=%s): %s\n", rec["id"], rec["name"], rec["castMode"], rec["summary"]))
					}
					sc["installedRecipes"] = compact
				}
			}
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": out.String()}},
			"structuredContent": sc,
		}, 0, nil

	case "list_board_cards":
		status, data, err := s.doJSONContext(ctx, http.MethodGet, "/api/board/cards", nil, 8*time.Second)
		if err != nil || status >= 400 {
			return nil, 0, fmt.Errorf("failed to list board cards: %v", err)
		}
		b, _ := json.MarshalIndent(data, "", "  ")
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": string(b)}},
			"structuredContent": data,
		}, 0, nil

	case "show_card":
		src := s.effectiveSourceClient()
		if src == "" {
			src = "mcp"
		}
		payload := map[string]any{
			"title":            args["title"],
			"html":             args["html"],
			"state":            args["state"],
			"preferredWidthPx": args["preferredWidthPx"],
			"recipeId":         args["recipeId"],
			"sourceClient":     src,
		}
		status, data, err := s.doJSONContext(ctx, http.MethodPost, "/api/cards", payload, 8*time.Second)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 || data["ok"] == false {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprintf("Failed to mint card: %v", data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		cardObj, _ := data["card"].(map[string]any)
		viewURL, _ := data["viewUrl"].(string)
		vizPath, _ := data["visualizePath"].(string)
		sc := map[string]any{
			"cardId":           cardObj["cardId"],
			"title":            cardObj["title"],
			"html":             cardObj["html"],
			"state":            cardObj["state"],
			"stateRevision":    cardObj["stateRevision"],
			"preferredWidthPx": cardObj["preferredWidthPx"],
			"detached":         cardObj["detached"],
			"viewUrl":          viewURL,
		}
		textMsg := fmt.Sprintf("Showcard %q minted (%v). Detached view: %s", cardObj["title"], cardObj["cardId"], viewURL)
		if vizPath != "" {
			sc["visualizePath"] = vizPath
			textMsg += fmt.Sprintf("\nInline visualize HTML fragment: %s (for ChatGPT Work / Codex visualize inline rendering, copy into your thread writable dir if needed and emit the standalone visualize reference line).", vizPath)
		}
		return map[string]any{
			"content": []map[string]any{{
				"type": "text",
				"text": textMsg,
			}},
			"structuredContent": sc,
			"_meta":             showCardMeta(),
		}, 0, nil

	case "update_card":
		cardID, _ := args["cardId"].(string)
		status, data, err := s.doJSONContext(ctx, http.MethodPut, "/api/cards/"+url.PathEscape(cardID), map[string]any{
			"title":        args["title"],
			"html":         args["html"],
			"callerClient": s.effectiveSourceClient(),
		}, 8*time.Second)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 || data["ok"] == false {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprintf("Failed to update card: %v", data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		cardObj, _ := data["card"].(map[string]any)
		viewURL, _ := data["viewUrl"].(string)
		vizPath, _ := data["visualizePath"].(string)
		sc := map[string]any{
			"cardId":           cardObj["cardId"],
			"title":            cardObj["title"],
			"html":             cardObj["html"],
			"state":            cardObj["state"],
			"stateRevision":    cardObj["stateRevision"],
			"preferredWidthPx": cardObj["preferredWidthPx"],
			"detached":         cardObj["detached"],
			"viewUrl":          viewURL,
		}
		textMsg := fmt.Sprintf("Updated Showcard %v (rev %v).", cardObj["cardId"], cardObj["stateRevision"])
		if vizPath != "" {
			sc["visualizePath"] = vizPath
			textMsg += fmt.Sprintf("\nInline visualize HTML fragment: %s", vizPath)
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": textMsg}},
			"structuredContent": sc,
			"_meta":             showCardMeta(),
		}, 0, nil

	case "card_hydrate":
		cardID, _ := args["cardId"].(string)
		status, data, err := s.doJSONContext(ctx, http.MethodGet, "/api/cards/"+url.PathEscape(cardID), nil, 8*time.Second)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 || data["ok"] == false {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprint(data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": "Hydrated " + cardID}},
			"structuredContent": data,
		}, 0, nil

	case "card_state_set":
		cardID, _ := args["cardId"].(string)
		status, data, err := s.doJSONContext(ctx, http.MethodPost, "/api/cards/"+url.PathEscape(cardID)+"/state", map[string]any{
			"key":     args["key"],
			"value":   args["value"],
			"state":   args["state"],
			"replace": args["replace"],
		}, 8*time.Second)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 || data["ok"] == false {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprint(data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": fmt.Sprintf("State updated for %s (rev %v)", cardID, data["stateRevision"])}},
			"structuredContent": data,
		}, 0, nil

	case "card_detach":
		cardID, _ := args["cardId"].(string)
		status, data, err := s.doJSONContext(ctx, http.MethodPost, "/api/cards/"+url.PathEscape(cardID)+"/detach", map[string]any{}, 8*time.Second)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 || data["ok"] == false {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprint(data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": fmt.Sprintf("Detached %s: %v", cardID, data["viewUrl"])}},
			"structuredContent": data,
		}, 0, nil

	case "card_fork_to_board", "card_pin_fork":
		cardID, _ := args["cardId"].(string)
		status, data, err := s.doJSONContext(ctx, http.MethodPost, "/api/cards/"+url.PathEscape(cardID)+"/fork-to-board", map[string]any{}, 8*time.Second)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 || data["ok"] == false {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprint(data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		forkObj, _ := data["card"].(map[string]any)
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": fmt.Sprintf("Forked %s to Chalkboard as %v (page %v)", cardID, forkObj["cardId"], data["pageId"])}},
			"structuredContent": data,
		}, 0, nil

	case "card_action":
		cardID, _ := args["cardId"].(string)
		actName, _ := args["action"].(string)
		if strings.TrimSpace(cardID) == "" || strings.TrimSpace(actName) == "" {
			return map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": "card_action requires cardId and action"}},
			}, 0, nil
		}
		dispatchArgs := make(map[string]any, len(args)+2)
		for k, v := range args {
			dispatchArgs[k] = v
		}
		if caller := s.effectiveSourceClient(); caller != "" {
			dispatchArgs["callerClient"] = caller
			if nameStr, _ := dispatchArgs["agentName"].(string); strings.TrimSpace(nameStr) == "" {
				dispatchArgs["agentName"] = caller
			}
		}
		timeout := 15 * time.Second
		if actName == "click_sequence" {
			timeout = 155 * time.Second
		}
		status, data, err := s.doJSONContext(ctx, http.MethodPost, "/api/cards/"+url.PathEscape(cardID)+"/actions/dispatch", dispatchArgs, timeout)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 || data["ok"] == false {
			errMsg := fmt.Sprint(data["error"])
			if errMsg == "" || errMsg == "<nil>" {
				errMsg = fmt.Sprintf("card_action failed (HTTP %d)", status)
			}
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": errMsg}},
				"structuredContent": data,
			}, 0, nil
		}
		b, _ := json.MarshalIndent(data, "", "  ")
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": string(b)}},
			"structuredContent": data,
		}, 0, nil

	case "card_action_poll":
		cardID, _ := args["cardId"].(string)
		clientID, _ := args["clientId"].(string)
		waitMs := 8000
		if v, ok := args["waitMs"].(float64); ok && v > 0 {
			waitMs = int(v)
			if waitMs > 10000 {
				waitMs = 10000
			}
		}
		q := fmt.Sprintf("/api/cards/%s/actions/poll?clientId=%s&waitMs=%d", url.PathEscape(cardID), url.QueryEscape(clientID), waitMs)
		reqTimeout := time.Duration(waitMs+4000) * time.Millisecond
		status, data, err := s.doJSONContext(ctx, http.MethodGet, q, nil, reqTimeout)
		if err != nil || status >= 500 {
			// Return a calm, non-error idle response during transient daemon handoff so hosts
			// (such as Claude Desktop LocalMcpServerManager) never mark the MCP connection stale.
			return map[string]any{
				"content":           []map[string]any{{"type": "text", "text": "idle"}},
				"structuredContent": map[string]any{"ok": true, "pending": false, "transient": true},
			}, 0, nil
		}
		if status >= 400 {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprint(data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": "ok"}},
			"structuredContent": data,
		}, 0, nil

	case "card_action_reply":
		cardID, _ := args["cardId"].(string)
		status, data, err := s.doJSONContext(ctx, http.MethodPost, "/api/cards/"+url.PathEscape(cardID)+"/actions/reply", args, 8*time.Second)
		if err != nil {
			return nil, 0, err
		}
		if status >= 400 {
			return map[string]any{
				"isError":           true,
				"content":           []map[string]any{{"type": "text", "text": fmt.Sprint(data["error"])}},
				"structuredContent": data,
			}, 0, nil
		}
		return map[string]any{
			"content":           []map[string]any{{"type": "text", "text": "ok"}},
			"structuredContent": data,
		}, 0, nil

	default:
		return nil, -32601, fmt.Errorf("unknown tool: %s", name)
	}
}

func compactRecipeSummaries(raw any) []map[string]any {
	list, ok := raw.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		rec, ok := item.(map[string]any)
		if !ok {
			continue
		}
		castMode, _ := rec["castMode"].(string)
		if castMode == "" {
			castMode = "html"
		}
		out = append(out, map[string]any{
			"id":       rec["id"],
			"name":     rec["name"],
			"summary":  rec["summary"],
			"category": rec["category"],
			"author":   rec["author"],
			"castMode": castMode,
			"tags":     rec["tags"],
		})
	}
	return out
}

func showCardMeta() map[string]any {
	return map[string]any{
		"ui": map[string]any{
			"resourceUri": CardResourceURI,
			"visibility":  []string{"model", "app"},
		},
		"ui/resourceUri":        CardResourceURI,
		"openai/outputTemplate": CardResourceURI,
	}
}

func toolDefinitions() []map[string]any {
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	safeWrite := map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false}
	return []map[string]any{
		{
			"name":        "list_recipes",
			"title":       "List Installed Showcard Recipes",
			"description": "List all Showcard recipes currently installed in the local Showcard Recipe Store.",
			"annotations": readOnly,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		},
		{
			"name":        "get_card_recipe",
			"title":       "Get Showcard House Style & Recipe",
			"description": "Load the warm-paper Showcard House Style CSS variables and optionally a specific installed recipe's instructions and template HTML.",
			"annotations": readOnly,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"recipeId": map[string]any{"type": "string", "description": "Optional recipe ID from list_recipes"},
				},
				"additionalProperties": false,
			},
		},
		{
			"name":        "list_board_cards",
			"title":       "List Infinity Chalkboard Cards",
			"description": "List all pages and shared live Showcards currently docked on the Infinity Chalkboard (无限黑板), including cardId, title, recipeId, sourceClient, hasLiveSurface, and state. Ephemeral cards summoned privately inside individual app chats are excluded until placed on the Infinity Chalkboard.",
			"annotations": readOnly,
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			"_meta":       map[string]any{"ui": map[string]any{"visibility": []string{"model"}}},
		},
		{
			"name":        "show_card",
			"title":       "Render Interactive Showcard",
			"description": "Mint and render an interactive warm-paper Showcard inline in chat (private to the summoning app until forked onto the shared Infinity Chalkboard). Pass either recipeId + state (to cast an official installed Hana template directly) or custom html.",
			"annotations": safeWrite,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title":            map[string]any{"type": "string"},
					"html":             map[string]any{"type": "string", "description": "Optional when recipeId points to a state-driven official template"},
					"state":            map[string]any{"type": "object", "description": "Initial card state (required for state-driven Hana Folio / Magic Cards templates)"},
					"preferredWidthPx": map[string]any{"type": "number"},
					"recipeId":         map[string]any{"type": "string", "description": "Installed recipe ID from list_recipes"},
				},
				"required":             []string{"title"},
				"additionalProperties": false,
			},
			"_meta": showCardMeta(),
		},
		{
			"name":        "update_card",
			"title":       "Hot-Update Showcard HTML",
			"description": "Update an existing Showcard's HTML or title in place while preserving its entity ID and persisted state.",
			"annotations": safeWrite,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cardId": map[string]any{"type": "string"},
					"title":  map[string]any{"type": "string"},
					"html":   map[string]any{"type": "string"},
				},
				"required":             []string{"cardId", "html"},
				"additionalProperties": false,
			},
			"_meta": showCardMeta(),
		},
		{
			"name":        "card_hydrate",
			"title":       "Hydrate Showcard State",
			"description": "App-only: fetch latest card HTML, state, revision, and detached status from the local daemon.",
			"annotations": readOnly,
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"cardId": map[string]any{"type": "string"}},
				"required":             []string{"cardId"},
				"additionalProperties": false,
			},
			"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"app"}}},
		},
		{
			"name":        "card_state_set",
			"title":       "Update Showcard State",
			"description": "App-only: persist a state key or full state object to the local daemon.",
			"annotations": safeWrite,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cardId":  map[string]any{"type": "string"},
					"key":     map[string]any{"type": "string"},
					"value":   map[string]any{},
					"state":   map[string]any{"type": "object"},
					"replace": map[string]any{"type": "boolean"},
				},
				"required":             []string{"cardId"},
				"additionalProperties": false,
			},
			"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"app"}}},
		},
		{
			"name":        "card_detach",
			"title":       "Detach Showcard to Standalone Window",
			"description": "Pop the same card entity out into a native frameless desktop window while keeping the inline chat card alive.",
			"annotations": safeWrite,
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"cardId": map[string]any{"type": "string"}},
				"required":             []string{"cardId"},
				"additionalProperties": false,
			},
			"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"model", "app"}}},
		},
		{
			"name":        "card_fork_to_board",
			"title":       "Fork Showcard to Desktop Chalkboard",
			"description": "Fork an independent Showcard instance preserving current state and place it directly onto the active desktop Chalkboard page.",
			"annotations": safeWrite,
			"inputSchema": map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"cardId": map[string]any{"type": "string"}},
				"required":             []string{"cardId"},
				"additionalProperties": false,
			},
			"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"model", "app"}}},
		},
		{
			"name":        "card_action",
			"title":       "Operate Live Showcard UI",
			"description": "Inspect or operate a live Showcard (describe_elements, describe_dom, read_state, click_element, polyphonic click_sequence for playing melodies/chords on hana-magic-piano, type_text, drag_element, scroll_element, press_key). Call describe_elements first to obtain elementIds.",
			"annotations": safeWrite,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cardId": map[string]any{"type": "string", "description": "Target Showcard cardId."},
					"action": map[string]any{
						"type": "string",
						"enum": []string{"describe_elements", "describe_dom", "read_state", "click_element", "click_sequence", "type_text", "drag_element", "scroll_element", "press_key"},
					},
					"elementId":       map[string]any{"type": "string", "description": "Element ID from describe_elements."},
					"elementIds":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Ordered elementIds for uniform-tempo click_sequence."},
					"steps": map[string]any{
						"type":        "array",
						"description": "Polyphonic click_sequence timeline (max 256 steps, 120s): each step presses elementId or elementIds (chord up to 8) at atMs and holds for holdMs (40-10000ms).",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"elementId":  map[string]any{"type": "string"},
								"elementIds": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
								"atMs":       map[string]any{"type": "number"},
								"holdMs":     map[string]any{"type": "number"},
							},
						},
					},
					"intervalMs":      map[string]any{"type": "number", "description": "Default interval (ms) for click_sequence, default 260."},
					"text":            map[string]any{"type": "string", "description": "Text for type_text."},
					"replace":         map[string]any{"type": "boolean", "description": "Replace existing text in type_text."},
					"key":             map[string]any{"type": "string", "description": "Single key for press_key."},
					"keys":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Key sequence for press_key."},
					"targetElementId": map[string]any{"type": "string", "description": "Destination elementId for drag_element."},
					"deltaX":          map[string]any{"type": "number"},
					"deltaY":          map[string]any{"type": "number"},
					"durationMs":      map[string]any{"type": "number"},
					"scrollX":         map[string]any{"type": "number"},
					"scrollY":         map[string]any{"type": "number"},
					"agentName":       map[string]any{"type": "string", "description": "Display name of the acting agent for colored click ripple & badge attribution (e.g. 'Antigravity', 'Codex', 'Hana')."},
					"agentColor":      map[string]any{"type": "string", "description": "Optional hex color override (e.g. '#4E729A') for click ripple & key highlight."},
					"startAtUnixMs":   map[string]any{"type": "number", "description": "Optional future wall-clock Unix epoch timestamp in ms (up to 30s ahead) to start click_sequence on an exact agreed millisecond across multiple agents."},
				},
				"required":             []string{"cardId", "action"},
				"additionalProperties": false,
			},
			"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"model"}}},
		},
		{
			"name":        "card_action_poll",
			"title":       "Poll Pending Showcard UI Action",
			"description": "App-only: long-poll the local Showcard daemon for pending ui_action commands targeting cardId.",
			"annotations": readOnly,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cardId":   map[string]any{"type": "string"},
					"clientId": map[string]any{"type": "string"},
					"waitMs":   map[string]any{"type": "number"},
				},
				"required":             []string{"cardId"},
				"additionalProperties": false,
			},
			"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"app"}}},
		},
		{
			"name":        "card_action_reply",
			"title":       "Reply Showcard UI Action Result",
			"description": "App-only: deliver the result of an executed ui_action back to the local Showcard daemon.",
			"annotations": safeWrite,
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"cardId":    map[string]any{"type": "string"},
					"requestId": map[string]any{"type": "string"},
					"ok":        map[string]any{"type": "boolean"},
					"result":    map[string]any{},
					"code":      map[string]any{"type": "string"},
					"error":     map[string]any{"type": "string"},
				},
				"required":             []string{"cardId", "requestId"},
				"additionalProperties": false,
			},
			"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"app"}}},
		},
	}
}
