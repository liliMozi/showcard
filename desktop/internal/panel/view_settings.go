package panel

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/settings"
)

func (p *Panel) renderSettingsModal() {
	ui.Box().OnClick(func() { p.showSettings.Set(false) }).Style(s.Dynamic(func() s.Attr {
		return s.Of(
			s.Position(s.Absolute),
			s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
			s.Background(p.pal().scrim),
			s.Padding(24),
			s.Align(s.Center), s.Justify(s.Center),
			s.ZIndex(45),
		)
	})).Children(func() {
		ui.Column().OnClick(func() {}).Style(s.Dynamic(func() s.Attr {
			pal := p.pal()
			return s.Of(
				s.Width(540),
				s.MaxWidth(s.Fill),
				s.Radius(radiusLG),
				s.Background(pal.bg),
				s.BorderWidth(1), s.BorderColor(pal.borderStrong),
				s.Shadow(pal.shadowModal),
				s.Overflow(s.Clip),
			)
		})).Children(func() {
			// Header
			ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Padding(14, 18, 14, 18),
				s.Align(s.Center),
			)).Children(func() {
				ui.Text("设置").Style(s.Dynamic(func() s.Attr {
					return s.Of(s.Grow(1), s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(p.pal().text))
				}))
				p.ghostIconButton("关闭设置", svgX, nil, func() { p.showSettings.Set(false) })
			})
			ui.Box().Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Width(s.Fill), s.Height(1), s.Background(p.pal().settingsDivider))
			}))

			// Body
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(16, 18, 20, 18), s.Gap(14))).Children(func() {
				// Theme card
				p.settingsSection("外观", func() {
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8))).Children(func() {
						ui.Text("主题").Style(s.Dynamic(func() s.Attr {
							return s.Of(s.Grow(1), s.FontSize(13), s.TextColor(p.pal().text))
						}))
						p.themeOption(settings.ThemeAuto, "跟随系统")
						p.themeOption(settings.ThemeWarmPaper, "暖纸")
						p.themeOption(settings.ThemeMidnight, "青夜")
					})
				})

				// Window behavior
				p.settingsSection("独立卡片窗口", func() {
					st := p.settingsSig.Get()
					p.toggleRow("拆出窗口默认置顶", st.AlwaysOnTop, func(v bool) {
						p.applySettingsPatch(settings.Patch{AlwaysOnTop: &v})
					})
					p.toggleRow("启动时恢复已钉住卡片", st.RestorePinnedOnLaunch, func(v bool) {
						p.applySettingsPatch(settings.Patch{RestorePinnedOnLaunch: &v})
					})
				})

				// Store registry URL
				p.settingsSection("配方商店", func() {
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
						ui.TextInput(p.registryURL).Placeholder("可选：自定义 https://.../registry.json").Style(s.Dynamic(func() s.Attr {
							pal := p.pal()
							return s.Of(
								s.Grow(1), s.Height(30), s.Padding(0, 10, 0, 10),
								s.Radius(radiusInput), s.FontSize(12.5),
								s.Background(pal.fieldBg), s.TextColor(pal.text),
								s.BorderWidth(1), s.BorderColor(pal.fieldBorder),
							)
						}))
						p.primaryButton("保存", func() {
							u := p.registryURL.Peek()
							p.applySettingsPatch(settings.Patch{StoreRegistryURL: &u})
							p.notify("已保存商店地址", false)
						})
					})
				})

				// Daemon info
				p.settingsSection("本机服务", func() {
					port := 0
					if p.be.DaemonPort != nil {
						port = p.be.DaemonPort()
					}
					ui.Text(fmt.Sprintf("监听端口：127.0.0.1:%d · 数据目录：%s", port, p.be.HostsEnv.DataDir)).Style(s.Dynamic(func() s.Attr {
						return s.Of(s.FontSize(12), s.TextColor(p.pal().muted))
					}))
				})
			})
		})
	})
}

func (p *Panel) settingsSection(title string, body func()) {
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
		ui.Text(title).Style(s.Dynamic(func() s.Attr {
			return s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(p.pal().muted))
		}))
		ui.Column().Style(s.Dynamic(func() s.Attr {
			pal := p.pal()
			return s.Of(
				s.Width(s.Fill),
				s.Padding(12, 14, 12, 14),
				s.Gap(10),
				s.Radius(controlRadius),
				s.Background(pal.card),
				s.BorderWidth(1), s.BorderColor(pal.settingsCardBorder),
			)
		})).Children(body)
	})
}

func (p *Panel) themeOption(val, label string) {
	p.filterChip(label, func() bool { return p.settingsSig.Get().Theme == val }, func() {
		v := val
		p.applySettingsPatch(settings.Patch{Theme: &v})
	})
}

func (p *Panel) toggleRow(label string, on bool, onToggle func(bool)) {
	ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10))).Children(func() {
		ui.Text(label).Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Grow(1), s.FontSize(13), s.TextColor(p.pal().text))
		}))
		btnLabel := "关"
		if on {
			btnLabel = "开"
		}
		p.filterChip(btnLabel, func() bool { return on }, func() { onToggle(!on) })
	})
}

func (p *Panel) applySettingsPatch(patch settings.Patch) {
	if p.be.Settings == nil {
		return
	}
	updated, err := p.be.Settings.Update(patch)
	if err != nil {
		p.notify("保存设置失败："+err.Error(), true)
		return
	}
	p.settingsSig.Set(updated)
	if p.be.OnTheme != nil {
		p.be.OnTheme(updated)
	}
}
