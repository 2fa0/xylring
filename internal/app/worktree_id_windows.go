//go:build windows

package app

import (
	"fmt"
	"os"
	"path/filepath"
)

func worktreeAdminIdentity(adminDir string) string {
	info, err := os.Stat(filepath.Join(adminDir, "commondir"))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}
