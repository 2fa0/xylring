package app

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type fakeFileInfo struct{ dir bool }

func (f fakeFileInfo) Name() string       { return "fake" }
func (f fakeFileInfo) Size() int64        { return 0 }
func (f fakeFileInfo) Mode() os.FileMode  { return 0755 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.dir }
func (f fakeFileInfo) Sys() any           { return nil }

// editorArgs 把启动计划摊成断言用的命令与参数。
func editorArgs(plan editorLaunchPlan, err error) (string, []string, error) {
	return plan.bin, plan.args, err
}

// scrollEditorControlIntoView 把「默认编辑器」控件滚进设置正文的可视区。
// Windows 的通用页多两行字体设置，900x760 的窗口里该控件初始落在折叠线以下；
// 每次选完菜单项，正文会回到顶部，所以每次点击前都要重新滚。
func scrollEditorControlIntoView(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for i := 0; i < 8; i++ {
		if node, ok := tt.AccessByRole(ui.RoleMenuButton, "默认编辑器"); ok && node.Bounds.W > 0 && node.Bounds.Y+node.Bounds.H < 680 {
			return
		}
		tt.Scroll(ui.Point{X: 450, Y: 380}, 0, 120)
		tt.Frame()
	}
}

func TestResolveEditorCommand(t *testing.T) {
	noStat := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	noPath := func(string) (string, error) { return "", errors.New("not found") }

	// System default per OS.
	for _, tc := range []struct {
		goos, wantBin    string
		wantArgs         []string
		wantShellExecute bool
		wantLauncher     bool
	}{
		{"darwin", "open", []string{"/work/repo"}, false, true},
		{"windows", "", nil, true, false},
		{"linux", "xdg-open", []string{"/work/repo"}, false, true},
	} {
		plan, err := resolveEditorLaunch(tc.goos, "/home/u", "", "/work/repo", noStat, noPath)
		if err != nil || plan.bin != tc.wantBin || !slices.Equal(plan.args, tc.wantArgs) || plan.windowsShellOpen != tc.wantShellExecute || plan.isLauncher != tc.wantLauncher {
			t.Fatalf("%s default: got (%+v, %v)", tc.goos, plan, err)
		}
	}

	// Preset resolves macOS .app bundle first, then CLI fallback.
	bin, args, err := editorArgs(resolveEditorLaunch("darwin", "/Users/u", "cursor", "/work/repo/main.go",
		func(p string) (os.FileInfo, error) {
			if p == "/Users/u/Applications/Cursor.app" {
				return fakeFileInfo{dir: true}, nil
			}
			return nil, os.ErrNotExist
		}, noPath))
	if err != nil || bin != "open" || !slices.Equal(args, []string{"-a", "/Users/u/Applications/Cursor.app", "/work/repo/main.go"}) {
		t.Fatalf("darwin app bundle: got (%q, %v, %v)", bin, args, err)
	}

	bin, args, err = editorArgs(resolveEditorLaunch("linux", "/home/u", "vscode", "/work/repo", noStat, func(name string) (string, error) {
		if name == "code" {
			return "/usr/bin/code", nil
		}
		return "", errors.New("missing")
	}))
	if err != nil || bin != "/usr/bin/code" || !slices.Equal(args, []string{"/work/repo"}) {
		t.Fatalf("linux preset cli: got (%q, %v, %v)", bin, args, err)
	}

	if _, _, err := editorArgs(resolveEditorLaunch("darwin", "/Users/u", "zed", "/work/repo", noStat, noPath)); err == nil || !strings.Contains(err.Error(), "Zed") {
		t.Fatalf("expected missing preset error, got %v", err)
	}

	// Custom .app and custom command.
	bin, args, err = editorArgs(resolveEditorLaunch("darwin", "/Users/u", "/Applications/Nova.app", "/work/repo",
		func(p string) (os.FileInfo, error) {
			if p == "/Applications/Nova.app" {
				return fakeFileInfo{dir: true}, nil
			}
			return nil, os.ErrNotExist
		}, noPath))
	if err != nil || bin != "open" || !slices.Equal(args, []string{"-a", "/Applications/Nova.app", "/work/repo"}) {
		t.Fatalf("custom mac app: got (%q, %v, %v)", bin, args, err)
	}

	bin, args, err = editorArgs(resolveEditorLaunch("linux", "/home/u", "hx", "/work/file.go", noStat, func(name string) (string, error) {
		if name == "hx" {
			return "/usr/local/bin/hx", nil
		}
		return "", errors.New("missing")
	}))
	if err != nil || bin != "/usr/local/bin/hx" || !slices.Equal(args, []string{"/work/file.go"}) {
		t.Fatalf("custom command: got (%q, %v, %v)", bin, args, err)
	}

	// Windows .cmd/.bat preset wrapper must run through cmd.exe /d /c call.
	plan, err := resolveEditorLaunch("windows", `C:\Users\u`, "vscode", `C:\My Projects\repo`, noStat, func(name string) (string, error) {
		if name == "code" {
			return `C:\Program Files\Microsoft VS Code\bin\code.cmd`, nil
		}
		return "", errors.New("missing")
	})
	wantCmdArgs := []string{"/d", "/c", "call", `C:\Program Files\Microsoft VS Code\bin\code.cmd`, `C:\My Projects\repo`}
	if err != nil || plan.bin != "cmd.exe" || !plan.isLauncher || !slices.Equal(plan.args, wantCmdArgs) {
		t.Fatalf("windows code.cmd preset: got (%+v, %v)", plan, err)
	}

	// Historical diff context must label the editor entry as opening the working tree file.
	appDefault := &app{}
	if got := appDefault.openEditorMenuLabelForContext(false); got != "使用默认编辑器打开工作区文件" {
		t.Fatalf("unexpected history default label: %q", got)
	}
	appNamed := &app{externalEditor: "cursor"}
	if got := appNamed.openEditorMenuLabelForContext(false); got != "在 Cursor 中打开工作区文件" {
		t.Fatalf("unexpected history named label: %q", got)
	}
}

func TestExternalEditorSettingsAndPersistence(t *testing.T) {
	oldDir := userConfigDir
	cfg := t.TempDir()
	userConfigDir = func() (string, error) { return cfg, nil }
	defer func() { userConfigDir = oldDir }()

	a := newApp()
	a.settings = settingsState{open: true}
	tt := ui.NewTester(a.view, 900, 760)
	defer retireTester(tt)
	tt.Frame()

	if !tt.HasText("默认编辑器") || !tt.HasText("系统默认") {
		t.Fatalf("missing external editor setting: %q", tt.Texts())
	}

	scrollEditorControlIntoView(t, tt)

	clickControl(t, tt, "默认编辑器")
	if err := tt.ChooseMenuItem("Cursor"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.externalEditor != "cursor" {
		t.Fatalf("expected cursor preset, got %q", a.externalEditor)
	}
	if a.openEditorMenuLabel() != "在 Cursor 中打开" {
		t.Fatalf("unexpected menu label: %q", a.openEditorMenuLabel())
	}

	scrollEditorControlIntoView(t, tt)
	clickControl(t, tt, "默认编辑器")
	if err := tt.ChooseMenuItem("自定义…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Scroll(ui.Point{X: 450, Y: 380}, 0, 120)
	tt.Frame()
	for i := 0; i < 10; i++ {
		field, ok := tt.AccessByRole(ui.RoleTextField, "自定义编辑器")
		if ok && field.Bounds.Y+field.Bounds.H < 650 {
			break
		}
		tt.Scroll(ui.Point{X: 450, Y: 380}, 0, 120)
		tt.Frame()
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, "自定义编辑器")
	if !ok {
		t.Fatal("missing input")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Frame()
	tt.Type("/Applications/Nova.app")
	tt.Frame()
	clickInDialogBody(t, tt, 900, 760, "应用")
	tt.Frame()
	if a.externalEditor != "/Applications/Nova.app" {
		t.Fatalf("expected custom editor saved, got %q", a.externalEditor)
	}
	if a.openEditorMenuLabel() != "在 Nova 中打开" {
		t.Fatalf("unexpected custom menu label: %q", a.openEditorMenuLabel())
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
	if restored.externalEditor != "/Applications/Nova.app" {
		t.Fatalf("restored externalEditor = %q", restored.externalEditor)
	}
}

func TestSidebarRepoMenuIncludesDefaultEditor(t *testing.T) {
	dir, _ := initTestRepo(t)
	tab := newTab(1, dir)
	tab.loaded = true
	tab.branch = "main"
	a := &app{tabs: []*repoTab{tab}, externalEditor: "zed"}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()

	if err := tt.RightClick(repoTitle(dir)); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("在 Zed 中打开") {
		t.Fatalf("expected editor item in repo context menu, got %v", tt.Texts())
	}
}

func TestStartAndReapEditorLauncherFailureAndNormalExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sh test")
	}

	errCh := make(chan error, 1)
	failCmd := exec.Command("sh", "-c", "echo 'boom launcher' >&2; exit 2")
	if err := startAndReapEditor(failCmd, true, func(err error) { errCh <- err }); err != nil {
		t.Fatalf("start failCmd: %v", err)
	}
	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "boom launcher") {
			t.Fatalf("expected launcher stderr error, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for launcher failure callback")
	}

	okErrCh := make(chan error, 1)
	okCmd := exec.Command("sh", "-c", "exit 0")
	if err := startAndReapEditor(okCmd, false, func(err error) { okErrCh <- err }); err != nil {
		t.Fatalf("start okCmd: %v", err)
	}
	select {
	case err := <-okErrCh:
		t.Fatalf("unexpected error for normal editor exit: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	// A grandchild keeping stderr open must not stall reporting an immediate launcher failure.
	grandchildErrCh := make(chan error, 1)
	grandchildCmd := exec.Command("sh", "-c", "(sleep 5 >&2 &); echo 'fast fail' >&2; exit 2")
	if err := startAndReapEditor(grandchildCmd, true, func(err error) { grandchildErrCh <- err }); err != nil {
		t.Fatalf("start grandchildCmd: %v", err)
	}
	select {
	case err := <-grandchildErrCh:
		if err == nil || !strings.Contains(err.Error(), "fast fail") {
			t.Fatalf("expected fast fail stderr error, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for launcher failure when grandchild holds stderr")
	}
}

func TestExternalEditorDetectionAndWindowsPaths(t *testing.T) {
	noPath := func(string) (string, error) { return "", errors.New("not found") }
	winEnv := func(key string) string {
		switch key {
		case "LOCALAPPDATA":
			return `C:\Users\alice\AppData\Local`
		case "ProgramFiles":
			return `C:\Program Files`
		default:
			return ""
		}
	}
	winStat := func(p string) (os.FileInfo, error) {
		switch p {
		case `C:\Users\alice\AppData\Local\Programs\cursor\Cursor.exe`,
			`C:\Program Files\Sublime Text\sublime_text.exe`,
			`C:\Program Files\Notepad++\notepad++.exe`,
			`C:\Users\alice\AppData\Local\JetBrains\Toolbox\scripts\goland.cmd`,
			`C:\Users\alice\AppData\Local\Programs\WebStorm\bin\webstorm64.exe`:
			return fakeFileInfo{dir: false}, nil
		default:
			return nil, os.ErrNotExist
		}
	}

	installed := detectInstalledEditors("windows", `C:\Users\alice`, winEnv, winStat, noPath)
	wantInstalled := []string{"cursor", "sublime", "notepadpp", "goland", "webstorm"}
	if !slices.Equal(installed, wantInstalled) {
		t.Fatalf("windows detectInstalledEditors = %v, want %v", installed, wantInstalled)
	}

	// Windows preset resolves standard install path without PATH.
	plan, err := resolveEditorLaunchEnv("windows", `C:\Users\alice`, "cursor", `C:\work\demo-app`, winEnv, winStat, noPath)
	if err != nil || plan.bin != `C:\Users\alice\AppData\Local\Programs\cursor\Cursor.exe` || !slices.Equal(plan.args, []string{`C:\work\demo-app`}) {
		t.Fatalf("windows cursor install path: got (%+v, %v)", plan, err)
	}

	// Windows JetBrains Toolbox .cmd script runs via cmd.exe /d /c call.
	plan, err = resolveEditorLaunchEnv("windows", `C:\Users\alice`, "goland", `C:\work\demo-app`, winEnv, winStat, noPath)
	wantCmd := []string{"/d", "/c", "call", `C:\Users\alice\AppData\Local\JetBrains\Toolbox\scripts\goland.cmd`, `C:\work\demo-app`}
	if err != nil || plan.bin != "cmd.exe" || !plan.isLauncher || !slices.Equal(plan.args, wantCmd) {
		t.Fatalf("windows goland toolbox cmd: got (%+v, %v)", plan, err)
	}

	// macOS JetBrains Toolbox, CotEditor & Winc app bundle detection.
	macStat := func(p string) (os.FileInfo, error) {
		switch p {
		case "/Users/alice/Applications/JetBrains Toolbox/GoLand.app",
			"/Users/alice/Applications/JetBrains Toolbox/RustRover.app",
			"/Applications/CotEditor.app",
			"/Applications/winc.app":
			return fakeFileInfo{dir: true}, nil
		default:
			return nil, os.ErrNotExist
		}
	}
	macInstalled := detectInstalledEditors("darwin", "/Users/alice", nil, macStat, noPath)
	if !slices.Equal(macInstalled, []string{"winc", "coteditor", "goland", "rustrover"}) {
		t.Fatalf("darwin detectInstalledEditors = %v, want [winc coteditor goland rustrover]", macInstalled)
	}
	plan, err = resolveEditorLaunchEnv("darwin", "/Users/alice", "winc", "/work/demo-app", nil, macStat, noPath)
	if err != nil || plan.bin != "open" || !slices.Equal(plan.args, []string{"-a", "/Applications/winc.app", "/work/demo-app"}) {
		t.Fatalf("darwin winc preset: got (%+v, %v)", plan, err)
	}
	plan, err = resolveEditorLaunchEnv("darwin", "/Users/alice", "coteditor", "/work/demo-app/README.md", nil, macStat, noPath)
	if err != nil || plan.bin != "open" || !slices.Equal(plan.args, []string{"-a", "/Applications/CotEditor.app", "/work/demo-app/README.md"}) {
		t.Fatalf("darwin coteditor preset: got (%+v, %v)", plan, err)
	}

	// Menu options filter to installed editors once probed, while keeping an uninstalled active selection.
	opts := editorMenuOptions([]string{"cursor", "zed"}, true, "goland")
	var vals []string
	for _, o := range opts {
		vals = append(vals, o.value)
	}
	wantVals := []string{"", "cursor", "zed", "goland", customEditorChoice}
	if !slices.Equal(vals, wantVals) {
		t.Fatalf("editorMenuOptions = %v, want %v", vals, wantVals)
	}
}

func TestCustomEditorArgumentsPlaceholderAndValidation(t *testing.T) {
	noStat := func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }
	lookPath := func(name string) (string, error) {
		switch name {
		case "code":
			return "/usr/local/bin/code", nil
		case "ghostty":
			return "/opt/homebrew/bin/ghostty", nil
		case "open":
			return "/usr/bin/open", nil
		default:
			return "", errors.New("missing")
		}
	}

	// macOS command whose last argument ends with .app must fall through to command splitting.
	plan, err := resolveEditorLaunchEnv("darwin", "/Users/alice", "open -a /Applications/Zed.app", "/work/demo-app/main.go", nil, noStat, lookPath)
	if err != nil || plan.bin != "/usr/bin/open" || !slices.Equal(plan.args, []string{"-a", "/Applications/Zed.app", "/work/demo-app/main.go"}) {
		t.Fatalf("darwin command ending in .app: got (%+v, %v)", plan, err)
	}
	if _, err := resolveEditorLaunchEnv("darwin", "/Users/alice", "/Applications/Missing.app", "/work/demo-app/main.go", nil, noStat, lookPath); err == nil || !strings.Contains(err.Error(), "未找到编辑器应用") {
		t.Fatalf("missing mac app bundle should still report missing app error, got %v", err)
	}

	// Command with extra flags appends target path.
	plan, err = resolveEditorLaunchEnv("darwin", "/Users/alice", "code --reuse-window", "/work/demo-app/main.go", nil, noStat, lookPath)
	if err != nil || plan.bin != "/usr/local/bin/code" || !slices.Equal(plan.args, []string{"--reuse-window", "/work/demo-app/main.go"}) {
		t.Fatalf("command with flags: got (%+v, %v)", plan, err)
	}

	// Command with {path} placeholder substitutes in place.
	plan, err = resolveEditorLaunchEnv("darwin", "/Users/alice", "ghostty -e nvim {path}", "/work/demo-app/main.go", nil, noStat, lookPath)
	if err != nil || plan.bin != "/opt/homebrew/bin/ghostty" || !slices.Equal(plan.args, []string{"-e", "nvim", "/work/demo-app/main.go"}) {
		t.Fatalf("command with {path}: got (%+v, %v)", plan, err)
	}

	// Unquoted Windows path with spaces resolves verbatim without splitting.
	winStat := func(p string) (os.FileInfo, error) {
		if p == `C:\Program Files\Demo Editor\editor.exe` {
			return fakeFileInfo{dir: false}, nil
		}
		return nil, os.ErrNotExist
	}
	plan, err = resolveEditorLaunchEnv("windows", `C:\Users\alice`, `C:\Program Files\Demo Editor\editor.exe`, `C:\work\repo`, nil, winStat, lookPath)
	if err != nil || plan.bin != `C:\Program Files\Demo Editor\editor.exe` || !slices.Equal(plan.args, []string{`C:\work\repo`}) {
		t.Fatalf("unquoted windows path with spaces: got (%+v, %v)", plan, err)
	}

	// Quoted executable path with extra args.
	plan, err = resolveEditorLaunchEnv("windows", `C:\Users\alice`, `"C:\Program Files\Demo Editor\editor.exe" --wait`, `C:\work\repo`, nil, winStat, lookPath)
	if err != nil || plan.bin != `C:\Program Files\Demo Editor\editor.exe` || !slices.Equal(plan.args, []string{"--wait", `C:\work\repo`}) {
		t.Fatalf("quoted windows path with args: got (%+v, %v)", plan, err)
	}

	// Unclosed quote returns clear error.
	if _, err := resolveEditorLaunchEnv("darwin", "/Users/alice", `code "--wait`, "/work/repo", nil, noStat, lookPath); err == nil || !strings.Contains(err.Error(), "引号未闭合") {
		t.Fatalf("expected unclosed quote error, got %v", err)
	}

	// Validation hints: bare command shows resolved path; missing command shows error; exact path shows no redundant hint.
	hint, errMsg := validateCustomEditor("darwin", "/Users/alice", "code --reuse-window", nil, noStat, lookPath)
	if errMsg != "" || hint != "/usr/local/bin/code" {
		t.Fatalf("bare command validation: hint=%q err=%q", hint, errMsg)
	}
	hint, errMsg = validateCustomEditor("darwin", "/Users/alice", "nonexistent-editor", nil, noStat, lookPath)
	if hint != "" || !strings.Contains(errMsg, "nonexistent-editor") {
		t.Fatalf("missing command validation: hint=%q err=%q", hint, errMsg)
	}
	hint, errMsg = validateCustomEditor("windows", `C:\Users\alice`, `C:\Program Files\Demo Editor\editor.exe`, nil, winStat, lookPath)
	if hint != "" || errMsg != "" {
		t.Fatalf("exact path should not repeat itself: hint=%q err=%q", hint, errMsg)
	}

	// Display names strip suffixes and ignore flags.
	if got := editorDisplayName("code --reuse-window"); got != "code" {
		t.Fatalf("editorDisplayName(flags) = %q", got)
	}
	if got := editorDisplayName(`C:\Program Files\Demo Editor\editor.exe`); got != "editor" {
		t.Fatalf("editorDisplayName(win exe) = %q", got)
	}
}

func TestExternalEditorSettingsFilteredDropdownAndWarning(t *testing.T) {
	a := &app{
		externalEditor: "goland",
		editorProbe: editorProbeState{
			probed:    true,
			installed: []string{"zed"},
		},
		settings: settingsState{open: true, page: settingsPageGeneral},
	}
	tt := ui.NewTester(a.view, 900, 760)
	defer retireTester(tt)
	tt.Frame()

	// Uninstalled saved preset surfaces warning detail.
	if !tt.HasText("未在本机找到") {
		t.Fatalf("expected missing preset warning, got %q", tt.Texts())
	}

	scrollEditorControlIntoView(t, tt)
	clickControl(t, tt, "默认编辑器")
	labels := tt.Menu()
	// Should contain 系统默认, Zed (installed), GoLand (active selection), 自定义… — not uninstalled presets like Sublime Text.
	if slices.Contains(labels, "Sublime Text") {
		t.Fatalf("uninstalled preset should be hidden after probe: %v", labels)
	}
	for _, want := range []string{"系统默认", "Zed", "GoLand", "自定义…"} {
		if !slices.Contains(labels, want) {
			t.Fatalf("expected %q in filtered editor menu, got %v", want, labels)
		}
	}
}
