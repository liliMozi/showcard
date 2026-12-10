package app

import (
	"fmt"
	"net/url"
	"runtime"

	"github.com/egoist/mygo"
)

// OpenStore opens or focuses the independent Store & Connect window (created on demand, destroyed on close).
func (a *App) OpenStore(tab string) {
	if tab != "connect" {
		tab = "recipes"
	}

	a.mu.Lock()
	existing := a.storeWin
	a.mu.Unlock()

	if existing != nil {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
		existing.Restore()
		existing.Show()
		existing.Focus()
		go func() {
			_, _ = existing.Page().Eval(fmt.Sprintf("window.__showcardSwitchTab && window.__showcardSwitchTab(%q)", tab))
		}()
		return
	}

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	st := a.settings.Get()
	bgHex := shellBackgroundHex(st.Theme, mygo.Theme.IsDark())

	q := url.Values{}
	q.Set("tab", tab)

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:                "Showcard · 商店",
		URL:                  a.uiPageURL("/ui/store.html", q),
		Width:                820,
		Height:               600,
		MinWidth:             640,
		MinHeight:            460,
		BackgroundColor:      bgHex,
		StateKey:             "store-window",
		TitleBarStyle:        mygo.TitleBarHidden,
		HideWindowButtons:    runtime.GOOS == "windows",
		TrafficLightPosition: &mygo.Point{X: 16, Y: 14},
		Page:                 defaultPageOptions(),
	})
	installNativeContextMenuGuard(win)

	a.mu.Lock()
	a.storeWin = win
	a.mu.Unlock()

	win.OnClosed(func() {
		a.mu.Lock()
		if a.storeWin == win {
			a.storeWin = nil
		}
		quitting := a.quitting
		hasBoard := a.boardWin != nil
		a.mu.Unlock()
		if !quitting && !hasBoard {
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
	})
}
