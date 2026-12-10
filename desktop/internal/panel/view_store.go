package panel

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/recipe"
)

func (p *Panel) renderStoreView() {
	// Category chips + refresh
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Margin(0, 0, 14, 0))).Children(func() {
		p.filterChip("全部", func() bool { return p.storeCat.Get() == "all" }, func() { p.storeCat.Set("all") })
		p.filterChip("花笺与阅读", func() bool { return p.storeCat.Get() == recipe.CategoryReading }, func() { p.storeCat.Set(recipe.CategoryReading) })
		p.filterChip("魔法交互", func() bool { return p.storeCat.Get() == recipe.CategoryInteractive }, func() { p.storeCat.Set(recipe.CategoryInteractive) })
		p.filterChip("设计套件", func() bool { return p.storeCat.Get() == recipe.CategoryTemplate }, func() { p.storeCat.Set(recipe.CategoryTemplate) })
		p.filterChip("开发工具", func() bool { return p.storeCat.Get() == recipe.CategoryDev }, func() { p.storeCat.Set(recipe.CategoryDev) })
		p.filterChip("已安装", func() bool { return p.storeCat.Get() == "installed" }, func() { p.storeCat.Set("installed") })
		ui.Box().Style(s.Of(s.Grow(1)))
		p.ghostIconButton("刷新商店", svgRefreshCW, nil, func() { p.refreshStoreRegistry() })
	})

	all := p.recipesSig.Get()
	cat := p.storeCat.Get()
	kw := strings.ToLower(strings.TrimSpace(p.searchQuery.Get()))

	filtered := make([]recipe.Recipe, 0, len(all))
	for _, r := range all {
		if cat == "installed" && !r.Installed {
			continue
		}
		if cat != "all" && cat != "installed" && r.Category != cat {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(r.Name), kw) && !strings.Contains(strings.ToLower(r.Summary), kw) {
			continue
		}
		filtered = append(filtered, r)
	}

	if len(filtered) == 0 {
		ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(48, 16, 48, 16), s.Align(s.Center), s.Gap(6))).Children(func() {
			ui.Text("没有匹配的配方").Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(13.5), s.TextColor(p.pal().muted))
			}))
		})
		return
	}

	ui.Row().Style(s.Of(s.Width(s.Fill), s.Wrap(true), s.Gap(12))).Children(func() {
		for _, r := range filtered {
			rec := r
			p.renderRecipeTile(rec)
		}
	})
}

func (p *Panel) renderRecipeTile(r recipe.Recipe) {
	ui.Column().Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		return s.Of(
			s.Width(286),
			s.Padding(14, 14, 12, 14),
			s.Gap(8),
			s.Radius(radiusCard),
			s.Background(pal.card),
			s.BorderWidth(1),
			s.BorderColor(pal.border),
			s.Shadow(pal.shadowXS),
		)
	})).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center))).Children(func() {
			if art := recipeArtworkImage(r.ID); art != nil {
				a := art
				ui.Box().Style(s.Dynamic(func() s.Attr {
					pal := p.pal()
					return s.Of(
						s.Width(44), s.Height(44), s.Radius(10),
						s.BorderWidth(1), s.BorderColor(pal.border),
						s.Overflow(s.Clip), s.Shrink(0),
					)
				})).Children(func() {
					ui.Image(func() ui.ImageSource { return a }).Style(s.Of(s.Width(44), s.Height(44)))
				})
			} else {
				ui.Box().Style(s.Dynamic(func() s.Attr {
					pal := p.pal()
					return s.Of(
						s.Width(44), s.Height(44), s.Radius(10),
						s.Background(pal.accentLight),
						s.Align(s.Center), s.Justify(s.Center),
						s.Shrink(0),
					)
				})).Children(func() {
					ui.Icon(recipeIcon(r.Icon)).Style(s.Dynamic(func() s.Attr {
						return s.Of(s.Width(20), s.Height(20), s.TextColor(p.pal().accent))
					}))
				})
			}
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(2))).Children(func() {
				ui.Text(r.Name).Style(s.Dynamic(func() s.Attr {
					return s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(p.pal().text), s.MaxLines(1))
				}))
				ui.Text(fmt.Sprintf("%s · v%s", r.Author, r.Version)).Style(s.Dynamic(func() s.Attr {
					return s.Of(s.FontSize(11), s.TextColor(p.pal().muted), s.MaxLines(1))
				}))
			})
			if r.Installed {
				p.statusPill("已装", true)
			}
		})

		ui.Text(r.Summary).Style(s.Dynamic(func() s.Attr {
			return s.Of(s.FontSize(12.5), s.TextColor(p.pal().textLight), s.MaxLines(2))
		}))

		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Padding(4, 0, 0, 0), s.Align(s.Center))).Children(func() {
			p.secondaryButton("实时预览", func() {
				u := ""
				if p.be.PreviewURL != nil {
					u = p.be.PreviewURL(r.ID, p.isDarkPeek())
				}
				p.openPreview("recipe", r.ID, r.Name, r.Summary, u)
			})
			if r.Installed {
				p.secondaryButton("试铸一张", func() {
					c, err := p.be.Cards.Mint(card.MintInput{
						Title:        r.Name,
						HTML:         r.TemplateHTML,
						State:        r.SampleState,
						SourceClient: "store-preview",
						RecipeID:     r.ID,
					})
					if err != nil {
						p.notify("铸卡失败："+err.Error(), true)
						return
					}
					p.Refresh()
					p.activeTab.Set(TabCards)
					p.notify("已铸出卡片："+c.Title, false)
				})
				ui.Box().Style(s.Of(s.Grow(1)))
				p.secondaryButton("卸载", func() {
					_ = p.be.Recipes.Uninstall(r.ID)
					p.Refresh()
					p.notify("已卸载配方："+r.Name, false)
				})
			} else {
				ui.Box().Style(s.Of(s.Grow(1)))
				p.primaryButton("安装", func() {
					if _, err := p.be.Recipes.Install(r.ID); err != nil {
						p.notify("安装失败："+err.Error(), true)
						return
					}
					p.Refresh()
					p.notify("已安装配方："+r.Name+"（四家 Agent 同步可用）", false)
				})
			}
		})
	})
}
