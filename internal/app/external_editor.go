package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type editorPreset struct {
	id          string
	label       string
	macApps     []string
	winRelPaths []string
	bins        []string
}

type editorProbeState struct {
	probed           bool
	probing          bool
	installed        []string
	seq              uint64
	gen              uint64
	cachedDraftValid bool
	cachedDraftRaw   string
	cachedDraftGen   uint64
	cachedDraftHint  string
	cachedDraftErr   string
}

var externalEditorPresets = []editorPreset{
	{
		id:      "vscode",
		label:   "Visual Studio Code",
		macApps: []string{"Visual Studio Code", "Visual Studio Code - Insiders"},
		winRelPaths: []string{
			`Programs\Microsoft VS Code\Code.exe`,
			`Programs\Microsoft VS Code Insiders\Code - Insiders.exe`,
			`Microsoft VS Code\Code.exe`,
		},
		bins: []string{"code", "code-insiders"},
	},
	{
		id:      "cursor",
		label:   "Cursor",
		macApps: []string{"Cursor"},
		winRelPaths: []string{
			`Programs\cursor\Cursor.exe`,
			`Programs\Cursor\Cursor.exe`,
		},
		bins: []string{"cursor"},
	},
	{
		id:      "zed",
		label:   "Zed",
		macApps: []string{"Zed"},
		winRelPaths: []string{
			`Programs\Zed\Zed.exe`,
		},
		bins: []string{"zed"},
	},
	{
		id:      "winc",
		label:   "Winc",
		macApps: []string{"winc", "Winc"},
		winRelPaths: []string{
			`Programs\Winc\winc.exe`,
			`Winc\winc.exe`,
		},
		bins: []string{"winc"},
	},
	{
		id:      "windsurf",
		label:   "Windsurf",
		macApps: []string{"Windsurf"},
		winRelPaths: []string{
			`Programs\Windsurf\Windsurf.exe`,
		},
		bins: []string{"windsurf"},
	},
	{
		id:      "trae",
		label:   "Trae",
		macApps: []string{"Trae"},
		winRelPaths: []string{
			`Programs\Trae\Trae.exe`,
		},
		bins: []string{"trae"},
	},
	{
		id:      "antigravity",
		label:   "Antigravity",
		macApps: []string{"Antigravity"},
		winRelPaths: []string{
			`Programs\Antigravity\Antigravity.exe`,
		},
		bins: []string{"agy"},
	},
	{
		id:      "codex-app",
		label:   "Codex",
		macApps: []string{"Codex"},
		winRelPaths: []string{
			`Programs\Codex\Codex.exe`,
			`Codex\Codex.exe`,
			`Microsoft\WindowsApps\Codex.exe`,
		},
	},
	{
		id:      "kiro",
		label:   "Kiro",
		macApps: []string{"Kiro"},
		winRelPaths: []string{
			`Programs\Kiro\Kiro.exe`,
			`Kiro\Kiro.exe`,
		},
		bins: []string{"kiro"},
	},
	{
		id:      "sublime",
		label:   "Sublime Text",
		macApps: []string{"Sublime Text"},
		winRelPaths: []string{
			`Sublime Text\sublime_text.exe`,
			`Sublime Text 3\sublime_text.exe`,
		},
		bins: []string{"subl"},
	},
	// Lightweight native & Notepad++-family editors
	{
		id:      "coteditor",
		label:   "CotEditor",
		macApps: []string{"CotEditor"},
		bins:    []string{"cot"},
	},
	{
		id:      "bbedit",
		label:   "BBEdit",
		macApps: []string{"BBEdit"},
		bins:    []string{"bbedit"},
	},
	{
		id:      "nova",
		label:   "Nova",
		macApps: []string{"Nova"},
		bins:    []string{"nova"},
	},
	{
		id:      "textmate",
		label:   "TextMate",
		macApps: []string{"TextMate"},
		bins:    []string{"mate"},
	},
	{
		id:      "xcode",
		label:   "Xcode",
		macApps: []string{"Xcode"},
		bins:    []string{"xed"},
	},
	{
		id:    "notepadpp",
		label: "Notepad++",
		winRelPaths: []string{
			`Notepad++\notepad++.exe`,
		},
		bins: []string{"notepad++"},
	},
	{
		id:      "notepadnext",
		label:   "NotepadNext",
		macApps: []string{"NotepadNext"},
		winRelPaths: []string{
			`NotepadNext\NotepadNext.exe`,
			`Programs\NotepadNext\NotepadNext.exe`,
		},
		bins: []string{"NotepadNext", "notepadnext"},
	},
	{
		id:      "notepadmm",
		label:   "Notepad--",
		macApps: []string{"Notepad--"},
		winRelPaths: []string{
			`Notepad--\Notepad--.exe`,
			`Programs\Notepad--\Notepad--.exe`,
		},
		bins: []string{"Notepad--", "notepad--"},
	},
	{
		id:    "notepad3",
		label: "Notepad3",
		winRelPaths: []string{
			`Notepad3\Notepad3.exe`,
		},
		bins: []string{"Notepad3", "notepad3"},
	},
	// JetBrains family & Android Studio
	{
		id:      "idea",
		label:   "IntelliJ IDEA",
		macApps: []string{"IntelliJ IDEA", "IntelliJ IDEA CE", "IntelliJ IDEA Ultimate"},
		winRelPaths: []string{
			`Programs\IntelliJ IDEA\bin\idea64.exe`,
			`Programs\IntelliJ IDEA Community Edition\bin\idea64.exe`,
			`Programs\IntelliJ IDEA Ultimate\bin\idea64.exe`,
			`JetBrains\Toolbox\scripts\idea.cmd`,
		},
		bins: []string{"idea"},
	},
	{
		id:      "goland",
		label:   "GoLand",
		macApps: []string{"GoLand"},
		winRelPaths: []string{
			`Programs\GoLand\bin\goland64.exe`,
			`JetBrains\Toolbox\scripts\goland.cmd`,
		},
		bins: []string{"goland"},
	},
	{
		id:      "pycharm",
		label:   "PyCharm",
		macApps: []string{"PyCharm", "PyCharm CE", "PyCharm Professional", "PyCharm Community Edition"},
		winRelPaths: []string{
			`Programs\PyCharm\bin\pycharm64.exe`,
			`Programs\PyCharm Community Edition\bin\pycharm64.exe`,
			`Programs\PyCharm Professional\bin\pycharm64.exe`,
			`JetBrains\Toolbox\scripts\pycharm.cmd`,
		},
		bins: []string{"pycharm"},
	},
	{
		id:      "webstorm",
		label:   "WebStorm",
		macApps: []string{"WebStorm"},
		winRelPaths: []string{
			`Programs\WebStorm\bin\webstorm64.exe`,
			`JetBrains\Toolbox\scripts\webstorm.cmd`,
		},
		bins: []string{"webstorm"},
	},
	{
		id:      "rustrover",
		label:   "RustRover",
		macApps: []string{"RustRover"},
		winRelPaths: []string{
			`Programs\RustRover\bin\rustrover64.exe`,
			`JetBrains\Toolbox\scripts\rustrover.cmd`,
		},
		bins: []string{"rustrover"},
	},
	{
		id:      "clion",
		label:   "CLion",
		macApps: []string{"CLion"},
		winRelPaths: []string{
			`Programs\CLion\bin\clion64.exe`,
			`JetBrains\Toolbox\scripts\clion.cmd`,
		},
		bins: []string{"clion"},
	},
	{
		id:      "rider",
		label:   "Rider",
		macApps: []string{"Rider"},
		winRelPaths: []string{
			`Programs\Rider\bin\rider64.exe`,
			`JetBrains\Toolbox\scripts\rider.cmd`,
		},
		bins: []string{"rider"},
	},
	{
		id:      "phpstorm",
		label:   "PhpStorm",
		macApps: []string{"PhpStorm"},
		winRelPaths: []string{
			`Programs\PhpStorm\bin\phpstorm64.exe`,
			`JetBrains\Toolbox\scripts\phpstorm.cmd`,
		},
		bins: []string{"phpstorm"},
	},
	{
		id:      "rubymine",
		label:   "RubyMine",
		macApps: []string{"RubyMine"},
		winRelPaths: []string{
			`Programs\RubyMine\bin\rubymine64.exe`,
			`JetBrains\Toolbox\scripts\rubymine.cmd`,
		},
		bins: []string{"rubymine"},
	},
	{
		id:      "datagrip",
		label:   "DataGrip",
		macApps: []string{"DataGrip"},
		winRelPaths: []string{
			`Programs\DataGrip\bin\datagrip64.exe`,
			`JetBrains\Toolbox\scripts\datagrip.cmd`,
		},
		bins: []string{"datagrip"},
	},
	{
		id:      "androidstudio",
		label:   "Android Studio",
		macApps: []string{"Android Studio"},
		winRelPaths: []string{
			`Android\Android Studio\bin\studio64.exe`,
			`Programs\Android Studio\bin\studio64.exe`,
			`JetBrains\Toolbox\scripts\studio.cmd`,
		},
		bins: []string{"studio"},
	},
	{
		id:      "fleet",
		label:   "Fleet",
		macApps: []string{"Fleet"},
		winRelPaths: []string{
			`Programs\Fleet\Fleet.exe`,
			`JetBrains\Toolbox\scripts\fleet.cmd`,
		},
		bins: []string{"fleet"},
	},
}

const customEditorChoice = "__custom__"

func findEditorPreset(id string) (editorPreset, bool) {
	for _, p := range externalEditorPresets {
		if p.id == id {
			return p, true
		}
	}
	return editorPreset{}, false
}

func isCustomEditorValue(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	_, ok := findEditorPreset(value)
	return !ok
}

func splitEditorCommand(raw string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inToken := false
	var quote byte
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
			inToken = true
		case ' ', '\t', '\r', '\n':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, errors.New("命令引号未闭合")
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

func expandEditorArgs(extraArgs []string, targetPath string) []string {
	out := make([]string, 0, len(extraArgs)+1)
	replaced := false
	for _, arg := range extraArgs {
		if strings.Contains(arg, "{path}") {
			out = append(out, strings.ReplaceAll(arg, "{path}", targetPath))
			replaced = true
		} else {
			out = append(out, arg)
		}
	}
	if !replaced {
		out = append(out, targetPath)
	}
	return out
}

func cleanEditorExecutableName(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	// Handle both POSIX and Windows separators regardless of host OS.
	idx := strings.LastIndexAny(token, `/\`)
	base := token
	if idx >= 0 {
		base = token[idx+1:]
	}
	if base == "" || base == "." {
		return token
	}
	lower := strings.ToLower(base)
	for _, suffix := range []string{".app", ".exe", ".cmd", ".bat"} {
		if strings.HasSuffix(lower, suffix) && len(base) > len(suffix) {
			return base[:len(base)-len(suffix)]
		}
	}
	return base
}

func editorDisplayName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return tr("系统默认")
	}
	if p, ok := findEditorPreset(value); ok {
		return p.label
	}
	// Preserve unquoted paths containing spaces (e.g. "/Applications/Sublime Text.app").
	if strings.HasSuffix(strings.ToLower(value), ".app") && !strings.HasPrefix(value, "\"") && !strings.HasPrefix(value, "'") {
		return cleanEditorExecutableName(value)
	}
	if argv, err := splitEditorCommand(value); err == nil && len(argv) > 0 {
		// If the entire string looks like an unquoted Windows/macOS path with spaces and an executable suffix,
		// prefer the full string's basename over the first space-split segment.
		lower := strings.ToLower(value)
		if strings.ContainsAny(value, `/\`) && (strings.HasSuffix(lower, ".exe") || strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat")) {
			return cleanEditorExecutableName(value)
		}
		return cleanEditorExecutableName(argv[0])
	}
	return cleanEditorExecutableName(value)
}

func editorMenuOptions(installed []string, probed bool, current string) []configOption {
	opts := make([]configOption, 0, len(externalEditorPresets)+2)
	opts = append(opts, configOption{"", "系统默认"})
	for _, p := range externalEditorPresets {
		if !probed || slices.Contains(installed, p.id) || current == p.id {
			opts = append(opts, configOption{p.id, p.label})
		}
	}
	opts = append(opts, configOption{customEditorChoice, "自定义…"})
	return opts
}

type editorLaunchPlan struct {
	bin              string
	args             []string
	resolvedBin      string
	windowsShellOpen bool
	isLauncher       bool
}

func isWindowsBatchFile(p string) bool {
	lower := strings.ToLower(strings.TrimSpace(p))
	return strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat")
}

func makeEditorLaunchPlan(goos, bin string, args []string) editorLaunchPlan {
	if goos == "windows" && isWindowsBatchFile(bin) {
		// Using "call" avoids cmd.exe /c stripping outer quotes when both the script path and an argument are quoted.
		cmdArgs := make([]string, 0, len(args)+4)
		cmdArgs = append(cmdArgs, "/d", "/c", "call", bin)
		cmdArgs = append(cmdArgs, args...)
		return editorLaunchPlan{bin: "cmd.exe", args: cmdArgs, resolvedBin: bin, isLauncher: true}
	}
	return editorLaunchPlan{bin: bin, args: args, resolvedBin: bin}
}

func macEditorRoots(home string) []string {
	roots := []string{"/Applications"}
	if home != "" {
		roots = append(roots,
			path.Join(home, "Applications"),
			path.Join(home, "Applications", "JetBrains Toolbox"),
		)
	}
	return roots
}

func windowsEditorRoots(envFn func(string) string) []string {
	if envFn == nil {
		return nil
	}
	var roots []string
	for _, key := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
		val := strings.TrimSpace(envFn(key))
		if val == "" {
			continue
		}
		if !slices.ContainsFunc(roots, func(existing string) bool { return strings.EqualFold(existing, val) }) {
			roots = append(roots, val)
		}
	}
	return roots
}

func joinWindowsPath(root, rel string) string {
	return strings.TrimRight(root, `\/`) + `\` + strings.TrimLeft(rel, `\/`)
}

func resolvePresetEditor(
	goos, home string,
	p editorPreset,
	targetPath string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) (editorLaunchPlan, bool) {
	if goos == "darwin" {
		for _, appName := range p.macApps {
			for _, root := range macEditorRoots(home) {
				appPath := path.Join(root, appName+".app")
				if _, err := statFn(appPath); err == nil {
					return editorLaunchPlan{bin: "open", args: []string{"-a", appPath, targetPath}, resolvedBin: appPath, isLauncher: true}, true
				}
			}
		}
	}
	if goos == "windows" {
		for _, root := range windowsEditorRoots(envFn) {
			for _, rel := range p.winRelPaths {
				exePath := joinWindowsPath(root, rel)
				if info, err := statFn(exePath); err == nil && !info.IsDir() {
					if wslArgs, ok := resolveWindowsWSLEditorArgs(p.id, targetPath); ok {
						return makeEditorLaunchPlan(goos, exePath, wslArgs), true
					}
					return makeEditorLaunchPlan(goos, exePath, []string{targetPath}), true
				}
			}
		}
	}
	for _, bin := range p.bins {
		if binPath, err := lookPathFn(bin); err == nil {
			if goos == "windows" {
				if wslArgs, ok := resolveWindowsWSLEditorArgs(p.id, targetPath); ok {
					return makeEditorLaunchPlan(goos, binPath, wslArgs), true
				}
			}
			return makeEditorLaunchPlan(goos, binPath, []string{targetPath}), true
		}
	}
	return editorLaunchPlan{}, false
}

func detectInstalledEditors(
	goos, home string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) []string {
	installed := make([]string, 0, len(externalEditorPresets))
	for _, p := range externalEditorPresets {
		if _, ok := resolvePresetEditor(goos, home, p, "target", envFn, statFn, lookPathFn); ok {
			installed = append(installed, p.id)
		}
	}
	return installed
}

func resolveEditorLaunch(
	goos, home, editor, targetPath string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) (editorLaunchPlan, error) {
	return resolveEditorLaunchEnv(goos, home, editor, targetPath, os.Getenv, statFn, lookPathFn)
}

func resolveEditorLaunchEnv(
	goos, home, editor, targetPath string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) (editorLaunchPlan, error) {
	editor = strings.TrimSpace(editor)
	if editor == "" {
		switch goos {
		case "darwin":
			return editorLaunchPlan{bin: "open", args: []string{targetPath}, isLauncher: true}, nil
		case "windows":
			return editorLaunchPlan{windowsShellOpen: true}, nil
		default:
			return editorLaunchPlan{bin: "xdg-open", args: []string{targetPath}, isLauncher: true}, nil
		}
	}
	if p, ok := findEditorPreset(editor); ok {
		if plan, found := resolvePresetEditor(goos, home, p, targetPath, envFn, statFn, lookPathFn); found {
			return plan, nil
		}
		return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认编辑器", p.label)
	}
	// First try the whole string verbatim so unquoted paths containing spaces
	// (e.g. "/Applications/Sublime Text.app" or "C:\Program Files\My Editor\editor.exe") work directly.
	if goos == "darwin" && strings.HasSuffix(strings.ToLower(editor), ".app") {
		if _, err := statFn(editor); err == nil {
			return editorLaunchPlan{bin: "open", args: []string{"-a", editor, targetPath}, resolvedBin: editor, isLauncher: true}, nil
		}
	}
	if strings.ContainsAny(editor, `/\`) {
		if info, err := statFn(editor); err == nil && !info.IsDir() {
			return makeEditorLaunchPlan(goos, editor, []string{targetPath}), nil
		}
	}

	argv, err := splitEditorCommand(editor)
	if err != nil {
		return editorLaunchPlan{}, err
	}
	if len(argv) == 0 {
		return editorLaunchPlan{}, fmt.Errorf("未找到编辑器命令：%s", editor)
	}
	cmdName := argv[0]
	extraArgs := argv[1:]
	if goos == "darwin" && strings.HasSuffix(strings.ToLower(cmdName), ".app") {
		if _, err := statFn(cmdName); err == nil {
			if len(extraArgs) == 0 {
				return editorLaunchPlan{bin: "open", args: []string{"-a", cmdName, targetPath}, resolvedBin: cmdName, isLauncher: true}, nil
			}
			openArgs := []string{"-a", cmdName}
			hasPlaceholder := slices.ContainsFunc(extraArgs, func(a string) bool { return strings.Contains(a, "{path}") })
			if hasPlaceholder {
				openArgs = append(openArgs, "--args")
				openArgs = append(openArgs, expandEditorArgs(extraArgs, targetPath)...)
			} else {
				openArgs = append(openArgs, targetPath, "--args")
				openArgs = append(openArgs, extraArgs...)
			}
			return editorLaunchPlan{bin: "open", args: openArgs, resolvedBin: cmdName, isLauncher: true}, nil
		}
		return editorLaunchPlan{}, fmt.Errorf("未找到编辑器应用：%s", cmdName)
	}
	finalArgs := expandEditorArgs(extraArgs, targetPath)
	if strings.ContainsAny(cmdName, `/\`) {
		if info, err := statFn(cmdName); err == nil && !info.IsDir() {
			return makeEditorLaunchPlan(goos, cmdName, finalArgs), nil
		}
		return editorLaunchPlan{}, fmt.Errorf("未找到编辑器：%s", cmdName)
	}
	if binPath, err := lookPathFn(cmdName); err == nil {
		return makeEditorLaunchPlan(goos, binPath, finalArgs), nil
	}
	return editorLaunchPlan{}, fmt.Errorf("未找到编辑器命令：%s", cmdName)
}

func validateCustomEditor(
	goos, home, raw string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) (resolvedHint, errMsg string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	plan, err := resolveEditorLaunchEnv(goos, home, trimmed, "target", envFn, statFn, lookPathFn)
	if err != nil {
		return "", err.Error()
	}
	if plan.resolvedBin != "" && plan.resolvedBin != trimmed {
		return plan.resolvedBin, ""
	}
	return "", ""
}

const (
	editorEarlyExitWindow = 2 * time.Second
	editorStderrWaitDelay = 250 * time.Millisecond
)

func startAndReapEditor(cmd *exec.Cmd, isLauncher bool, onAsyncErr func(error)) error {
	stderr := &limitedBuffer{limit: 4096}
	cmd.Stderr = stderr
	// Avoid hanging cmd.Wait() if a spawned grandchild inherits stderr and stays open.
	cmd.WaitDelay = editorStderrWaitDelay
	hideConsoleWindow(cmd)
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		err := cmd.Wait()
		if err == nil || errors.Is(err, exec.ErrWaitDelay) || onAsyncErr == nil {
			return
		}
		// Launchers (open / xdg-open) exit quickly; any non-zero exit means launching failed.
		// Direct editor binaries may exit non-zero much later (e.g. terminated by user);
		// only surface immediate startup failures.
		if !isLauncher && time.Since(started) >= editorEarlyExitWindow {
			return
		}
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			onAsyncErr(fmt.Errorf("%v: %s", err, msg))
		} else {
			onAsyncErr(err)
		}
	}()
	return nil
}

func openWithConfiguredEditor(targetPath, editor string, onAsyncErr func(error)) error {
	home, _ := os.UserHomeDir()
	plan, err := resolveEditorLaunch(runtime.GOOS, home, editor, targetPath, os.Stat, exec.LookPath)
	if err != nil {
		return err
	}
	if plan.windowsShellOpen {
		return openWithWindowsDefaultApp(targetPath)
	}
	cmd := exec.Command(plan.bin, plan.args...)
	return startAndReapEditor(cmd, plan.isLauncher, onAsyncErr)
}

func (a *app) probeInstalledEditors() {
	if a.editorProbe.probing {
		return
	}
	a.editorProbe.probing = true
	a.editorProbe.seq++
	seq := a.editorProbe.seq
	go func() {
		home, _ := os.UserHomeDir()
		installed := detectInstalledEditors(runtime.GOOS, home, os.Getenv, os.Stat, exec.LookPath)
		a.post(func() {
			if a.closed || a.editorProbe.seq != seq {
				return
			}
			a.editorProbe.probing = false
			a.editorProbe.probed = true
			a.editorProbe.installed = installed
			a.editorProbe.gen++
			a.updateWindowPage()
		})
	}()
}

func (a *app) openInEditor(targetPath string) error {
	if _, err := os.Stat(targetPath); err != nil {
		return err
	}
	return openWithConfiguredEditor(targetPath, a.externalEditor, func(err error) {
		a.post(func() {
			a.setBanner(trimMsg(err.Error()), "")
		})
	})
}

func (a *app) openEditorMenuLabel() string {
	return a.openEditorMenuLabelForContext(true)
}

func (a *app) openEditorMenuLabelForContext(inWorktree bool) string {
	if strings.TrimSpace(a.externalEditor) == "" {
		if !inWorktree {
			return tr("使用默认编辑器打开工作区文件")
		}
		return tr("使用默认编辑器打开")
	}
	if !inWorktree {
		return fmt.Sprintf(tr("在 %s 中打开工作区文件"), editorDisplayName(a.externalEditor))
	}
	return fmt.Sprintf(tr("在 %s 中打开"), editorDisplayName(a.externalEditor))
}

func (a *app) applyCustomEditorPath(raw string) {
	trimmed := strings.TrimSpace(raw)
	a.editorPathDraft = trimmed
	a.externalEditor = trimmed
	if trimmed == "" {
		a.settings.customEditor = false
	} else {
		a.settings.customEditor = isCustomEditorValue(trimmed)
	}
	if !a.settingsHasUnsavedEdits() {
		a.settings.confirmClose = false
	}
	a.updateWindowPage()
}

func (a *app) pickEditorApp() {
	if a.picking || a.win == nil {
		return
	}
	a.picking = true
	win := a.win
	go func() {
		paths, err := openEditorDialog(win)
		a.post(func() {
			a.picking = false
			if err != nil {
				a.setBanner(trimMsg(err.Error()), "")
				return
			}
			if len(paths) == 0 {
				return
			}
			a.applyCustomEditorPath(paths[0])
		})
	}()
}

func (a *app) validateEditorDraft(raw string) (resolvedHint, errMsg string) {
	if a.editorProbe.cachedDraftValid && a.editorProbe.cachedDraftRaw == raw && a.editorProbe.cachedDraftGen == a.editorProbe.gen {
		return a.editorProbe.cachedDraftHint, a.editorProbe.cachedDraftErr
	}
	home, _ := os.UserHomeDir()
	hint, errMsg := validateCustomEditor(runtime.GOOS, home, raw, os.Getenv, os.Stat, exec.LookPath)
	a.editorProbe.cachedDraftValid = true
	a.editorProbe.cachedDraftRaw = raw
	a.editorProbe.cachedDraftGen = a.editorProbe.gen
	a.editorProbe.cachedDraftHint = hint
	a.editorProbe.cachedDraftErr = errMsg
	return hint, errMsg
}

func (a *app) editorSettingsRows() []func() {
	customActive := a.settings.customEditor || isCustomEditorValue(a.externalEditor)
	selected := a.externalEditor
	if customActive {
		selected = customEditorChoice
	}
	rows := []func(){
		func() {
			missingPreset := !customActive && a.externalEditor != "" && a.editorProbe.probed && !slices.Contains(a.editorProbe.installed, a.externalEditor)
			settingsRow("settings-default-editor", func() {
				settingsName("默认编辑器")
				if missingPreset {
					ui.Text(tr("未在本机找到")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
				}
			}, func() {
				settingsChoice("settings-default-editor-menu", "默认编辑器", selected,
					editorMenuOptions(a.editorProbe.installed, a.editorProbe.probed, a.externalEditor),
					func(v string) {
						if v == customEditorChoice {
							a.settings.customEditor = true
							if isCustomEditorValue(a.externalEditor) {
								a.editorPathDraft = a.externalEditor
							}
							a.updateWindowPage()
							return
						}
						a.settings.customEditor = false
						a.externalEditor = v
						a.editorPathDraft = ""
						a.updateWindowPage()
					})
			})
		},
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if customActive {
		rows = append(rows, func() {
			resolvedHint, customErr := a.validateEditorDraft(a.editorPathDraft)
			ui.Column().Key("settings-editor-custom").Style(s.Width(s.Fill), s.Padding(11, 16), s.Gap(8)).Children(func() {
				settingsName("自定义编辑器")
				ui.Row().Key("settings-editor-custom-input").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.editorPathDraft in a *ui.Signal and pass it
					input := ui.TextInput(draftSignal(&a.editorPathDraft)).
						Placeholder(tr("输入应用路径或命令，例如 /Applications/Zed.app 或 code")).Key("value").
						Label(tr("自定义编辑器")).
						Invalid(customErr != "").
						Style(s.Grow(1), s.MinWidth(0))
					input.OnShortcut(0, ui.KeyEnter, func() {
						a.applyCustomEditorPath(a.editorPathDraft)
					})
					ui.Button(tr("选择…")).Key("settings-editor-browse").Style(s.NoShrink(true)).Disabled(a.picking).OnClick(func() {
						a.pickEditorApp()
					})
					ui.Button(tr("应用")).Key("settings-editor-apply").Style(s.NoShrink(true)).
						Disabled(strings.TrimSpace(a.editorPathDraft) == a.externalEditor).OnClick(func() {
						a.applyCustomEditorPath(a.editorPathDraft)
					})
				})
				if customErr != "" {
					ui.Text(trMessage(customErr)).Key("settings-editor-custom-err").
						Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.SingleLine(true)).Tooltip(trMessage(customErr))
				} else if resolvedHint != "" {
					ui.Text(resolvedHint).Key("settings-editor-custom-resolved").
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(resolvedHint)
				}
			})
		})
	}
	return rows
}
