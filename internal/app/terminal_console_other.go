//go:build !windows

package app

import "os/exec"

func startTerminalConsole(cmd *exec.Cmd) error { return cmd.Start() }
