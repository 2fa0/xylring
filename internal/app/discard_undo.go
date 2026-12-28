package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxDiscardUndoBytes = 4 << 20 // 4 MiB per discard undo snapshot

type discardUndoFile struct {
	rel         string
	mode        os.FileMode
	data        []byte
	existed     bool // false if tracked file was deleted in worktree before discard
	postKnown   bool
	postMissing bool
	postMode    os.FileMode
	postSize    int64
	postSHA256  string
}

type discardUndoSnapshot struct {
	repo           string
	untracked      bool
	expectedBranch string
	expectedHead   string
	indexVersion   string
	files          []discardUndoFile
}

func (s *discardUndoSnapshot) totalBytes() int64 {
	if s == nil {
		return 0
	}
	var n int64
	for _, f := range s.files {
		n += int64(len(f.data))
	}
	return n
}

func readRepoRefState(ctx context.Context, repo string) (branch, head string) {
	b, _ := runGit(ctx, repo, "--no-optional-locks", "symbolic-ref", "-q", "HEAD")
	branch = strings.TrimSpace(string(b))
	b, _ = runGit(ctx, repo, "--no-optional-locks", "rev-parse", "--verify", "HEAD")
	head = strings.TrimSpace(string(b))
	return branch, head
}

func hasRegularIndexMode(ctx context.Context, repo, rel string) bool {
	out, err := runGit(ctx, repo, "--no-optional-locks", "--literal-pathspecs", "ls-files", "--stage", "-z", "--", rel)
	if err != nil {
		return false
	}
	text := strings.TrimSuffix(string(out), "\x00")
	if text == "" {
		return false
	}
	// Multiple stage entries (conflicts) or non-regular modes (symlink 120000 / gitlink 160000) fall back to confirmation.
	if strings.ContainsRune(text, '\x00') {
		return false
	}
	return strings.HasPrefix(text, "100644 ") || strings.HasPrefix(text, "100755 ")
}

func ensureNoSymlinkParents(base, abs string) error {
	rel, err := filepath.Rel(base, abs)
	if err != nil {
		return err
	}
	if rel == "." || strings.HasPrefix(rel, "..") {
		return errors.New("路径超出仓库")
	}
	cur := base
	dirRel := filepath.Dir(rel)
	if dirRel == "." {
		return nil
	}
	for _, part := range strings.Split(dirRel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("无法撤销：%s 经过符号链接目录", rel)
		}
		if !info.IsDir() {
			return fmt.Errorf("无法撤销：%s 父路径不是目录", rel)
		}
	}
	return nil
}

// recordPostDiscardState fingerprints the target files immediately after discard
// so Undo refuses to clobber edits saved after the discard.
func recordPostDiscardState(snap *discardUndoSnapshot) error {
	if snap == nil || len(snap.files) == 0 {
		return errors.New("没有可撤销的快照")
	}
	base, err := filepath.Abs(snap.repo)
	if err != nil {
		return err
	}
	for i := range snap.files {
		f := &snap.files[i]
		abs := filepath.Join(base, filepath.FromSlash(f.rel))
		if !pathWithinBase(base, abs) {
			return errors.New("路径超出仓库")
		}
		if err := ensureNoSymlinkParents(base, abs); err != nil {
			return err
		}
		info, err := os.Lstat(abs)
		if err != nil {
			if os.IsNotExist(err) {
				f.postKnown = true
				f.postMissing = true
				f.postMode = 0
				f.postSize = 0
				f.postSHA256 = ""
				continue
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || info.Mode().IsDir() || !info.Mode().IsRegular() {
			return fmt.Errorf("目标文件类型不支持撤销：%s", f.rel)
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		f.postKnown = true
		f.postMissing = false
		f.postMode = info.Mode()
		f.postSize = info.Size()
		f.postSHA256 = hex.EncodeToString(sum[:])
	}
	return nil
}

// captureDiscardUndoSnapshot snapshots a single local regular file right before discard
// so Tier-2 "execute immediately + Undo" never fakes reversibility.
func captureDiscardUndoSnapshot(plan *discardPlan) (*discardUndoSnapshot, bool) {
	if plan == nil || isDockerRepoPath(plan.repo) {
		return nil, false
	}
	if plan.isDir {
		return nil, false
	}
	if !plan.untracked {
		e := plan.trackedEntry
		if e.missing || !e.mode.IsRegular() || e.mode&os.ModeSymlink != 0 || e.mode.IsDir() || e.size > maxDiscardUndoBytes {
			return nil, false
		}
		abs := filepath.Join(plan.repo, filepath.FromSlash(e.rel))
		data, err := os.ReadFile(abs)
		if err != nil || int64(len(data)) > maxDiscardUndoBytes {
			return nil, false
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != e.sha256 {
			return nil, false
		}
		return &discardUndoSnapshot{
			repo:         plan.repo,
			untracked:    false,
			indexVersion: plan.indexVersion,
			files: []discardUndoFile{{
				rel:     e.rel,
				mode:    e.mode.Perm(),
				data:    data,
				existed: true,
			}},
		}, true
	}

	// Only allow immediate no-confirm discard for a single regular untracked file.
	// Multi-file directories stay behind the confirmation modal so partial removal
	// cannot lose already-deleted files without an undo path.
	if plan.skippedCount > 0 || len(plan.targets) != 1 {
		return nil, false
	}
	e := plan.targets[0]
	if e.missing || !e.mode.IsRegular() || e.mode&os.ModeSymlink != 0 || e.mode.IsDir() || e.size > maxDiscardUndoBytes || hasNestedGitRepo(plan.repo, e.rel) {
		return nil, false
	}
	abs := filepath.Join(plan.repo, filepath.FromSlash(e.rel))
	data, err := os.ReadFile(abs)
	if err != nil || int64(len(data)) > maxDiscardUndoBytes {
		return nil, false
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != e.sha256 {
		return nil, false
	}
	return &discardUndoSnapshot{
		repo:      plan.repo,
		untracked: true,
		files: []discardUndoFile{{
			rel:     e.rel,
			mode:    e.mode.Perm(),
			data:    data,
			existed: true,
		}},
	}, true
}

func verifyPostDiscardFile(base string, f discardUndoFile, untracked bool) (os.FileInfo, error) {
	abs := filepath.Join(base, filepath.FromSlash(f.rel))
	if !pathWithinBase(base, abs) {
		return nil, errors.New("路径超出仓库")
	}
	if err := ensureNoSymlinkParents(base, abs); err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if untracked {
		if err == nil {
			return nil, fmt.Errorf("无法撤销：%s 已重新存在", f.rel)
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
		return nil, nil
	}
	if !f.postKnown {
		return nil, fmt.Errorf("无法撤销：%s 缺少丢弃后状态快照", f.rel)
	}
	if f.postMissing {
		if err == nil {
			return nil, fmt.Errorf("无法撤销：%s 已重新存在", f.rel)
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("无法撤销：%s 在丢弃后已发生变化", f.rel)
	}
	if info.Mode() != f.postMode || info.Size() != f.postSize || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("无法撤销：%s 在丢弃后已被修改", f.rel)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != f.postSHA256 {
		return nil, fmt.Errorf("无法撤销：%s 在丢弃后已被修改", f.rel)
	}
	return info, nil
}

func writeFileAtomicWithPerm(abs string, data []byte, perm os.FileMode, prevInfo os.FileInfo) error {
	dir := filepath.Dir(abs)
	tmp, err := os.CreateTemp(dir, ".xylring-undo-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	curInfo, err := os.Lstat(abs)
	if prevInfo != nil {
		if err != nil || !os.SameFile(prevInfo, curInfo) || curInfo.Mode() != prevInfo.Mode() || curInfo.Size() != prevInfo.Size() {
			return fmt.Errorf("无法撤销：%s 在恢复过程中发生变化", filepath.Base(abs))
		}
	} else if err == nil {
		return fmt.Errorf("无法撤销：%s 已重新存在", filepath.Base(abs))
	}
	if err := os.Rename(tmpPath, abs); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func writeNewFileExclusive(abs string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(abs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("无法撤销：%s 已重新存在", filepath.Base(abs))
		}
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		_ = os.Remove(abs)
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(abs)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(abs)
		return err
	}
	return nil
}

func restoreDiscardUndoSnapshot(snap *discardUndoSnapshot) error {
	return restoreDiscardUndoSnapshotWithContext(context.Background(), snap)
}

func restoreDiscardUndoSnapshotWithContext(ctx context.Context, snap *discardUndoSnapshot) error {
	if snap == nil || len(snap.files) == 0 {
		return errors.New("没有可撤销的快照")
	}
	base, err := filepath.Abs(snap.repo)
	if err != nil {
		return err
	}
	if snap.expectedBranch != "" || snap.expectedHead != "" {
		branch, head := readRepoRefState(ctx, snap.repo)
		if branch != snap.expectedBranch || head != snap.expectedHead {
			return errors.New("HEAD 或当前分支已变化，无法撤销")
		}
	}
	if !snap.untracked && snap.indexVersion != "" {
		paths := make([]string, len(snap.files))
		for i, f := range snap.files {
			paths[i] = f.rel
		}
		versions := worktreeIndexVersions(ctx, snap.repo, paths)
		if len(snap.files) == 1 && versions[snap.files[0].rel] != snap.indexVersion {
			return errors.New("暂存区内容已变化，无法撤销")
		}
	}

	prevInfos := make([]os.FileInfo, len(snap.files))
	for i, f := range snap.files {
		info, err := verifyPostDiscardFile(base, f, snap.untracked)
		if err != nil {
			return err
		}
		prevInfos[i] = info
	}

	for i, f := range snap.files {
		abs := filepath.Join(base, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return err
		}
		if err := ensureNoSymlinkParents(base, abs); err != nil {
			return err
		}
		perm := f.mode.Perm()
		if perm == 0 {
			perm = 0o644
		}
		if snap.untracked || f.postMissing {
			if err := writeNewFileExclusive(abs, f.data, perm); err != nil {
				return err
			}
		} else {
			if err := writeFileAtomicWithPerm(abs, f.data, perm, prevInfos[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// requestDiscardWorktreeFile applies our Tier-2 / Tier-3 policy:
//   - If we can capture a verified in-memory snapshot (single local regular file <= 4 MiB):
//     discard immediately and offer an Undo toast.
//   - Otherwise (Docker, symlinks, directories, large files, nested repos, deletions):
//     open the confirmation modal via promptDiscardWorktreeFile.
func (a *app) requestDiscardWorktreeFile(t *repoTab, f fileChange) {
	if t == nil || t.unavailable {
		return
	}
	if isDockerRepoPath(t.path) || a.write.busy || t.commitBusy || t.pullBusy {
		a.promptDiscardWorktreeFile(t, f)
		return
	}
	repoPath := t.path
	t.commitBusy = true
	w := a.startGitWrite("正在放弃改动")
	go func() {
		ctx, cancel := writeContext(repoPath, 10*time.Second)
		defer cancel()
		plan, err := prepareDiscardPlan(ctx, repoPath, f)
		if err != nil {
			a.post(func() {
				a.finishGitWrite(w)
				t.commitBusy = false
				a.promptDiscardWorktreeFile(t, f)
			})
			return
		}
		if !plan.untracked && !hasRegularIndexMode(ctx, repoPath, plan.trackedEntry.rel) {
			a.post(func() {
				a.finishGitWrite(w)
				t.commitBusy = false
				a.promptDiscardWorktreeFile(t, f)
			})
			return
		}
		snap, ok := captureDiscardUndoSnapshot(plan)
		if !ok {
			a.post(func() {
				a.finishGitWrite(w)
				t.commitBusy = false
				a.promptDiscardWorktreeFile(t, f)
			})
			return
		}
		branch, head := readRepoRefState(ctx, repoPath)
		snap.expectedBranch = branch
		snap.expectedHead = head
		if err := executeDiscardPlan(ctx, repoPath, plan); err != nil {
			a.post(func() {
				a.finishGitWrite(w)
				t.commitBusy = false
				a.setBannerErr("丢弃失败: ", err, repoPath)
			})
			return
		}
		postErr := recordPostDiscardState(snap)
		a.post(func() {
			a.finishGitWrite(w)
			t.commitBusy = false
			a.refreshWorktree(t)
			if postErr != nil {
				a.pendingToast = fmt.Sprintf("已丢弃改动: %s", filepath.Base(f.path))
				return
			}
			a.showUndoAsync(fmt.Sprintf("已丢弃改动: %s", filepath.Base(f.path)), "撤销", "git:"+repoPath, snap.totalBytes(), func(done func(bool)) {
				a.runRestoreDiscardUndo(t, snap, done)
			})
		})
	}()
}

func (a *app) runRestoreDiscardUndo(t *repoTab, snap *discardUndoSnapshot, done func(ok bool)) {
	if snap == nil {
		if done != nil {
			done(false)
		}
		return
	}
	repoPath := snap.repo
	// Always look up the live tab: the original tab may have been closed and reopened.
	t = a.tabByPath(repoPath)
	if a.write.busy || (t != nil && (t.commitBusy || t.anySyncBusy())) {
		a.setBanner("请等待当前仓库操作完成", repoPath)
		if done != nil {
			done(false)
		}
		return
	}
	a.write.busy = true
	if t != nil {
		t.commitBusy = true
	}
	w := a.startGitWrite("正在撤销丢弃改动")
	go func() {
		ctx, cancel := writeContext(repoPath, 10*time.Second)
		defer cancel()
		err := restoreDiscardUndoSnapshotWithContext(ctx, snap)
		a.post(func() {
			a.finishGitWrite(w)
			a.write.busy = false
			if t != nil {
				t.commitBusy = false
			}
			if err != nil {
				a.setBannerErr("撤销失败: ", err, repoPath)
				if done != nil {
					done(false)
				}
				return
			}
			a.pendingToast = "已撤销丢弃改动"
			if live := a.tabByPath(repoPath); live != nil && !live.closed {
				a.refreshWorktree(live)
			}
			if done != nil {
				done(true)
			}
		})
	}()
}

func (a *app) runRestorePatchUndo(repoPath, filePath, patch, expectedBranch, expectedHead, expectedIndex string, done func(ok bool)) {
	if len(patch) == 0 {
		if done != nil {
			done(false)
		}
		return
	}
	t := a.tabByPath(repoPath)
	if a.write.busy || (t != nil && (t.commitBusy || t.anySyncBusy())) {
		a.setBanner("请等待当前仓库操作完成", repoPath)
		if done != nil {
			done(false)
		}
		return
	}
	a.write.busy = true
	if t != nil {
		t.commitBusy = true
	}
	w := a.startGitWrite("正在撤销丢弃改动")
	go func() {
		ctx, cancel := writeContext(repoPath, 10*time.Second)
		defer cancel()
		var err error
		if expectedBranch != "" || expectedHead != "" {
			branch, head := readRepoRefState(ctx, repoPath)
			if branch != expectedBranch || head != expectedHead {
				err = errors.New("HEAD 或当前分支已变化，无法撤销")
			}
		}
		if err == nil && filePath != "" && expectedIndex != "" {
			versions := worktreeIndexVersions(ctx, repoPath, []string{filePath})
			if versions[filePath] != expectedIndex {
				err = errors.New("暂存区内容已变化，无法撤销")
			}
		}
		if err == nil {
			_, err = runGitExtraInput(ctx, repoPath, 16<<20, nil, patch, "apply", "--check", "--whitespace=nowarn", "-")
		}
		if err == nil {
			_, err = runGitExtraInput(ctx, repoPath, 16<<20, nil, patch, "apply", "--whitespace=nowarn", "-")
		}
		a.post(func() {
			a.finishGitWrite(w)
			a.write.busy = false
			if t != nil {
				t.commitBusy = false
			}
			if err != nil {
				a.setBannerErr("撤销失败: ", err, repoPath)
				if done != nil {
					done(false)
				}
				return
			}
			a.pendingToast = "已撤销丢弃改动"
			if t := a.tabByPath(repoPath); t != nil && !t.closed {
				a.refresh(t)
			}
			if done != nil {
				done(true)
			}
		})
	}()
}
