package app

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// trayFlyoutWindow abstracts the native flyout window for testability.
type trayFlyoutWindow interface {
	Close()
	Destroy()
	Hide()
	Show()
	Focus()
	Reposition()
	OnClose(fn func(prevent func())) (off func())
	OnClosed(fn func()) (off func())
}

type trayFlyoutHooks struct {
	create  func() trayFlyoutWindow
	opening func()
	after   func(d time.Duration, fn func())
}

// trayFlyout manages the native tray flyout lifecycle cleanly: clicking the tray icon
// toggles open/close; closing defers off windowShouldClose via after() so mygo never
// re-enters synchronously; Quitting(true) lets App.Quit close without blocking.
type trayFlyout struct {
	hooks trayFlyoutHooks

	mu       sync.Mutex
	win      trayFlyoutWindow
	closing  bool
	folding  bool
	quitting bool
	foldGen  uint64
}

func (f *trayFlyout) Toggle() {
	f.mu.Lock()
	win, closing := f.win, f.closing
	f.mu.Unlock()
	switch {
	case closing:
		// Wait for in-flight close to complete.
	case win != nil:
		f.mu.Lock()
		f.closing = true
		f.mu.Unlock()
		win.Close()
	default:
		f.open()
	}
}

func (f *trayFlyout) open() {
	if f.hooks.opening != nil {
		f.hooks.opening()
	}
	win := f.hooks.create()
	f.mu.Lock()
	f.win = win
	f.closing = false
	f.folding = false
	f.mu.Unlock()
	win.OnClose(func(prevent func()) { f.beforeClose(win, prevent) })
	win.OnClosed(func() { f.closed(win) })
}

func (f *trayFlyout) beforeClose(win trayFlyoutWindow, prevent func()) {
	f.mu.Lock()
	if f.quitting || f.win != win {
		f.mu.Unlock()
		return
	}
	if f.folding {
		f.mu.Unlock()
		return
	}
	f.folding = true
	f.closing = true
	f.foldGen++
	gen := f.foldGen
	f.mu.Unlock()

	prevent()
	if f.hooks.after != nil {
		f.hooks.after(0, func() { f.finishClose(win, gen) })
	} else {
		f.finishClose(win, gen)
	}
}

func (f *trayFlyout) finishClose(win trayFlyoutWindow, gen uint64) {
	f.mu.Lock()
	if f.win != win || !f.folding || f.foldGen != gen {
		f.mu.Unlock()
		return
	}
	f.mu.Unlock()
	win.Close()
}

func (f *trayFlyout) closed(win trayFlyoutWindow) {
	f.mu.Lock()
	if f.win == win {
		f.win = nil
		f.closing = false
		f.folding = false
		f.foldGen++
	}
	f.mu.Unlock()
}

func (f *trayFlyout) Quitting(on bool) {
	f.mu.Lock()
	f.quitting = on
	f.mu.Unlock()
}

func (f *trayFlyout) Shown() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.win != nil
}

type trayWindow struct{ *mygo.Window }

func (w trayWindow) OnClose(fn func(prevent func())) (off func()) {
	return w.Window.OnClose(func(e *mygo.CloseEvent) { fn(e.PreventDefault) })
}

func (w trayWindow) Reposition() {
	w.Window.SetAnchor(mygo.Rectangle{})
}
