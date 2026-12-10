package app

import (
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/settings"
)

const (
	nativeTrayPadTop       = 12
	nativeTrayPadTopDarwin = 6
	nativeTrayPadRight     = 16
	nativeTrayPadBottom    = 18
	nativeTrayPadLeft      = 16
	nativeTrayCardWidth    = 168
	nativeTrayWinWidth     = nativeTrayCardWidth + nativeTrayPadLeft + nativeTrayPadRight // 200
	nativeTrayWinMaxW      = 240
	nativeTrayWinInitH     = 206
)

func nativeTrayTopPad() int {
	if runtime.GOOS == "darwin" {
		return nativeTrayPadTopDarwin
	}
	return nativeTrayPadTop
}

// computeDarwinTrayFlyoutX returns the flyout window's top-left X (DIPs) so the
// visible card's left edge aligns with the menu-bar icon's left edge (extending
// rightward, matching native macOS NSMenu), compensating for transparent shadow
// padding. Flips to right-aligned against the icon when there is no room on the
// right, then clamps the visible card inside [workLeft, workRight].
func computeDarwinTrayFlyoutX(trayX, trayW, winW, padL, padR, workLeft, workRight int) int {
	cardW := max(winW-padL-padR, 1)
	cardX := trayX
	if workRight > workLeft {
		if cardX+cardW > workRight {
			cardX = trayX + trayW - cardW
		}
		if cardX+cardW > workRight {
			cardX = workRight - cardW
		}
		if cardX < workLeft {
			cardX = workLeft
		}
	}
	return cardX - padL
}

type nativeTrayPalette struct {
	card      s.Color
	text      s.Color
	muted     s.Color
	accent    s.Color
	border    s.Color
	separator s.Color
	hover     s.Color
	shadowA   s.Color
	shadowB   s.Color
	cardRGB   [3]uint8
}

// resolveNativeTrayPalette mirrors Evergarden's exact Warm Paper / Midnight tokens.
func resolveNativeTrayPalette(dark bool) nativeTrayPalette {
	if dark {
		return nativeTrayPalette{
			card:      s.RGB(0x41, 0x48, 0x4E),
			text:      s.RGB(0xEB, 0xEE, 0xF0),
			muted:     s.RGB(0xC5, 0xCA, 0xCE),
			accent:    s.RGB(0x93, 0xBC, 0xD8),
			border:    s.RGBA(0xE1, 0xEA, 0xF0, 0.14),
			separator: s.RGBA(0xE1, 0xEA, 0xF0, 0.12),
			hover:     s.RGBA(0xFF, 0xFF, 0xFF, 0.07),
			shadowA:   s.RGBA(0x00, 0x00, 0x00, 0.36),
			shadowB:   s.RGBA(0x00, 0x00, 0x00, 0.16),
			cardRGB:   [3]uint8{0x41, 0x48, 0x4E},
		}
	}
	return nativeTrayPalette{
		card:      s.RGB(0xFC, 0xFA, 0xF5),
		text:      s.RGB(0x3B, 0x3D, 0x3F),
		muted:     s.RGB(0x6B, 0x6F, 0x73),
		accent:    s.RGB(0x53, 0x7D, 0x96),
		border:    s.RGBA(0x7A, 0x60, 0x58, 0.14),
		separator: s.RGBA(0x7A, 0x60, 0x58, 0.13),
		hover:     s.RGBA(0x00, 0x00, 0x00, 0.04),
		shadowA:   s.RGBA(0x3B, 0x3D, 0x3F, 0.14),
		shadowB:   s.RGBA(0x3B, 0x3D, 0x3F, 0.07),
		cardRGB:   [3]uint8{0xFC, 0xFA, 0xF5},
	}
}

type nativeTrayModel struct {
	dark *ui.Signal[bool]

	onOpenBoard      func()
	onOpenCollection func()
	onOpenRecipes    func()
	onOpenConnect    func()
	onQuit           func()
	onClose          func()
}

func newNativeTrayModel() *nativeTrayModel {
	return &nativeTrayModel{
		dark: ui.NewSignal(false),
	}
}

func resolveDarkAppearance(themeChoice string, systemDark bool) bool {
	switch themeChoice {
	case settings.ThemeMidnight:
		return true
	case settings.ThemeWarmPaper:
		return false
	default:
		return systemDark
	}
}

func (m *nativeTrayModel) syncFromApp(a *App) {
	if a == nil || a.settings == nil {
		return
	}
	st := a.settings.Get()
	m.dark.Set(resolveDarkAppearance(st.Theme, mygo.Theme.IsDark()))
}

type nativeTrayViewOpts struct {
	previewHoverIndex int
	stageBg           s.Color
}

// squirclePath builds an Apple-style continuous-curvature rounded rectangle
// matching Evergarden's native GPU tray card.
func squirclePath(r ui.Rect, radius float32) *ui.Path {
	var p ui.Path
	if r.W <= 0 || r.H <= 0 {
		return &p
	}
	rad := radius
	if maxR := min(r.W, r.H) * 0.5; rad > maxR {
		rad = maxR
	}
	lead := min(rad*1.528665, min(r.W, r.H)*0.5)
	c1 := lead * 0.45
	c2 := rad * 0.16

	x0, y0 := r.X, r.Y
	x1, y1 := r.X+r.W, r.Y+r.H

	p.MoveTo(x0+lead, y0)
	p.LineTo(x1-lead, y0)
	p.CubeTo(x1-c1, y0, x1, y0+c2, x1, y0+lead)
	p.LineTo(x1, y1-lead)
	p.CubeTo(x1, y1-c1, x1-c2, y1, x1-lead, y1)
	p.LineTo(x0+lead, y1)
	p.CubeTo(x0+c1, y1, x0, y1-c2, x0, y1-lead)
	p.LineTo(x0, y0+lead)
	p.CubeTo(x0, y0+c1, x0+c2, y0, x0+lead, y0)
	p.Close()
	return &p
}

func (m *nativeTrayModel) view(opts nativeTrayViewOpts) func() {
	return func() {
		if ctx := ui.Current(); ctx != nil {
			applyTheme := func(dark bool) {
				base := ui.LightTheme()
				if dark {
					base = ui.DarkTheme()
				}
				t := *base
				t.Background = s.Transparent
				ctx.SetTheme(&t)
			}
			applyTheme(m.dark.Peek())
			ui.Effect(func() {
				applyTheme(m.dark.Get())
			})
		}

		pal := func() nativeTrayPalette { return resolveNativeTrayPalette(m.dark.Get()) }

		outerStyle := s.Dynamic(func() s.Attr {
			attrs := []s.Attr{
				s.Padding(nativeTrayTopPad(), nativeTrayPadRight, nativeTrayPadBottom, nativeTrayPadLeft),
			}
			if opts.stageBg.A > 0 {
				attrs = append(attrs, s.Background(opts.stageBg))
			} else {
				attrs = append(attrs, s.Background(s.Transparent))
			}
			return s.Of(attrs...)
		})

		ui.Box().Style(outerStyle).Children(func() {
			cardStyle := s.Dynamic(func() s.Attr {
				p := pal()
				return s.Of(
					s.Width(nativeTrayCardWidth),
					s.Radius(12),
					s.Background(s.Transparent),
					s.Shadow(
						s.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.shadowA},
						s.BoxShadow{X: 0, Y: 1, Blur: 4, Color: p.shadowB},
					),
					s.Padding(6),
					s.Gap(2),
					s.Overflow(s.Clip),
				)
			})

			ui.Column().Style(cardStyle).Draw(func(p *ui.Painter, r ui.Rect) {
				pl := pal()
				sq := squirclePath(r, 12)
				p.FillPath(sq, pl.card)
				inset := ui.Rect{X: r.X + 0.5, Y: r.Y + 0.5, W: r.W - 1, H: r.H - 1}
				p.StrokePath(squirclePath(inset, 11.5), 1, pl.border)
			}).Children(func() {
				sep := func() {
					ui.Box().Style(s.Dynamic(func() s.Attr {
						return s.Of(
							s.Height(1),
							s.MarginX(8),
							s.MarginY(4),
							s.Background(pal().separator),
						)
					}))
				}

				menuRow := func(idx int, label string, onClick func()) {
					ui.ButtonBase().
						Label(label).
						Style(s.Dynamic(func() s.Attr {
							p := pal()
							bg := s.Transparent
							if opts.previewHoverIndex == idx {
								bg = p.hover
							}
							return s.Of(
								s.Width(s.Fill),
								s.Height(28),
								s.Direction(s.Horizontal),
								s.PaddingX(8),
								s.Radius(8),
								s.Align(s.Center),
								s.Justify(s.Start),
								s.Background(bg),
								s.Hover(s.Background(p.hover)),
							)
						})).
						OnClick(func() {
							if onClick != nil {
								onClick()
							}
						}).
						Children(func() {
							ui.Text(label).Style(s.Dynamic(func() s.Attr {
								return s.Of(s.FontSize(13), s.TextColor(pal().text))
							}))
						})
				}

				menuRow(0, "无限黑板", func() {
					if m.onOpenBoard != nil {
						m.onOpenBoard()
					}
					if m.onClose != nil {
						m.onClose()
					}
				})
				menuRow(1, "收藏陈列", func() {
					if m.onOpenCollection != nil {
						m.onOpenCollection()
					}
					if m.onClose != nil {
						m.onClose()
					}
				})
				sep()
				menuRow(2, "配方商店", func() {
					if m.onOpenRecipes != nil {
						m.onOpenRecipes()
					}
					if m.onClose != nil {
						m.onClose()
					}
				})
				menuRow(3, "接入与外观…", func() {
					if m.onOpenConnect != nil {
						m.onOpenConnect()
					}
					if m.onClose != nil {
						m.onClose()
					}
				})
				sep()
				menuRow(4, "退出 Showcard", func() {
					if m.onQuit != nil {
						m.onQuit()
					}
				})
			})
		})
	}
}
