package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func withFontSettingsPlatform(t *testing.T, enabled bool) {
	t.Helper()
	oldEnabled := fontSettingsPlatformEnabled
	oldMono, _ := activeMonoFont.Load().(string)
	fontSettingsPlatformEnabled = enabled
	t.Cleanup(func() {
		fontSettingsPlatformEnabled = oldEnabled
		setActiveMonoFont(oldMono)
	})
}

func TestFontResolutionByPlatform(t *testing.T) {
	t.Run("non-windows keeps system defaults", func(t *testing.T) {
		withFontSettingsPlatform(t, false)
		a := &app{uiFont: "MiSans", monoFont: "JetBrains Mono"}
		if got := a.effectiveUIFont(); got != "" {
			t.Fatalf("non-windows effectiveUIFont = %q, want empty", got)
		}
		if got := a.effectiveMonoFont(); got != "monospace" {
			t.Fatalf("non-windows effectiveMonoFont = %q, want monospace", got)
		}
		a.syncMonoFont()
		if got := currentMonoFont(); got != "monospace" {
			t.Fatalf("non-windows currentMonoFont = %q, want monospace", got)
		}
	})

	t.Run("windows uses fallback chains and user override", func(t *testing.T) {
		withFontSettingsPlatform(t, true)
		a := &app{}
		if got := a.effectiveUIFont(); got != windowsDefaultUIFont {
			t.Fatalf("default windows UI font = %q, want %q", got, windowsDefaultUIFont)
		}
		if got := a.effectiveMonoFont(); got != windowsDefaultMonoFont {
			t.Fatalf("default windows mono font = %q, want %q", got, windowsDefaultMonoFont)
		}
		a.setUIFont("  MiSans ")
		a.setMonoFont("JetBrains Mono")
		if got := a.effectiveUIFont(); !strings.HasPrefix(got, "MiSans, ") || !strings.Contains(got, "Microsoft YaHei UI") {
			t.Fatalf("custom windows UI font = %q", got)
		}
		if got := a.effectiveMonoFont(); !strings.HasPrefix(got, "JetBrains Mono, ") || !strings.HasSuffix(got, "monospace") {
			t.Fatalf("custom windows mono font = %q", got)
		}
		if got := currentMonoFont(); got != a.effectiveMonoFont() {
			t.Fatalf("currentMonoFont = %q, want %q", got, a.effectiveMonoFont())
		}
		// Reject commas or newlines to protect fallback list syntax.
		a.setUIFont("Bad,Font")
		if a.uiFont != "" {
			t.Fatalf("expected invalid font name to clear, got %q", a.uiFont)
		}
	})
}

func TestBuildFontMenuGroups(t *testing.T) {
	families := []ui.FontFamily{
		{Name: "Zeta Sans", Monospaced: false},
		{Name: "Microsoft YaHei UI", Monospaced: false},
		{Name: "MiSans", Monospaced: false},
		{Name: "Consolas", Monospaced: true},
		{Name: "JetBrains Mono", Monospaced: true},
		{Name: "Alpha Mono", Monospaced: true},
		{Name: "Arial", Monospaced: false},
	}

	uiGroups := buildFontMenuGroups(families, false)
	if len(uiGroups.recommended) != 2 || uiGroups.recommended[0] != "MiSans" || uiGroups.recommended[1] != "Microsoft YaHei UI" {
		t.Fatalf("ui recommended = %v", uiGroups.recommended)
	}
	if len(uiGroups.others) != 5 || uiGroups.others[0] != "Alpha Mono" || uiGroups.others[len(uiGroups.others)-1] != "Zeta Sans" {
		t.Fatalf("ui others = %v", uiGroups.others)
	}

	monoGroups := buildFontMenuGroups(families, true)
	if len(monoGroups.recommended) != 2 || monoGroups.recommended[0] != "JetBrains Mono" || monoGroups.recommended[1] != "Consolas" {
		t.Fatalf("mono recommended = %v", monoGroups.recommended)
	}
	if len(monoGroups.others) != 1 || monoGroups.others[0] != "Alpha Mono" {
		t.Fatalf("mono others = %v", monoGroups.others)
	}
}

func TestFontSettingsVisibilityAndPersistence(t *testing.T) {
	oldList := listFontFamilies
	listFontFamilies = func() []ui.FontFamily {
		return []ui.FontFamily{
			{Name: "MiSans", Monospaced: false},
			{Name: "JetBrains Mono", Monospaced: true},
		}
	}
	t.Cleanup(func() { listFontFamilies = oldList })

	t.Run("hidden on non-windows", func(t *testing.T) {
		withFontSettingsPlatform(t, false)
		a := &app{settings: settingsState{open: true, page: settingsPageGeneral}}
		tt := ui.NewTester(a.view, 900, 760)
		if tt.HasText("界面字体") || tt.HasText("等宽字体") {
			t.Fatalf("font settings should be hidden on non-windows: %v", tt.Texts())
		}
	})

	t.Run("shown and applied on windows", func(t *testing.T) {
		withFontSettingsPlatform(t, true)
		old := userConfigDir
		config := t.TempDir()
		userConfigDir = func() (string, error) { return config, nil }
		defer func() { userConfigDir = old }()

		a := newApp()
		a.sessionReady = true
		a.setUIFont("MiSans")
		a.setMonoFont("JetBrains Mono")
		a.queueSession()
		close(a.sessionWrites)
		<-a.sessionDone

		restored := newApp()
		if restored.uiFont != "MiSans" || restored.monoFont != "JetBrains Mono" {
			t.Fatalf("restored fonts = (%q, %q)", restored.uiFont, restored.monoFont)
		}

		diff := &editor.DiffState{}
		restored.prepareDiffState(diff)
		if !strings.HasPrefix(diff.Font.Family, "JetBrains Mono, ") {
			t.Fatalf("diff font family = %q", diff.Font.Family)
		}

		var observedThemeFont string
		restored.settings = settingsState{open: true, page: settingsPageGeneral}
		tt := ui.NewTester(func() {
			c := ui.Current()
			restored.view()
			observedThemeFont = c.Theme().Font
		}, 900, 760)
		if !tt.HasText("界面字体") || !tt.HasText("等宽字体") {
			t.Fatalf("expected font settings rows on windows: %v", tt.Texts())
		}
		if !strings.HasPrefix(observedThemeFont, "MiSans, ") {
			t.Fatalf("observed theme font = %q", observedThemeFont)
		}
	})
}
