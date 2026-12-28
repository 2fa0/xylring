package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type worktreeFinishResult struct {
	Merged       bool
	Conflict     bool
	Integrated   bool
	Removable    bool
	RecoveryHint string
	Message      string
}

type topDirIgnoredSummary struct {
	Dir   string
	Count int
}

// finishWorktree merges sourceBranch into targetBranch inside mainDir.
// On merge conflict it preserves the worktree and returns Conflict=true with a
// recovery hint; removal is only marked eligible after integration is verified.
func finishWorktree(ctx context.Context, mainDir, sourceBranch, targetBranch string) (worktreeFinishResult, error) {
	src := strings.TrimSpace(sourceBranch)
	dst := strings.TrimSpace(targetBranch)
	if src == "" || dst == "" {
		return worktreeFinishResult{}, errors.New("请指定来源分支和目标分支")
	}
	if src == dst {
		return worktreeFinishResult{}, errors.New("来源分支和目标分支不能相同")
	}
	curOut, err := runGit(ctx, mainDir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return worktreeFinishResult{}, err
	}
	if strings.TrimSpace(string(curOut)) != dst {
		return worktreeFinishResult{}, fmt.Errorf("主仓库当前不在目标分支 %s", dst)
	}
	if _, err := runGit(ctx, mainDir, "merge", "--no-edit", src); err != nil {
		// Detect active merge conflict; keep worktree untouched for recovery.
		if state, _ := operationState(ctx, mainDir); state == "merge" {
			return worktreeFinishResult{
				Conflict:     true,
				RecoveryHint: "保留工作树，解决冲突后继续合并或中止合并。",
				Message:      err.Error(),
			}, nil
		}
		return worktreeFinishResult{}, err
	}
	integrated := false
	if _, err := runGit(ctx, mainDir, "merge-base", "--is-ancestor", src, dst); err == nil {
		integrated = true
	}
	return worktreeFinishResult{
		Merged:     true,
		Integrated: integrated,
		Removable:  integrated,
	}, nil
}

// aggregateIgnoredByTopDir groups ignored relative file paths by their top-level
// directory (or "." for root-level files) for batch cleanup summaries.
func aggregateIgnoredByTopDir(paths []string) []topDirIgnoredSummary {
	counts := map[string]int{}
	for _, p := range paths {
		clean := strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./")
		clean = strings.TrimSuffix(clean, "/")
		if clean == "" {
			continue
		}
		top := clean
		if idx := strings.IndexByte(clean, '/'); idx >= 0 {
			top = clean[:idx]
		}
		counts[top]++
	}
	out := make([]topDirIgnoredSummary, 0, len(counts))
	for dir, n := range counts {
		out = append(out, topDirIgnoredSummary{Dir: dir, Count: n})
	}
	slices.SortFunc(out, func(a, b topDirIgnoredSummary) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Dir, b.Dir)
	})
	return out
}
