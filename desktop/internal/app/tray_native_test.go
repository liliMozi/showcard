package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNativeTrayPalette(t *testing.T) {
	light := resolveNativeTrayPalette(false)
	dark := resolveNativeTrayPalette(true)
	if light.cardRGB != [3]uint8{0xFC, 0xFA, 0xF5} {
		t.Fatalf("light card RGB = %v", light.cardRGB)
	}
	if dark.cardRGB != [3]uint8{0x41, 0x48, 0x4E} {
		t.Fatalf("dark card RGB = %v", dark.cardRGB)
	}
}

func TestNativeTrayTransparentRoot(t *testing.T) {
	for _, dark := range []bool{false, true} {
		m := newNativeTrayModel()
		m.dark.Set(dark)
		img := ui.Render(m.view(nativeTrayViewOpts{previewHoverIndex: -1}), nativeTrayWinWidth, nativeTrayWinInitH, 2.0)
		b := img.Bounds()
		for _, pt := range [][2]int{{b.Min.X, b.Min.Y}, {b.Max.X - 1, b.Min.Y}} {
			if c := img.RGBAAt(pt[0], pt[1]); c.A != 0 {
				t.Fatalf("dark=%v top corner %v = %+v, want transparent A=0", dark, pt, c)
			}
		}
		for _, pt := range [][2]int{{b.Min.X, b.Max.Y - 1}, {b.Max.X - 1, b.Max.Y - 1}} {
			if c := img.RGBAAt(pt[0], pt[1]); c.A > 8 {
				t.Fatalf("dark=%v bottom corner %v = %+v, want transparent/faint shadow tail A<=8", dark, pt, c)
			}
		}
		mid := img.RGBAAt(b.Dx()/2, b.Dy()/2)
		if mid.A != 255 {
			t.Fatalf("dark=%v center = %+v, want opaque A=255", dark, mid)
		}
	}
}

func TestNativeTrayClicks(t *testing.T) {
	m := newNativeTrayModel()
	var openBoard, openCol, openRecipes, openConnect, quits, closes int
	m.onOpenBoard = func() { openBoard++ }
	m.onOpenCollection = func() { openCol++ }
	m.onOpenRecipes = func() { openRecipes++ }
	m.onOpenConnect = func() { openConnect++ }
	m.onQuit = func() { quits++ }
	m.onClose = func() { closes++ }

	tt := ui.NewTester(m.view(nativeTrayViewOpts{previewHoverIndex: -1}), float32(nativeTrayWinWidth), float32(nativeTrayWinInitH))
	tt.Frame()

	clickAt := func(x, y float32) {
		tt.Press(ui.Point{X: x, Y: y}, 0)
		tt.Release(ui.Point{X: x, Y: y})
		tt.Frame()
	}

	// Row center Y coordinates (topPad + cardPadding(6)):
	// Row 0 (无限黑板): +14
	// Row 1 (收藏陈列): +44 (28 + gap 2 + 14)
	// Sep: +60..+71 (gap 2 + marginY 4 + h 1 + marginY 4 + gap 2 = 13)
	// Row 2 (配方商店): +85
	// Row 3 (接入与外观…): +115
	// Sep: +131..+142
	// Row 4 (退出 Showcard): +156
	top := float32(nativeTrayTopPad() + 6)
	clickAt(100, top+14)
	clickAt(100, top+44)
	clickAt(100, top+85)
	clickAt(100, top+115)
	clickAt(100, top+156)

	if openBoard != 1 {
		t.Fatalf("openBoard = %d, want 1", openBoard)
	}
	if openCol != 1 {
		t.Fatalf("openCollection = %d, want 1", openCol)
	}
	if openRecipes != 1 {
		t.Fatalf("openRecipes = %d, want 1", openRecipes)
	}
	if openConnect != 1 {
		t.Fatalf("openConnect = %d, want 1", openConnect)
	}
	if quits != 1 {
		t.Fatalf("quits = %d, want 1", quits)
	}
	if closes != 4 {
		t.Fatalf("closes = %d, want 4", closes)
	}
}

func TestComputeDarwinTrayFlyoutX(t *testing.T) {
	const (
		winW = nativeTrayWinWidth
		padL = nativeTrayPadLeft
		padR = nativeTrayPadRight
	)

	got := computeDarwinTrayFlyoutX(1000, 28, winW, padL, padR, 0, 1512)
	if got != 1000-padL {
		t.Fatalf("middle bar: got winX=%d, want %d", got, 1000-padL)
	}
	if got2 := computeDarwinTrayFlyoutX(1000, 28, winW, padL, padR, 0, 1512); got2 != got {
		t.Fatalf("not idempotent: %d != %d", got2, got)
	}

	gotFlip := computeDarwinTrayFlyoutX(1420, 28, winW, padL, padR, 0, 1512)
	wantFlipCardX := 1420 + 28 - nativeTrayCardWidth
	if gotFlip != wantFlipCardX-padL {
		t.Fatalf("right flip: got winX=%d, want %d", gotFlip, wantFlipCardX-padL)
	}

	gotClampR := computeDarwinTrayFlyoutX(1500, 28, winW, padL, padR, 0, 1512)
	wantClampRCardX := 1512 - nativeTrayCardWidth
	if gotClampR != wantClampRCardX-padL {
		t.Fatalf("right clamp: got winX=%d, want %d", gotClampR, wantClampRCardX-padL)
	}

	gotClampL := computeDarwinTrayFlyoutX(-10, 28, winW, padL, padR, 0, 1512)
	if gotClampL != 0-padL {
		t.Fatalf("left clamp: got winX=%d, want %d", gotClampL, -padL)
	}

	gotNoWork := computeDarwinTrayFlyoutX(900, 28, winW, padL, padR, 0, 0)
	if gotNoWork != 900-padL {
		t.Fatalf("empty workArea: got winX=%d, want %d", gotNoWork, 900-padL)
	}
}

type fakeTrayWin struct {
	onClose  func(prevent func())
	onClosed func()
	closed   bool
}

func (f *fakeTrayWin) Close() {
	if f.closed {
		return
	}
	prevented := false
	if f.onClose != nil {
		f.onClose(func() { prevented = true })
	}
	if prevented {
		return
	}
	f.closed = true
	if f.onClosed != nil {
		f.onClosed()
	}
}
func (f *fakeTrayWin) Destroy() { f.closed = true }
func (f *fakeTrayWin) Hide()    {}
func (f *fakeTrayWin) Show()    {}
func (f *fakeTrayWin) Focus()   {}
func (f *fakeTrayWin) Reposition() {
}
func (f *fakeTrayWin) OnClose(fn func(prevent func())) func() {
	f.onClose = fn
	return func() { f.onClose = nil }
}
func (f *fakeTrayWin) OnClosed(fn func()) func() {
	f.onClosed = fn
	return func() { f.onClosed = nil }
}

func TestTrayFlyoutLifecycle(t *testing.T) {
	var created int
	var lastWin *fakeTrayWin
	fl := &trayFlyout{
		hooks: trayFlyoutHooks{
			create: func() trayFlyoutWindow {
				created++
				lastWin = &fakeTrayWin{}
				return lastWin
			},
			after: func(_ time.Duration, fn func()) { fn() },
		},
	}

	fl.Toggle()
	if !fl.Shown() || created != 1 {
		t.Fatalf("after open: shown=%v created=%d", fl.Shown(), created)
	}
	fl.Toggle()
	if fl.Shown() || !lastWin.closed {
		t.Fatalf("after close: shown=%v closed=%v", fl.Shown(), lastWin.closed)
	}
	fl.Toggle()
	if !fl.Shown() || created != 2 {
		t.Fatalf("after reopen: shown=%v created=%d", fl.Shown(), created)
	}
	fl.Quitting(true)
	lastWin.Close()
	if fl.Shown() {
		t.Fatalf("expected quitting close to pass straight through")
	}
}

// TestRenderNativeTrayPreview renders @2x light and dark native tray flyout PNGs
// when SHOWCARD_SNAP_NATIVE_TRAY=<dir> is set.
func TestRenderNativeTrayPreview(t *testing.T) {
	outDir := os.Getenv("SHOWCARD_SNAP_NATIVE_TRAY")
	if outDir == "" {
		t.Skip("set SHOWCARD_SNAP_NATIVE_TRAY=<dir> to render native tray previews")
	}

	renderOne := func(name string, dark bool, stageBg s.Color, hoverIdx int) {
		t.Helper()
		m := newNativeTrayModel()
		m.dark.Set(dark)
		img := ui.Render(m.view(nativeTrayViewOpts{
			previewHoverIndex: hoverIdx,
			stageBg:           stageBg,
		}), nativeTrayWinWidth, nativeTrayWinInitH, 2.0)

		dst := filepath.Join(outDir, name)
		f, err := os.Create(dst)
		if err != nil {
			t.Fatalf("create %s: %v", dst, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", dst, err)
		}
		t.Logf("wrote %s (%dx%d)", dst, img.Bounds().Dx(), img.Bounds().Dy())
	}

	renderOne("tray-native-light.png", false, s.RGB(0xEC, 0xE7, 0xDF), 0)
	renderOne("tray-native-dark.png", true, s.RGB(0x28, 0x2D, 0x31), 0)
}
