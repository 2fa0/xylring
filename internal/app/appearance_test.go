package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestAppearanceRecolorsMountedWorkspace(t *testing.T) {
	a := &app{tabs: []*repoTab{graphTabForWrite()}}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.SetDark(false)
	tt.Frame()
	check := func(mode string, dark bool) {
		t.Helper()
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		img := tt.Image()
		// 两条提交下方的空白区域，避开文字和选中行。
		for name, x := range map[string]int{"sidebar": 100, "commits": 600} {
			p := img.RGBAAt(x, 400)
			if p.A == 0 || (p.R < 128) != dark {
				t.Errorf("%s %s background=%v, want dark=%t", mode, name, p, dark)
			}
		}
	}
	check("initial", false)
	a.setThemeMode("dark")
	check("dark", true)
	a.setThemeMode("light")
	check("light", false)
	a.setThemeMode("")
	tt.SetDark(true)
	check("system", true)
}

func TestAppearanceSwitchesFromSettings(t *testing.T) {
	for _, graph := range []bool{false, true} {
		a := &app{}
		if graph {
			a.tabs = []*repoTab{graphTabForWrite()}
		}
		tt := ui.NewTester(a.view, 1100, 720)
		isDark := func() bool { return a.viewContext.Theme().Dark }
		defer retireTester(tt)
		tt.SetDark(false)
		tt.Frame()
		if err := tt.Click("设置"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		clickAppearanceRadio := func(label string) {
			t.Helper()
			node, ok := tt.AccessByRole(ui.RoleRadio, label)
			if !ok {
				t.Fatalf("missing appearance radio %q", label)
			}
			tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
			tt.Frame()
		}
		for _, step := range []struct {
			label, mode string
			dark        bool
		}{
			{"深色", "dark", true},
			{"浅色", "light", false},
			{"跟随系统", "", false},
		} {
			clickAppearanceRadio(step.label)
			saveLobePreview(t, tt, "appearance-"+step.mode)
			if a.themeMode != step.mode || isDark() != step.dark {
				t.Fatalf("%s: mode=%q dark=%t", step.label, a.themeMode, isDark())
			}
		}
		tt.SetDark(true)
		tt.Frame()
		if !isDark() {
			t.Fatal("system appearance changes must apply in automatic mode")
		}
		clickAppearanceRadio("浅色")
		if isDark() {
			t.Fatal("manual light mode must override a dark system")
		}
	}
}

func TestAppearancePersistsAcrossLaunches(t *testing.T) {
	config := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return config, nil }
	defer func() { userConfigDir = old }()
	a := newApp()
	if a.themeMode != "" {
		t.Fatal("new installs should follow the system")
	}
	a.sessionReady = true
	for _, mode := range []string{"dark", "light", ""} {
		a.themeMode = mode
		a.queueSession()
		if a.lastSession.ThemeMode != mode {
			t.Fatal("theme-only change was not queued")
		}
	}
	close(a.sessionWrites)
	<-a.sessionDone
	if got := newApp().themeMode; got != "" {
		t.Fatalf("restored mode=%q", got)
	}
	for _, mode := range []string{"dark", "light", "unknown"} {
		p, err := configFile("session.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := writeJSON(p, savedSession{ThemeMode: mode}); err != nil {
			t.Fatal(err)
		}
		want := mode
		if mode == "unknown" {
			want = ""
		}
		if got := newApp().themeMode; got != want {
			t.Fatalf("restored mode=%q want=%q", got, want)
		}
	}
}

func TestAppearanceSyncsNativeThemeSource(t *testing.T) {
	var got []mygo.ThemeSource
	prev := setNativeThemeSource
	setNativeThemeSource = func(source mygo.ThemeSource) {
		got = append(got, source)
	}
	defer func() { setNativeThemeSource = prev }()

	a := &app{themeMode: "light"}
	a.syncNativeTheme()
	if len(got) != 1 || got[0] != mygo.ThemeLight {
		t.Fatalf("startup sync got=%v want=[%q]", got, mygo.ThemeLight)
	}

	// Headless tests without a live window should not mutate global native theme state.
	got = nil
	a.setThemeMode("dark")
	if a.themeMode != "dark" || len(got) != 0 {
		t.Fatalf("headless setThemeMode: mode=%q calls=%v", a.themeMode, got)
	}

	// With a window attached, switching appearance updates the native theme source so
	// Windows titlebar controls and native menus stay in sync with the UI theme.
	a.win = &mygo.Window{}
	for _, tc := range []struct {
		mode string
		want mygo.ThemeSource
	}{
		{"light", mygo.ThemeLight},
		{"dark", mygo.ThemeDark},
		{"", mygo.ThemeSystem},
		{"unknown", mygo.ThemeSystem},
	} {
		got = nil
		a.setThemeMode(tc.mode)
		if len(got) != 1 || got[0] != tc.want {
			t.Fatalf("mode=%q: got=%v want=[%q]", tc.mode, got, tc.want)
		}
	}
}

func TestThemePresetsSwitchFromSettings(t *testing.T) {
	a := &app{}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.SetDark(false)
	tt.Frame()
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	for _, preset := range lightThemePresets {
		clickInDialogBody(t, tt, 1100, 720, preset.label)
		tt.Frame()
		if a.lightTheme != preset.id {
			t.Fatalf("lightTheme=%q want=%q", a.lightTheme, preset.id)
		}
		if got := paletteForTheme(a.viewContext.Theme()).id; got != preset.id {
			t.Fatalf("active light palette=%q want=%q", got, preset.id)
		}
	}

	a.setThemeMode("dark")
	tt.Frame()
	for _, preset := range darkThemePresets {
		clickInDialogBody(t, tt, 1100, 720, preset.label)
		tt.Frame()
		if a.darkTheme != preset.id {
			t.Fatalf("darkTheme=%q want=%q", a.darkTheme, preset.id)
		}
		if got := paletteForTheme(a.viewContext.Theme()).id; got != preset.id {
			t.Fatalf("active dark palette=%q want=%q", got, preset.id)
		}
	}
}

func TestThemePresetsPersistAcrossLaunches(t *testing.T) {
	config := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return config, nil }
	defer func() { userConfigDir = old }()

	a := newApp()
	if a.lightTheme != defaultLightThemeID || a.darkTheme != defaultDarkThemeID {
		t.Fatalf("defaults: light=%q dark=%q", a.lightTheme, a.darkTheme)
	}
	a.sessionReady = true
	a.lightTheme = "warm"
	a.darkTheme = "slate"
	a.queueSession()
	if a.lastSession.LightTheme != "warm" || a.lastSession.DarkTheme != "slate" {
		t.Fatalf("queued session mismatch: light=%q dark=%q", a.lastSession.LightTheme, a.lastSession.DarkTheme)
	}
	close(a.sessionWrites)
	<-a.sessionDone

	restored := newApp()
	if restored.lightTheme != "warm" || restored.darkTheme != "slate" {
		t.Fatalf("restored presets: light=%q dark=%q", restored.lightTheme, restored.darkTheme)
	}

	p, err := configFile("session.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(p, savedSession{LightTheme: "invalid", DarkTheme: "unknown"}); err != nil {
		t.Fatal(err)
	}
	fallback := newApp()
	if fallback.lightTheme != defaultLightThemeID || fallback.darkTheme != defaultDarkThemeID {
		t.Fatalf("fallback presets: light=%q dark=%q", fallback.lightTheme, fallback.darkTheme)
	}
}

func TestThemePaletteAppliesColors(t *testing.T) {
	for _, p := range lightThemePresets {
		th := applyThemePalette(ui.LightTheme(), p)
		if th.Background != p.background || th.Surface != p.surface || th.Border != p.border {
			t.Fatalf("light preset %q colors not applied", p.id)
		}
		if got := paletteForTheme(th); got.id != p.id || got.dark {
			t.Fatalf("light preset %q lookup mismatch: %+v", p.id, got)
		}
	}
	for _, p := range darkThemePresets {
		th := applyThemePalette(ui.DarkTheme(), p)
		if th.Background != p.background || th.Surface != p.surface || th.Border != p.border {
			t.Fatalf("dark preset %q colors not applied", p.id)
		}
		if got := paletteForTheme(th); got.id != p.id || !got.dark {
			t.Fatalf("dark preset %q lookup mismatch: %+v", p.id, got)
		}
	}
	if got := paletteForTheme(ui.DarkTheme()); got.id != defaultDarkThemeID {
		t.Fatalf("default dark fallback=%q want=%q", got.id, defaultDarkThemeID)
	}
	if got := paletteForTheme(ui.LightTheme()); got.id != defaultLightThemeID {
		t.Fatalf("default light fallback=%q want=%q", got.id, defaultLightThemeID)
	}
}
