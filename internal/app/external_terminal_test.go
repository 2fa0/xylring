package app

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestResolveTerminalLaunch(t *testing.T) {
	noStat := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	noPath := func(string) (string, error) { return "", errors.New("not found") }

	// Default terminal per OS without CLI command.
	plan, err := resolveTerminalLaunchEnv("darwin", "/Users/alice", "", "/work/demo-app", nil, nil, noStat, noPath)
	if err != nil || plan.bin != "open" || !slices.Equal(plan.args, []string{"-a", "Terminal", "/work/demo-app"}) || !plan.isLauncher {
		t.Fatalf("darwin default terminal: got (%+v, %v)", plan, err)
	}

	// Default macOS terminal with CLI command uses osascript + cd && cmd.
	plan, err = resolveTerminalLaunchEnv("darwin", "/Users/alice", "", "/work/demo repo", []string{"/opt/homebrew/bin/codex", "--full-auto"}, nil, noStat, noPath)
	if err != nil || plan.bin != "osascript" || !plan.isLauncher || len(plan.args) != 2 || plan.args[0] != "-e" {
		t.Fatalf("darwin default terminal with cli: got (%+v, %v)", plan, err)
	}
	if !strings.Contains(plan.args[1], "cd '/work/demo repo' && '/opt/homebrew/bin/codex' '--full-auto'") {
		t.Fatalf("unexpected osascript payload: %s", plan.args[1])
	}

	// Ghostty on macOS prefers CLI binary when present, else open -na Ghostty.app --args.
	plan, err = resolveTerminalLaunchEnv("darwin", "/Users/alice", "ghostty", "/work/demo-app", []string{"/opt/homebrew/bin/claude"}, nil, noStat, func(name string) (string, error) {
		if name == "ghostty" {
			return "/opt/homebrew/bin/ghostty", nil
		}
		return "", errors.New("missing")
	})
	wantGhostty := []string{"--working-directory=/work/demo-app", "-e", "/opt/homebrew/bin/claude"}
	if err != nil || plan.bin != "/opt/homebrew/bin/ghostty" || !slices.Equal(plan.args, wantGhostty) {
		t.Fatalf("darwin ghostty cli: got (%+v, %v)", plan, err)
	}

	macAppStat := func(p string) (os.FileInfo, error) {
		switch p {
		case "/Applications/Ghostty.app", "/Applications/iTerm.app", "/Applications/Warp.app":
			return fakeFileInfo{dir: true}, nil
		default:
			return nil, os.ErrNotExist
		}
	}
	plan, err = resolveTerminalLaunchEnv("darwin", "/Users/alice", "ghostty", "/work/demo-app", []string{"/usr/local/bin/grok"}, nil, macAppStat, noPath)
	wantGhosttyApp := []string{"-na", "/Applications/Ghostty.app", "--args", "--working-directory=/work/demo-app", "-e", "/usr/local/bin/grok"}
	if err != nil || plan.bin != "open" || !plan.isLauncher || !slices.Equal(plan.args, wantGhosttyApp) {
		t.Fatalf("darwin ghostty app bundle: got (%+v, %v)", plan, err)
	}

	// iTerm2 on macOS with CLI command uses AppleScript write text.
	plan, err = resolveTerminalLaunchEnv("darwin", "/Users/alice", "iterm2", "/work/demo-app", []string{"/opt/homebrew/bin/codex"}, nil, macAppStat, noPath)
	if err != nil || plan.bin != "osascript" || !plan.isLauncher || !strings.Contains(plan.args[1], "tell application \"iTerm\"") {
		t.Fatalf("darwin iterm2 with cli: got (%+v, %v)", plan, err)
	}

	// Warp supports plain directory open, and falls back to system Terminal when launching a CLI command.
	plan, err = resolveTerminalLaunchEnv("darwin", "/Users/alice", "warp", "/work/demo-app", nil, nil, macAppStat, noPath)
	if err != nil || plan.bin != "open" || !slices.Equal(plan.args, []string{"-a", "/Applications/Warp.app", "/work/demo-app"}) {
		t.Fatalf("darwin warp plain open: got (%+v, %v)", plan, err)
	}
	plan, err = resolveTerminalLaunchEnv("darwin", "/Users/alice", "warp", "/work/demo-app", []string{"/opt/homebrew/bin/codex"}, nil, macAppStat, noPath)
	if err != nil || plan.bin != "osascript" || !strings.Contains(plan.args[1], "tell application \"Terminal\"") {
		t.Fatalf("darwin warp cli fallback: got (%+v, %v)", plan, err)
	}

	// Windows Terminal preset with CLI command.
	plan, err = resolveTerminalLaunchEnv("windows", `C:\Users\alice`, "wt", `C:\work\demo-app`, []string{`C:\tools\codex.exe`, "--full-auto"}, nil, noStat, func(name string) (string, error) {
		if name == "wt.exe" {
			return `C:\Users\alice\AppData\Local\Microsoft\WindowsApps\wt.exe`, nil
		}
		return "", errors.New("missing")
	})
	wantWT := []string{"-d", `C:\work\demo-app`, "powershell.exe", "-NoExit", "-Command", `Set-Location -LiteralPath 'C:\work\demo-app' -ErrorAction Stop\; & 'C:\tools\codex.exe' '--full-auto'`}
	if err != nil || !plan.isLauncher || !slices.Equal(plan.args, wantWT) {
		t.Fatalf("windows wt with cli: got (%+v, %v)", plan, err)
	}

	// Linux gnome-terminal and foot presets with CLI command.
	plan, err = resolveTerminalLaunchEnv("linux", "/home/alice", "gnome-terminal", "/work/demo-app", []string{"/usr/local/bin/claude"}, nil, noStat, func(name string) (string, error) {
		if name == "gnome-terminal" {
			return "/usr/bin/gnome-terminal", nil
		}
		return "", errors.New("missing")
	})
	wantGnome := []string{"--working-directory=/work/demo-app", "--", "/usr/local/bin/claude"}
	if err != nil || plan.bin != "/usr/bin/gnome-terminal" || !slices.Equal(plan.args, wantGnome) {
		t.Fatalf("linux gnome-terminal with cli: got (%+v, %v)", plan, err)
	}
	plan, err = resolveTerminalLaunchEnv("linux", "/home/alice", "foot", "/work/demo-app", []string{"/usr/local/bin/agy"}, nil, noStat, func(name string) (string, error) {
		if name == "foot" {
			return "/usr/bin/foot", nil
		}
		return "", errors.New("missing")
	})
	wantFoot := []string{"--working-directory=/work/demo-app", "/usr/local/bin/agy"}
	if err != nil || plan.bin != "/usr/bin/foot" || !slices.Equal(plan.args, wantFoot) {
		t.Fatalf("linux foot with cli: got (%+v, %v)", plan, err)
	}

	// Rio on macOS launches with --working-dir and -e.
	plan, err = resolveTerminalLaunchEnv("darwin", "/Users/alice", "rio", "/work/demo-app", []string{"/opt/homebrew/bin/agy"}, nil, noStat, func(name string) (string, error) {
		if name == "rio" {
			return "/opt/homebrew/bin/rio", nil
		}
		return "", errors.New("missing")
	})
	wantRio := []string{"--working-dir", "/work/demo-app", "-e", "/opt/homebrew/bin/agy"}
	if err != nil || plan.bin != "/opt/homebrew/bin/rio" || !slices.Equal(plan.args, wantRio) {
		t.Fatalf("darwin rio with cli: got (%+v, %v)", plan, err)
	}

	// Missing preset reports clear error.
	if _, err := resolveTerminalLaunchEnv("darwin", "/Users/alice", "kitty", "/work/demo-app", nil, nil, noStat, noPath); err == nil || !strings.Contains(err.Error(), "Kitty") {
		t.Fatalf("expected missing terminal preset error, got %v", err)
	}
}

func TestDetectAndResolveCLIAgents(t *testing.T) {
	noPath := func(string) (string, error) { return "", errors.New("not found") }
	macStat := func(p string) (os.FileInfo, error) {
		switch p {
		case "/opt/homebrew/bin/codex",
			"/Users/alice/.local/bin/claude",
			"/opt/homebrew/bin/agy",
			"/Users/alice/.grok/bin/grok",
			"/Users/alice/.cursor/bin/cursor-agent",
			"/opt/homebrew/bin/copilot",
			"/Users/alice/.local/bin/kiro-cli",
			"/Users/alice/.opencode/bin/opencode":
			return fakeFileInfo{dir: false}, nil
		default:
			return nil, os.ErrNotExist
		}
	}

	// Finds CLI agents in common user bin directories even when inherited PATH misses them.
	installed := detectInstalledCLIAgents("darwin", "/Users/alice", nil, macStat, noPath)
	wantInstalled := []string{"codex", "claude", "agy", "grok", "cursor-cli", "copilot", "kiro", "opencode"}
	if !slices.Equal(installed, wantInstalled) {
		t.Fatalf("detectInstalledCLIAgents = %v, want %v", installed, wantInstalled)
	}

	// Windows detection finds Grok Build in %USERPROFILE%\.grok\bin and npm global CLIs.
	winStat := func(p string) (os.FileInfo, error) {
		switch p {
		case `C:\Users\alice\.grok\bin\grok.exe`,
			`C:\Users\alice\AppData\Roaming\npm\codex.cmd`:
			return fakeFileInfo{dir: false}, nil
		default:
			return nil, os.ErrNotExist
		}
	}
	winEnv := func(k string) string {
		if k == "APPDATA" {
			return `C:\Users\alice\AppData\Roaming`
		}
		return ""
	}
	winInstalled := detectInstalledCLIAgents("windows", `C:\Users\alice`, winEnv, winStat, noPath)
	if !slices.Equal(winInstalled, []string{"codex", "grok"}) {
		t.Fatalf("windows detectInstalledCLIAgents = %v, want [codex grok]", winInstalled)
	}

	// Preset resolves full binary path.
	argv, resolved, err := resolveCLIAgentCommand("darwin", "/Users/alice", "agy", nil, macStat, noPath)
	if err != nil || resolved != "/opt/homebrew/bin/agy" || !slices.Equal(argv, []string{"/opt/homebrew/bin/agy"}) {
		t.Fatalf("resolve preset agy: argv=%v resolved=%q err=%v", argv, resolved, err)
	}

	// Custom command preserves extra arguments.
	argv, resolved, err = resolveCLIAgentCommand("darwin", "/Users/alice", "claude --dangerously-skip-permissions", nil, macStat, noPath)
	if err != nil || resolved != "/Users/alice/.local/bin/claude" || !slices.Equal(argv, []string{"/Users/alice/.local/bin/claude", "--dangerously-skip-permissions"}) {
		t.Fatalf("resolve custom claude: argv=%v resolved=%q err=%v", argv, resolved, err)
	}

	// Validation hints and errors.
	hint, errMsg := validateCustomCLIAgent("darwin", "/Users/alice", "grok --model grok-code", nil, macStat, noPath)
	if errMsg != "" || hint != "/Users/alice/.grok/bin/grok" {
		t.Fatalf("validate custom grok: hint=%q err=%q", hint, errMsg)
	}
	hint, errMsg = validateCustomCLIAgent("darwin", "/Users/alice", "missing-agent", nil, macStat, noPath)
	if hint != "" || !strings.Contains(errMsg, "missing-agent") {
		t.Fatalf("validate missing agent: hint=%q err=%q", hint, errMsg)
	}
	if _, _, err := resolveCLIAgentCommand("darwin", "/Users/alice", `codex "--unclosed`, nil, macStat, noPath); err == nil || !strings.Contains(err.Error(), "引号未闭合") {
		t.Fatalf("expected unclosed quote error, got %v", err)
	}

	// Display names strip flags cleanly.
	if got := cliAgentDisplayName("codex --full-auto"); got != "codex" {
		t.Fatalf("cliAgentDisplayName(flags) = %q", got)
	}
	if got := cliAgentDisplayName("agy"); got != "Antigravity CLI" {
		t.Fatalf("cliAgentDisplayName(agy) = %q", got)
	}
	if got := cliAgentDisplayName("grok"); got != "Grok Build" {
		t.Fatalf("cliAgentDisplayName(grok) = %q", got)
	}
}

func TestTerminalAndCLIAgentSettingsAndPersistence(t *testing.T) {
	oldDir := userConfigDir
	cfg := t.TempDir()
	userConfigDir = func() (string, error) { return cfg, nil }
	defer func() { userConfigDir = oldDir }()

	a := newApp()
	a.terminalProbe = editorProbeState{probed: true, installed: []string{"ghostty", "iterm2"}}
	a.cliAgentProbe = editorProbeState{probed: true, installed: []string{"codex", "claude", "grok"}}
	a.settings = settingsState{open: true, page: settingsPageGeneral}
	tt := ui.NewTester(a.view, 900, 760)
	defer retireTester(tt)
	tt.Frame()

	scrollToControl := func(label string) {
		for i := 0; i < 10; i++ {
			if node, ok := tt.AccessByRole(ui.RoleMenuButton, label); ok && node.Bounds.Y+node.Bounds.H < 680 {
				return
			}
			tt.Scroll(ui.Point{X: 450, Y: 380}, 0, 140)
			tt.Frame()
		}
	}

	scrollToControl("默认终端")
	clickControl(t, tt, "默认终端")
	if err := tt.ChooseMenuItem("Ghostty"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.externalTerminal != "ghostty" {
		t.Fatalf("expected ghostty, got %q", a.externalTerminal)
	}
	if a.openTerminalMenuLabel() != "在 Ghostty 中打开" {
		t.Fatalf("unexpected terminal label: %q", a.openTerminalMenuLabel())
	}

	scrollToControl("CLI Harness")
	clickControl(t, tt, "CLI Harness")
	if err := tt.ChooseMenuItem("Codex"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cliAgent != "codex" {
		t.Fatalf("expected codex, got %q", a.cliAgent)
	}
	if a.openCLIAgentMenuLabel() != "使用 Ghostty 打开 Codex" {
		t.Fatalf("unexpected cli agent label: %q", a.openCLIAgentMenuLabel())
	}

	// Default terminal and non-cmd terminals fall back to generic terminal wording.
	plainDefault := &app{cliAgent: "agy"}
	if got := plainDefault.openCLIAgentMenuLabel(); got != "使用终端打开 Antigravity CLI" {
		t.Fatalf("unexpected default terminal cli label: %q", got)
	}
	warpFallback := &app{externalTerminal: "warp", cliAgent: "grok"}
	if got := warpFallback.openCLIAgentMenuLabel(); got != "使用终端打开 Grok Build" {
		t.Fatalf("unexpected warp fallback cli label: %q", got)
	}

	// Custom CLI agent with flags.
	scrollToControl("CLI Harness")
	clickControl(t, tt, "CLI Harness")
	if err := tt.ChooseMenuItem("自定义…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Scroll(ui.Point{X: 450, Y: 380}, 0, 140)
	tt.Frame()
	for i := 0; i < 10; i++ {
		field, ok := tt.AccessByRole(ui.RoleTextField, "自定义 CLI Harness")
		if ok && field.Bounds.Y+field.Bounds.H < 650 {
			break
		}
		tt.Scroll(ui.Point{X: 450, Y: 380}, 0, 120)
		tt.Frame()
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, "自定义 CLI Harness")
	if !ok {
		t.Fatal("missing input")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Frame()
	tt.Type("codex --full-auto")
	tt.Frame()
	clickInDialogBody(t, tt, 900, 760, "应用")
	tt.Frame()
	if a.cliAgent != "codex --full-auto" {
		t.Fatalf("expected custom cli agent saved, got %q", a.cliAgent)
	}

	// Persistence roundtrip via session.json.
	p, err := configFile("session.json")
	if err != nil {
		t.Fatal(err)
	}
	prefs := a.preferences()
	if err := writeJSON(p, savedSession{Preferences: &prefs}); err != nil {
		t.Fatal(err)
	}
	restored := newApp()
	if restored.externalTerminal != "ghostty" || restored.cliAgent != "codex --full-auto" {
		t.Fatalf("restored terminal=%q cliAgent=%q", restored.externalTerminal, restored.cliAgent)
	}
}

func TestDesktopAIAgentEditorPresets(t *testing.T) {
	noPath := func(string) (string, error) { return "", errors.New("not found") }
	macStat := func(p string) (os.FileInfo, error) {
		switch p {
		case "/Applications/Codex.app", "/Applications/Antigravity.app", "/Applications/Kiro.app":
			return fakeFileInfo{dir: true}, nil
		default:
			return nil, os.ErrNotExist
		}
	}
	installed := detectInstalledEditors("darwin", "/Users/alice", nil, macStat, noPath)
	for _, id := range []string{"antigravity", "codex-app", "kiro"} {
		if !slices.Contains(installed, id) {
			t.Fatalf("expected desktop app %q detected in %v", id, installed)
		}
	}
	plan, err := resolveEditorLaunchEnv("darwin", "/Users/alice", "codex-app", "/work/demo-app", nil, macStat, noPath)
	if err != nil || plan.bin != "open" || !slices.Equal(plan.args, []string{"-a", "/Applications/Codex.app", "/work/demo-app"}) {
		t.Fatalf("codex desktop launch: got (%+v, %v)", plan, err)
	}
}

func TestSidebarRepoMenuIncludesTerminalAndCLIAgent(t *testing.T) {
	dir, _ := initTestRepo(t)
	tab := newTab(1, dir)
	tab.loaded = true
	tab.branch = "main"
	a := &app{tabs: []*repoTab{tab}, externalEditor: "codex-app", externalTerminal: "ghostty", cliAgent: "codex"}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()

	if err := tt.RightClick(repoTitle(dir)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"在 Codex 中打开", "在 Ghostty 中打开", "使用 Ghostty 打开 Codex"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in repo context menu, got %v", want, tt.Texts())
		}
	}
}

func TestWindowsShellDirectoryAndArguments(t *testing.T) {
	dir := "C:\\work\\demo team's app"
	plan := windowsShellPlan("powershell.exe", dir, []string{"C:\\tools\\demo app.exe", "it's fine", ""})
	if plan.args[2] != "Set-Location -LiteralPath 'C:\\work\\demo team''s app' -ErrorAction Stop; & 'C:\\tools\\demo app.exe' 'it''s fine' ''" {
		t.Fatalf("wrong command: %q", plan.args)
	}
}
