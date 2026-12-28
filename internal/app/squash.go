package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type squashOptions struct {
	ExpectedHead     string
	ExpectedBranch   string
	CheckBranch      bool
	ExpectedBaseHash string
	AllowPublished   bool
}

type squashResult struct {
	BackupRef     string
	OrigHead      string
	NewHead       string
	Published     bool
	TreeMatch     bool
	Recovered     bool
	RecoveryError string
}

// isRangePublished reports whether ANY commit inside (baseHash..headHash]
// is already reachable from a remote-tracking branch.
func isRangePublished(ctx context.Context, dir, baseHash, headHash string) (bool, error) {
	if baseHash == "" || headHash == "" {
		return false, errors.New("缺少提交范围，无法检查远端发布状态")
	}
	rangeOut, err := runGit(ctx, dir, "rev-list", baseHash+".."+headHash)
	if err != nil {
		return false, fmt.Errorf("检查远端发布状态失败：%w", err)
	}
	inRange := map[string]bool{}
	for _, h := range strings.Fields(string(rangeOut)) {
		inRange[h] = true
	}
	if len(inRange) == 0 {
		return false, nil
	}
	remoteOut, err := runGit(ctx, dir, "rev-list", "--remotes", "--not", baseHash)
	if err != nil {
		return false, fmt.Errorf("检查远端发布状态失败：%w", err)
	}
	for _, h := range strings.Fields(string(remoteOut)) {
		if inRange[h] {
			return true, nil
		}
	}
	return false, nil
}

func readHeadBranchRef(ctx context.Context, dir string) (string, error) {
	out, err := runGit(ctx, dir, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func hasExtraStagedChanges(ctx context.Context, dir, origTree string) (bool, error) {
	unmerged, err := runGit(ctx, dir, "ls-files", "-u")
	if err != nil {
		return false, err
	}
	if len(bytes.TrimSpace(unmerged)) > 0 {
		return true, nil
	}
	staged, err := runGit(ctx, dir, "diff", "--cached", "--name-only", "HEAD", "--")
	if err != nil {
		return false, err
	}
	if len(bytes.TrimSpace(staged)) > 0 {
		return true, nil
	}
	idxTree, err := runGit(ctx, dir, "write-tree")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(idxTree)) != origTree, nil
}

func recoverSquashHead(dir, branch, origHead, expected string) (bool, error) {
	recCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	current, err := readHeadBranchRef(recCtx, dir)
	if err != nil {
		return false, err
	}
	if current != branch {
		return false, errors.New("HEAD 或当前分支已变化，请关闭后重新确认")
	}
	// Only move the original ref if it still points to our intermediate
	// commit. Never reset the index, which may contain newer staged work.
	if _, err := runGit(recCtx, dir, "update-ref", "--no-deref", branch, origHead, expected); err != nil {
		head, readErr := runGit(recCtx, dir, "rev-parse", "--verify", branch)
		if readErr != nil || strings.TrimSpace(string(head)) != origHead {
			return false, err
		}
	}
	headBytes, err := runGit(recCtx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return false, err
	}
	curHead := strings.TrimSpace(string(headBytes))
	if curHead != origHead {
		return false, fmt.Errorf("恢复后 HEAD 为 %s，与原提交 %s 不一致", curHead, origHead)
	}
	return true, nil
}

func squashFailureResult(backupRef, origHead string, published, recovered bool, recErr, causeErr error) (squashResult, error) {
	res := squashResult{
		BackupRef: backupRef,
		OrigHead:  origHead,
		Published: published,
		Recovered: recovered,
	}
	if recErr != nil {
		res.RecoveryError = recErr.Error()
	}
	if !recovered {
		return res, fmt.Errorf("合并提交失败且自动恢复原 HEAD 失败（备份：%s，恢复错误：%v）：%w", backupRef, recErr, causeErr)
	}
	return res, fmt.Errorf("合并提交失败，已恢复原 HEAD（备份：%s）：%w", backupRef, causeErr)
}

// squashCommits squashes (baseRef..HEAD] into a single commit with message,
// always creating a backup ref first and verifying the final tree matches the
// original HEAD tree. If commit creation or tree verification fails it safely
// restores HEAD via an independent context.
func squashCommits(ctx context.Context, dir, baseRef, message string) (squashResult, error) {
	return squashCommitsWithOptions(ctx, dir, baseRef, message, squashOptions{})
}

func squashCommitsWithOptions(ctx context.Context, dir, baseRef, message string, opts squashOptions) (squashResult, error) {
	base := strings.TrimSpace(baseRef)
	msg := strings.TrimSpace(message)
	if base == "" {
		return squashResult{}, errors.New("请指定合并起点提交")
	}
	if msg == "" {
		return squashResult{}, errors.New("请输入合并后的提交说明")
	}
	origHeadBytes, err := runGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return squashResult{}, err
	}
	origHead := strings.TrimSpace(string(origHeadBytes))
	curBranch, err := readHeadBranchRef(ctx, dir)
	if err != nil {
		return squashResult{}, err
	}
	baseHashBytes, err := runGit(ctx, dir, "rev-parse", "--verify", "--end-of-options", base+"^{commit}")
	if err != nil {
		return squashResult{}, err
	}
	baseHash := strings.TrimSpace(string(baseHashBytes))
	if opts.ExpectedHead != "" && origHead != opts.ExpectedHead {
		return squashResult{}, errors.New("HEAD 或当前分支已变化，请关闭后重新确认")
	}
	if opts.CheckBranch && curBranch != opts.ExpectedBranch {
		return squashResult{}, errors.New("HEAD 或当前分支已变化，请关闭后重新确认")
	}
	if opts.ExpectedBaseHash != "" && baseHash != opts.ExpectedBaseHash {
		return squashResult{}, errors.New("合并起点已变化，请重新确认")
	}
	if origHead == baseHash {
		return squashResult{}, errors.New("起点与当前提交相同，没有可合并的提交")
	}
	if _, err := runGit(ctx, dir, "merge-base", "--is-ancestor", baseHash, origHead); err != nil {
		return squashResult{}, errors.New("起点不是当前提交的祖先")
	}
	origTreeBytes, err := runGit(ctx, dir, "rev-parse", origHead+"^{tree}")
	if err != nil {
		return squashResult{}, err
	}
	origTree := strings.TrimSpace(string(origTreeBytes))
	hasStaged, err := hasExtraStagedChanges(ctx, dir, origTree)
	if err != nil {
		return squashResult{}, err
	}
	if hasStaged {
		return squashResult{}, errors.New("暂存区已有未提交改动，合并提交前请先取消暂存或提交")
	}
	published, err := isRangePublished(ctx, dir, baseHash, origHead)
	if err != nil {
		return squashResult{}, err
	}
	if published && !opts.AllowPublished {
		return squashResult{}, errors.New("所选范围包含已推送到远端的提交，请先确认改写已推送历史")
	}
	// Ensure we have a clean backup ref before rewriting history.
	backupRef := fmt.Sprintf("refs/xylring-backup/squash-%d", time.Now().UnixNano())
	if _, err := runGit(ctx, dir, "update-ref", backupRef, origHead); err != nil {
		return squashResult{}, fmt.Errorf("创建备份引用失败：%w", err)
	}

	current, err := readHeadBranchRef(ctx, dir)
	if err != nil || current != curBranch {
		return squashResult{BackupRef: backupRef, OrigHead: origHead}, errors.New("HEAD 或当前分支已变化，请关闭后重新确认")
	}
	if state, err := operationState(ctx, dir); err != nil {
		return squashResult{BackupRef: backupRef, OrigHead: origHead}, err
	} else if state != "" {
		return squashResult{BackupRef: backupRef, OrigHead: origHead}, fmt.Errorf("请先完成或中止 %s", state)
	}
	// Move only the checked branch, leaving the worktree and index untouched.
	if _, err := runGit(ctx, dir, "update-ref", "--no-deref", curBranch, baseHash, origHead); err != nil {
		recovered, recErr := recoverSquashHead(dir, curBranch, origHead, baseHash)
		return squashFailureResult(backupRef, origHead, published, recovered, recErr, err)
	}
	if branch, err := readHeadBranchRef(ctx, dir); err != nil || branch != curBranch {
		recovered, recErr := recoverSquashHead(dir, curBranch, origHead, baseHash)
		return squashFailureResult(backupRef, origHead, published, recovered, recErr, errors.New("HEAD 或当前分支已变化，请关闭后重新确认"))
	}
	// Preserve normal commit hooks (do not pass --no-verify).
	if _, err := runGit(ctx, dir, "commit", "-m", msg); err != nil {
		recovered, recErr := recoverSquashHead(dir, curBranch, origHead, baseHash)
		return squashFailureResult(backupRef, origHead, published, recovered, recErr, err)
	}
	newHeadBytes, err := runGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		recovered, recErr := recoverSquashHead(dir, curBranch, origHead, baseHash)
		return squashFailureResult(backupRef, origHead, published, recovered, recErr, err)
	}
	newHead := strings.TrimSpace(string(newHeadBytes))
	parent, err := runGit(ctx, dir, "rev-parse", "--verify", newHead+"^")
	branch, branchErr := readHeadBranchRef(ctx, dir)
	if err != nil || branchErr != nil || branch != curBranch || strings.TrimSpace(string(parent)) != baseHash {
		recovered, recErr := recoverSquashHead(dir, curBranch, origHead, baseHash)
		return squashFailureResult(backupRef, origHead, published, recovered, recErr, errors.New("HEAD 或当前分支已变化，请关闭后重新确认"))
	}
	newTreeBytes, err := runGit(ctx, dir, "rev-parse", newHead+"^{tree}")
	if err != nil {
		recovered, recErr := recoverSquashHead(dir, curBranch, origHead, newHead)
		return squashFailureResult(backupRef, origHead, published, recovered, recErr, err)
	}
	treeMatch := strings.TrimSpace(string(newTreeBytes)) == origTree
	if !treeMatch {
		recovered, recErr := recoverSquashHead(dir, curBranch, origHead, newHead)
		return squashFailureResult(backupRef, origHead, published, recovered, recErr, errors.New("合并后的文件树与原 HEAD 不一致"))
	}
	return squashResult{
		BackupRef: backupRef,
		OrigHead:  origHead,
		NewHead:   newHead,
		Published: published,
		TreeMatch: true,
	}, nil
}
