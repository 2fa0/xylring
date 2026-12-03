//go:build !windows

package app

import (
	"fmt"
	"os"
	"syscall"
)

func worktreeAdminIdentity(adminDir string) string {
	info, err := os.Stat(adminDir)
	if err != nil {
		return ""
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	}
	return fmt.Sprintf("%d", info.ModTime().UnixNano())
}
