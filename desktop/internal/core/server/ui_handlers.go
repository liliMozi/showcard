package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"showcard-desktop/internal/core/board"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/settings"
	"showcard-desktop/internal/core/shell"
)

func (s *Server) requireUIToken(w http.ResponseWriter, r *http.Request) bool {
	tok := r.Header.Get("X-Showcard-Token")
	if tok == "" {
		tok = r.URL.Query().Get("token")
	}
	if tok != s.token {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "unauthorized"})
		return false
	}
	return true
}

func (s *Server) writeVisualizePreview(c card.Card) string {
	if s.opts.DataDir == "" {
		return ""
	}
	dir := filepath.Join(s.opts.DataDir, "previews")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	frag := shell.BuildVisualizeFragmentHTML(shell.CardSnapshot{
		ID:            c.ID,
		Title:         c.Title,
		HTML:          c.HTML,
		State:         c.State,
		StateRevision: c.StateRevision,
		Pinned:        c.Pinned,
	})
	target := filepath.Join(dir, c.ID+".html")
	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	tmp := target + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	if err := os.WriteFile(tmp, []byte(frag), 0o644); err != nil {
		return ""
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return ""
	}
	return target
}

func (s *Server) subscribeBoard() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 4)
	s.mu.Lock()
	s.boardSubs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.boardSubs, ch)
		s.mu.Unlock()
	}
}

func (s *Server) isDark() bool {
	if s.opts.SystemDark != nil {
		return s.opts.SystemDark()
	}
	return false
}

func (s *Server) resolvedThemeParam() string {
	if s.opts.Settings != nil {
		switch s.opts.Settings.Get().Theme {
		case settings.ThemeMidnight:
			return "dark"
		case settings.ThemeWarmPaper:
			return "light"
		}
	}
	if s.isDark() {
		return "dark"
	}
	return "light"
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !s.requireUIToken(w, r) {
		return
	}
	list := s.opts.Cards.ListMeta()
	onBoard := s.onBoardCardSet()
	ids := make([]string, 0, len(list))
	themeParam := s.resolvedThemeParam()
	cardsOut := make([]map[string]any, 0, len(list))
	for _, c := range list {
		if !c.Pinned && !onBoard[c.ID] {
			continue
		}
		ids = append(ids, c.ID)
		viewURL := s.ViewURL(c)
		cardsOut = append(cardsOut, map[string]any{
			"cardId":           c.ID,
			"title":            c.Title,
			"recipeId":         c.RecipeID,
			"sourceClient":     c.SourceClient,
			"pinned":           c.Pinned,
			"detached":         c.Detached,
			"stateRevision":    c.StateRevision,
			"preferredWidthPx": c.PreferredWidthPx,
			"createdAt":        c.CreatedAt,
			"updatedAt":        c.UpdatedAt,
			"viewUrl":          viewURL,
			"embedUrl":         fmt.Sprintf("%s?embed=1&theme=%s", viewURL, themeParam),
		})
	}
	doc := s.opts.Board.Reconcile(ids)
	st := settings.Default()
	if s.opts.Settings != nil {
		st = s.opts.Settings.Get()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"cards":      cardsOut,
		"board":      doc,
		"settings":   st,
		"systemDark": s.isDark(),
	})
}

func (s *Server) handleBoardSub(w http.ResponseWriter, r *http.Request) {
	if !s.requireUIToken(w, r) {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/board/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		return
	}

	switch parts[0] {
	case "pages":
		if len(parts) == 1 {
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
				return
			}
			var req struct {
				Name string `json:"name"`
			}
			_ = decodeJSON(r, &req)
			p, doc, err := s.opts.Board.CreatePage(req.Name)
			if err != nil {
				writeBoardErr(w, err)
				return
			}
			s.NotifyBoardChange()
			writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "page": p, "board": doc})
			return
		}
		pageID := parts[1]
		if len(parts) == 2 && r.Method == http.MethodPost {
			switch pageID {
			case "reorder":
				var req struct {
					FromIndex int `json:"fromIndex"`
					ToIndex   int `json:"toIndex"`
				}
				if err := decodeJSON(r, &req); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				doc, err := s.opts.Board.ReorderPages(req.FromIndex, req.ToIndex)
				if err != nil {
					writeBoardErr(w, err)
					return
				}
				s.NotifyBoardChange()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
				return
			case "move-card":
				var req struct {
					CardID     string `json:"cardId"`
					FromPageID string `json:"fromPageId"`
					ToPageID   string `json:"toPageId"`
				}
				if err := decodeJSON(r, &req); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				doc, err := s.opts.Board.MoveCardToPage(req.CardID, req.FromPageID, req.ToPageID)
				if err != nil {
					writeBoardErr(w, err)
					return
				}
				s.NotifyBoardChange()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
				return
			case "create-with-card":
				var req struct {
					CardID     string `json:"cardId"`
					FromPageID string `json:"fromPageId"`
					Name       string `json:"name"`
				}
				if err := decodeJSON(r, &req); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				p, doc, err := s.opts.Board.CreatePageWithCard(req.CardID, req.FromPageID, req.Name)
				if err != nil {
					writeBoardErr(w, err)
					return
				}
				s.NotifyBoardChange()
				writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "page": p, "board": doc})
				return
			}
		}
		if len(parts) == 2 {
			switch r.Method {
			case http.MethodPatch:
				var req struct {
					Name   *string `json:"name"`
					Active *bool   `json:"active"`
				}
				if err := decodeJSON(r, &req); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				var (
					doc board.Document
					err error
				)
				if req.Name != nil {
					doc, err = s.opts.Board.RenamePage(pageID, *req.Name)
					if err != nil {
						writeBoardErr(w, err)
						return
					}
				}
				if req.Active != nil && *req.Active {
					doc, err = s.opts.Board.SetActivePage(pageID)
					if err != nil {
						writeBoardErr(w, err)
						return
					}
				}
				if req.Name == nil && (req.Active == nil || !*req.Active) {
					doc = s.opts.Board.Get()
				}
				s.NotifyBoardChange()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
			case http.MethodDelete:
				doc, err := s.opts.Board.DeletePage(pageID)
				if err != nil {
					writeBoardErr(w, err)
					return
				}
				s.NotifyBoardChange()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
			default:
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			}
			return
		}
		switch parts[2] {
		case "layout":
			if r.Method != http.MethodPut && r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
				return
			}
			var req struct {
				Root *board.LayoutNode `json:"root"`
			}
			if err := decodeJSON(r, &req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			doc, err := s.opts.Board.SetPageLayout(pageID, req.Root)
			if err != nil {
				writeBoardErr(w, err)
				return
			}
			s.NotifyBoardChange()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
		case "cards":
			if len(parts) == 3 {
				if r.Method != http.MethodPost {
					writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
					return
				}
				var req struct {
					CardID string `json:"cardId"`
				}
				if err := decodeJSON(r, &req); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				doc, err := s.opts.Board.AddCardToPage(pageID, req.CardID)
				if err != nil {
					writeBoardErr(w, err)
					return
				}
				s.NotifyBoardChange()
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
				return
			}
			if r.Method != http.MethodDelete {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
				return
			}
			doc, err := s.opts.Board.RemoveCardFromPage(pageID, parts[3])
			if err != nil {
				writeBoardErr(w, err)
				return
			}
			s.NotifyBoardChange()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown page action"})
		}

	case "events":
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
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
		_, _ = fmt.Fprint(w, "event: ready\ndata: {\"ok\":true}\n\n")
		flusher.Flush()

		ch, cancel := s.subscribeBoard()
		defer cancel()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ch:
				_, _ = fmt.Fprint(w, "event: refresh\ndata: {\"ok\":true}\n\n")
				flusher.Flush()
			}
		}

	case "folders":
		if len(parts) == 1 {
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
				return
			}
			var req struct {
				Name    string   `json:"name"`
				CardIDs []string `json:"cardIds"`
			}
			if err := decodeJSON(r, &req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			f, doc, err := s.opts.Board.CreateFolder(req.Name, req.CardIDs)
			if err != nil {
				writeBoardErr(w, err)
				return
			}
			s.NotifyBoardChange()
			writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "folder": f, "board": doc})
			return
		}
		folderID := parts[1]
		switch r.Method {
		case http.MethodPatch:
			var req struct {
				Name      *string `json:"name"`
				Collapsed *bool   `json:"collapsed"`
			}
			if err := decodeJSON(r, &req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			var (
				doc board.Document
				err error
			)
			if req.Name != nil {
				doc, err = s.opts.Board.RenameFolder(folderID, *req.Name)
				if err != nil {
					writeBoardErr(w, err)
					return
				}
			}
			if req.Collapsed != nil {
				doc, err = s.opts.Board.SetFolderCollapsed(folderID, *req.Collapsed)
				if err != nil {
					writeBoardErr(w, err)
					return
				}
			}
			if req.Name == nil && req.Collapsed == nil {
				doc = s.opts.Board.Get()
			}
			s.NotifyBoardChange()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
		case http.MethodDelete:
			doc, err := s.opts.Board.DeleteFolder(folderID)
			if err != nil {
				writeBoardErr(w, err)
				return
			}
			s.NotifyBoardChange()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		}

	case "move":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		var req struct {
			CardID   string `json:"cardId"`
			FolderID string `json:"folderId"`
			Index    int    `json:"index"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		doc, err := s.opts.Board.MoveCard(req.CardID, req.FolderID, req.Index)
		if err != nil {
			writeBoardErr(w, err)
			return
		}
		s.NotifyBoardChange()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "board": doc})

	case "group":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
			return
		}
		var req struct {
			SourceCardID string `json:"sourceCardId"`
			TargetCardID string `json:"targetCardId"`
			Name         string `json:"name"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		f, doc, err := s.opts.Board.GroupCards(req.SourceCardID, req.TargetCardID, req.Name)
		if err != nil {
			writeBoardErr(w, err)
			return
		}
		s.NotifyBoardChange()
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "folder": f, "board": doc})

	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown board action"})
	}
}

func (s *Server) handleHostByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !s.requireUIToken(w, r) {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/hosts/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		return
	}
	hostID, action := parts[0], parts[1]
	switch action {
	case "install":
		msg, err := hosts.Install(s.opts.HostsEnv, hostID)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg, "hosts": hosts.DetectAll(s.opts.HostsEnv)})
	case "uninstall":
		if err := hosts.Uninstall(s.opts.HostsEnv, hostID); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "hosts": hosts.DetectAll(s.opts.HostsEnv)})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown host action"})
	}
}

func (s *Server) handleUIAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !s.requireUIToken(w, r) {
		return
	}
	action := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/ui/"), "/")
	switch action {
	case "open-store":
		var req struct {
			Tab string `json:"tab"`
		}
		_ = decodeJSON(r, &req)
		if s.opts.OnOpenStore != nil {
			s.opts.OnOpenStore(req.Tab)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case "focus-board":
		if s.opts.OnFocusBoard != nil {
			s.opts.OnFocusBoard()
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case "copy":
		var req struct {
			Text string `json:"text"`
		}
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if s.opts.OnCopyText != nil {
			if err := s.opts.OnCopyText(req.Text); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	case "sample-card":
		var req struct {
			PageID string `json:"pageId"`
		}
		_ = decodeJSON(r, &req)
		htmlContent := `<div class="sc-doc"><h1>每加一个零，瓶颈就换一个地方</h1></div>`
		sampleState := map[string]any{
			"uiLanguage": "zh",
			"eyebrow":    "Addy Osmani · Your Ambition is your Agent's Bottleneck",
			"title":      "每加一个零，瓶颈就换一个地方",
			"subtitle":   "合并自原文两张表：倍数阶梯，以及升到每一级的前提。",
			"columns":    []string{"2x", "5x", "10x", "100x"},
			"rows": []map[string]any{
				{"dimension": "你在做什么", "values": []string{"同样的事，更快", "换做法，多线并行", "做不同的事", "问不同的问题"}},
				{"dimension": "要改变的", "values": []string{"工具", "流程", "验证", "决策"}},
				{"dimension": "核心杠杆", "values": []string{"单步提速", "并行编排", "自动验收", "重新定义目标"}},
			},
			"verdictTitle": "关键洞察",
			"verdict":      "每一级跃迁都不是把上一级做得更快，而是把上一级的人工瓶颈换成新的系统前提。",
		}
		if s.opts.Recipes != nil {
			if rec, ok := s.opts.Recipes.Get("hana-folio-comparison"); ok && rec.TemplateHTML != "" {
				htmlContent = rec.TemplateHTML
			}
		}
		c, err := s.opts.Cards.Mint(card.MintInput{
			Title:        "每加一个零，瓶颈就换一个地方",
			HTML:         htmlContent,
			State:        sampleState,
			SourceClient: "showcard",
			RecipeID:     "hana-folio-comparison",
		})
		if err != nil {
			writeCardErr(w, err)
			return
		}
		_, _ = s.opts.Board.AddCardToPage(req.PageID, c.ID)
		vizPath := s.writeVisualizePreview(c)
		s.NotifyBoardChange()
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "card": c, "viewUrl": s.ViewURL(c), "visualizePath": vizPath})

	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "unknown ui action"})
	}
}

func (s *Server) handleWindowAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !s.requireUIToken(w, r) {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/api/windows/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "invalid window action path"})
		return
	}
	var payload map[string]any
	_ = decodeJSON(r, &payload)
	if s.opts.OnWindowAction == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	res, err := s.opts.OnWindowAction(parts[0], parts[1], payload)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if res == nil {
		res = map[string]any{"ok": true}
	}
	if _, has := res["ok"]; !has {
		res["ok"] = true
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUIAssets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.opts.UIFS == nil {
		http.NotFound(w, r)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/ui/")
	if rel == "" || rel == "/" {
		rel = "board.html"
	}
	if strings.Contains(rel, "..") {
		http.NotFound(w, r)
		return
	}

	var fsPath string
	if strings.HasPrefix(rel, "assets/") {
		fsPath = rel
	} else {
		fsPath = "dist/" + rel
	}

	data, err := fs.ReadFile(s.opts.UIFS, fsPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if strings.HasSuffix(rel, ".html") {
		metaTag := fmt.Sprintf(`<meta name="showcard-token" content="%s" />`, s.token)
		doc := string(data)
		if idx := strings.Index(strings.ToLower(doc), "<head>"); idx >= 0 {
			doc = doc[:idx+6] + "\n  " + metaTag + doc[idx+6:]
		} else {
			doc = metaTag + "\n" + doc
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-src 'self'; connect-src 'self'")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(doc))
		return
	}

	if ct := mime.TypeByExtension(filepath.Ext(rel)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func writeBoardErr(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, board.ErrFolderNotFound) || errors.Is(err, board.ErrPageNotFound) {
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]any{"ok": false, "code": err.Error(), "error": err.Error()})
}
