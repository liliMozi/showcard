package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
	"showcard-desktop/internal/panel"
)

// App wires the pure-Go core stores, local HTTP daemon, tray, main native panel, and detached card windows.
type App struct {
	dataDir  string
	exePath  string
	cards    *card.Store
	recipes  *recipe.Store
	settings *settings.Store
	srv      *server.Server
	cardWins *cardWindowManager
	tray     *mygo.Tray

	mu       sync.Mutex
	mainWin  *mygo.Window
	mainPane *panel.Panel
	quitting bool
}

// Start initializes core stores, local HTTP server, tray, and Evergarden-style window lifecycle.
func Start(dataDir, exePath string) (*App, error) {
	cards, err := card.Open(filepath.Join(dataDir, "cards.json"))
	if err != nil {
		return nil, err
	}
	recipes, err := recipe.Open(filepath.Join(dataDir, "recipes.json"))
	if err != nil {
		return nil, err
	}
	sets, err := settings.Open(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	hostsEnv := hosts.Env{HomeDir: home, DataDir: dataDir, ExePath: exePath}

	a := &App{
		dataDir:  dataDir,
		exePath:  exePath,
		cards:    cards,
		recipes:  recipes,
		settings: sets,
	}

	srv, err := server.Start(server.Options{
		DataDir:    dataDir,
		Mode:       "gui",
		Cards:      cards,
		Recipes:    recipes,
		Settings:   sets,
		HostsEnv:   hostsEnv,
		OnShutdown: func() { mygo.RunOnMain(func() { mygo.App.Quit() }) },
	})
	if err != nil {
		return nil, err
	}
	a.srv = srv
	a.cardWins = newCardWindowManager(cards, sets, srv, a.exportCardWithDialog)

	// Wire core store events back to main panel & detached window manager.
	cards.OnChange(func() {
		a.mu.Lock()
		p := a.mainPane
		a.mu.Unlock()
		if p != nil {
			p.Refresh()
		}
	})
	recipes.OnChange(func() {
		a.mu.Lock()
		p := a.mainPane
		a.mu.Unlock()
		if p != nil {
			p.Refresh()
		}
	})
	cards.OnDetachRequested(func(cardID string) {
		if a.settings.Get().AutoOpenOnDetach {
			mygo.RunOnMain(func() { a.cardWins.Open(cardID) })
		}
	})

	// Evergarden tray-resident lifecycle: keep running when all windows close.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(_ bool) { a.OpenPanel(panel.TabCards) })
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.mu.Lock()
		a.quitting = true
		a.mu.Unlock()
		a.cardWins.CloseAll()
		_ = a.srv.Close()
	})

	// Build native system tray menu.
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "打开卡片台", Click: func(*mygo.MenuItem, *mygo.Window) { a.OpenPanel(panel.TabCards) }},
		{Label: "配方商店", Click: func(*mygo.MenuItem, *mygo.Window) { a.OpenPanel(panel.TabStore) }},
		{Label: "连接 Coding Agent", Click: func(*mygo.MenuItem, *mygo.Window) { a.OpenPanel(panel.TabAgents) }},
		mygo.Separator(),
		{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) { a.OpenSettings() }},
		mygo.Separator(),
		{Label: "退出 Showcard", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "showcard-main",
		Icon:           buildTrayIconPNG(),
		IconIsTemplate: true,
		ToolTip:        "Showcard",
		Menu:           menu,
	})
	if err != nil {
		_ = srv.Close()
		return nil, fmt.Errorf("create tray: %w", err)
	}
	a.tray = tray

	// Restore pinned cards if enabled, then open main panel.
	if sets.Get().RestorePinnedOnLaunch {
		for _, c := range cards.List() {
			if c.Pinned {
				a.cardWins.Open(c.ID)
			}
		}
	}
	a.OpenPanel(panel.TabCards)
	return a, nil
}

// OpenPanel opens or focuses the Evergarden-style native mygo/ui main panel.
func (a *App) OpenPanel(tab string) {
	a.mu.Lock()
	win := a.mainWin
	p := a.mainPane
	a.mu.Unlock()

	if win != nil && p != nil {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
		win.Restore()
		win.Show()
		win.Focus()
		if tab != "" {
			p.OpenTab(tab)
		}
		return
	}

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	home, _ := os.UserHomeDir()
	st := a.settings.Get()
	bgHex := panel.ShellBackgroundHex(st.Theme, mygo.Theme.IsDark())

	var createdWin *mygo.Window
	newPane := panel.New(panel.Backend{
		Cards:      a.cards,
		Recipes:    a.recipes,
		Settings:   a.settings,
		HostsEnv:   hosts.Env{HomeDir: home, DataDir: a.dataDir, ExePath: a.exePath},
		DaemonPort: a.srv.Port,
		ViewURL:    a.srv.ViewURL,
		PreviewURL: a.srv.RecipePreviewURL,
		OpenDetach: func(cardID string) {
			_, _ = a.cards.Detach(cardID)
		},
		ExportCard: a.exportCardWithDialog,
		CopyText: func(text string) error {
			mygo.Clipboard.WriteText(text)
			return nil
		},
		NewWebView: func(targetURL, bg string) (ui.NativeWebView, func(), error) {
			if createdWin == nil {
				return nil, nil, fmt.Errorf("panel window not ready")
			}
			wv, err := createdWin.NewWebView(mygo.WebViewOptions{
				URL:             targetURL,
				BackgroundColor: bg,
			})
			if err != nil {
				return nil, nil, err
			}
			return wv, func() { wv.Destroy() }, nil
		},
		SystemDark: func() bool { return mygo.Theme.IsDark() },
		OnTheme: func(updated settings.Settings) {
			if createdWin != nil {
				_ = createdWin.SetBackgroundColor(panel.ShellBackgroundHex(updated.Theme, mygo.Theme.IsDark()))
			}
		},
	}, tab)

	createdWin = mygo.NewWindow(mygo.WindowOptions{
		Title:                "Showcard",
		Width:                980,
		Height:               660,
		MinWidth:             740,
		MinHeight:            520,
		BackgroundColor:      bgHex,
		StateKey:             "main-panel",
		TitleBarStyle:        mygo.TitleBarHidden,
		HideWindowButtons:    runtime.GOOS == "windows",
		TrafficLightPosition: &mygo.Point{X: 16, Y: 14},
		Content:              ui.View(newPane.View),
	})

	a.mu.Lock()
	a.mainWin = createdWin
	a.mainPane = newPane
	a.mu.Unlock()

	createdWin.OnClosed(func() {
		newPane.ClosePreview()
		a.mu.Lock()
		if a.mainWin == createdWin {
			a.mainWin = nil
			a.mainPane = nil
		}
		quitting := a.quitting
		a.mu.Unlock()
		if !quitting {
			// Evergarden lifecycle: hide Dock icon when main panel closes, stay quiet in menu bar.
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
	})
}

// OpenSettings opens the main panel and shows the settings overlay.
func (a *App) OpenSettings() {
	a.OpenPanel(panel.TabCards)
	a.mu.Lock()
	p := a.mainPane
	a.mu.Unlock()
	if p != nil {
		p.OpenSettings()
	}
}

func (a *App) exportCardWithDialog(cardID string) (string, error) {
	data, defaultName, err := a.cards.ExportZip(cardID)
	if err != nil {
		return "", err
	}
	savePath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Title:       "导出 Showcard (.card.zip)",
		DefaultPath: defaultName,
		Filters:     []mygo.FileFilter{{Name: "Showcard Package", Extensions: []string{"zip"}}},
	})
	if err != nil || savePath == "" {
		return "", err
	}
	if err := os.WriteFile(savePath, data, 0o644); err != nil {
		return "", err
	}
	return savePath, nil
}
