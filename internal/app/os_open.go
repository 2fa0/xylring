package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func revealInFileManager(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-R", path).Start()
	case "windows":
		return exec.Command("explorer", "/select,", path).Start()
	default:
		if info.IsDir() {
			return exec.Command("xdg-open", path).Start()
		}
		return exec.Command("xdg-open", filepath.Dir(path)).Start()
	}
}

func openFolderInFileManager(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", dir).Start()
	case "windows":
		return exec.Command("explorer", dir).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}

func openInTerminal(dir string) error {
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
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", "-a", "Terminal", abs).Start()
	case "windows":
		if bin, args, ok := resolveWindowsWSLTerminalCommand(abs, exec.LookPath); ok {
			cmd := exec.Command(bin, args...)
			hideConsoleWindow(cmd)
			return cmd.Start()
		}
		cmd := exec.Command("cmd", "/c", "start", "cmd.exe")
		cmd.Dir = abs
		return cmd.Start()
	default:
		term := os.Getenv("TERMINAL")
		if term != "" {
			cmd := exec.Command(term)
			cmd.Dir = abs
			return cmd.Start()
		}
		for _, name := range []string{"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal", "alacritty", "xterm"} {
			if p, err := exec.LookPath(name); err == nil {
				cmd := exec.Command(p)
				cmd.Dir = abs
				return cmd.Start()
			}
		}
		return errors.New("未找到可用的终端应用")
	}
}
