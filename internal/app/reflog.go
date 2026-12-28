package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type reflogEntry struct {
	hash     string
	selector string
	subject  string
	when     time.Time
}

func (e reflogEntry) shortHash() string {
	if len(e.hash) > 8 {
		return e.hash[:8]
	}
	return e.hash
}

func (e reflogEntry) summary() string {
	whenStr := ""
	if !e.when.IsZero() {
		whenStr = e.when.Format("2006-01-02 15:04")
	}
	parts := []string{e.selector, e.shortHash(), e.subject}
	if whenStr != "" {
		parts = append(parts, whenStr)
	}
	return strings.Join(parts, " · ")
}

func parseReflogSelectorAndTime(rawGD string, idx int, fallbackCommitUnix string) (selector string, when time.Time) {
	rawGD = strings.TrimSpace(rawGD)
	refName := "HEAD"
	if before, after, ok := strings.Cut(rawGD, "@{"); ok {
		if strings.TrimSpace(before) != "" {
			refName = strings.TrimSpace(before)
		}
		inner := strings.TrimSuffix(strings.TrimSpace(after), "}")
		if sec, err := strconv.ParseInt(inner, 10, 64); err == nil && sec > 0 {
			when = time.Unix(sec, 0)
		}
	}
	selector = fmt.Sprintf("%s@{%d}", refName, idx)
	if when.IsZero() {
		if sec, err := strconv.ParseInt(strings.TrimSpace(fallbackCommitUnix), 10, 64); err == nil && sec > 0 {
			when = time.Unix(sec, 0)
		}
	}
	return selector, when
}

func listReflog(ctx context.Context, dir string, limit int) ([]reflogEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	// Use --date=unix so %gd yields the actual reflog event timestamp, while
	// reconstructing the sequential selector (e.g. HEAD@{0}) from row order.
	out, err := runGit(ctx, dir, "reflog", "show", "--date=unix", "--format=%H%x1f%gd%x1f%gs%x1f%ct", "-n", strconv.Itoa(limit))
	if err != nil {
		return nil, err
	}
	var entries []reflogEntry
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 4)
		if len(parts) < 3 {
			continue
		}
		fallbackCT := ""
		if len(parts) == 4 {
			fallbackCT = parts[3]
		}
		selector, when := parseReflogSelectorAndTime(parts[1], len(entries), fallbackCT)
		entries = append(entries, reflogEntry{
			hash:     strings.TrimSpace(parts[0]),
			selector: selector,
			subject:  strings.TrimSpace(parts[2]),
			when:     when,
		})
	}
	return entries, nil
}

// createRecoveryBranchFromReflog creates a new branch pointing at hash without
// changing HEAD, the current branch, the index, or the working tree.
func createRecoveryBranchFromReflog(ctx context.Context, dir, branchName, hash string) error {
	name := strings.TrimSpace(branchName)
	target := strings.TrimSpace(hash)
	if name == "" {
		return errors.New("请输入恢复分支名")
	}
	if target == "" {
		return errors.New("请选择一条 Reflog 记录")
	}
	if _, err := runGit(ctx, dir, "check-ref-format", "refs/heads/"+name); err != nil {
		return fmt.Errorf("分支名无效：%w", err)
	}
	if _, err := runGit(ctx, dir, "show-ref", "--verify", "--quiet", "refs/heads/"+name); err == nil {
		return fmt.Errorf("分支 %s 已存在", name)
	}
	_, err := runGit(ctx, dir, "branch", "--", name, target)
	return err
}
