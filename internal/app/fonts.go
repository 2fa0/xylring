package app

import (
	"slices"
	"strings"
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// windowsDefaultUIFont prioritizes modern Windows 11 sans-serif and
	// high-quality CJK fonts before falling back to Microsoft YaHei UI / Segoe UI.
	windowsDefaultUIFont = "Segoe UI Variable Text, Segoe UI Variable, Inter, MiSans, HarmonyOS Sans SC, PingFang SC, Noto Sans SC, Source Han Sans SC, Microsoft YaHei UI, Microsoft YaHei, Segoe UI"

	// windowsDefaultMonoFont prioritizes modern programming monospace fonts
	// before falling back to Consolas and Windows CJK fallback.
	windowsDefaultMonoFont = "JetBrains Mono, Maple Mono NF CN, Maple Mono, Cascadia Mono, Cascadia Code, Sarasa Mono SC, Consolas, Microsoft YaHei UI, monospace"
)

var (
	windowsRecommendedUIFonts = []string{
		"Segoe UI Variable Text",
		"Segoe UI Variable",
		"MiSans",
		"HarmonyOS Sans SC",
		"PingFang SC",
		"Noto Sans SC",
		"Source Han Sans SC",
		"Inter",
		"Microsoft YaHei UI",
		"Microsoft YaHei",
		"Segoe UI",
	}
	windowsRecommendedMonoFonts = []string{
		"JetBrains Mono",
		"Maple Mono NF CN",
		"Maple Mono",
		"Cascadia Mono",
		"Cascadia Code",
		"Sarasa Mono SC",
		"Fira Code",
		"Source Code Pro",
		"Consolas",
	}

	// Hooks overridden in tests.
	fontSettingsPlatformEnabled = defaultFontSettingsPlatformEnabled
	listFontFamilies            = ui.FontFamilies

	activeMonoFont atomic.Value
)

func fontSettingsEnabled() bool {
	return fontSettingsPlatformEnabled
}

func normalizeFontName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, ",\r\n") {
		return ""
	}
	return name
}

func resolveUIFont(chosen string) string {
	if !fontSettingsEnabled() {
		return ""
	}
	if chosen = normalizeFontName(chosen); chosen != "" {
		return chosen + ", " + windowsDefaultUIFont
	}
	return windowsDefaultUIFont
}

func resolveMonoFont(chosen string) string {
	if !fontSettingsEnabled() {
		return "monospace"
	}
	if chosen = normalizeFontName(chosen); chosen != "" {
		return chosen + ", " + windowsDefaultMonoFont
	}
	return windowsDefaultMonoFont
}

func setActiveMonoFont(family string) {
	activeMonoFont.Store(family)
}

func currentMonoFont() string {
	if !fontSettingsEnabled() {
		return "monospace"
	}
	if v, ok := activeMonoFont.Load().(string); ok && v != "" {
		return v
	}
	return windowsDefaultMonoFont
}

func (a *app) effectiveUIFont() string {
	return resolveUIFont(a.uiFont)
}

func (a *app) effectiveMonoFont() string {
	return resolveMonoFont(a.monoFont)
}

func (a *app) syncMonoFont() {
	setActiveMonoFont(a.effectiveMonoFont())
}

func (a *app) setUIFont(name string) {
	a.uiFont = normalizeFontName(name)
}

func (a *app) setMonoFont(name string) {
	a.monoFont = normalizeFontName(name)
	a.syncMonoFont()
}

type fontMenuGroups struct {
	recommended []string
	others      []string
}

func buildFontMenuGroups(families []ui.FontFamily, mono bool) fontMenuGroups {
	recommendedOrder := windowsRecommendedUIFonts
	if mono {
		recommendedOrder = windowsRecommendedMonoFonts
	}
	byLower := make(map[string]ui.FontFamily, len(families))
	var available []string
	for _, f := range families {
		name := normalizeFontName(f.Name)
		if name == "" {
			continue
		}
		if mono && !f.Monospaced {
			continue
		}
		key := strings.ToLower(name)
		if _, exists := byLower[key]; exists {
			continue
		}
		f.Name = name
		byLower[key] = f
		available = append(available, name)
	}

	var out fontMenuGroups
	used := make(map[string]bool, len(recommendedOrder))
	for _, pref := range recommendedOrder {
		key := strings.ToLower(pref)
		if f, ok := byLower[key]; ok {
			out.recommended = append(out.recommended, f.Name)
			used[key] = true
		}
	}
	for _, name := range available {
		if !used[strings.ToLower(name)] {
			out.others = append(out.others, name)
		}
	}
	slices.SortFunc(out.others, func(a, b string) int {
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	return out
}

func settingsFontRow(key, label, value string, mono bool, choose func(string)) {
	settingsRow(key, func() {
		settingsName(label)
	}, func() {
		selected := normalizeFontName(value)
		display := selected
		if display == "" {
			display = tr("默认")
		}
		ui.MenuButton(display, func(m *ui.Menu) {
			m.Item(tr("默认")).Checked(selected == "").OnClick(func() {
				choose("")
			})
			groups := buildFontMenuGroups(listFontFamilies(), mono)
			if len(groups.recommended) > 0 {
				m.Separator()
				for _, name := range groups.recommended {
					m.Item(name).Checked(strings.EqualFold(selected, name)).OnClick(func() {
						choose(name)
					})
				}
			}
			if len(groups.others) > 0 {
				m.Separator()
				m.Submenu(tr("其他字体"), func(sub *ui.Menu) {
					for _, name := range groups.others {
						sub.Item(name).Checked(strings.EqualFold(selected, name)).OnClick(func() {
							choose(name)
						})
					}
				})
			}
		}).Key(key+"-menu").
			Label(tr(label)).Style(s.NoShrink(true), s.Width(settingsControlWidth()))
	})
}
