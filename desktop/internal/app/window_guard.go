package app

import (
	"os"

	"github.com/egoist/mygo"
)

func defaultPageOptions() mygo.PageOptions {
	devTools := mygo.DevToolsDisabled
	if os.Getenv("SHOWCARD_DEVTOOLS") == "1" {
		devTools = mygo.DevToolsEnabled
	}
	return mygo.PageOptions{
		DevTools: devTools,
		Autoplay: mygo.AutoplayAllow,
	}
}

// installNativeContextMenuGuard suppresses WebKit's native Reload / Inspect Element
// context menu across the main page and all child iframes while preserving text editing
// menus inside inputs and textareas.
func installNativeContextMenuGuard(win *mygo.Window) {
	if win == nil {
		return
	}
	win.Page().OnContextMenu(func(e *mygo.ContextMenuEvent) {
		if !e.Editable {
			e.PreventDefault()
		}
	})
}
