package app

import (
	"fmt"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
	"showcard-desktop/internal/panel"
)

type detachedEntry struct {
	win *mygo.Window
	wv  *mygo.WebView
}

// cardWindowManager owns native detached Showcard windows (native Evergarden titlebar + embedded ui.WebView).
type cardWindowManager struct {
	mu         sync.Mutex
	open       map[string]*detachedEntry
	cards      *card.Store
	settings   *settings.Store
	srv        *server.Server
	exportCard func(cardID string) (string, error)
}

func newCardWindowManager(cards *card.Store, sets *settings.Store, srv *server.Server, exportFn func(string) (string, error)) *cardWindowManager {
	return &cardWindowManager{
		open:       map[string]*detachedEntry{},
		cards:      cards,
		settings:   sets,
		srv:        srv,
		exportCard: exportFn,
	}
}

// Open creates or focuses the detached native window for cardID (must be called on the main thread).
func (m *cardWindowManager) Open(cardID string) {
	c, ok := m.cards.Get(cardID)
	if !ok {
		return
	}
	m.mu.Lock()
	if existing := m.open[cardID]; existing != nil && existing.win != nil {
		win := existing.win
		m.mu.Unlock()
		win.Restore()
		win.Show()
		win.Focus()
		return
	}
	m.mu.Unlock()

	st := m.settings.Get()
	sysDark := mygo.Theme.IsDark()
	bgHex := panel.ShellBackgroundHex(st.Theme, sysDark)
	alwaysOnTop := ui.NewSignal(st.AlwaysOnTop)
	viewURL := m.srv.ViewURL(c)

	width := c.PreferredWidthPx + 32
	if width < 420 {
		width = 420
	}
	if width > 960 {
		width = 960
	}

	var win *mygo.Window
	var wv *mygo.WebView

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:                c.Title,
		Width:                width,
		Height:               560,
		MinWidth:             320,
		MinHeight:            260,
		BackgroundColor:      bgHex,
		AlwaysOnTop:          st.AlwaysOnTop,
		TitleBarStyle:        mygo.TitleBarHidden,
		HideWindowButtons:    runtime.GOOS == "windows",
		TrafficLightPosition: &mygo.Point{X: 14, Y: 12},
		StateKey:             "card-" + c.ID,
		Content: ui.View(func() {
			if wv == nil && win != nil {
				created, err := win.NewWebView(mygo.WebViewOptions{
					URL:             viewURL,
					BackgroundColor: bgHex,
				})
				if err == nil {
					wv = created
					m.mu.Lock()
					if ent := m.open[cardID]; ent != nil {
						ent.wv = wv
					}
					m.mu.Unlock()
				}
			}

			ui.Column().Style(s.Of(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Background(s.Hex(bgHex)),
			)).Children(func() {
				// Native Evergarden-style card window titlebar (physically isolated from untrusted card HTML).
				ui.Row().DragWindow().Style(s.Of(
					s.Width(s.Fill),
					s.Height(36),
					s.Padding(0, 10, 0, 72),
					s.Gap(8),
					s.Align(s.Center),
					s.Shrink(0),
				)).Children(func() {
					ui.Text(c.Title).Style(s.Of(
						s.Grow(1),
						s.FontSize(13),
						s.FontWeight(s.Semibold),
						s.MaxLines(1),
					))
					ui.ButtonBase().Label("置顶").OnClick(func() {
						next := !alwaysOnTop.Peek()
						alwaysOnTop.Set(next)
						if win != nil {
							win.SetAlwaysOnTop(next)
						}
					}).Style(s.Dynamic(func() s.Attr {
						on := alwaysOnTop.Get()
						bg := s.RGBA(0, 0, 0, 0.05)
						if on {
							bg = s.RGBA(83, 125, 150, 0.18)
						}
						return s.Of(s.Height(24), s.Padding(0, 8, 0, 8), s.Radius(6), s.Align(s.Center), s.Background(bg))
					})).Children(func() {
						ui.Text(func() string {
							if alwaysOnTop.Get() {
								return "已置顶"
							}
							return "置顶"
						}).Style(s.Of(s.FontSize(11.5)))
					})
					ui.ButtonBase().Label("钉住").OnClick(func() {
						_, _ = m.cards.PinFork(cardID)
					}).Style(s.Of(
						s.Height(24), s.Padding(0, 8, 0, 8), s.Radius(6),
						s.Align(s.Center), s.Background(s.RGBA(0, 0, 0, 0.05)),
					)).Children(func() {
						ui.Text("钉住").Style(s.Of(s.FontSize(11.5)))
					})
					ui.ButtonBase().Label("导出").OnClick(func() {
						if m.exportCard != nil {
							_, _ = m.exportCard(cardID)
						}
					}).Style(s.Of(
						s.Height(24), s.Padding(0, 8, 0, 8), s.Radius(6),
						s.Align(s.Center), s.Background(s.RGBA(0, 0, 0, 0.05)),
					)).Children(func() {
						ui.Text("导出").Style(s.Of(s.FontSize(11.5)))
					})
				})

				// Embedded sandboxed Showcard WebView body.
				ui.Box().Style(s.Of(
					s.Grow(1),
					s.Width(s.Fill),
					s.Padding(0, 6, 6, 6),
				)).Children(func() {
					if wv != nil {
						ui.WebView(wv).Style(s.Of(
							s.Width(s.Fill),
							s.Height(s.Fill),
							s.Radius(8),
						))
					} else {
						ui.Text(fmt.Sprintf("正在加载 %s…", c.Title)).Style(s.Of(s.Padding(16), s.FontSize(13)))
					}
				})
			})
		}),
	})

	m.mu.Lock()
	m.open[cardID] = &detachedEntry{win: win, wv: wv}
	m.mu.Unlock()

	win.OnClosed(func() {
		m.mu.Lock()
		ent := m.open[cardID]
		delete(m.open, cardID)
		m.mu.Unlock()
		if ent != nil && ent.wv != nil {
			ent.wv.Destroy()
		}
		_ = m.cards.SetDetached(cardID, false)
	})
}

// CloseAll destroys all detached card windows cleanly during app quit.
func (m *cardWindowManager) CloseAll() {
	m.mu.Lock()
	all := make([]*detachedEntry, 0, len(m.open))
	for _, ent := range m.open {
		all = append(all, ent)
	}
	m.open = map[string]*detachedEntry{}
	m.mu.Unlock()
	for _, ent := range all {
		if ent.wv != nil {
			ent.wv.Destroy()
		}
		if ent.win != nil {
			ent.win.Destroy()
		}
	}
}
