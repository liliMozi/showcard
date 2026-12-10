package panel

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/hosts"
)

func (p *Panel) renderAgentsView() {
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Margin(0, 0, 12, 0))).Children(func() {
		ui.Text("将本机 Coding Agent 接到同一个 Showcard 伴侣宿主，共享卡片库与配方商店。").Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Grow(1), s.FontSize(12.5), s.TextColor(p.pal().muted))
		}))
		p.ghostIconButton("重新检测", svgRefreshCW, nil, func() {
			p.hostsSig.Set(hosts.DetectAll(p.be.HostsEnv))
			p.notify("已刷新本机 Coding Agent 状态", false)
		})
	})

	list := p.hostsSig.Get()
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
		for _, h := range list {
			hostItem := h
			p.renderHostCard(hostItem)
		}
	})
}

func (p *Panel) renderHostCard(h hosts.HostStatus) {
	ui.Column().Style(s.Dynamic(func() s.Attr {
		pal := p.pal()
		return s.Of(
			s.Width(s.Fill),
			s.Padding(14, 16, 14, 16),
			s.Gap(8),
			s.Radius(radiusCard),
			s.Background(pal.card),
			s.BorderWidth(1),
			s.BorderColor(pal.border),
			s.Shadow(pal.shadowXS),
		)
	})).Children(func() {
		ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center))).Children(func() {
			ui.Column().Style(s.Of(s.Grow(1), s.Gap(3))).Children(func() {
				ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
					ui.Text(h.Name).Style(s.Dynamic(func() s.Attr {
						return s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.pal().text))
					}))
					p.statusPill(h.InlineLabel, h.InlineMode == "mcp-apps")
					if h.Connected {
						p.statusPill("已接入", true)
					} else if h.Detected {
						p.statusPill("已检测到", false)
					} else {
						p.statusPill("未检测到", false)
					}
				})
				ui.Text(h.ConfigPath).Style(s.Dynamic(func() s.Attr {
					return s.Of(s.FontSize(11.5), s.TextColor(p.pal().muted), s.MaxLines(1))
				}))
			})

			p.secondaryButton("复制配置", func() {
				if p.be.CopyText != nil {
					if err := p.be.CopyText(h.Snippet); err != nil {
						p.notify("复制失败："+err.Error(), true)
						return
					}
				}
				p.notify("已复制 "+h.Name+" 接入配置", false)
			})

			p.secondaryButton("查看片段", func() {
				if p.expandedHost.Peek() == h.ID {
					p.expandedHost.Set("")
				} else {
					p.expandedHost.Set(h.ID)
				}
			})

			if h.Connected {
				p.secondaryButton("移除接入", func() {
					if err := hosts.Uninstall(p.be.HostsEnv, h.ID); err != nil {
						p.notify("移除失败："+err.Error(), true)
						return
					}
					p.hostsSig.Set(hosts.DetectAll(p.be.HostsEnv))
					p.notify("已移除 "+h.Name+" 接入配置", false)
				})
			} else {
				p.primaryButton("一键接入", func() {
					msg, err := hosts.Install(p.be.HostsEnv, h.ID)
					if err != nil {
						p.notify("接入失败："+err.Error(), true)
						return
					}
					p.hostsSig.Set(hosts.DetectAll(p.be.HostsEnv))
					p.notify(msg, false)
				})
			}
		})

		ui.Show(func() bool { return p.expandedHost.Get() == h.ID }, func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				pal := p.pal()
				return s.Of(
					s.Width(s.Fill),
					s.Padding(10, 12, 10, 12),
					s.Radius(radiusInput),
					s.Background(pal.sidebar),
					s.BorderWidth(1), s.BorderColor(pal.border),
				)
			})).Children(func() {
				ui.Text(h.Snippet).Style(s.Dynamic(func() s.Attr {
					return s.Of(s.FontSize(12), s.TextColor(p.pal().textLight))
				}))
			})
		})
	})
}
