//go:build !windows

package app

import (
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type darwinTrayWindow struct {
	trayWindow

	tray          *mygo.Tray
	mu            sync.Mutex
	repositioning bool
	closed        bool
}

func newNativeTrayFlyoutWindow(tray *mygo.Tray, m *nativeTrayModel) trayFlyoutWindow {
	w := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:       tray,
		Placement:  mygo.PlacementBottomStart,
		Gap:        0,
		Focusable:  true,
		FitContent: true,
		Hidden:     true,
		Width:      nativeTrayWinWidth,
		Height:     nativeTrayWinInitH,
		MinWidth:   nativeTrayWinWidth,
		MaxWidth:   nativeTrayWinMaxW,
		MinHeight:  140,
		Content:    ui.View(m.view(nativeTrayViewOpts{previewHoverIndex: -1})),
	})

	dw := &darwinTrayWindow{trayWindow: trayWindow{w}, tray: tray}
	w.OnClosed(func() {
		dw.mu.Lock()
		dw.closed = true
		dw.mu.Unlock()
	})
	w.OnResize(func() {
		dw.applyIconAnchor()
	})
	w.OnShow(func() {
		dw.applyIconAnchor()
	})

	dw.applyIconAnchor()
	w.Show()
	dw.applyIconAnchor()
	time.AfterFunc(0, func() {
		mygo.RunOnMain(func() {
			dw.applyIconAnchor()
		})
	})
	return dw
}

func (dw *darwinTrayWindow) Reposition() {
	dw.trayWindow.Reposition()
	dw.applyIconAnchor()
}

func (dw *darwinTrayWindow) applyIconAnchor() {
	if runtime.GOOS != "darwin" || dw.tray == nil {
		return
	}
	dw.mu.Lock()
	if dw.closed || dw.repositioning {
		dw.mu.Unlock()
		return
	}
	dw.repositioning = true
	dw.mu.Unlock()
	defer func() {
		dw.mu.Lock()
		dw.repositioning = false
		dw.mu.Unlock()
	}()

	tb := dw.tray.Bounds()
	wb := dw.Window.Bounds()
	if tb.Width <= 0 || wb.Width <= 0 {
		return
	}

	var workLeft, workRight int
	if disp := mygo.Screen.DisplayNearestPoint(mygo.Point{
		X: tb.X + tb.Width/2,
		Y: tb.Y + tb.Height/2,
	}); disp.WorkArea.Width > 0 {
		workLeft = disp.WorkArea.X
		workRight = disp.WorkArea.X + disp.WorkArea.Width
	}

	targetX := computeDarwinTrayFlyoutX(
		tb.X, tb.Width, wb.Width,
		nativeTrayPadLeft, nativeTrayPadRight,
		workLeft, workRight,
	)
	if targetX != wb.X {
		dw.Window.SetPosition(targetX, wb.Y)
	}
}
