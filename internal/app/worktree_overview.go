package app

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

type worktreeOverviewEntry struct {
	Path        string
	Branch      string
	DirtyFiles  []string
	Unavailable bool
	Err         string
}

type worktreeOverlap struct {
	File      string
	Worktrees []string
}

const worktreeOverviewMaxConcurrency = 4

// collectWorktreeOverview inspects each repository/worktree concurrently with
// bounded parallelism and per-repo timeouts so one hanging or offline repo
// never blocks the rest, and timeouts never drop entries from the result.
func collectWorktreeOverview(ctx context.Context, paths []string) ([]worktreeOverviewEntry, []worktreeOverlap) {
	entries := make([]worktreeOverviewEntry, len(paths))
	commonDirs := make([]string, len(paths))
	if len(paths) == 0 {
		return entries, nil
	}

	workers := min(worktreeOverviewMaxConcurrency, len(paths))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup

	for i, p := range paths {
		wg.Add(1)
		go func(idx int, repoPath string) {
			defer wg.Done()
			if ctx.Err() != nil {
				entries[idx] = worktreeOverviewEntry{
					Path:        repoPath,
					Unavailable: true,
					Err:         ctx.Err().Error(),
				}
				return
			}
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				entries[idx] = worktreeOverviewEntry{
					Path:        repoPath,
					Unavailable: true,
					Err:         ctx.Err().Error(),
				}
				return
			}

			repoCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()

			e := worktreeOverviewEntry{Path: repoPath}
			b, err := runGit(repoCtx, repoPath, "rev-parse", "--abbrev-ref", "HEAD")
			if err != nil {
				e.Unavailable = true
				e.Err = err.Error()
				entries[idx] = e
				return
			}
			e.Branch = strings.TrimSpace(string(b))

			commonOut, err := runGit(repoCtx, repoPath, "rev-parse", "--git-common-dir")
			if err != nil {
				e.Unavailable = true
				e.Err = err.Error()
				entries[idx] = e
				return
			}
			commonDir := canonicalRepoDir(resolveRepoGitPath(repoPath, strings.TrimSpace(string(commonOut))))

			statusOut, err := runGit(repoCtx, repoPath, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=normal")
			if err != nil {
				e.Unavailable = true
				e.Err = err.Error()
				entries[idx] = e
				return
			}
			files := parsePorcelainZ(statusOut)
			for _, f := range files {
				e.DirtyFiles = append(e.DirtyFiles, f.path)
			}
			entries[idx] = e
			commonDirs[idx] = commonDir
		}(i, p)
	}
	wg.Wait()

	type overlapKey struct {
		commonDir string
		file      string
	}
	byKey := map[overlapKey][]string{}
	for i, e := range entries {
		if e.Unavailable || commonDirs[i] == "" {
			continue
		}
		for _, f := range e.DirtyFiles {
			k := overlapKey{commonDir: commonDirs[i], file: f}
			if !slices.Contains(byKey[k], e.Path) {
				byKey[k] = append(byKey[k], e.Path)
			}
		}
	}
	var overlaps []worktreeOverlap
	for k, wts := range byKey {
		if len(wts) > 1 {
			slices.Sort(wts)
			overlaps = append(overlaps, worktreeOverlap{File: k.file, Worktrees: wts})
		}
	}
	slices.SortFunc(overlaps, func(a, b worktreeOverlap) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if len(a.Worktrees) > 0 && len(b.Worktrees) > 0 {
			return strings.Compare(a.Worktrees[0], b.Worktrees[0])
		}
		return len(a.Worktrees) - len(b.Worktrees)
	})
	return entries, overlaps
}
