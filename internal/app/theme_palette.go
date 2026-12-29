package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	defaultLightThemeID = "paper"
	defaultDarkThemeID  = "soft"
)

type themePalette struct {
	id           string
	label        string
	dark         bool
	background   s.Color
	surface      s.Color
	surfaceHover s.Color
	surfacePress s.Color
	border       s.Color
	text         s.Color
	textMuted    s.Color
	canvasBg     s.Color // 点阵画布（空状态、看板、年度）
	sidebarBg    s.Color // 侧边栏背景
	studioBg     s.Color // 图片对比画布
	backdropBg   s.Color // 图片预览底板（浅色/深色各自对应色）
	cardBg       s.Color // 卡片底色
	focusCardBg  s.Color // 聚焦卡片底色
	activeRowBg  s.Color // 侧栏选中行底色
	menuPanelBg  s.Color // 右键菜单面板底色
	pillActiveBg s.Color // 分段切换激活胶囊底色
}

var lightThemePresets = []themePalette{
	{
		id:           "paper",
		label:        "纸感",
		background:   s.Hex("#ffffff"),
		surface:      s.Hex("#f4f4f5"),
		surfaceHover: s.Hex("#e9e9ec"),
		surfacePress: s.Hex("#dddde1"),
		border:       s.Hex("#d9d9de"),
		text:         s.Hex("#18181b"),
		textMuted:    s.Hex("#71717a"),
		canvasBg:     s.Hex("#F4F3EF"),
		sidebarBg:    s.Hex("#F7F6F3"),
		studioBg:     s.Hex("#F3F4F6"),
		backdropBg:   s.Hex("#FFFFFF"),
		cardBg:       s.Hex("#FFFFFF"),
		focusCardBg:  s.Hex("#FFFCF6"),
		activeRowBg:  s.Hex("#FFFFFF"),
		menuPanelBg:  s.Hex("#FFFFFF"),
		pillActiveBg: s.Hex("#FFFFFF"),
	},
	{
		id:           "pure",
		label:        "纯白",
		background:   s.Hex("#ffffff"),
		surface:      s.Hex("#f4f4f5"),
		surfaceHover: s.Hex("#e9e9ec"),
		surfacePress: s.Hex("#dddde1"),
		border:       s.Hex("#e4e4e7"),
		text:         s.Hex("#18181b"),
		textMuted:    s.Hex("#71717a"),
		canvasBg:     s.Hex("#F8F9FA"),
		sidebarBg:    s.Hex("#F5F6F8"),
		studioBg:     s.Hex("#F4F5F7"),
		backdropBg:   s.Hex("#FFFFFF"),
		cardBg:       s.Hex("#FFFFFF"),
		focusCardBg:  s.Hex("#FDFBF5"),
		activeRowBg:  s.Hex("#FFFFFF"),
		menuPanelBg:  s.Hex("#FFFFFF"),
		pillActiveBg: s.Hex("#FFFFFF"),
	},
	{
		id:           "warm",
		label:        "暖米",
		background:   s.Hex("#faf8f4"),
		surface:      s.Hex("#f1ede6"),
		surfaceHover: s.Hex("#e7e1d7"),
		surfacePress: s.Hex("#dcd4c8"),
		border:       s.Hex("#dcd6cb"),
		text:         s.Hex("#292524"),
		textMuted:    s.Hex("#78716c"),
		canvasBg:     s.Hex("#EFEBE3"),
		sidebarBg:    s.Hex("#F4F0E8"),
		studioBg:     s.Hex("#EEEBE4"),
		backdropBg:   s.Hex("#FAF8F4"),
		cardBg:       s.Hex("#FFFDF9"),
		focusCardBg:  s.Hex("#FDF6E7"),
		activeRowBg:  s.Hex("#FFFDF9"),
		menuPanelBg:  s.Hex("#FFFDF9"),
		pillActiveBg: s.Hex("#FFFDF9"),
	},
	{
		id:           "cool",
		label:        "雾蓝",
		background:   s.Hex("#f8fafc"),
		surface:      s.Hex("#eef2f6"),
		surfaceHover: s.Hex("#e2e8f0"),
		surfacePress: s.Hex("#d5dde8"),
		border:       s.Hex("#d4dce6"),
		text:         s.Hex("#1e293b"),
		textMuted:    s.Hex("#64748b"),
		canvasBg:     s.Hex("#EDF1F7"),
		sidebarBg:    s.Hex("#F1F5F9"),
		studioBg:     s.Hex("#ECF0F5"),
		backdropBg:   s.Hex("#F8FAFC"),
		cardBg:       s.Hex("#FFFFFF"),
		focusCardBg:  s.Hex("#FDFBF4"),
		activeRowBg:  s.Hex("#FFFFFF"),
		menuPanelBg:  s.Hex("#FFFFFF"),
		pillActiveBg: s.Hex("#FFFFFF"),
	},
}

var darkThemePresets = []themePalette{
	{
		id:           "soft",
		label:        "柔和灰",
		dark:         true,
		background:   s.Hex("#24262b"),
		surface:      s.Hex("#2f3238"),
		surfaceHover: s.Hex("#393d45"),
		surfacePress: s.Hex("#434852"),
		border:       s.Hex("#454a54"),
		text:         s.Hex("#eceef2"),
		textMuted:    s.Hex("#a8aeb8"),
		canvasBg:     s.Hex("#1E2025"),
		sidebarBg:    s.Hex("#202227"),
		studioBg:     s.Hex("#202227"),
		backdropBg:   s.Hex("#24262B"),
		cardBg:       s.Hex("#282B31"),
		focusCardBg:  s.Hex("#2E2B25"),
		activeRowBg:  s.Hex("#2D3139"),
		menuPanelBg:  s.Hex("#30333B"),
		pillActiveBg: s.Hex("#343842"),
	},
	{
		id:           "obsidian",
		label:        "曜石黑",
		dark:         true,
		background:   s.Hex("#18181b"),
		surface:      s.Hex("#27272a"),
		surfaceHover: s.Hex("#323236"),
		surfacePress: s.Hex("#3c3c41"),
		border:       s.Hex("#3f3f46"),
		text:         s.Hex("#f4f4f5"),
		textMuted:    s.Hex("#a1a1aa"),
		canvasBg:     s.Hex("#111215"),
		sidebarBg:    s.Hex("#141519"),
		studioBg:     s.Hex("#14161B"),
		backdropBg:   s.Hex("#181A20"),
		cardBg:       s.Hex("#1A1D24"),
		focusCardBg:  s.Hex("#211F1B"),
		activeRowBg:  s.Hex("#21242D"),
		menuPanelBg:  s.Hex("#25272F"),
		pillActiveBg: s.Hex("#232630"),
	},
	{
		id:           "warm",
		label:        "暖炭灰",
		dark:         true,
		background:   s.Hex("#262422"),
		surface:      s.Hex("#312e2b"),
		surfaceHover: s.Hex("#3c3834"),
		surfacePress: s.Hex("#46413c"),
		border:       s.Hex("#4a453f"),
		text:         s.Hex("#f0ece6"),
		textMuted:    s.Hex("#aba399"),
		canvasBg:     s.Hex("#201E1C"),
		sidebarBg:    s.Hex("#22201E"),
		studioBg:     s.Hex("#211F1D"),
		backdropBg:   s.Hex("#262422"),
		cardBg:       s.Hex("#2B2825"),
		focusCardBg:  s.Hex("#332E26"),
		activeRowBg:  s.Hex("#312E2A"),
		menuPanelBg:  s.Hex("#33302C"),
		pillActiveBg: s.Hex("#38342F"),
	},
	{
		id:           "slate",
		label:        "冷靛灰",
		dark:         true,
		background:   s.Hex("#21262e"),
		surface:      s.Hex("#2b313c"),
		surfaceHover: s.Hex("#353c49"),
		surfacePress: s.Hex("#3f4857"),
		border:       s.Hex("#414b5b"),
		text:         s.Hex("#e6ebf2"),
		textMuted:    s.Hex("#98a4b5"),
		canvasBg:     s.Hex("#1B1F26"),
		sidebarBg:    s.Hex("#1D2129"),
		studioBg:     s.Hex("#1D2129"),
		backdropBg:   s.Hex("#21262E"),
		cardBg:       s.Hex("#252B35"),
		focusCardBg:  s.Hex("#2C2A26"),
		activeRowBg:  s.Hex("#2C3340"),
		menuPanelBg:  s.Hex("#2D3441"),
		pillActiveBg: s.Hex("#323A48"),
	},
}

var themePaletteKey = ui.NewThemeKey[themePalette]()

func normalizeLightThemeID(id string) string {
	for _, p := range lightThemePresets {
		if p.id == id {
			return id
		}
	}
	return defaultLightThemeID
}

func normalizeDarkThemeID(id string) string {
	for _, p := range darkThemePresets {
		if p.id == id {
			return id
		}
	}
	return defaultDarkThemeID
}

func lightThemePalette(id string) themePalette {
	id = normalizeLightThemeID(id)
	for _, p := range lightThemePresets {
		if p.id == id {
			return p
		}
	}
	return lightThemePresets[0]
}

func darkThemePalette(id string) themePalette {
	id = normalizeDarkThemeID(id)
	for _, p := range darkThemePresets {
		if p.id == id {
			return p
		}
	}
	return darkThemePresets[0]
}

func applyThemePalette(base *ui.Theme, p themePalette) *ui.Theme {
	base.Background = p.background
	base.Surface = p.surface
	base.SurfaceHover = p.surfaceHover
	base.SurfacePressed = p.surfacePress
	base.Border = p.border
	base.Text = p.text
	base.TextMuted = p.textMuted
	return themePaletteKey.With(base, p)
}

func paletteForTheme(t *ui.Theme) themePalette {
	if p, ok := themePaletteKey.Lookup(t); ok {
		return p
	}
	if t != nil && t.Dark {
		return darkThemePresets[0]
	}
	return lightThemePresets[0]
}

func themeOptions(presets []themePalette) []configOption {
	opts := make([]configOption, len(presets))
	for i, p := range presets {
		opts[i] = configOption{value: p.id, label: p.label}
	}
	return opts
}
