package app

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
)

type detachedEntry struct {
	win         *mygo.Window
	alwaysOnTop bool
	fullScreen  bool
}

type hiddenAudioEntry struct {
	win   *mygo.Window
	timer *time.Timer
}

// cardWindowManager owns frameless WebView detached Showcard windows (zero traffic lights, custom frameless card chrome).
type cardWindowManager struct {
	mu          sync.Mutex
	open        map[string]*detachedEntry
	hiddenAudio map[string]*hiddenAudioEntry
	app         *App
	cards       *card.Store
	settings    *settings.Store
	srv         *server.Server
}

func newCardWindowManager(a *App, cards *card.Store, sets *settings.Store, srv *server.Server) *cardWindowManager {
	return &cardWindowManager{
		open:        map[string]*detachedEntry{},
		hiddenAudio: map[string]*hiddenAudioEntry{},
		app:         a,
		cards:       cards,
		settings:    sets,
		srv:         srv,
	}
}

// EnsureHiddenAudio opens an invisible WKWebView (AutoplayAllow) for cardID so inline Electron iframes
// whose AudioContext is locked by Chromium autoplay policy still play audible sound via CoreAudio.
func (m *cardWindowManager) EnsureHiddenAudio(cardID string) {
	c, ok := m.cards.Get(cardID)
	if !ok {
		return
	}
	m.mu.Lock()
	if m.open[cardID] != nil {
		m.mu.Unlock()
		return
	}
	if ent := m.hiddenAudio[cardID]; ent != nil && ent.win != nil {
		if ent.timer != nil {
			ent.timer.Reset(45 * time.Second)
		}
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:  "Showcard Audio",
		URL:    m.srv.ViewURL(c),
		Width:  520,
		Height: 300,
		Hidden: true,
		Page:   defaultPageOptions(),
	})

	ent := &hiddenAudioEntry{win: win}
	ent.timer = time.AfterFunc(45*time.Second, func() {
		mygo.RunOnMain(func() {
			m.mu.Lock()
			cur := m.hiddenAudio[cardID]
			if cur == ent {
				delete(m.hiddenAudio, cardID)
			}
			m.mu.Unlock()
			if cur == ent && ent.win != nil {
				ent.win.Destroy()
			}
		})
	})

	m.mu.Lock()
	m.hiddenAudio[cardID] = ent
	m.mu.Unlock()
}

// Open creates or focuses the frameless detached WebView window for cardID (must be called on the main thread).
func (m *cardWindowManager) Open(cardID string) {
	m.openCard(cardID, false)
}

// OpenInactive opens the frameless detached WebView window without stealing foreground focus (used as
// an automatic live surface when an external CLI or static visualize host calls card_action).
func (m *cardWindowManager) OpenInactive(cardID string) {
	m.openCard(cardID, true)
}

func (m *cardWindowManager) openCard(cardID string, inactive bool) {
	c, ok := m.cards.Get(cardID)
	if !ok {
		return
	}
	m.mu.Lock()
	if ha := m.hiddenAudio[cardID]; ha != nil {
		if ha.timer != nil {
			ha.timer.Stop()
		}
		delete(m.hiddenAudio, cardID)
		if ha.win != nil {
			ha.win.Destroy()
		}
	}
	if existing := m.open[cardID]; existing != nil && existing.win != nil {
		win := existing.win
		m.mu.Unlock()
		if !inactive {
			win.Restore()
			win.Show()
			win.Focus()
		}
		return
	}
	m.mu.Unlock()

	st := m.settings.Get()
	bgHex := detachedShellBackgroundHex(st.Theme, mygo.Theme.IsDark())

	width := c.PreferredWidthPx + 24
	if width < 420 {
		width = 420
	}
	if width > 960 {
		width = 960
	}

	q := url.Values{}
	q.Set("cardId", c.ID)

	noFocus := os.Getenv("SHOWCARD_NO_FOCUS") == "1"
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:             c.Title,
		URL:               m.app.uiPageURL("/ui/detached.html", q),
		Width:             width,
		Height:            580,
		MinWidth:          320,
		MinHeight:         260,
		BackgroundColor:   bgHex,
		AlwaysOnTop:       st.AlwaysOnTop,
		TitleBarStyle:     mygo.TitleBarHidden,
		HideWindowButtons: true, // Zero macOS traffic lights — custom-drawn frameless chrome only.
		Hidden:            noFocus || inactive,
		StateKey:          "card-" + c.ID,
		Page:              defaultPageOptions(),
	})
	installNativeContextMenuGuard(win)
	if inactive && !noFocus {
		win.ShowInactive()
	}
	_ = m.cards.SetDetached(cardID, true)

	ent := &detachedEntry{
		win:         win,
		alwaysOnTop: st.AlwaysOnTop,
		fullScreen:  false,
	}

	m.mu.Lock()
	m.open[cardID] = ent
	m.mu.Unlock()

	win.OnEnterFullScreen(func() {
		m.mu.Lock()
		ent.fullScreen = true
		m.mu.Unlock()
		go func() { _, _ = win.Page().Eval("window.__showcardSetFullScreen && window.__showcardSetFullScreen(true)") }()
	})
	win.OnLeaveFullScreen(func() {
		m.mu.Lock()
		ent.fullScreen = false
		m.mu.Unlock()
		go func() { _, _ = win.Page().Eval("window.__showcardSetFullScreen && window.__showcardSetFullScreen(false)") }()
	})
	win.OnClosed(func() {
		m.mu.Lock()
		delete(m.open, cardID)
		m.mu.Unlock()
		_ = m.cards.SetDetached(cardID, false)
	})
}

// HandleAction executes a privileged window-chrome command from detached.html.
func (m *cardWindowManager) HandleAction(cardID, action string, _ map[string]any) (map[string]any, error) {
	m.mu.Lock()
	ent := m.open[cardID]
	m.mu.Unlock()
	if ent == nil || ent.win == nil {
		return nil, fmt.Errorf("window not open for %s", cardID)
	}
	win := ent.win

	switch action {
	case "state":
		c, _ := m.cards.Get(cardID)
		m.mu.Lock()
		res := map[string]any{
			"alwaysOnTop": ent.alwaysOnTop,
			"fullScreen":  ent.fullScreen,
			"pinned":      c.Pinned,
		}
		m.mu.Unlock()
		return res, nil

	case "close":
		mygo.RunOnMain(func() { win.Close() })
		return map[string]any{"closed": true}, nil

	case "minimize":
		mygo.RunOnMain(func() { win.Minimize() })
		return map[string]any{"minimized": true}, nil

	case "fullscreen":
		mygo.RunOnMain(func() { win.ToggleFullScreen() })
		return map[string]any{"toggled": true}, nil

	case "pin-top":
		m.mu.Lock()
		next := !ent.alwaysOnTop
		ent.alwaysOnTop = next
		m.mu.Unlock()
		mygo.RunOnMain(func() { win.SetAlwaysOnTop(next) })
		return map[string]any{"alwaysOnTop": next}, nil

	case "dock-back":
		if m.app != nil && m.app.board != nil {
			_, _ = m.app.board.AddCardToPage("", cardID)
			if m.app.srv != nil {
				m.app.srv.NotifyBoardChange()
			}
		}
		mygo.RunOnMain(func() {
			m.app.OpenBoard()
			win.Close()
		})
		return map[string]any{"dockedBack": true}, nil

	case "screenshot":
		pngBytes, err := win.CapturePage()
		if err != nil {
			return nil, fmt.Errorf("capture page: %w", err)
		}
		defaultName := "showcard.png"
		if c, ok := m.cards.Get(cardID); ok && strings.TrimSpace(c.Title) != "" {
			defaultName = strings.ReplaceAll(strings.TrimSpace(c.Title), "/", "-") + ".png"
		}
		savePath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "保存卡片截图 (.png)",
			DefaultPath: defaultName,
			Filters:     []mygo.FileFilter{{Name: "PNG Image", Extensions: []string{"png"}}},
		})
		if err != nil || savePath == "" {
			return map[string]any{"savedPath": ""}, err
		}
		if err := os.WriteFile(savePath, pngBytes, 0o644); err != nil {
			return nil, err
		}
		return map[string]any{"savedPath": savePath}, nil

	case "export":
		savedPath, err := m.app.exportCardWithDialog(cardID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"savedPath": savedPath}, nil

	default:
		return nil, fmt.Errorf("unknown window action: %s", action)
	}
}

// CloseAll destroys all detached and hidden audio card windows cleanly during app quit.
func (m *cardWindowManager) CloseAll() {
	m.mu.Lock()
	all := make([]*detachedEntry, 0, len(m.open))
	for _, ent := range m.open {
		all = append(all, ent)
	}
	m.open = map[string]*detachedEntry{}
	hidden := make([]*hiddenAudioEntry, 0, len(m.hiddenAudio))
	for _, ha := range m.hiddenAudio {
		if ha.timer != nil {
			ha.timer.Stop()
		}
		hidden = append(hidden, ha)
	}
	m.hiddenAudio = map[string]*hiddenAudioEntry{}
	m.mu.Unlock()
	for _, ent := range all {
		if ent.win != nil {
			ent.win.Destroy()
		}
	}
	for _, ha := range hidden {
		if ha.win != nil {
			ha.win.Destroy()
		}
	}
}
