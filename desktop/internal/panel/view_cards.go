package panel

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/card"
)

func (p *Panel) renderCardsView() {
	// Filter strip + quick sample card action
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Margin(0, 0, 14, 0))).Children(func() {
		p.filterChip("全部", func() bool { return p.cardFilter.Get() == "all" }, func() { p.cardFilter.Set("all") })
		p.filterChip("已拆窗", func() bool { return p.cardFilter.Get() == "detached" }, func() { p.cardFilter.Set("detached") })
		p.filterChip("已钉住", func() bool { return p.cardFilter.Get() == "pinned" }, func() { p.cardFilter.Set("pinned") })
		ui.Box().Style(s.Of(s.Grow(1)))
		p.secondaryButton("铸一张示例卡片", func() {
			p.mintSampleCard()
		})
	})

	all := p.cardsSig.Get()
	flt := p.cardFilter.Get()
	kw := strings.ToLower(strings.TrimSpace(p.searchQuery.Get()))

	filtered := make([]card.Card, 0, len(all))
	for _, c := range all {
		if flt == "detached" && !c.Detached {
			continue
		}
		if flt == "pinned" && !c.Pinned {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(c.Title), kw) && !strings.Contains(strings.ToLower(c.SourceClient), kw) {
			continue
		}
		filtered = append(filtered, c)
	}

	if len(filtered) == 0 {
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(56, 16, 56, 16),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Gap(10),
		)).Children(func() {
			ui.Icon(svgLayers).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Width(28), s.Height(28), s.TextColor(p.pal().muted))
			}))
			ui.Text("卡片台还没有卡片").Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(14), s.FontWeight(s.Medium), s.TextColor(p.pal().textLight))
			}))
			ui.Text("在 Antigravity、Codex、Claude Code 或 DSH 里调用 show_card，或先铸一张示例卡片体验同体拆窗。").Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(12.5), s.TextColor(p.pal().muted))
			}))
			p.primaryButton("铸一张示例卡片", func() { p.mintSampleCard() })
		})
		return
	}

	// Responsive wrapping grid of warm-paper card tiles.
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Wrap(true), s.Gap(12))).Children(func() {
		for _, c := range filtered {
			cardCopy := c
			p.renderCardTile(cardCopy)
		}
	})
}

func (p *Panel) renderCardTile(c card.Card) {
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
		// Top row: title + status badges
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Align(s.Center))).Children(func() {
			ui.Text(c.Title).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Grow(1), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.pal().text), s.MaxLines(1))
			}))
			if c.Detached {
				p.statusPill("已拆窗", true)
			}
			if c.Pinned {
				p.statusPill("已钉住", false)
			}
		})

		// Metadata line
		ui.Text(fmt.Sprintf("%s · rev %d · %s", c.SourceClient, c.StateRevision, c.ID)).Style(s.Dynamic(func() s.Attr {
			return s.Of(s.FontSize(11.5), s.TextColor(p.pal().muted), s.MaxLines(1))
		}))

		// Action row
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Padding(4, 0, 0, 0), s.Align(s.Center))).Children(func() {
			detachLabel := "拆出窗口"
			if c.Detached {
				detachLabel = "聚焦窗口"
			}
			p.primaryButton(detachLabel, func() {
				if p.be.OpenDetach != nil {
					p.be.OpenDetach(c.ID)
				} else {
					_, _ = p.be.Cards.Detach(c.ID)
					p.Refresh()
				}
			})
			p.ghostIconButton("预览卡片", svgEye, nil, func() {
				u := ""
				if p.be.ViewURL != nil {
					u = p.be.ViewURL(c)
				}
				p.openPreview("card", c.ID, c.Title, fmt.Sprintf("%s · rev %d", c.SourceClient, c.StateRevision), u)
			})
			p.ghostIconButton("钉住副本", svgPin, nil, func() {
				fork, err := p.be.Cards.PinFork(c.ID)
				if err != nil {
					p.notify("钉住失败："+err.Error(), true)
					return
				}
				p.Refresh()
				p.notify("已拓印为常驻卡片："+fork.Title, false)
			})
			p.ghostIconButton("导出 .card.zip", svgDownload, nil, func() {
				if p.be.ExportCard == nil {
					p.notify("导出功能未连接", true)
					return
				}
				outPath, err := p.be.ExportCard(c.ID)
				if err != nil {
					p.notify("导出失败："+err.Error(), true)
					return
				}
				if outPath != "" {
					p.notify("已导出："+outPath, false)
				}
			})
			ui.Box().Style(s.Of(s.Grow(1)))
			p.ghostIconButton("删除卡片", svgTrash2, nil, func() {
				_ = p.be.Cards.Delete(c.ID)
				p.Refresh()
				p.notify("已删除卡片", false)
			})
		})
	})
}

func (p *Panel) statusPill(label string, accent bool) {
	ui.Box().Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		bg := pal.overlayLight
		fg := pal.muted
		if accent {
			bg = pal.accentLight
			fg = pal.accent
		}
		return s.Of(s.Padding(2, 7, 2, 7), s.Radius(999), s.Background(bg), s.TextColor(fg))
	})).Children(func() {
		ui.Text(label).Style(s.Of(s.FontSize(10.5), s.FontWeight(s.Medium)))
	})
}

func (p *Panel) mintSampleCard() {
	rec, ok := p.be.Recipes.Get("hana-folio-comparison")
	if !ok {
		return
	}
	c, err := p.be.Cards.Mint(card.MintInput{
		Title:        "每加一个零，瓶颈就换一个地方",
		HTML:         rec.TemplateHTML,
		State:        rec.SampleState,
		SourceClient: "showcard-desktop",
		RecipeID:     rec.ID,
	})
	if err != nil {
		p.notify("铸卡失败："+err.Error(), true)
		return
	}
	p.Refresh()
	p.notify("已铸出示例卡片："+c.Title, false)
}
