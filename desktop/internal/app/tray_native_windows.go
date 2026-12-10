//go:build windows

package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func newNativeTrayFlyoutWindow(tray *mygo.Tray, m *nativeTrayModel) trayFlyoutWindow {
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:       tray,
		Placement:  mygo.PlacementTopStart,
		Gap:        0,
		Focusable:  true,
		FitContent: true,
		Width:      nativeTrayWinWidth,
		Height:     nativeTrayWinInitH,
		MinWidth:   nativeTrayWinWidth,
		MaxWidth:   nativeTrayWinMaxW,
		MinHeight:  140,
		Content:    ui.View(m.view(nativeTrayViewOpts{previewHoverIndex: -1})),
	})
	return trayWindow{w}
}
