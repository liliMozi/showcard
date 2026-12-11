package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"showcard-desktop/internal/core/board"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/settings"
	"showcard-desktop/internal/core/shell"
)

// DaemonInfo is written to <dataDir>/daemon.json so CLI and MCP subcommands find the live daemon.
type DaemonInfo struct {
	PID       int    `json:"pid"`
	Port      int    `json:"port"`
	Token     string `json:"token"`
	Mode      string `json:"mode"` // "gui" | "headless"
	StartedAt string `json:"startedAt"`
}

// DefaultLoopbackPort is the well-known preferred loopback TCP port for the local
// Showcard companion daemon (falling back to an ephemeral port if already occupied).
const DefaultLoopbackPort = 41937

// Options configures the local Showcard companion HTTP server.
type Options struct {
	DataDir        string
	Port           int
	PreferredPort  int
	Mode           string // "gui" or "headless"
	Cards          *card.Store
	Board          *board.Store
	Recipes        *recipe.Store
	Settings       *settings.Store
	HostsEnv       hosts.Env
	UIFS           fs.FS
	OnShutdown     func()
	OnOpenStore    func(tab string)
	OnFocusBoard   func()
	OnWindowAction       func(cardID, action string, payload map[string]any) (map[string]any, error)
	OnEnsureCardSurface  func(cardID string)
	OnEnsureAudioSurface func(cardID string)
	OnCopyText           func(text string) error
	SystemDark     func() bool
}

// Server serves the local loopback API, SSE state sync, ticketed Showcard HTML, embedded WebView UI, and Recipe Store previews.
type Server struct {
	opts      Options
	token     string
	ln        net.Listener
	httpSrv   *http.Server
	port      int
	infoPath  string
	mu        sync.Mutex
	closed    bool
	boardSubs map[chan struct{}]struct{}
	actions   *ActionHub
}

// Start binds to 127.0.0.1 and begins serving.
func Start(opts Options) (*Server, error) {
	if opts.Mode == "" {
		opts.Mode = "headless"
	}
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		return nil, err
	}
	if opts.Board == nil {
		b, err := board.Open(filepath.Join(opts.DataDir, "board.json"))
		if err != nil {
			return nil, err
		}
		opts.Board = b
	}
	var ln net.Listener
	var err error
	if opts.Port == 0 && opts.PreferredPort > 0 {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", opts.PreferredPort))
	}
	if ln == nil {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", opts.Port))
	}
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().(*net.TCPAddr)
	var tokBytes [16]byte
	_, _ = rand.Read(tokBytes[:])

	s := &Server{
		opts:      opts,
		token:     hex.EncodeToString(tokBytes[:]),
		ln:        ln,
		port:      addr.Port,
		infoPath:  filepath.Join(opts.DataDir, "daemon.json"),
		boardSubs: map[chan struct{}]struct{}{},
		actions:   NewActionHub(),
	}
	s.httpSrv = &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	if err := writeDaemonInfo(s.infoPath, DaemonInfo{
		PID:       os.Getpid(),
		Port:      s.port,
		Token:     s.token,
		Mode:      opts.Mode,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		_ = ln.Close()
		return nil, err
	}

	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return s, nil
}

// Port returns the bound loopback TCP port.
func (s *Server) Port() int { return s.port }

// BaseURL returns http://127.0.0.1:<port>.
func (s *Server) BaseURL() string { return fmt.Sprintf("http://127.0.0.1:%d", s.port) }

// Token returns the per-launch UI auth token.
func (s *Server) Token() string { return s.token }

// UIURL returns the full loopback URL for a trusted UI path (e.g. "/ui/board.html").
func (s *Server) UIURL(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return s.BaseURL() + path
}

// NotifyBoardChange wakes all SSE /api/board/events subscribers.
func (s *Server) NotifyBoardChange() {
	s.mu.Lock()
	for ch := range s.boardSubs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
}

// ViewURL returns the Showcard 1.0 §1.1 ticketed URL for a card instance.
func (s *Server) ViewURL(c card.Card) string {
	return fmt.Sprintf("%s/cards/%s/t/%s/index.html", s.BaseURL(), c.ID, c.Ticket)
}

// RecipePreviewURL returns the live sandboxed preview URL for a recipe in the Store.
func (s *Server) RecipePreviewURL(recipeID string, dark bool) string {
	theme := "light"
	if dark {
		theme = "dark"
	}
	return fmt.Sprintf("%s/recipes/%s/preview/index.html?theme=%s", s.BaseURL(), recipeID, theme)
}

// Close shuts down the HTTP server and removes daemon.json if it still points to this PID.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()

	if s.opts.Cards != nil {
		_ = s.opts.Cards.Close()
	}
	if data, err := os.ReadFile(s.infoPath); err == nil {
		var info DaemonInfo
		if json.Unmarshal(data, &info) == nil && info.PID == os.Getpid() {
			_ = os.Remove(s.infoPath)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/shutdown", s.handleShutdown)
	mux.HandleFunc("/api/board", s.handleBoard)
	mux.HandleFunc("/api/board/cards", s.handleBoardCards)
	mux.HandleFunc("/api/board/", s.handleBoardSub)
	mux.HandleFunc("/api/cards", s.handleCards)
	mux.HandleFunc("/api/cards/", s.handleCardByID)
	mux.HandleFunc("/api/recipes", s.handleRecipes)
	mux.HandleFunc("/api/recipes/", s.handleRecipeByID)
	mux.HandleFunc("/api/hosts", s.handleHosts)
	mux.HandleFunc("/api/hosts/", s.handleHostByID)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/ui/", s.handleUIAction)
	mux.HandleFunc("/api/windows/", s.handleWindowAction)
	mux.HandleFunc("/ui/", s.handleUIAssets)
	mux.HandleFunc("/cards/", s.handleCardView)
	mux.HandleFunc("/recipes/", s.handleRecipePreview)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"pid":              os.Getpid(),
		"port":             s.port,
		"mode":             s.opts.Mode,
		"cardCount":        s.opts.Cards.Count(),
		"installedRecipes": s.opts.Recipes.InstalledCount(),
	})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "shuttingDown": true})
	go func() {
		time.Sleep(40 * time.Millisecond)
		_ = s.Close()
		if s.opts.OnShutdown != nil {
			s.opts.OnShutdown()
		}
	}()
}

func (s *Server) handleCards(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		list := s.opts.Cards.ListMeta()
		out := make([]map[string]any, 0, len(list))
		for _, c := range list {
			out = append(out, map[string]any{
				"cardId":        c.ID,
				"title":         c.Title,
				"stateRevision": c.StateRevision,
				"detached":      c.Detached,
				"pinned":        c.Pinned,
				"sourceClient":  c.SourceClient,
				"createdAt":     c.CreatedAt,
				"updatedAt":     c.UpdatedAt,
				"viewUrl":       s.ViewURL(c),
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cards": out})
	case http.MethodPost:
		var req struct {
			Title            string         `json:"title"`
			HTML             string         `json:"html"`
			State            map[string]any `json:"state"`
			PreferredWidthPx int            `json:"preferredWidthPx"`
			SourceClient     string         `json:"sourceClient"`
			RecipeID         string         `json:"recipeId"`
			PlaceOnBoard     bool           `json:"placeOnBoard"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if strings.TrimSpace(req.HTML) == "" && strings.TrimSpace(req.RecipeID) != "" {
			if s.opts.Recipes == nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "code": recipe.ErrNotFound.Error(), "error": "recipe store unavailable"})
				return
			}
			rec, ok := s.opts.Recipes.Get(strings.TrimSpace(req.RecipeID))
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "code": recipe.ErrNotFound.Error(), "error": "unknown recipeId: " + req.RecipeID})
				return
			}
			req.HTML = rec.TemplateHTML
			if req.State == nil && len(rec.SampleState) > 0 {
				copied := make(map[string]any, len(rec.SampleState))
				for k, v := range rec.SampleState {
					copied[k] = v
				}
				req.State = copied
			}
		}
		c, err := s.opts.Cards.Mint(card.MintInput{
			Title:            req.Title,
			HTML:             req.HTML,
			State:            req.State,
			PreferredWidthPx: req.PreferredWidthPx,
			SourceClient:     req.SourceClient,
			RecipeID:         req.RecipeID,
		})
		if err != nil {
			writeCardErr(w, err)
			return
		}
		if req.PlaceOnBoard && s.opts.Board != nil {
			_, _ = s.opts.Board.AddCardToPage("", c.ID)
		}
		vizPath := ""
		if canon := card.CanonicalSourceAgent(c.SourceClient); canon == "" || canon == "codex" {
			vizPath = s.writeVisualizePreview(c)
		}
		s.NotifyBoardChange()
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":            true,
			"card":          c,
			"viewUrl":       s.ViewURL(c),
			"visualizePath": vizPath,
			"placedOnBoard": req.PlaceOnBoard,
		})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleCardByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/cards/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		return
	}
	cardID := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	switch action {
	case "":
		switch r.Method {
		case http.MethodGet:
			c, ok := s.opts.Cards.Get(cardID)
			if !ok {
				writeCardErr(w, card.ErrNotFound)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "card": c, "viewUrl": s.ViewURL(c)})
		case http.MethodPut:
			existing, ok := s.opts.Cards.Get(cardID)
			if !ok {
				writeCardErr(w, card.ErrNotFound)
				return
			}
			var req struct {
				Title        string `json:"title"`
				HTML         string `json:"html"`
				CallerClient string `json:"callerClient"`
			}
			if err := decodeJSON(r, &req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			if !s.checkOffBoardAccess(w, r, existing, req.CallerClient) {
				return
			}
			c, err := s.opts.Cards.UpdateHTML(cardID, req.Title, req.HTML)
			if err != nil {
				writeCardErr(w, err)
				return
			}
			vizPath := s.writeVisualizePreview(c)
			s.NotifyBoardChange()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"card":          c,
				"viewUrl":       s.ViewURL(c),
				"visualizePath": vizPath,
			})
		case http.MethodDelete:
			if err := s.opts.Cards.Delete(cardID); err != nil {
				writeCardErr(w, err)
				return
			}
			s.NotifyBoardChange()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": cardID})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		}

	case "state":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		var req struct {
			Key     string         `json:"key"`
			Value   any            `json:"value"`
			State   map[string]any `json:"state"`
			Replace bool           `json:"replace"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		c, err := s.opts.Cards.SetState(cardID, req.Key, req.Value, req.State, req.Replace)
		if err != nil {
			writeCardErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"cardId":        c.ID,
			"state":         c.State,
			"stateRevision": c.StateRevision,
		})

	case "detach":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		c, err := s.opts.Cards.Detach(cardID)
		if err != nil {
			writeCardErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"cardId":        c.ID,
			"detached":      c.Detached,
			"stateRevision": c.StateRevision,
			"viewUrl":       s.ViewURL(c),
		})

	case "keep":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		if !s.requireUIToken(w, r) {
			return
		}
		var req struct {
			Pinned bool `json:"pinned"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		c, err := s.opts.Cards.SetPinned(cardID, req.Pinned)
		if err != nil {
			writeCardErr(w, err)
			return
		}
		s.NotifyBoardChange()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"cardId": c.ID,
			"pinned": c.Pinned,
			"card":   c,
		})

	case "fork-to-board":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		fork, err := s.opts.Cards.PinFork(cardID)
		if err != nil {
			writeCardErr(w, err)
			return
		}
		doc, err := s.opts.Board.AddCardToPage("", fork.ID)
		if err != nil {
			writeBoardErr(w, err)
			return
		}
		vizPath := s.writeVisualizePreview(fork)
		s.NotifyBoardChange()
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":            true,
			"forkedCardId":  fork.ID,
			"pageId":        doc.ActivePageID,
			"card":          fork,
			"viewUrl":       s.ViewURL(fork),
			"visualizePath": vizPath,
			"board":         doc,
		})

	case "pin":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		fork, err := s.opts.Cards.PinFork(cardID)
		if err != nil {
			writeCardErr(w, err)
			return
		}
		doc, _ := s.opts.Board.AddCardToPage("", fork.ID)
		s.NotifyBoardChange()
		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":           true,
			"forkedCardId": fork.ID,
			"pageId":       doc.ActivePageID,
			"card":         fork,
			"viewUrl":      s.ViewURL(fork),
			"board":        doc,
		})

	case "export":
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		data, fname, err := s.opts.Cards.ExportZip(cardID)
		if err != nil {
			writeCardErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)

	case "events":
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		c, ok := s.opts.Cards.Get(cardID)
		if !ok {
			writeCardErr(w, card.ErrNotFound)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "streaming unsupported"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		readyPayload, _ := json.Marshal(map[string]any{"cardId": c.ID, "stateRevision": c.StateRevision, "detached": c.Detached})
		_, _ = fmt.Fprintf(w, "event: ready\ndata: %s\n\n", readyPayload)
		flusher.Flush()

		ch, cancel := s.opts.Cards.SubscribeState(cardID)
		defer cancel()
		actCh, actCancel := s.actions.SubscribeSSE(cardID)
		defer actCancel()
		for {
			select {
			case <-r.Context().Done():
				return
			case ev := <-ch:
				b, _ := json.Marshal(ev)
				_, _ = fmt.Fprintf(w, "event: state\ndata: %s\n\n", b)
				flusher.Flush()
			case act := <-actCh:
				b, _ := json.Marshal(act)
				_, _ = fmt.Fprintf(w, "event: ui_action\ndata: %s\n\n", b)
				flusher.Flush()
			}
		}

	case "actions":
		sub := ""
		if len(parts) > 2 {
			sub = parts[2]
		}
		switch sub {
		case "dispatch":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
				return
			}
			c, ok := s.opts.Cards.Get(cardID)
			if !ok {
				writeCardErr(w, card.ErrNotFound)
				return
			}
			var payload map[string]any
			if err := decodeJSON(r, &payload); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			if payload == nil {
				payload = map[string]any{}
			}
			bodyCaller, _ := payload["callerClient"].(string)
			if !s.checkOffBoardAccess(w, r, c, bodyCaller) {
				return
			}
			actName, _ := payload["action"].(string)
			if actName == "read_state" && !s.actions.HasActiveSurface(cardID) {
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":     true,
					"result": map[string]any{"state": c.State, "stateRevision": c.StateRevision},
				})
				return
			}
			timeout := 12 * time.Second
			if actName == "click_sequence" {
				timeout = 150 * time.Second
			}
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			if actName == "click_sequence" && !s.actions.HasSSESurface(cardID) && s.actions.IsInlineAudioLocked(cardID) && s.opts.OnEnsureAudioSurface != nil {
				s.opts.OnEnsureAudioSurface(cardID)
				s.actions.WaitForSSESurface(ctx, cardID, 1500*time.Millisecond)
			}
			resp, err := s.actions.Dispatch(ctx, cardID, payload, s.opts.OnEnsureCardSurface)
			if err != nil {
				status := http.StatusGatewayTimeout
				code := "UI_ACTION_TIMEOUT"
				if errors.Is(err, ErrNoCardSurface) {
					status = http.StatusServiceUnavailable
					code = "UI_ACTION_NO_SURFACE"
				}
				writeJSON(w, status, map[string]any{"ok": false, "code": code, "error": err.Error()})
				return
			}
			if resp == nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "empty action response"})
				return
			}
			writeJSON(w, http.StatusOK, resp)

		case "poll":
			if r.Method != http.MethodGet {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
				return
			}
			wait := 2400 * time.Millisecond
			if raw := r.URL.Query().Get("waitMs"); raw != "" {
				var ms int
				if _, err := fmt.Sscanf(raw, "%d", &ms); err == nil && ms > 0 {
					wait = time.Duration(ms) * time.Millisecond
				}
			}
			clientID := r.URL.Query().Get("clientId")
			req, has := s.actions.Poll(r.Context(), cardID, clientID, wait)
			out := map[string]any{"ok": true, "pending": has}
			if has {
				out["request"] = req
			}
			writeJSON(w, http.StatusOK, out)

		case "reply":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
				return
			}
			var payload map[string]any
			if err := decodeJSON(r, &payload); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			reqID, _ := payload["requestId"].(string)
			accepted := s.actions.Reply(reqID, payload)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accepted": accepted})

		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown actions endpoint"})
		}

	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown action"})
	}
}

func (s *Server) handleRecipes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	installedOnly := r.URL.Query().Get("installed") == "true"
	var list []recipe.Recipe
	if installedOnly {
		list = s.opts.Recipes.Installed()
	} else {
		list = s.opts.Recipes.Catalog()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recipes": list})
}

func (s *Server) handleRecipeByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/recipes/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		return
	}
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	switch action {
	case "":
		rec, ok := s.opts.Recipes.Get(id)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "code": recipe.ErrNotFound.Error(), "error": "recipe not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recipe": rec})
	case "install":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		rec, err := s.opts.Recipes.Install(id)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recipe": rec})
	case "uninstall":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		if err := s.opts.Recipes.Uninstall(id); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "uninstalled": id})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown action"})
	}
}

func (s *Server) handleHosts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hosts": hosts.DetectAll(s.opts.HostsEnv)})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if s.opts.Settings == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": settings.Default()})
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": s.opts.Settings.Get()})
	case http.MethodPost:
		if !s.requireUIToken(w, r) {
			return
		}
		var patch settings.Patch
		if err := decodeJSON(r, &patch); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		updated, err := s.opts.Settings.Update(patch)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		s.NotifyBoardChange()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": updated})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}

func (s *Server) handleCardView(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// /cards/{cardId}/t/{ticket}/index.html
	rest := strings.TrimPrefix(r.URL.Path, "/cards/")
	parts := strings.Split(rest, "/")
	if len(parts) != 4 || parts[1] != "t" || parts[3] != "index.html" {
		http.NotFound(w, r)
		return
	}
	cardID, ticket := parts[0], parts[2]
	c, ok := s.opts.Cards.Get(cardID)
	if !ok || c.Ticket != ticket {
		http.NotFound(w, r)
		return
	}
	theme := r.URL.Query().Get("theme")
	if theme != "dark" && s.opts.Settings != nil && s.opts.Settings.Get().Theme == settings.ThemeMidnight {
		theme = "dark"
	}
	snap := shell.CardSnapshot{
		ID:            c.ID,
		Title:         c.Title,
		HTML:          c.HTML,
		State:         c.State,
		StateRevision: c.StateRevision,
		Pinned:        c.Pinned,
		Theme:         theme,
	}
	var doc string
	if r.URL.Query().Get("sizing") == "content" {
		doc = shell.BuildInlineEmbedCardHTML(snap, s.BaseURL())
	} else {
		doc = shell.BuildDetachedCardHTML(snap, s.BaseURL())
	}
	var csp string
	if r.URL.Query().Get("embed") == "1" {
		csp = "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:"
	} else {
		csp = fmt.Sprintf("default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src %s; img-src 'self' data: blob:; font-src 'self' data:", s.BaseURL())
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(doc))
}

func (s *Server) handleRecipePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// /recipes/{id}/preview/index.html
	rest := strings.TrimPrefix(r.URL.Path, "/recipes/")
	parts := strings.Split(rest, "/")
	if len(parts) != 3 || parts[1] != "preview" || parts[2] != "index.html" {
		http.NotFound(w, r)
		return
	}
	rec, ok := s.opts.Recipes.Get(parts[0])
	if !ok {
		http.NotFound(w, r)
		return
	}
	dark := r.URL.Query().Get("theme") == "dark"
	doc := shell.BuildRecipePreviewHTML(rec.Name, rec.TemplateHTML, rec.SampleState, dark)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data: blob:; font-src data:")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(doc))
}

func collectLayoutCardIDs(n *board.LayoutNode, seen map[string]bool, out *[]string) {
	if n == nil {
		return
	}
	for _, cid := range n.CardIDs {
		if cid != "" && !seen[cid] {
			seen[cid] = true
			*out = append(*out, cid)
		}
	}
	for _, ch := range n.Children {
		collectLayoutCardIDs(ch, seen, out)
	}
}

func (s *Server) onBoardCardSet() map[string]bool {
	if s.opts.Board == nil {
		return map[string]bool{}
	}
	return s.opts.Board.OnBoardCardSet()
}

func (s *Server) isCardOnBoard(cardID string) bool {
	if s.opts.Board == nil {
		return false
	}
	return s.opts.Board.HasCardOnPages(cardID)
}

func (s *Server) checkOffBoardAccess(w http.ResponseWriter, r *http.Request, c card.Card, bodyCaller string) bool {
	if s.isCardOnBoard(c.ID) {
		return true
	}
	caller := strings.TrimSpace(r.Header.Get("X-Showcard-Client"))
	if caller == "" {
		caller = strings.TrimSpace(bodyCaller)
	}
	ownerCanon := card.CanonicalSourceAgent(c.SourceClient)
	callerCanon := card.CanonicalSourceAgent(caller)
	if ownerCanon != "" && callerCanon != "" && ownerCanon != callerCanon {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"ok":    false,
			"code":  "CARD_PRIVATE_TO_SOURCE_APP",
			"error": "card belongs privately to " + ownerCanon + " until placed on Infinity Chalkboard",
		})
		return false
	}
	return true
}

func (s *Server) handleBoardCards(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	allCards := s.opts.Cards.List()
	cardMap := make(map[string]card.Card, len(allCards))
	for _, c := range allCards {
		cardMap[c.ID] = c
	}
	summarize := func(c card.Card) map[string]any {
		return map[string]any{
			"cardId":         c.ID,
			"title":          c.Title,
			"recipeId":       c.RecipeID,
			"pinned":         c.Pinned,
			"detached":       c.Detached,
			"sourceClient":   c.SourceClient,
			"hasLiveSurface": s.actions.HasActiveSurface(c.ID),
			"stateRevision":  c.StateRevision,
			"state":          c.State,
			"viewUrl":        s.ViewURL(c),
			"updatedAt":      c.UpdatedAt,
		}
	}

	doc := s.opts.Board.Get()
	pagesOut := make([]map[string]any, 0, len(doc.Pages))
	for _, p := range doc.Pages {
		var pageCardIDs []string
		pageSeen := map[string]bool{}
		collectLayoutCardIDs(p.Root, pageSeen, &pageCardIDs)
		cardsOut := make([]map[string]any, 0, len(pageCardIDs))
		for _, cid := range pageCardIDs {
			if c, ok := cardMap[cid]; ok {
				cardsOut = append(cardsOut, summarize(c))
			}
		}
		pagesOut = append(pagesOut, map[string]any{
			"id":     p.ID,
			"name":   p.Name,
			"active": p.ID == doc.ActivePageID,
			"cards":  cardsOut,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"activePageId": doc.ActivePageID,
		"pages":        pagesOut,
	})
}

func decodeJSON(r *http.Request, dst any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		return err
	}
	if len(bytesTrimSpace(body)) == 0 {
		return nil
	}
	return json.Unmarshal(body, dst)
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func writeCardErr(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, card.ErrNotFound) {
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]any{"ok": false, "code": err.Error(), "error": err.Error()})
}

func writeDaemonInfo(path string, info DaemonInfo) error {
	b, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	tmp := path + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
