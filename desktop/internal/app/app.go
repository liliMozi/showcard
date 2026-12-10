package app

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"showcard-desktop/internal/control/client"
	"showcard-desktop/internal/core/board"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
	"showcard-desktop/internal/webui"
)

// App wires the pure-Go core stores, local HTTP daemon, tray, main WebView Chalkboard,
// independent Store window, and frameless detached card windows.
type App struct {
	dataDir  string
	exePath  string
	cards    *card.Store
	board    *board.Store
	recipes  *recipe.Store
	settings *settings.Store
	srv        *server.Server
	cardWins   *cardWindowManager
	tray       *mygo.Tray
	nativeTray *nativeTrayModel
	flyout     *trayFlyout

	mu       sync.Mutex
	boardWin *mygo.Window
	storeWin *mygo.Window
	quitting bool
}

// reconcileExistingDaemon prevents headless ctl serve vs GUI split-brain before opening JSON stores.
func reconcileExistingDaemon(dataDir, exePath string, background bool) bool {
	cli := client.New(dataDir, exePath)
	base, info, ok := cli.CheckAlive()
	if !ok || info.PID == os.Getpid() {
		return false
	}
	httpCli := &http.Client{Timeout: 800 * time.Millisecond}
	if info.Mode == "gui" {
		if !background {
			req, err := http.NewRequest(http.MethodPost, base+"/api/ui/focus-board", nil)
			if err == nil {
				req.Header.Set("X-Showcard-Token", info.Token)
				if resp, err := httpCli.Do(req); err == nil {
					_ = resp.Body.Close()
				}
			}
		}
		return true
	}
	// Existing headless daemon (ctl serve): shut it down cleanly so its flushed disk state
	// is loaded by this GUI instance with a single authoritative daemon.
	req, err := http.NewRequest(http.MethodPost, base+"/api/shutdown", nil)
	if err == nil {
		if resp, err := httpCli.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if _, _, alive := cli.CheckAlive(); !alive {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	return false
}

// Start initializes core stores, local HTTP server, tray, and Evergarden-style window lifecycle.
func Start(dataDir, exePath string) (*App, error) {
	background := os.Getenv("SHOWCARD_BACKGROUND") == "1"
	if reconcileExistingDaemon(dataDir, exePath, background) {
		mygo.App.Quit()
		return nil, nil
	}

	cards, err := card.Open(filepath.Join(dataDir, "cards.json"))
	if err != nil {
		return nil, err
	}
	brd, err := board.Open(filepath.Join(dataDir, "board.json"))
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
		board:    brd,
		recipes:  recipes,
		settings: sets,
	}

	srv, err := server.Start(server.Options{
		DataDir:       dataDir,
		PreferredPort: server.DefaultLoopbackPort,
		Mode:          "gui",
		Cards:        cards,
		Board:        brd,
		Recipes:      recipes,
		Settings:     sets,
		HostsEnv:     hostsEnv,
		UIFS:         webui.FS,
		OnShutdown:   func() { mygo.RunOnMain(func() { mygo.App.Quit() }) },
		OnOpenStore:  func(tab string) { mygo.RunOnMain(func() { a.OpenStore(tab) }) },
		OnFocusBoard: func() { mygo.RunOnMain(func() { a.OpenBoard() }) },
		OnWindowAction: func(cardID, action string, payload map[string]any) (map[string]any, error) {
			return a.cardWins.HandleAction(cardID, action, payload)
		},
		OnEnsureCardSurface: func(cardID string) {
			mygo.RunOnMain(func() { a.cardWins.OpenInactive(cardID) })
		},
		OnEnsureAudioSurface: func(cardID string) {
			mygo.RunOnMain(func() { a.cardWins.EnsureHiddenAudio(cardID) })
		},
		OnCopyText: func(text string) error {
			mygo.RunOnMain(func() { mygo.Clipboard.WriteText(text) })
			return nil
		},
		SystemDark: func() bool { return mygo.Theme.IsDark() },
	})
	if err != nil {
		return nil, err
	}
	a.srv = srv
	a.cardWins = newCardWindowManager(a, cards, sets, srv)

	// Push live SSE refreshes to all open WebView windows whenever state changes.
	cards.OnChange(func() { srv.NotifyBoardChange() })
	brd.OnChange(func() { srv.NotifyBoardChange() })
	recipes.OnChange(func() { srv.NotifyBoardChange() })
	sets.OnChange(func(updated settings.Settings) {
		srv.NotifyBoardChange()
		bgHex := shellBackgroundHex(updated.Theme, mygo.Theme.IsDark())
		mygo.RunOnMain(func() {
			if a.nativeTray != nil {
				a.nativeTray.syncFromApp(a)
			}
			a.mu.Lock()
			bw := a.boardWin
			sw := a.storeWin
			a.mu.Unlock()
			if bw != nil {
				_ = bw.SetBackgroundColor(bgHex)
			}
			if sw != nil {
				_ = sw.SetBackgroundColor(bgHex)
			}
		})
	})

	cards.OnDetachRequested(func(cardID string) {
		if a.settings.Get().AutoOpenOnDetach {
			mygo.RunOnMain(func() { a.cardWins.Open(cardID) })
		}
	})

	// Evergarden tray-resident lifecycle: keep running quietly when all windows close.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(_ bool) { a.OpenBoard() })
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		if a.flyout != nil {
			a.flyout.Quitting(true)
		}
		a.mu.Lock()
		a.quitting = true
		sw := a.storeWin
		a.storeWin = nil
		a.mu.Unlock()
		if sw != nil {
			sw.Destroy()
		}
		a.cardWins.CloseAll()
		_ = a.srv.Close()
	})

	// Evergarden-style native GPU-drawn mygo/ui tray flyout (zero NSMenu, zero WebView cold start).
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "showcard-main",
		Icon:           buildTrayIconPNG(),
		IconIsTemplate: true,
		ToolTip:        "Showcard",
	})
	if err != nil {
		_ = srv.Close()
		return nil, fmt.Errorf("create tray: %w", err)
	}
	a.tray = tray

	m := newNativeTrayModel()
	closeAsync := func() {
		time.AfterFunc(0, func() {
			mygo.RunOnMain(func() {
				if a.flyout != nil && a.flyout.Shown() {
					a.flyout.Toggle()
				}
			})
		})
	}
	m.onOpenBoard = func() {
		time.AfterFunc(0, func() { mygo.RunOnMain(func() { a.OpenBoardView("chalkboard") }) })
	}
	m.onOpenCollection = func() {
		time.AfterFunc(0, func() { mygo.RunOnMain(func() { a.OpenBoardView("collection") }) })
	}
	m.onOpenRecipes = func() {
		time.AfterFunc(0, func() { mygo.RunOnMain(func() { a.OpenStore("recipes") }) })
	}
	m.onOpenConnect = func() {
		time.AfterFunc(0, func() { mygo.RunOnMain(func() { a.OpenStore("connect") }) })
	}
	m.onQuit = func() {
		time.AfterFunc(0, func() { mygo.RunOnMain(func() { mygo.App.Quit() }) })
	}
	m.onClose = closeAsync
	m.syncFromApp(a)
	a.nativeTray = m
	a.flyout = &trayFlyout{
		hooks: trayFlyoutHooks{
			create: func() trayFlyoutWindow {
				m.syncFromApp(a)
				return newNativeTrayFlyoutWindow(tray, m)
			},
			opening: func() {
				m.syncFromApp(a)
			},
			after: func(_ time.Duration, fn func()) {
				time.AfterFunc(0, func() { mygo.RunOnMain(fn) })
			},
		},
	}
	tray.OnClick(func() { a.flyout.Toggle() })
	tray.OnRightClick(func() { a.flyout.Toggle() })

	// Restore kept/pinned cards if enabled, then open main Chalkboard window unless launched in --background.
	if background {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	} else {
		if sets.Get().RestorePinnedOnLaunch {
			for _, c := range cards.List() {
				if c.Pinned {
					a.cardWins.Open(c.ID)
				}
			}
		}
		a.OpenBoard()
	}
	return a, nil
}

// OpenBoard opens or focuses the pure-WebView Chalkboard main window.
func (a *App) OpenBoard() {
	a.OpenBoardView("chalkboard")
}

// OpenBoardView opens or focuses the main window on either "chalkboard" or "collection".
func (a *App) OpenBoardView(view string) {
	if view != "collection" {
		view = "chalkboard"
	}

	a.mu.Lock()
	win := a.boardWin
	a.mu.Unlock()

	if win != nil {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
		win.Restore()
		win.Show()
		win.Focus()
		go func() {
			_, _ = win.Page().Eval(fmt.Sprintf("window.__showcardSetView && window.__showcardSetView(%q)", view))
		}()
		return
	}

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	st := a.settings.Get()
	bgHex := shellBackgroundHex(st.Theme, mygo.Theme.IsDark())

	var extra url.Values
	if view == "collection" {
		extra = url.Values{"view": {"collection"}}
	}

	createdWin := mygo.NewWindow(mygo.WindowOptions{
		Title:                "Showcard",
		URL:                  a.uiPageURL("/ui/board.html", extra),
		Width:                1000,
		Height:               680,
		MinWidth:             680,
		MinHeight:            460,
		BackgroundColor:      bgHex,
		StateKey:             "main-chalkboard",
		TitleBarStyle:        mygo.TitleBarHidden,
		HideWindowButtons:    runtime.GOOS == "windows",
		TrafficLightPosition: &mygo.Point{X: 16, Y: 14},
		Page:                 defaultPageOptions(),
	})
	installNativeContextMenuGuard(createdWin)

	a.mu.Lock()
	a.boardWin = createdWin
	a.mu.Unlock()

	createdWin.OnClosed(func() {
		a.mu.Lock()
		if a.boardWin == createdWin {
			a.boardWin = nil
		}
		quitting := a.quitting
		hasStore := a.storeWin != nil
		a.mu.Unlock()
		if !quitting && !hasStore {
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		}
	})
}

func (a *App) uiPageURL(path string, extra url.Values) string {
	q := url.Values{}
	q.Set("theme", a.settings.Get().Theme)
	for k, vals := range extra {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	return a.srv.UIURL(path) + "?" + q.Encode()
}

func shellBackgroundHex(themeChoice string, systemDark bool) string {
	switch themeChoice {
	case settings.ThemeMidnight:
		return "#383E43"
	case settings.ThemeWarmPaper:
		return "#F8F4ED"
	default:
		if systemDark {
			return "#383E43"
		}
		return "#F8F4ED"
	}
}

func detachedShellBackgroundHex(themeChoice string, systemDark bool) string {
	switch themeChoice {
	case settings.ThemeMidnight:
		return "#33383C"
	case settings.ThemeWarmPaper:
		return "#F4F0EA"
	default:
		if systemDark {
			return "#33383C"
		}
		return "#F4F0EA"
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
