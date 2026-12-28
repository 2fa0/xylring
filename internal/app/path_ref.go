package app

import (
	"fmt"
	"path/filepath"
	"strings"
)

type diffPathSide uint8

const (
	diffPathNew diffPathSide = iota
	diffPathOld
)

// diffSidePath returns the file path corresponding to the left (old) or right (new)
// side of a diff, accounting for renames and copies.
func diffSidePath(f fileChange, side diffPathSide) string {
	if side == diffPathOld && f.oldPath != "" {
		return f.oldPath
	}
	return f.path
}

// formatDiffLocation formats a file location (optionally with a 1-based line number)
// for either side of a diff. Relative paths use forward slashes and are the default
// when handing references to an Agent.
func formatDiffLocation(repoDir string, f fileChange, side diffPathSide, line int, absolute bool) string {
	p := diffSidePath(f, side)
	if p == "" {
		return ""
	}
	base := p
	if absolute && repoDir != "" && !isDockerRepoPath(repoDir) {
		base = filepath.Clean(filepath.Join(repoDir, filepath.FromSlash(p)))
	}
	if line > 0 {
		return fmt.Sprintf("%s:%d", base, line)
	}
	return base
}

// parseFileJumpTarget parses quick-jump input like "src/main.go:42" or "src/main.go".
func parseFileJumpTarget(raw string) (path string, line int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0
	}
	if idx := strings.LastIndexByte(s, ':'); idx > 0 && idx < len(s)-1 {
		tail := s[idx+1:]
		n := 0
		valid := true
		for i := 0; i < len(tail); i++ {
			if tail[i] < '0' || tail[i] > '9' {
				valid = false
				break
			}
			n = n*10 + int(tail[i]-'0')
		}
		if valid && n > 0 {
			return strings.TrimSpace(s[:idx]), n
		}
	}
	return s, 0
}
