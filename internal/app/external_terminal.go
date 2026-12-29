package app

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type terminalPreset struct {
	id          string
	label       string
	macApps     []string
	winRelPaths []string
	bins        []string
	supportsCmd bool
}

var externalTerminalPresets = []terminalPreset{
	{
		id:          "terminal",
		label:       "Terminal",
		macApps:     []string{"Terminal"},
		supportsCmd: true,
	},
	{
		id:          "iterm2",
		label:       "iTerm2",
		macApps:     []string{"iTerm", "iTerm2"},
		supportsCmd: true,
	},
	{
		id:          "ghostty",
		label:       "Ghostty",
		macApps:     []string{"Ghostty"},
		bins:        []string{"ghostty"},
		supportsCmd: true,
	},
	{
		id:          "wezterm",
		label:       "WezTerm",
		macApps:     []string{"WezTerm"},
		winRelPaths: []string{`WezTerm\wezterm-gui.exe`, `WezTerm\wezterm.exe`},
		bins:        []string{"wezterm"},
		supportsCmd: true,
	},
	{
		id:          "kitty",
		label:       "Kitty",
		macApps:     []string{"kitty", "Kitty"},
		bins:        []string{"kitty"},
		supportsCmd: true,
	},
	{
		id:          "alacritty",
		label:       "Alacritty",
		macApps:     []string{"Alacritty"},
		winRelPaths: []string{`Alacritty\alacritty.exe`},
		bins:        []string{"alacritty"},
		supportsCmd: true,
	},
	{
		id:          "rio",
		label:       "Rio",
		macApps:     []string{"Rio"},
		winRelPaths: []string{`Rio\rio.exe`},
		bins:        []string{"rio"},
		supportsCmd: true,
	},
	{
		id:          "warp",
		label:       "Warp",
		macApps:     []string{"Warp"},
		bins:        []string{"warp-terminal"},
		supportsCmd: false,
	},
	{
		id:          "tabby",
		label:       "Tabby",
		macApps:     []string{"Tabby"},
		winRelPaths: []string{`Programs\Tabby\Tabby.exe`, `Tabby\Tabby.exe`},
		bins:        []string{"tabby"},
		supportsCmd: false,
	},
	{
		id:          "hyper",
		label:       "Hyper",
		macApps:     []string{"Hyper"},
		winRelPaths: []string{`Programs\Hyper\Hyper.exe`, `Hyper\Hyper.exe`},
		bins:        []string{"hyper"},
		supportsCmd: false,
	},
	{
		id:          "wave",
		label:       "Wave",
		macApps:     []string{"Wave"},
		supportsCmd: false,
	},
	{
		id:          "wt",
		label:       "Windows Terminal",
		winRelPaths: []string{`Microsoft\WindowsApps\wt.exe`},
		bins:        []string{"wt.exe", "wt"},
		supportsCmd: true,
	},
	{
		id:          "pwsh",
		label:       "PowerShell",
		bins:        []string{"pwsh.exe", "powershell.exe"},
		supportsCmd: true,
	},
	{
		id:          "gnome-terminal",
		label:       "GNOME Terminal",
		bins:        []string{"gnome-terminal"},
		supportsCmd: true,
	},
	{
		id:          "konsole",
		label:       "Konsole",
		bins:        []string{"konsole"},
		supportsCmd: true,
	},
	{
		id:          "xfce4-terminal",
		label:       "Xfce Terminal",
		bins:        []string{"xfce4-terminal"},
		supportsCmd: true,
	},
	{
		id:          "foot",
		label:       "Foot",
		bins:        []string{"foot"},
		supportsCmd: true,
	},
	{
		id:          "tilix",
		label:       "Tilix",
		bins:        []string{"tilix"},
		supportsCmd: true,
	},
}

type cliAgentPreset struct {
	id    string
	label string
	bins  []string
}

var externalCLIAgentPresets = []cliAgentPreset{
	{id: "codex", label: "Codex", bins: []string{"codex"}},
	{id: "claude", label: "Claude Code", bins: []string{"claude"}},
	{id: "agy", label: "Antigravity CLI", bins: []string{"agy"}},
	{id: "grok", label: "Grok Build", bins: []string{"grok"}},
	{id: "gemini", label: "Gemini CLI", bins: []string{"gemini"}},
	{id: "cursor-cli", label: "Cursor CLI", bins: []string{"cursor-agent"}},
	{id: "copilot", label: "GitHub Copilot CLI", bins: []string{"copilot"}},
	{id: "kiro", label: "Kiro CLI", bins: []string{"kiro-cli"}},
	{id: "opencode", label: "OpenCode", bins: []string{"opencode"}},
	{id: "amp", label: "Amp", bins: []string{"amp"}},
	{id: "droid", label: "Droid", bins: []string{"droid"}},
	{id: "goose", label: "Goose", bins: []string{"goose"}},
	{id: "kilo", label: "Kilo CLI", bins: []string{"kilo", "kilocode"}},
	{id: "crush", label: "Crush", bins: []string{"crush"}},
	{id: "cline", label: "Cline", bins: []string{"cline"}},
	{id: "qwen", label: "Qwen Code", bins: []string{"qwen"}},
	{id: "kimi", label: "Kimi CLI", bins: []string{"kimi"}},
	{id: "aider", label: "Aider", bins: []string{"aider"}},
}

const customCLIAgentChoice = "__custom__"

func findTerminalPreset(id string) (terminalPreset, bool) {
	for _, p := range externalTerminalPresets {
		if p.id == id {
			return p, true
		}
	}
	return terminalPreset{}, false
}

func findCLIAgentPreset(id string) (cliAgentPreset, bool) {
	for _, p := range externalCLIAgentPresets {
		if p.id == id {
			return p, true
		}
	}
	return cliAgentPreset{}, false
}

func isCustomCLIAgentValue(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	_, ok := findCLIAgentPreset(value)
	return !ok
}

func terminalDisplayName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return tr("系统默认")
	}
	if p, ok := findTerminalPreset(value); ok {
		return p.label
	}
	return cleanEditorExecutableName(value)
}

func cliAgentDisplayName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return tr("关闭")
	}
	if p, ok := findCLIAgentPreset(value); ok {
		return p.label
	}
	if argv, err := splitEditorCommand(value); err == nil && len(argv) > 0 {
		return cleanEditorExecutableName(argv[0])
	}
	return cleanEditorExecutableName(value)
}

func terminalMenuOptions(installed []string, probed bool, current string) []configOption {
	opts := make([]configOption, 0, len(externalTerminalPresets)+1)
	opts = append(opts, configOption{"", "系统默认"})
	for _, p := range externalTerminalPresets {
		if !probed || slices.Contains(installed, p.id) || current == p.id {
			opts = append(opts, configOption{p.id, p.label})
		}
	}
	return opts
}

func cliAgentMenuOptions(installed []string, probed bool, current string) []configOption {
	opts := make([]configOption, 0, len(externalCLIAgentPresets)+2)
	opts = append(opts, configOption{"", "关闭"})
	for _, p := range externalCLIAgentPresets {
		if !probed || slices.Contains(installed, p.id) || current == p.id {
			opts = append(opts, configOption{p.id, p.label})
		}
	}
	opts = append(opts, configOption{customCLIAgentChoice, "自定义…"})
	return opts
}

// commonCLIBinDirs returns well-known user bin directories that GUI apps
// often miss in their minimal inherited PATH.
func commonCLIBinDirs(goos, home string, envFn func(string) string) []string {
	if goos == "windows" {
		var dirs []string
		if home != "" {
			dirs = append(dirs,
				joinWindowsPath(home, `.grok\bin`),
				joinWindowsPath(home, `.local\bin`),
				joinWindowsPath(home, `.cursor\bin`),
				joinWindowsPath(home, `.opencode\bin`),
				joinWindowsPath(home, `.bun\bin`),
				joinWindowsPath(home, `.cargo\bin`),
			)
		}
		if envFn != nil {
			if appData := strings.TrimSpace(envFn("APPDATA")); appData != "" {
				dirs = append(dirs, joinWindowsPath(appData, `npm`))
			}
			if localAppData := strings.TrimSpace(envFn("LOCALAPPDATA")); localAppData != "" {
				dirs = append(dirs, joinWindowsPath(localAppData, `Volta\bin`))
			}
		}
		return dirs
	}
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home != "" {
		dirs = append(dirs,
			path.Join(home, ".local", "bin"),
			path.Join(home, ".grok", "bin"),
			path.Join(home, ".cursor", "bin"),
			path.Join(home, ".opencode", "bin"),
			path.Join(home, ".claude", "local"),
			path.Join(home, ".npm-global", "bin"),
			path.Join(home, ".bun", "bin"),
			path.Join(home, ".volta", "bin"),
			path.Join(home, ".asdf", "shims"),
			path.Join(home, ".mise", "shims"),
			path.Join(home, ".local", "share", "mise", "shims"),
			path.Join(home, ".cargo", "bin"),
			path.Join(home, "go", "bin"),
		)
	}
	return dirs
}

func makeCLILookPath(goos, home string, envFn func(string) string, statFn func(string) (os.FileInfo, error), lookPathFn func(string) (string, error)) func(string) (string, error) {
	extraDirs := commonCLIBinDirs(goos, home, envFn)
	return func(name string) (string, error) {
		if lookPathFn != nil {
			if p, err := lookPathFn(name); err == nil {
				return p, nil
			}
		}
		if statFn != nil {
			for _, dir := range extraDirs {
				if goos == "windows" {
					cands := []string{name}
					if !strings.Contains(name, ".") {
						cands = []string{name + ".exe", name + ".cmd", name + ".bat", name}
					}
					for _, c := range cands {
						cand := joinWindowsPath(dir, c)
						if info, err := statFn(cand); err == nil && !info.IsDir() {
							return cand, nil
						}
					}
					continue
				}
				cand := path.Join(dir, name)
				if info, err := statFn(cand); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 && !info.IsDir() {
					return cand, nil
				}
			}
		}
		return "", fmt.Errorf("未找到命令：%s", name)
	}
}

func detectInstalledTerminals(
	goos, home string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) []string {
	cliLook := makeCLILookPath(goos, home, envFn, statFn, lookPathFn)
	installed := make([]string, 0, len(externalTerminalPresets))
	for _, p := range externalTerminalPresets {
		if goos == "darwin" {
			found := false
			for _, appName := range p.macApps {
				for _, root := range macEditorRoots(home) {
					if _, err := statFn(path.Join(root, appName+".app")); err == nil {
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if found {
				installed = append(installed, p.id)
				continue
			}
		}
		if goos == "windows" {
			found := false
			for _, root := range windowsEditorRoots(envFn) {
				for _, rel := range p.winRelPaths {
					exePath := joinWindowsPath(root, rel)
					if info, err := statFn(exePath); err == nil && !info.IsDir() {
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if found {
				installed = append(installed, p.id)
				continue
			}
		}
		for _, bin := range p.bins {
			if _, err := cliLook(bin); err == nil {
				installed = append(installed, p.id)
				break
			}
		}
	}
	return installed
}

func detectInstalledCLIAgents(
	goos, home string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) []string {
	cliLook := makeCLILookPath(goos, home, envFn, statFn, lookPathFn)
	installed := make([]string, 0, len(externalCLIAgentPresets))
	for _, p := range externalCLIAgentPresets {
		for _, bin := range p.bins {
			if _, err := cliLook(bin); err == nil {
				installed = append(installed, p.id)
				break
			}
		}
	}
	return installed
}

func resolveCLIAgentCommand(
	goos, home, agent string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) (argv []string, resolvedBin string, err error) {
	trimmed := strings.TrimSpace(agent)
	if trimmed == "" {
		return nil, "", nil
	}
	cliLook := makeCLILookPath(goos, home, envFn, statFn, lookPathFn)
	if p, ok := findCLIAgentPreset(trimmed); ok {
		for _, bin := range p.bins {
			if binPath, err := cliLook(bin); err == nil {
				return []string{binPath}, binPath, nil
			}
		}
		return nil, "", fmt.Errorf("未找到 %s，请在设置中检查默认 CLI Agent", p.label)
	}
	parts, err := splitEditorCommand(trimmed)
	if err != nil {
		return nil, "", err
	}
	if len(parts) == 0 {
		return nil, "", fmt.Errorf("未找到 CLI 命令：%s", trimmed)
	}
	cmdName := parts[0]
	if strings.ContainsAny(cmdName, `/\`) {
		if goos != "windows" && !path.IsAbs(cmdName) {
			cmdName, err = filepath.Abs(cmdName)
			if err != nil {
				return nil, "", err
			}
			parts[0] = cmdName
		}
		if info, err := statFn(cmdName); err == nil && !info.IsDir() && (goos == "windows" || info.Mode().Perm()&0111 != 0) {
			return parts, cmdName, nil
		}
		return nil, "", fmt.Errorf("未找到 CLI 命令：%s", cmdName)
	}
	if binPath, err := cliLook(cmdName); err == nil {
		out := append([]string{binPath}, parts[1:]...)
		return out, binPath, nil
	}
	return nil, "", fmt.Errorf("未找到 CLI 命令：%s", cmdName)
}

func validateCustomCLIAgent(
	goos, home, raw string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) (resolvedHint, errMsg string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	_, resolvedBin, err := resolveCLIAgentCommand(goos, home, trimmed, envFn, statFn, lookPathFn)
	if err != nil {
		return "", err.Error()
	}
	if resolvedBin != "" && resolvedBin != trimmed {
		return resolvedBin, ""
	}
	return "", ""
}

func shellQuotePOSIX(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func joinShellCommandPOSIX(argv []string) string {
	parts := make([]string, len(argv))
	for i, arg := range argv {
		parts[i] = shellQuotePOSIX(arg)
	}
	return strings.Join(parts, " ")
}

func powershellLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func windowsShellPlan(shell, dir string, argv []string) editorLaunchPlan {
	args := []string{"-NoExit", "-Command", "Set-Location -LiteralPath " + powershellLiteral(dir) + " -ErrorAction Stop"}
	if len(argv) > 0 {
		parts := make([]string, len(argv))
		for i, v := range argv {
			parts[i] = powershellLiteral(v)
		}
		args[2] += "; & " + strings.Join(parts, " ")
	}
	return editorLaunchPlan{bin: shell, args: args, resolvedBin: shell}
}

func windowsTerminalPlan(bin, dir string, argv []string) editorLaunchPlan {
	args := []string{"-d", dir}
	if len(argv) > 0 {
		shell := windowsShellPlan("powershell.exe", dir, argv)
		args = append(args, shell.bin)
		args = append(args, shell.args...)
	}
	// Windows Terminal treats semicolons as tab separators, even inside commands.
	for i, arg := range args {
		args[i] = strings.ReplaceAll(arg, ";", `\;`)
	}
	return editorLaunchPlan{bin: bin, args: args, resolvedBin: bin, isLauncher: true}
}

func findMacTerminalApp(home string, p terminalPreset, statFn func(string) (os.FileInfo, error)) (string, bool) {
	for _, appName := range p.macApps {
		for _, root := range macEditorRoots(home) {
			appPath := path.Join(root, appName+".app")
			if _, err := statFn(appPath); err == nil {
				return appPath, true
			}
		}
	}
	return "", false
}

func resolveTerminalLaunchEnv(
	goos, home, terminal, dir string,
	cliArgv []string,
	envFn func(string) string,
	statFn func(string) (os.FileInfo, error),
	lookPathFn func(string) (string, error),
) (editorLaunchPlan, error) {
	cliLook := makeCLILookPath(goos, home, envFn, statFn, lookPathFn)
	terminal = strings.TrimSpace(terminal)
	hasCmd := len(cliArgv) > 0

	if terminal == "" {
		switch goos {
		case "darwin":
			if !hasCmd {
				return editorLaunchPlan{bin: "open", args: []string{"-a", "Terminal", dir}, isLauncher: true}, nil
			}
			scriptCmd := "cd " + shellQuotePOSIX(dir) + " && " + joinShellCommandPOSIX(cliArgv)
			script := "tell application \"Terminal\"\nactivate\ndo script " + strconv.Quote(scriptCmd) + "\nend tell"
			return editorLaunchPlan{bin: "osascript", args: []string{"-e", script}, isLauncher: true}, nil
		case "windows":
			if !hasCmd {
				if bin, args, ok := resolveWindowsWSLTerminalCommand(dir, lookPathFn); ok {
					if bin == "cmd" && len(args) >= 4 {
						return editorLaunchPlan{bin: args[3], args: args[4:]}, nil
					}
					return editorLaunchPlan{bin: bin, args: args, resolvedBin: bin, isLauncher: true}, nil
				}
				return editorLaunchPlan{bin: "cmd.exe", args: []string{"/d"}}, nil
			}
			if wtPath, err := cliLook("wt.exe"); err == nil {
				return windowsTerminalPlan(wtPath, dir, cliArgv), nil
			}
			return windowsShellPlan("powershell.exe", dir, cliArgv), nil
		default:
			if envFn != nil {
				if envTerm := strings.TrimSpace(envFn("TERMINAL")); envTerm != "" {
					if binPath, err := cliLook(envTerm); err == nil {
						return buildGenericLinuxTerminalPlan(path.Base(envTerm), binPath, dir, cliArgv), nil
					}
				}
			}
			for _, name := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal", "alacritty", "xterm"} {
				if binPath, err := cliLook(name); err == nil {
					return buildGenericLinuxTerminalPlan(name, binPath, dir, cliArgv), nil
				}
			}
			return editorLaunchPlan{}, fmt.Errorf("未找到可用的终端应用")
		}
	}

	p, ok := findTerminalPreset(terminal)
	if !ok {
		return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", terminal)
	}

	// Fall back to system Terminal when the chosen emulator does not support
	// launching a command directly (e.g. Warp).
	if hasCmd && !p.supportsCmd {
		return resolveTerminalLaunchEnv(goos, home, "", dir, cliArgv, envFn, statFn, lookPathFn)
	}

	if goos == "darwin" {
		switch p.id {
		case "terminal":
			if !hasCmd {
				return editorLaunchPlan{bin: "open", args: []string{"-a", "Terminal", dir}, isLauncher: true}, nil
			}
			scriptCmd := "cd " + shellQuotePOSIX(dir) + " && " + joinShellCommandPOSIX(cliArgv)
			script := "tell application \"Terminal\"\nactivate\ndo script " + strconv.Quote(scriptCmd) + "\nend tell"
			return editorLaunchPlan{bin: "osascript", args: []string{"-e", script}, isLauncher: true}, nil
		case "iterm2":
			appPath, found := findMacTerminalApp(home, p, statFn)
			if !found {
				return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
			}
			if !hasCmd {
				return editorLaunchPlan{bin: "open", args: []string{"-a", appPath, dir}, resolvedBin: appPath, isLauncher: true}, nil
			}
			scriptCmd := "cd " + shellQuotePOSIX(dir) + " && " + joinShellCommandPOSIX(cliArgv)
			script := "tell application \"iTerm\"\nactivate\nset newWindow to (create window with default profile)\ntell current session of newWindow\nwrite text " + strconv.Quote(scriptCmd) + "\nend tell\nend tell"
			return editorLaunchPlan{bin: "osascript", args: []string{"-e", script}, resolvedBin: appPath, isLauncher: true}, nil
		case "ghostty":
			if binPath, err := cliLook("ghostty"); err == nil {
				args := []string{"--working-directory=" + dir}
				if hasCmd {
					args = append(args, "-e")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
			}
			if appPath, found := findMacTerminalApp(home, p, statFn); found {
				args := []string{"-na", appPath, "--args", "--working-directory=" + dir}
				if hasCmd {
					args = append(args, "-e")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: "open", args: args, resolvedBin: appPath, isLauncher: true}, nil
			}
			return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
		case "wezterm":
			if binPath, err := cliLook("wezterm"); err == nil {
				args := []string{"start", "--cwd", dir}
				if hasCmd {
					args = append(args, "--")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
			}
			if appPath, found := findMacTerminalApp(home, p, statFn); found {
				args := []string{"-na", appPath, "--args", "start", "--cwd", dir}
				if hasCmd {
					args = append(args, "--")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: "open", args: args, resolvedBin: appPath, isLauncher: true}, nil
			}
			return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
		case "kitty":
			if binPath, err := cliLook("kitty"); err == nil {
				args := []string{"--directory", dir}
				if hasCmd {
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
			}
			if appPath, found := findMacTerminalApp(home, p, statFn); found {
				args := []string{"-na", appPath, "--args", "--directory", dir}
				if hasCmd {
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: "open", args: args, resolvedBin: appPath, isLauncher: true}, nil
			}
			return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
		case "alacritty":
			if binPath, err := cliLook("alacritty"); err == nil {
				args := []string{"--working-directory", dir}
				if hasCmd {
					args = append(args, "-e")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
			}
			if appPath, found := findMacTerminalApp(home, p, statFn); found {
				args := []string{"-na", appPath, "--args", "--working-directory", dir}
				if hasCmd {
					args = append(args, "-e")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: "open", args: args, resolvedBin: appPath, isLauncher: true}, nil
			}
			return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
		case "rio":
			if binPath, err := cliLook("rio"); err == nil {
				args := []string{"--working-dir", dir}
				if hasCmd {
					args = append(args, "-e")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
			}
			if appPath, found := findMacTerminalApp(home, p, statFn); found {
				args := []string{"-na", appPath, "--args", "--working-dir", dir}
				if hasCmd {
					args = append(args, "-e")
					args = append(args, cliArgv...)
				}
				return editorLaunchPlan{bin: "open", args: args, resolvedBin: appPath, isLauncher: true}, nil
			}
			return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
		case "warp", "tabby", "hyper", "wave":
			if appPath, found := findMacTerminalApp(home, p, statFn); found {
				return editorLaunchPlan{bin: "open", args: []string{"-a", appPath, dir}, resolvedBin: appPath, isLauncher: true}, nil
			}
			return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
		}
	}

	if goos == "windows" {
		resolveWinBin := func() (string, bool) {
			for _, root := range windowsEditorRoots(envFn) {
				for _, rel := range p.winRelPaths {
					exePath := joinWindowsPath(root, rel)
					if info, err := statFn(exePath); err == nil && !info.IsDir() {
						return exePath, true
					}
				}
			}
			for _, bin := range p.bins {
				if binPath, err := cliLook(bin); err == nil {
					return binPath, true
				}
			}
			return "", false
		}
		binPath, found := resolveWinBin()
		if !found {
			return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
		}
		switch p.id {
		case "wt":
			return windowsTerminalPlan(binPath, dir, cliArgv), nil
		case "wezterm":
			args := []string{"start", "--cwd", dir}
			if hasCmd {
				args = append(args, "--")
				args = append(args, cliArgv...)
			}
			return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
		case "alacritty":
			args := []string{"--working-directory", dir}
			if hasCmd {
				args = append(args, "-e")
				args = append(args, cliArgv...)
			}
			return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
		case "rio":
			args := []string{"--working-dir", dir}
			if hasCmd {
				args = append(args, "-e")
				args = append(args, cliArgv...)
			}
			return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}, nil
		case "pwsh":
			return windowsShellPlan(binPath, dir, cliArgv), nil
		case "tabby":
			return editorLaunchPlan{bin: binPath, args: []string{"open", dir}, resolvedBin: binPath}, nil
		case "hyper":
			return editorLaunchPlan{bin: binPath, args: []string{dir}, resolvedBin: binPath}, nil
		}
	}

	// Linux / generic preset binary
	for _, bin := range p.bins {
		if binPath, err := cliLook(bin); err == nil {
			return buildGenericLinuxTerminalPlan(p.id, binPath, dir, cliArgv), nil
		}
	}
	return editorLaunchPlan{}, fmt.Errorf("未找到 %s，请在设置中检查默认终端", p.label)
}

func buildGenericLinuxTerminalPlan(id, binPath, dir string, cliArgv []string) editorLaunchPlan {
	hasCmd := len(cliArgv) > 0
	switch id {
	case "ghostty":
		args := []string{"--working-directory=" + dir}
		if hasCmd {
			args = append(args, "-e")
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "wezterm":
		args := []string{"start", "--cwd", dir}
		if hasCmd {
			args = append(args, "--")
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "kitty":
		args := []string{"--directory", dir}
		if hasCmd {
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "alacritty":
		args := []string{"--working-directory", dir}
		if hasCmd {
			args = append(args, "-e")
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "gnome-terminal":
		args := []string{"--working-directory=" + dir}
		if hasCmd {
			args = append(args, "--")
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "konsole":
		args := []string{"--workdir", dir}
		if hasCmd {
			args = append(args, "-e")
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "rio":
		args := []string{"--working-dir", dir}
		if hasCmd {
			args = append(args, "-e")
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "xfce4-terminal":
		args := []string{"--working-directory=" + dir}
		if hasCmd {
			args = append(args, "-e", joinShellCommandPOSIX(cliArgv))
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "foot":
		args := []string{"--working-directory=" + dir}
		if hasCmd {
			args = append(args, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "tilix":
		args := []string{"--working-directory=" + dir}
		if hasCmd {
			args = append(args, "-e", joinShellCommandPOSIX(cliArgv))
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	case "tabby":
		return editorLaunchPlan{bin: binPath, args: []string{"open", dir}, resolvedBin: binPath}
	case "hyper":
		return editorLaunchPlan{bin: binPath, args: []string{dir}, resolvedBin: binPath}
	default:
		var args []string
		if hasCmd {
			args = append([]string{"-e"}, cliArgv...)
		}
		return editorLaunchPlan{bin: binPath, args: args, resolvedBin: binPath}
	}
}

func openWithConfiguredTerminal(dir, terminal, cliAgent string, onAsyncErr func(error)) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	home, _ := os.UserHomeDir()
	var cliArgv []string
	if strings.TrimSpace(cliAgent) != "" {
		cliArgv, _, err = resolveCLIAgentCommand(runtime.GOOS, home, cliAgent, os.Getenv, os.Stat, exec.LookPath)
		if err != nil {
			return err
		}
	}
	plan, err := resolveTerminalLaunchEnv(runtime.GOOS, home, terminal, abs, cliArgv, os.Getenv, os.Stat, exec.LookPath)
	if err != nil {
		return err
	}
	cmd := exec.Command(plan.bin, plan.args...)
	if runtime.GOOS == "windows" {
		switch strings.ToLower(filepath.Base(plan.bin)) {
		case "cmd.exe", "powershell.exe", "pwsh.exe", "wsl.exe":
			cmd.Dir = abs
			return startTerminalConsole(cmd)
		}
	}
	if runtime.GOOS == "linux" && plan.resolvedBin != "" {
		cmd.Dir = abs
	}
	return startAndReapEditor(cmd, plan.isLauncher, onAsyncErr)
}

func (a *app) probeInstalledTerminalsAndCLIs() {
	if a.terminalProbe.probing && a.cliAgentProbe.probing {
		return
	}
	if !a.terminalProbe.probing {
		a.terminalProbe.probing = true
		a.terminalProbe.seq++
		seq := a.terminalProbe.seq
		go func() {
			home, _ := os.UserHomeDir()
			installed := detectInstalledTerminals(runtime.GOOS, home, os.Getenv, os.Stat, exec.LookPath)
			a.post(func() {
				if a.closed || a.terminalProbe.seq != seq {
					return
				}
				a.terminalProbe.probing = false
				a.terminalProbe.probed = true
				a.terminalProbe.installed = installed
				a.terminalProbe.gen++
				a.updateWindowPage()
			})
		}()
	}
	if !a.cliAgentProbe.probing {
		a.cliAgentProbe.probing = true
		a.cliAgentProbe.seq++
		seq := a.cliAgentProbe.seq
		go func() {
			home, _ := os.UserHomeDir()
			installed := detectInstalledCLIAgents(runtime.GOOS, home, os.Getenv, os.Stat, exec.LookPath)
			a.post(func() {
				if a.closed || a.cliAgentProbe.seq != seq {
					return
				}
				a.cliAgentProbe.probing = false
				a.cliAgentProbe.probed = true
				a.cliAgentProbe.installed = installed
				a.cliAgentProbe.gen++
				a.updateWindowPage()
			})
		}()
	}
}

func (a *app) openInTerminal(dir string) error {
	return openWithConfiguredTerminal(dir, a.externalTerminal, "", func(err error) {
		a.post(func() {
			a.setBanner(trimMsg(err.Error()), dir)
		})
	})
}

func (a *app) openInCLIAgent(dir string) error {
	return openWithConfiguredTerminal(dir, a.externalTerminal, a.cliAgent, func(err error) {
		a.post(func() {
			a.setBanner(trimMsg(err.Error()), dir)
		})
	})
}

func (a *app) openTerminalMenuLabel() string {
	if strings.TrimSpace(a.externalTerminal) == "" {
		return tr("在终端中打开")
	}
	return fmt.Sprintf(tr("在 %s 中打开"), terminalDisplayName(a.externalTerminal))
}

func (a *app) openCLIAgentMenuLabel() string {
	agentName := cliAgentDisplayName(a.cliAgent)
	term := strings.TrimSpace(a.externalTerminal)
	if term != "" {
		if p, ok := findTerminalPreset(term); !ok || p.supportsCmd {
			return fmt.Sprintf(tr("使用 %s 打开 %s"), terminalDisplayName(term), agentName)
		}
	}
	return fmt.Sprintf(tr("使用终端打开 %s"), agentName)
}

func (a *app) applyCustomCLIAgent(raw string) {
	trimmed := strings.TrimSpace(raw)
	a.cliAgentDraft = trimmed
	a.cliAgent = trimmed
	if trimmed == "" {
		a.settings.customCLIAgent = false
	} else {
		a.settings.customCLIAgent = isCustomCLIAgentValue(trimmed)
	}
	if !a.settingsHasUnsavedEdits() {
		a.settings.confirmClose = false
	}
	a.updateWindowPage()
}

func (a *app) validateCLIAgentDraft(raw string) (resolvedHint, errMsg string) {
	if a.cliAgentProbe.cachedDraftValid && a.cliAgentProbe.cachedDraftRaw == raw && a.cliAgentProbe.cachedDraftGen == a.cliAgentProbe.gen {
		return a.cliAgentProbe.cachedDraftHint, a.cliAgentProbe.cachedDraftErr
	}
	home, _ := os.UserHomeDir()
	hint, errMsg := validateCustomCLIAgent(runtime.GOOS, home, raw, os.Getenv, os.Stat, exec.LookPath)
	a.cliAgentProbe.cachedDraftValid = true
	a.cliAgentProbe.cachedDraftRaw = raw
	a.cliAgentProbe.cachedDraftGen = a.cliAgentProbe.gen
	a.cliAgentProbe.cachedDraftHint = hint
	a.cliAgentProbe.cachedDraftErr = errMsg
	return hint, errMsg
}

func (a *app) terminalSettingsRows() []func() {
	return []func(){
		func() {
			missingPreset := a.externalTerminal != "" && a.terminalProbe.probed && !slices.Contains(a.terminalProbe.installed, a.externalTerminal)
			settingsRow("settings-default-terminal", func() {
				settingsName("默认终端")
				if missingPreset {
					ui.Text(tr("未在本机找到")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
				}
			}, func() {
				settingsChoice("settings-default-terminal-menu", "默认终端", a.externalTerminal,
					terminalMenuOptions(a.terminalProbe.installed, a.terminalProbe.probed, a.externalTerminal),
					func(v string) {
						a.externalTerminal = v
						a.updateWindowPage()
					})
			})
		},
	}
}

func (a *app) cliAgentSettingsRows() []func() {
	customActive := a.settings.customCLIAgent || isCustomCLIAgentValue(a.cliAgent)
	selected := a.cliAgent
	if customActive {
		selected = customCLIAgentChoice
	}
	rows := []func(){
		func() {
			missingPreset := !customActive && a.cliAgent != "" && a.cliAgentProbe.probed && !slices.Contains(a.cliAgentProbe.installed, a.cliAgent)
			settingsRow("settings-default-cli-agent", func() {
				settingsName("CLI Harness")

				if missingPreset {
					ui.Text(tr("未在本机找到")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
				}
			}, func() {
				settingsChoice("settings-default-cli-agent-menu", "CLI Harness", selected,
					cliAgentMenuOptions(a.cliAgentProbe.installed, a.cliAgentProbe.probed, a.cliAgent),
					func(v string) {
						if v == customCLIAgentChoice {
							a.settings.customCLIAgent = true
							if isCustomCLIAgentValue(a.cliAgent) {
								a.cliAgentDraft = a.cliAgent
							}
							a.updateWindowPage()
							return
						}
						a.settings.customCLIAgent = false
						a.cliAgent = v
						a.cliAgentDraft = ""
						a.updateWindowPage()
					})
			})
		},
	}
	if customActive {
		rows = append(rows, func() {
			resolvedHint, customErr := a.validateCLIAgentDraft(a.cliAgentDraft)
			ui.Column().Key("settings-cli-agent-custom").Style(s.Width(s.Fill), s.Padding(11, 16), s.Gap(8)).Children(func() {
				settingsName("自定义 CLI Harness")
				ui.Row().Key("settings-cli-agent-custom-input").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					input := ui.TextInput(draftSignal(&a.cliAgentDraft)).
						Placeholder(tr("输入命令及参数，例如 codex --full-auto 或 grok")).Key("value").
						Label(tr("自定义 CLI Harness")).
						Invalid(customErr != "").
						Style(s.Grow(1), s.MinWidth(0))
					input.OnShortcut(0, ui.KeyEnter, func() {
						a.applyCustomCLIAgent(a.cliAgentDraft)
					})
					ui.Button(tr("应用")).Key("settings-cli-agent-apply").Style(s.NoShrink(true)).
						Disabled(strings.TrimSpace(a.cliAgentDraft) == a.cliAgent).OnClick(func() {
						a.applyCustomCLIAgent(a.cliAgentDraft)
					})
				})
				if customErr != "" {
					ui.Text(trMessage(customErr)).Key("settings-cli-agent-custom-err").
						Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.SingleLine(true)).Tooltip(trMessage(customErr))
				} else if resolvedHint != "" {
					ui.Text(resolvedHint).Key("settings-cli-agent-custom-resolved").
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(resolvedHint)
				}
			})
		})
	}
	return rows
}
