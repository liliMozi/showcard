package panel

import (
	"context"
	"fmt"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/settings"
)

const (
	TabCards  = "cards"
	TabStore  = "store"
	TabAgents = "agents"
)

// Backend wires Panel to the live companion stores, detached window manager, and optional embedded WebView factory.
type Backend struct {
	Cards      *card.Store
	Recipes    *recipe.Store
	Settings   *settings.Store
	HostsEnv   hosts.Env
	DaemonPort func() int
	ViewURL    func(c card.Card) string
	PreviewURL func(recipeID string, dark bool) string
	OpenDetach func(cardID string)
	ExportCard func(cardID string) (string, error)
	CopyText   func(text string) error
	NewWebView func(url string, bgHex string) (ui.NativeWebView, func(), error)
	SystemDark func() bool
	OnTheme    func(st settings.Settings)
}

type toastMsg struct {
	text  string
	isErr bool
}

type previewTarget struct {
	kind     string // "card" | "recipe"
	id       string
	title    string
	subtitle string
	url      string
	wv       ui.NativeWebView
	destroy  func()
}

// Panel is the pure-Go mygo/ui Evergarden-style main companion window.
type Panel struct {
	be Backend

	mu    sync.Mutex
	uiCtx *ui.Context

	sysDark      *ui.Signal[bool]
	settingsSig  *ui.Signal[settings.Settings]
	activeTab    *ui.Signal[string]
	cardFilter   *ui.Signal[string] // "all" | "detached" | "pinned"
	storeCat     *ui.Signal[string] // "all" | "reading" | "dev" | "interactive" | "template" | "installed"
	searchQuery  *ui.Signal[string]
	cardsSig     *ui.Signal[[]card.Card]
	recipesSig   *ui.Signal[[]recipe.Recipe]
	hostsSig     *ui.Signal[[]hosts.HostStatus]
	expandedHost *ui.Signal[string]
	showSettings *ui.Signal[bool]
	registryURL  *ui.Signal[string]
	preview      *ui.Signal[*previewTarget]
	toast        *ui.Signal[*toastMsg]
}

// New creates a Panel wired to Backend.
func New(be Backend, initialTab string) *Panel {
	if initialTab == "" {
		initialTab = TabCards
	}
	sysDark := false
	if be.SystemDark != nil {
		sysDark = be.SystemDark()
	}
	st := settings.Default()
	if be.Settings != nil {
		st = be.Settings.Get()
	}
	p := &Panel{
		be:           be,
		sysDark:      ui.NewSignal(sysDark),
		settingsSig:  ui.NewSignalFunc(st, nil),
		activeTab:    ui.NewSignal(initialTab),
		cardFilter:   ui.NewSignal("all"),
		storeCat:     ui.NewSignal("all"),
		searchQuery:  ui.NewSignal(""),
		cardsSig:     ui.NewSignalFunc(be.Cards.List(), nil),
		recipesSig:   ui.NewSignalFunc(be.Recipes.Catalog(), nil),
		hostsSig:     ui.NewSignalFunc(hosts.DetectAll(be.HostsEnv), nil),
		expandedHost: ui.NewSignal(""),
		showSettings: ui.NewSignal(false),
		registryURL:  ui.NewSignal(st.StoreRegistryURL),
		preview:      ui.NewSignal[*previewTarget](nil),
		toast:        ui.NewSignal[*toastMsg](nil),
	}
	return p
}

// Refresh reloads cards, recipes, hosts, and settings from core stores.
func (p *Panel) Refresh() {
	p.postUI(func() {
		if p.be.Cards != nil {
			p.cardsSig.Set(p.be.Cards.List())
		}
		if p.be.Recipes != nil {
			p.recipesSig.Set(p.be.Recipes.Catalog())
		}
		p.hostsSig.Set(hosts.DetectAll(p.be.HostsEnv))
		if p.be.Settings != nil {
			st := p.be.Settings.Get()
			p.settingsSig.Set(st)
			p.registryURL.Set(st.StoreRegistryURL)
		}
	})
}

// OpenTab switches to a top-level tab and closes settings overlay.
func (p *Panel) OpenTab(tab string) {
	p.postUI(func() {
		p.showSettings.Set(false)
		p.activeTab.Set(tab)
	})
}

// OpenSettings opens the Evergarden-style settings modal overlay.
func (p *Panel) OpenSettings() {
	p.postUI(func() {
		p.closePreview()
		p.showSettings.Set(true)
	})
}

// ClosePreview destroys any active embedded preview WebView cleanly.
func (p *Panel) ClosePreview() {
	p.postUI(func() { p.closePreview() })
}

func (p *Panel) closePreview() {
	if cur := p.preview.Peek(); cur != nil {
		if cur.destroy != nil {
			cur.destroy()
		}
		p.preview.Set(nil)
	}
}

func (p *Panel) openPreview(kind, id, title, subtitle, targetURL string) {
	p.closePreview()
	var wv ui.NativeWebView
	var destroy func()
	if p.be.NewWebView != nil && targetURL != "" {
		bg := "#FCFAF5"
		if p.isDarkPeek() {
			bg = "#41484E"
		}
		if created, d, err := p.be.NewWebView(targetURL, bg); err == nil {
			wv = created
			destroy = d
		}
	}
	p.preview.Set(&previewTarget{
		kind:     kind,
		id:       id,
		title:    title,
		subtitle: subtitle,
		url:      targetURL,
		wv:       wv,
		destroy:  destroy,
	})
}

func (p *Panel) setUIContext(ctx *ui.Context) {
	p.mu.Lock()
	p.uiCtx = ctx
	p.mu.Unlock()
}

func (p *Panel) postUI(fn func()) {
	p.mu.Lock()
	ctx := p.uiCtx
	p.mu.Unlock()
	if ctx != nil {
		ctx.Post(fn)
		return
	}
	fn()
}

func (p *Panel) isDark() bool {
	return resolveThemeDark(p.settingsSig.Get().Theme, p.sysDark.Get())
}

func (p *Panel) isDarkPeek() bool {
	return resolveThemeDark(p.settingsSig.Peek().Theme, p.sysDark.Peek())
}

func (p *Panel) pal() palette {
	return paletteFor(p.isDark())
}

func (p *Panel) notify(msg string, isErr bool) {
	p.toast.Set(&toastMsg{text: msg, isErr: isErr})
	go func() {
		time.Sleep(4 * time.Second)
		p.postUI(func() {
			if cur := p.toast.Peek(); cur != nil && cur.text == msg {
				p.toast.Set(nil)
			}
		})
	}()
}

// View renders the complete Evergarden-style pure-Go mygo/ui panel.
func (p *Panel) View() {
	ctx := ui.Current()
	p.setUIContext(ctx)
	ctx.SetTheme(buildUITheme(p.isDarkPeek()))
	ui.Effect(func() {
		ctx.SetTheme(buildUITheme(p.isDark()))
	})

	ui.Shortcut(0, ui.KeyEscape, func() {
		if p.preview.Peek() != nil {
			p.closePreview()
			return
		}
		if p.showSettings.Peek() {
			p.showSettings.Set(false)
		}
	})

	ui.Box().Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		return s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(pal.shell))
	})).Children(func() {
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Padding(0, cardBodyInset, cardBodyInset, cardBodyInset),
		)).Children(func() {
			p.renderTitlebar()

			// Evergarden concentric card-in-card inner sheet.
			ui.Column().Style(s.Dynamic(func() s.Attr {
				pal := p.pal()
				return s.Of(
					s.Grow(1),
					s.Width(s.Fill),
					s.Radius(cardBodyInnerRadius),
					s.Background(pal.bg),
					s.BorderWidth(1),
					s.BorderColor(pal.cardBodyBorder),
					s.Shadow(pal.shadowXS),
					s.Overflow(s.Clip),
				)
			})).Children(func() {
				p.renderNavBar()
				ui.Column().Style(s.Of(
					s.Grow(1),
					s.Width(s.Fill),
					s.Overflow(s.Scroll),
					s.Padding(14, sheetPadX, 20, sheetPadX),
				)).Children(func() {
					ui.Dynamic(func() {
						switch p.activeTab.Get() {
						case TabStore:
							p.renderStoreView()
						case TabAgents:
							p.renderAgentsView()
						default:
							p.renderCardsView()
						}
					})
				})
			})
		})

		ui.Show(func() bool { return p.preview.Get() != nil }, func() {
			p.renderPreviewModal()
		})
		ui.Show(func() bool { return p.showSettings.Get() }, func() {
			p.renderSettingsModal()
		})
		ui.Show(func() bool { return p.toast.Get() != nil }, func() {
			p.renderToast()
		})
	})
}

func (p *Panel) renderTitlebar() {
	ui.Row().DragWindow().Style(s.Of(
		s.Width(s.Fill),
		s.Height(titlebarHeight),
		s.Padding(0, 4, 0, 4),
		s.Align(s.Center),
		s.Shrink(0),
	)).Children(func() {
		// Left spacer for macOS traffic lights.
		ui.Box().Style(s.Of(s.Width(72), s.Height(s.Fill), s.Shrink(0)))

		// Centered Showcard brand lockup (Evergarden style).
		ui.Row().Style(s.Of(
			s.Grow(1),
			s.Height(s.Fill),
			s.Gap(7),
			s.Align(s.Center),
			s.Justify(s.Center),
		)).Children(func() {
			if mark := brandMarkImage(); mark != nil {
				m := mark
				ui.Image(func() ui.ImageSource { return m }).Style(s.Of(
					s.Width(22), s.Height(22), s.Radius(11),
					s.Overflow(s.Clip),
				))
			} else {
				ui.Box().Style(s.Dynamic(func() s.Attr {
					pal := p.pal()
					return s.Of(
						s.Width(20), s.Height(20), s.Radius(6),
						s.Background(pal.accent),
						s.Align(s.Center), s.Justify(s.Center),
					)
				})).Children(func() {
					ui.Icon(svgLayers).Style(s.Dynamic(func() s.Attr {
						return s.Of(s.Width(12), s.Height(12), s.TextColor(p.pal().onAccent))
					}))
				})
			}
			ui.Text("Showcard").Style(s.Dynamic(func() s.Attr {
				pal := p.pal()
				return s.Of(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(pal.brandColor))
			}))
		})

		// Right utility icons (Store / Agents / Settings).
		ui.Row().Style(s.Of(
			s.MinWidth(72),
			s.Height(s.Fill),
			s.Gap(2),
			s.Align(s.Center),
			s.Justify(s.End),
			s.Shrink(0),
		)).Children(func() {
			p.ghostIconButton("配方商店", svgStore, func() bool { return p.activeTab.Get() == TabStore }, func() {
				p.activeTab.Set(TabStore)
			})
			p.ghostIconButton("连接助手", svgPuzzle, func() bool { return p.activeTab.Get() == TabAgents }, func() {
				p.activeTab.Set(TabAgents)
			})
			p.ghostIconButton("设置", svgSettings, func() bool { return p.showSettings.Get() }, func() {
				p.showSettings.Set(!p.showSettings.Peek())
			})
		})
	})
}

func (p *Panel) renderNavBar() {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Shrink(0))).Children(func() {
		ui.Row().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(10, sheetPadX, 10, sheetPadX),
			s.Gap(8),
			s.Align(s.Center),
		)).Children(func() {
			p.navTab(TabCards, "卡片台", svgLayers)
			p.navTab(TabStore, "配方商店", svgStore)
			p.navTab(TabAgents, "连接助手", svgPuzzle)

			ui.Box().Style(s.Of(s.Grow(1)))

			// Compact search field.
			ui.Row().Style(s.Dynamic(func() s.Attr {
				pal := p.pal()
				return s.Of(
					s.Width(210),
					s.Height(28),
					s.Padding(0, 8, 0, 8),
					s.Gap(6),
					s.Radius(radiusInput),
					s.Background(pal.fieldBg),
					s.BorderWidth(1),
					s.BorderColor(pal.fieldBorder),
					s.Align(s.Center),
				)
			})).Children(func() {
				ui.Icon(svgSearch).Style(s.Dynamic(func() s.Attr {
					return s.Of(s.Width(13), s.Height(13), s.TextColor(p.pal().muted))
				}))
				ui.TextInput(p.searchQuery).Placeholder("搜索卡片或配方…").Style(s.Dynamic(func() s.Attr {
					return s.Of(s.Grow(1), s.FontSize(12.5), s.TextColor(p.pal().text), s.Background(s.Transparent), s.BorderWidth(0))
				}))
			})
		})
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Width(s.Fill), s.Height(1), s.Background(p.pal().settingsDivider))
		}))
	})
}

func (p *Panel) navTab(id, label string, icon *ui.SVG) {
	ui.ButtonBase().Label(label).OnClick(func() {
		p.activeTab.Set(id)
	}).Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		active := p.activeTab.Get() == id
		bg := s.Transparent
		fg := pal.muted
		if active {
			bg = pal.overlayLight
			fg = pal.text
		}
		return s.Of(
			s.Direction(s.Horizontal),
			s.Height(29),
			s.Padding(0, 10, 0, 8),
			s.Gap(6),
			s.Radius(radiusSM),
			s.Align(s.Center),
			s.Background(bg),
			s.TextColor(fg),
			s.Hover(s.Background(pal.overlayLight), s.TextColor(pal.text)),
		)
	})).Children(func() {
		ui.Icon(icon).Style(s.Of(s.Width(15), s.Height(15)))
		ui.Text(label).Style(s.Of(s.FontSize(13)))
	})
}

func (p *Panel) ghostIconButton(label string, icon *ui.SVG, active func() bool, onClick func()) {
	ui.ButtonBase().Label(label).OnClick(onClick).Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		bg := s.Transparent
		fg := pal.muted
		if active != nil && active() {
			bg = pal.overlayLight
			fg = pal.text
		}
		return s.Of(
			s.Width(28), s.Height(28), s.Radius(radiusInput),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(bg), s.TextColor(fg),
			s.Hover(s.Background(pal.overlayLight), s.TextColor(pal.text)),
		)
	})).Children(func() {
		ui.Icon(icon).Style(s.Of(s.Width(15), s.Height(15)))
	})
}

func (p *Panel) primaryButton(label string, onClick func()) {
	ui.ButtonBase().Label(label).OnClick(onClick).Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		return s.Of(
			s.Height(28), s.Padding(0, 12, 0, 12), s.Radius(radiusCard),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(pal.accent), s.TextColor(pal.onAccent),
			s.Hover(s.Background(pal.accentHover)),
		)
	})).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(12.5), s.FontWeight(s.Medium)))
	})
}

func (p *Panel) secondaryButton(label string, onClick func()) {
	ui.ButtonBase().Label(label).OnClick(onClick).Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		return s.Of(
			s.Height(28), s.Padding(0, 10, 0, 10), s.Radius(radiusCard),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(pal.card), s.TextColor(pal.text),
			s.BorderWidth(1), s.BorderColor(pal.border),
			s.Hover(s.Background(pal.overlayLight)),
		)
	})).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(12.5)))
	})
}

func (p *Panel) filterChip(label string, active func() bool, onClick func()) {
	ui.ButtonBase().Label(label).OnClick(onClick).Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		on := active()
		bg := s.Transparent
		fg := pal.muted
		border := pal.border
		if on {
			bg = pal.accentLight
			fg = pal.accent
			border = pal.accent
		}
		return s.Of(
			s.Height(26), s.Padding(0, 10, 0, 10), s.Radius(999),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(bg), s.TextColor(fg),
			s.BorderWidth(1), s.BorderColor(border),
		)
	})).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(12)))
	})
}

func (p *Panel) renderPreviewModal() {
	pv := p.preview.Get()
	if pv == nil {
		return
	}
	ui.Box().OnClick(func() { p.closePreview() }).Style(s.Dynamic(func() s.Attr {
		return s.Of(
			s.Position(s.Absolute),
			s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
			s.Background(p.pal().scrim),
			s.Padding(24),
			s.Align(s.Center), s.Justify(s.Center),
			s.ZIndex(40),
		)
	})).Children(func() {
		ui.Column().OnClick(func() {}).Style(s.Dynamic(func() s.Attr {
			pal := p.pal()
			return s.Of(
				s.Width(760), s.Height(540),
				s.MaxWidth(s.Fill), s.MaxHeight(s.Fill),
				s.Radius(radiusLG),
				s.Background(pal.card),
				s.BorderWidth(1), s.BorderColor(pal.borderStrong),
				s.Shadow(pal.shadowModal),
				s.Overflow(s.Clip),
			)
		})).Children(func() {
			// Modal header
			ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(12, 16, 12, 16), s.Gap(10),
				s.Align(s.Center),
				s.Shrink(0),
			)).Children(func() {
				ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
					ui.Text(pv.title).Style(s.Dynamic(func() s.Attr {
						return s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.pal().text))
					}))
					if pv.subtitle != "" {
						ui.Text(pv.subtitle).Style(s.Dynamic(func() s.Attr {
							return s.Of(s.FontSize(12), s.TextColor(p.pal().muted))
						}))
					}
				})
				if pv.kind == "card" && p.be.OpenDetach != nil {
					p.primaryButton("拆出独立窗口", func() {
						id := pv.id
						p.closePreview()
						p.be.OpenDetach(id)
					})
				}
				if pv.kind == "recipe" {
					rec, ok := p.be.Recipes.Get(pv.id)
					if ok {
						if rec.Installed {
							p.secondaryButton("卸载配方", func() {
								_ = p.be.Recipes.Uninstall(rec.ID)
								p.Refresh()
								p.notify("已卸载配方："+rec.Name, false)
							})
						} else {
							p.primaryButton("安装配方", func() {
								if _, err := p.be.Recipes.Install(rec.ID); err != nil {
									p.notify("安装失败："+err.Error(), true)
									return
								}
								p.Refresh()
								p.notify("已安装配方，所有接入的 Coding Agent 均可使用", false)
							})
						}
					}
				}
				p.ghostIconButton("关闭预览", svgX, nil, func() { p.closePreview() })
			})

			// Live embedded WebView body (or clean fallback notice in headless tester).
			ui.Box().Style(s.Of(s.Grow(1), s.Width(s.Fill))).Children(func() {
				if pv.wv != nil {
					ui.WebView(pv.wv).Style(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
				} else {
					ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(6))).Children(func() {
						ui.Text("实时预览地址已就绪").Style(s.Dynamic(func() s.Attr {
							return s.Of(s.FontSize(13), s.TextColor(p.pal().text))
						}))
						ui.Text(pv.url).Style(s.Dynamic(func() s.Attr {
							return s.Of(s.FontSize(11.5), s.TextColor(p.pal().muted))
						}))
					})
				}
			})
		})
	})
}

func (p *Panel) renderToast() {
	tm := p.toast.Get()
	if tm == nil {
		return
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		bg := pal.card
		border := pal.borderStrong
		fg := pal.text
		if tm.isErr {
			bg = pal.dangerBg
			border = pal.danger
			fg = pal.dangerText
		}
		return s.Of(
			s.Position(s.Absolute),
			s.Right(18), s.Bottom(18),
			s.Padding(9, 14, 9, 14),
			s.Gap(8),
			s.Radius(radiusCard),
			s.Background(bg),
			s.BorderWidth(1), s.BorderColor(border),
			s.Shadow(pal.shadowMD),
			s.Align(s.Center),
			s.TextColor(fg),
			s.ZIndex(60),
		)
	})).Children(func() {
		ui.Text(tm.text).Style(s.Of(s.FontSize(12.5)))
		p.ghostIconButton("关闭提示", svgX, nil, func() { p.toast.Set(nil) })
	})
}

func (p *Panel) refreshStoreRegistry() {
	url := p.settingsSig.Peek().StoreRegistryURL
	if url == "" {
		p.Refresh()
		p.notify("已刷新内置配方商店目录", false)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		n, err := p.be.Recipes.FetchRegistry(ctx, url)
		p.postUI(func() {
			if err != nil {
				p.notify("拉取远程商店失败："+err.Error(), true)
				return
			}
			p.Refresh()
			p.notify(fmt.Sprintf("已同步远程商店，更新 %d 个配方", n), false)
		})
	}()
}
