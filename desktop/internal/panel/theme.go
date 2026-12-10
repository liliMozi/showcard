package panel

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"showcard-desktop/internal/core/settings"
)

const (
	shellBgLight = "#F9F5EF"
	shellBgDark  = "#3A4045"

	windowRadius        float32 = 16 // Evergarden --window-radius
	cardBodyInset       float32 = 7  // Evergarden --card-body-inset
	cardBodyInnerRadius float32 = 9  // Evergarden concentric inner radius (16 - 7)
	radiusXS            float32 = 3
	radiusSM            float32 = 5
	radiusInput         float32 = 6
	radiusCard          float32 = 8
	controlRadius       float32 = 10
	radiusLG            float32 = 12

	titlebarHeight float32 = 38
	sheetPadX      float32 = 16
)

var (
	iosSpring = ui.Animation{Spring: ui.SpringOptions{Duration: 360 * time.Millisecond, Bounce: 0.06}}
	fastEase  = ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}
)

type palette struct {
	dark               bool
	shell              s.Color
	bg                 s.Color
	card               s.Color
	cardHover          s.Color
	sidebar            s.Color
	text               s.Color
	textLight          s.Color
	muted              s.Color
	brandColor         s.Color
	accent             s.Color
	accentHover        s.Color
	accentLight        s.Color
	onAccent           s.Color
	border             s.Color
	borderStrong       s.Color
	cardBodyBorder     s.Color
	settingsCardBorder s.Color
	settingsDivider    s.Color
	overlaySubtle      s.Color
	overlayLight       s.Color
	overlayMedium      s.Color
	fieldBg            s.Color
	fieldBorder        s.Color
	scrim              s.Color
	danger             s.Color
	dangerBg           s.Color
	dangerText         s.Color
	success            s.Color
	successBg          s.Color
	warn               s.Color
	warnBg             s.Color
	warnText           s.Color
	shadowXS           s.BoxShadow
	shadowMD           s.BoxShadow
	shadowModal        s.BoxShadow
}

func paletteFor(dark bool) palette {
	if dark {
		return palette{
			dark:               true,
			shell:              s.Hex(shellBgDark),
			bg:                 s.Hex("#383E43"),
			card:               s.Hex("#41484E"),
			cardHover:          s.Hex("#485057"),
			sidebar:            s.Hex("#31363A"),
			text:               s.Hex("#EBEEF0"),
			textLight:          s.RGBA(235, 238, 240, 0.80),
			muted:              s.Hex("#C5CACE"),
			brandColor:         s.Hex("#EBEEF0"),
			accent:             s.Hex("#93BCD8"),
			accentHover:        s.Hex("#A6C8DF"),
			accentLight:        s.RGBA(147, 188, 216, 0.14),
			onAccent:           s.Hex("#1E2A31"),
			border:             s.RGBA(225, 234, 240, 0.18),
			borderStrong:       s.RGBA(225, 234, 240, 0.28),
			cardBodyBorder:     s.RGBA(225, 234, 240, 0.148),
			settingsCardBorder: s.RGBA(225, 234, 240, 0.14),
			settingsDivider:    s.RGBA(225, 234, 240, 0.122),
			overlaySubtle:      s.RGBA(255, 255, 255, 0.03),
			overlayLight:       s.RGBA(255, 255, 255, 0.06),
			overlayMedium:      s.RGBA(255, 255, 255, 0.10),
			fieldBg:            s.RGBA(0, 0, 0, 0.22),
			fieldBorder:        s.RGBA(225, 234, 240, 0.18),
			scrim:              s.RGBA(10, 12, 14, 0.42),
			danger:             s.Hex("#C77070"),
			dangerBg:           s.RGBA(199, 112, 112, 0.18),
			dangerText:         s.Hex("#F2B3AE"),
			success:            s.Hex("#4F946B"),
			successBg:          s.RGBA(79, 148, 107, 0.22),
			warn:               s.Hex("#D4A14B"),
			warnBg:             s.RGBA(212, 161, 75, 0.18),
			warnText:           s.Hex("#F3D59B"),
			shadowXS:           s.BoxShadow{X: 0, Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.36)},
			shadowMD:           s.BoxShadow{X: 0, Y: 2, Blur: 8, Color: s.RGBA(0, 0, 0, 0.36)},
			shadowModal:        s.BoxShadow{X: 0, Y: 18, Blur: 48, Color: s.RGBA(0, 0, 0, 0.50)},
		}
	}
	return palette{
		dark:               false,
		shell:              s.Hex(shellBgLight),
		bg:                 s.Hex("#F8F4ED"),
		card:               s.Hex("#FCFAF5"),
		cardHover:          s.Hex("#FFFFFF"),
		sidebar:            s.Hex("#F4F0EA"),
		text:               s.Hex("#3B3D3F"),
		textLight:          s.RGBA(59, 61, 63, 0.74),
		muted:              s.Hex("#6B6F73"),
		brandColor:         s.Hex("#537D96"),
		accent:             s.Hex("#537D96"),
		accentHover:        s.Hex("#476C82"),
		accentLight:        s.RGBA(83, 125, 150, 0.12),
		onAccent:           s.Hex("#FFFFFF"),
		border:             s.RGBA(122, 96, 88, 0.15),
		borderStrong:       s.RGBA(122, 96, 88, 0.26),
		cardBodyBorder:     s.RGBA(122, 96, 88, 0.123),
		settingsCardBorder: s.RGBA(122, 96, 88, 0.115),
		settingsDivider:    s.RGBA(122, 96, 88, 0.098),
		overlaySubtle:      s.RGBA(0, 0, 0, 0.03),
		overlayLight:       s.RGBA(0, 0, 0, 0.05),
		overlayMedium:      s.RGBA(0, 0, 0, 0.08),
		fieldBg:            s.Hex("#FFFFFF"),
		fieldBorder:        s.RGBA(122, 96, 88, 0.18),
		scrim:              s.RGBA(20, 18, 14, 0.24),
		danger:             s.Hex("#C54B48"),
		dangerBg:           s.RGBA(197, 75, 72, 0.10),
		dangerText:         s.Hex("#A53A37"),
		success:            s.Hex("#3F7D58"),
		successBg:          s.RGBA(63, 125, 88, 0.12),
		warn:               s.Hex("#B9832F"),
		warnBg:             s.RGBA(185, 131, 47, 0.12),
		warnText:           s.Hex("#8B5F1C"),
		shadowXS:           s.BoxShadow{X: 0, Y: 1, Blur: 3, Color: s.RGBA(59, 61, 63, 0.08)},
		shadowMD:           s.BoxShadow{X: 0, Y: 2, Blur: 8, Color: s.RGBA(59, 61, 63, 0.09)},
		shadowModal:        s.BoxShadow{X: 0, Y: 20, Blur: 52, Color: s.RGBA(20, 18, 14, 0.18)},
	}
}

func buildUITheme(dark bool) *ui.Theme {
	p := paletteFor(dark)
	var t ui.Theme
	if dark {
		t = *ui.DarkTheme()
	} else {
		t = *ui.LightTheme()
	}
	t.Dark = dark
	t.Background = p.bg
	t.Surface = p.card
	t.SurfaceHover = p.overlayLight
	t.SurfacePressed = p.overlayMedium
	t.Border = p.border
	t.BorderStrong = p.borderStrong
	t.Text = p.text
	t.TextMuted = p.muted
	t.Accent = p.accent
	t.AccentHover = p.accentHover
	t.AccentPressed = p.accentHover
	t.AccentText = p.onAccent
	t.Danger = p.danger
	t.Warning = p.warn
	t.Success = p.success
	t.Selection = p.accentLight
	t.Focus = p.accent
	t.Radius = radiusCard
	t.FontSize = 13
	t.Spacing = 4
	return &t
}

func resolveThemeDark(themeSetting string, sysDark bool) bool {
	switch themeSetting {
	case settings.ThemeMidnight:
		return true
	case settings.ThemeWarmPaper:
		return false
	default:
		return sysDark
	}
}

// ShellBackgroundHex returns the outer window hex background matching Evergarden.
func ShellBackgroundHex(themeSetting string, sysDark bool) string {
	if resolveThemeDark(themeSetting, sysDark) {
		return shellBgDark
	}
	return shellBgLight
}
