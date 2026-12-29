package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type worktreeRemoveCheck struct {
	checking          bool
	dirty             bool
	ignored           bool
	unmerged          bool
	submodule         bool
	reflogUnreachable bool
	prunableStaged    bool
	prunableDetached  bool
	hasDraft          bool
	draftText         string
	dirtyEntries      []string
	ignoredEntries    []string
	submoduleEntries  []string
	stateDigest       string
	compareTarget     string
	locked            string
	err               string
}

type worktreeDialog struct {
	parentRepo string
	wt         repoWorktree
	check      worktreeRemoveCheck
	force      bool
	busy       bool
	err        string
	gen        int
}

func isTempWorktreePath(path string) bool {
	if path == "" || isDockerRepoPath(path) {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	if strings.HasPrefix(clean, "/tmp/") || strings.HasPrefix(clean, "/private/tmp/") {
		return true
	}
	if tmp := filepath.ToSlash(filepath.Clean(os.TempDir())); tmp != "" && tmp != "/" {
		if !strings.HasSuffix(tmp, "/") {
			tmp += "/"
		}
		if strings.HasPrefix(clean, tmp) {
			return true
		}
	}
	return false
}

func resolveWorktreeGitArg(parentDir, wtPath string) (string, error) {
	parentDistro, _, parentWSL := parseWSLUNCPath(parentDir)
	wtDistro, wtLinux, wtWSL := parseWSLUNCPath(wtPath)
	if parentWSL {
		if !wtWSL || !strings.EqualFold(parentDistro, wtDistro) {
			return "", errors.New(tr("工作树与父仓库不在同一个 WSL 发行版中"))
		}
		return wtLinux, nil
	}
	if wtWSL {
		return "", errors.New(tr("工作树与父仓库不在同一个文件系统环境中"))
	}
	return wtPath, nil
}

func evalPathPrefix(p string) string {
	clean := canonicalRepoDir(p)
	if clean == "" || isDockerRepoPath(clean) {
		return clean
	}
	if _, _, isWSL := parseWSLUNCPath(clean); isWSL {
		return clean
	}
	cur := clean
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func sameWorktreePath(a, b string) bool {
	ca, cb := canonicalRepoDir(a), canonicalRepoDir(b)
	if ca == cb {
		return true
	}
	return evalPathPrefix(ca) == evalPathPrefix(cb)
}

func findLinkedWorktree(ctx context.Context, parentDir, wtPath string) (repoWorktree, bool, error) {
	linked, err := listWorktrees(ctx, parentDir)
	if err != nil {
		return repoWorktree{}, false, err
	}
	for _, wt := range linked {
		if sameWorktreePath(wt.path, wtPath) {
			return wt, true, nil
		}
	}
	return repoWorktree{}, false, nil
}

func removeWorktree(ctx context.Context, parentDir, wtPath string, force bool) error {
	argPath, err := resolveWorktreeGitArg(parentDir, wtPath)
	if err != nil {
		return err
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, argPath)
	_, err = runGit(ctx, parentDir, args...)
	return err
}

func resolveWorktreeAdminDir(ctx context.Context, parentDir, wtPath string) (string, string, error) {
	if isDockerRepoPath(parentDir) {
		return "", "", errors.New(tr("无法安全清理该工作树记录"))
	}
	if _, err := resolveWorktreeGitArg(parentDir, wtPath); err != nil {
		return "", "", err
	}
	common, err := runGit(ctx, parentDir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	commonPath := strings.TrimSuffix(string(common), "\n")
	distro, _, wsl := parseWSLUNCPath(parentDir)
	if wsl {
		commonPath = formatWSLUNCPath(distro, commonPath)
	}
	if !filepath.IsAbs(commonPath) {
		return "", "", errors.New(tr("无法安全清理该工作树记录"))
	}
	commonRoot, err := os.OpenRoot(commonPath)
	if err != nil {
		return "", "", err
	}
	defer commonRoot.Close()
	meta, err := commonRoot.Lstat("worktrees")
	if err != nil {
		return "", "", err
	}
	if !meta.IsDir() {
		return "", "", errors.New(tr("无法安全清理该工作树记录"))
	}
	root, err := commonRoot.OpenRoot("worktrees")
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return "", "", err
	}
	var match string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		gitdir, readErr := root.ReadFile(filepath.Join(entry.Name(), "gitdir"))
		if readErr != nil {
			return "", "", readErr
		}
		p := strings.TrimSuffix(string(gitdir), "\n")
		if wsl && strings.HasPrefix(p, "/") {
			p = formatWSLUNCPath(distro, p)
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(root.Name(), entry.Name(), p)
		}
		if sameWorktreePath(filepath.Dir(p), wtPath) && filepath.Base(p) == ".git" {
			if match != "" {
				return "", "", errors.New(tr("无法安全清理该工作树记录"))
			}
			match = entry.Name()
		}
	}
	if match == "" {
		return "", "", errors.New(tr("无法安全清理该工作树记录"))
	}
	return commonPath, match, nil
}

func inspectWorktreeAdminRecoverable(ctx context.Context, parentDir string, wt repoWorktree, checkIndex bool) (staged bool, detached bool, adminDigest string, err error) {
	commonPath, match, err := resolveWorktreeAdminDir(ctx, parentDir, wt.path)
	if err != nil {
		return false, false, "", err
	}
	wtGitDir := filepath.Join(commonPath, "worktrees", match)
	gitDirArg := wtGitDir
	if _, wtLinux, wsl := parseWSLUNCPath(wtGitDir); wsl {
		gitDirArg = wtLinux
	}
	h := sha256.New()
	_, _ = h.Write(wt.head[:])
	_, _ = io.WriteString(h, "WORKTREE:"+match+"\x00"+worktreeAdminIdentity(wtGitDir)+"\x00")

	// 1. Check whether the worktree's index still holds staged-only changes.
	if checkIndex {
		indexPath := filepath.Join(wtGitDir, "index")
		if info, statErr := os.Lstat(indexPath); statErr == nil {
			if !info.Mode().IsRegular() {
				return false, false, "", errors.New(tr("工作树索引文件类型异常"))
			}
			indexBytes, rerr := os.ReadFile(indexPath)
			if rerr != nil {
				return false, false, "", rerr
			}
			_, _ = io.WriteString(h, "INDEX:\x00")
			_, _ = h.Write(indexBytes)
			if _, headErr := runGit(ctx, parentDir, "--git-dir="+gitDirArg, "rev-parse", "--verify", "--quiet", "HEAD"); headErr == nil {
				diffOut, diffErr := runGit(ctx, parentDir, "--git-dir="+gitDirArg, "diff", "--cached", "--name-only")
				if diffErr != nil {
					return false, false, "", diffErr
				}
				if len(bytes.TrimSpace(diffOut)) > 0 {
					staged = true
				}
			} else {
				lsOut, lsErr := runGit(ctx, parentDir, "--git-dir="+gitDirArg, "ls-files")
				if lsErr != nil {
					return false, false, "", lsErr
				}
				if len(bytes.TrimSpace(lsOut)) > 0 {
					staged = true
				}
			}
		} else if !os.IsNotExist(statErr) {
			return false, false, "", statErr
		}
	}

	// 2. Check whether detached HEAD or worktree reflog references commits not on any branch/tag/remote.
	candidates := map[string]struct{}{}
	if wt.branch == "" && wt.head != zeroHash {
		candidates[hashHex(wt.head)] = struct{}{}
	}
	reflogPath := filepath.Join(wtGitDir, "logs", "HEAD")
	if info, statErr := os.Lstat(reflogPath); statErr == nil {
		if !info.Mode().IsRegular() {
			return staged, false, "", errors.New(tr("工作树 reflog 文件类型异常"))
		}
		reflogBytes, rerr := os.ReadFile(reflogPath)
		if rerr != nil {
			return staged, false, "", rerr
		}
		_, _ = io.WriteString(h, "REFLOG:\x00")
		_, _ = h.Write(reflogBytes)
		for _, line := range strings.Split(string(reflogBytes), "\n") {
			fields := strings.Fields(line)
			for i := 0; i < 2 && i < len(fields); i++ {
				oid := fields[i]
				if len(oid) == 40 && strings.Trim(oid, "0") != "" {
					candidates[oid] = struct{}{}
				}
			}
		}
	} else if !os.IsNotExist(statErr) {
		return staged, false, "", statErr
	}
	if len(candidates) > 0 {
		oids := make([]string, 0, len(candidates))
		for oid := range candidates {
			oids = append(oids, oid)
		}
		slices.Sort(oids)
		args := make([]string, 0, len(oids)+7)
		args = append(args, "rev-list", "--ignore-missing", "--max-count=1")
		args = append(args, oids...)
		args = append(args, "--not", "--branches", "--tags", "--remotes")
		unreached, rerr := runGit(ctx, parentDir, args...)
		if rerr != nil {
			return staged, false, "", rerr
		}
		if len(bytes.TrimSpace(unreached)) > 0 {
			detached = true
		}
	}
	return staged, detached, hex.EncodeToString(h.Sum(nil)), nil
}

func inspectPrunableWorktreeRecoverable(ctx context.Context, parentDir string, wt repoWorktree) (staged bool, detached bool, err error) {
	staged, detached, _, err = inspectWorktreeAdminRecoverable(ctx, parentDir, wt, true)
	return staged, detached, err
}

func pruneWorktreeRecord(ctx context.Context, parentDir, wtPath string, force bool) error {
	ctx, release := acquireWorktreeLanes(ctx, parentDir, wtPath)
	defer release()
	return pruneWorktreeRecordLocked(ctx, parentDir, wtPath, force)
}

func pruneWorktreeRecordLocked(ctx context.Context, parentDir, wtPath string, force bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isDockerRepoPath(parentDir) {
		return errors.New(tr("无法安全清理该工作树记录"))
	}
	if _, err := resolveWorktreeGitArg(parentDir, wtPath); err != nil {
		return err
	}
	current, found, err := findLinkedWorktree(ctx, parentDir, wtPath)
	if err != nil {
		return err
	}
	if !found {
		return errors.New(tr("未在父仓库中找到该工作树记录"))
	}
	if current.prunable == "" {
		return errors.New(tr("工作树目录已恢复存在，请改用移除工作树"))
	}
	if current.locked != "" {
		return errors.New(tr("该工作树已锁定，请先解锁后再移除。"))
	}
	if !force {
		staged, detached, rerr := inspectPrunableWorktreeRecoverable(ctx, parentDir, current)
		if rerr != nil {
			return fmt.Errorf("%s: %w", tr("无法确认失效工作树是否包含可恢复数据"), rerr)
		}
		if staged || detached {
			return errors.New(tr("该失效工作树仍包含可恢复的暂存改动或游离提交，请在弹窗中确认强制清理。"))
		}
	}
	commonPath, match, err := resolveWorktreeAdminDir(ctx, parentDir, wtPath)
	if err != nil {
		return err
	}
	commonRoot, err := os.OpenRoot(commonPath)
	if err != nil {
		return err
	}
	defer commonRoot.Close()
	root, err := commonRoot.OpenRoot("worktrees")
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat(filepath.Join(match, "locked")); err == nil || !os.IsNotExist(err) {
		return errors.New(tr("无法安全清理该工作树记录"))
	}
	if _, err := os.Lstat(wtPath); err == nil || !os.IsNotExist(err) {
		return errors.New(tr("工作树目录已恢复存在，请改用移除工作树"))
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := root.RemoveAll(match); err != nil {
		return err
	}
	_, stillThere, err := findLinkedWorktree(ctx, parentDir, wtPath)
	if err != nil {
		return err
	}
	if stillThere {
		return errors.New(tr("工作树记录未能移除"))
	}
	return nil
}

func hashWorktreePath(ctx context.Context, h io.Writer, baseDir, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	full := filepath.Join(baseDir, filepath.FromSlash(relPath))
	info, err := os.Lstat(full)
	if err != nil {
		return fmt.Errorf("%s: %w", relPath, err)
	}
	fmt.Fprintf(h, "path:%s:%d:%d:%d\x00", relPath, info.Mode(), info.Size(), info.ModTime().UnixNano())
	if info.Mode()&os.ModeSymlink != 0 {
		target, lerr := os.Readlink(full)
		if lerr != nil {
			return fmt.Errorf("%s: %w", relPath, lerr)
		}
		fmt.Fprintf(h, "link:%s\x00", target)
		return nil
	}
	if info.IsDir() {
		entries, derr := os.ReadDir(full)
		if derr != nil {
			return fmt.Errorf("%s: %w", relPath, derr)
		}
		for _, e := range entries {
			if err := hashWorktreePath(ctx, h, baseDir, pathJoinSlash(relPath, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		// Never open FIFOs, sockets, or device nodes: opening a FIFO blocks indefinitely.
		fmt.Fprintf(h, "special:%s:%d\x00", relPath, info.Mode())
		return nil
	}
	f, ferr := os.Open(full)
	if ferr != nil {
		return fmt.Errorf("%s: %w", relPath, ferr)
	}
	defer f.Close()
	if _, cerr := io.Copy(h, f); cerr != nil {
		return fmt.Errorf("%s: %w", relPath, cerr)
	}
	_, _ = io.WriteString(h, "\x00")
	return nil
}

func pathJoinSlash(a, b string) string {
	a = strings.TrimSuffix(a, "/")
	if a == "" {
		return b
	}
	return a + "/" + b
}

func inspectWorktreeRemoval(ctx context.Context, parentDir string, wt repoWorktree) (repoWorktree, worktreeRemoveCheck) {
	current, found, err := findLinkedWorktree(ctx, parentDir, wt.path)
	if err != nil {
		return wt, worktreeRemoveCheck{err: trimMsg(err.Error())}
	}
	if !found {
		return wt, worktreeRemoveCheck{err: tr("未在父仓库中找到该工作树记录")}
	}
	wt = current
	check := worktreeRemoveCheck{locked: wt.locked}
	if wt.prunable != "" {
		staged, detached, adminDigest, rerr := inspectWorktreeAdminRecoverable(ctx, parentDir, wt, true)
		if rerr != nil {
			check.err = trimMsg(rerr.Error())
		} else {
			check.prunableStaged = staged
			check.prunableDetached = detached
			check.stateDigest = adminDigest
		}
		return wt, check
	}
	out, err := runGit(ctx, wt.path, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--untracked-files=normal", "--ignored=matching")
	if err != nil {
		check.err = trimMsg(err.Error())
		return wt, check
	}
	tokens := strings.Split(string(out), "\x00")
	var contentPaths []string
	for i := 0; i < len(tokens); i++ {
		entry := tokens[i]
		if entry == "" {
			continue
		}
		if len(entry) >= 3 && (entry[0] == 'R' || entry[0] == 'C' || entry[1] == 'R' || entry[1] == 'C') && i+1 < len(tokens) {
			orig := tokens[i+1]
			i++
			entry = entry + "\x00" + orig
		}
		if strings.HasPrefix(entry, "!! ") {
			check.ignored = true
			check.ignoredEntries = append(check.ignoredEntries, entry)
			contentPaths = append(contentPaths, entry[3:])
		} else {
			check.dirty = true
			check.dirtyEntries = append(check.dirtyEntries, entry)
			if len(entry) > 3 {
				p := entry[3:]
				if idx := strings.IndexByte(p, 0); idx >= 0 {
					p = p[:idx]
				}
				contentPaths = append(contentPaths, p)
			}
		}
	}
	slices.Sort(check.dirtyEntries)
	slices.Sort(check.ignoredEntries)
	slices.Sort(contentPaths)
	contentPaths = slices.Compact(contentPaths)

	subOut, subErr := runGit(ctx, wt.path, "submodule", "status", "--recursive")
	if subErr != nil {
		check.err = trimMsg(subErr.Error())
		return wt, check
	}
	for _, line := range bytes.Split(subOut, []byte{'\n'}) {
		if len(line) > 0 && line[0] != '-' {
			check.submodule = true
			check.submoduleEntries = append(check.submoduleEntries, string(line))
		}
	}
	slices.Sort(check.submoduleEntries)

	// Hash staged diff, unstaged diff, and dirty/untracked/ignored file contents so
	// post-confirmation edits to an already-dirty file are caught before removal.
	h := sha256.New()
	_, _ = h.Write(wt.head[:])
	for _, e := range check.dirtyEntries {
		_, _ = io.WriteString(h, "D:"+e+"\x00")
	}
	for _, e := range check.ignoredEntries {
		_, _ = io.WriteString(h, "I:"+e+"\x00")
	}
	for _, e := range check.submoduleEntries {
		_, _ = io.WriteString(h, "S:"+e+"\x00")
	}
	cachedDiff, err := runGit(ctx, wt.path, "--no-optional-locks", "diff", "--cached", "--binary")
	if err != nil {
		check.err = trimMsg(err.Error())
		return wt, check
	}
	_, _ = io.WriteString(h, "CACHED:\x00")
	_, _ = h.Write(cachedDiff)
	worktreeDiff, err := runGit(ctx, wt.path, "--no-optional-locks", "diff", "--binary")
	if err != nil {
		check.err = trimMsg(err.Error())
		return wt, check
	}
	_, _ = io.WriteString(h, "WORKTREE:\x00")
	_, _ = h.Write(worktreeDiff)
	for _, relPath := range contentPaths {
		if err := hashWorktreePath(ctx, h, wt.path, relPath); err != nil {
			check.err = trimMsg(err.Error())
			return wt, check
		}
	}
	_, reflogDetached, adminDigest, rerr := inspectWorktreeAdminRecoverable(ctx, parentDir, wt, false)
	if rerr != nil {
		check.err = trimMsg(rerr.Error())
		return wt, check
	}
	check.reflogUnreachable = reflogDetached
	_, _ = io.WriteString(h, "ADMIN:"+adminDigest+"\x00")
	check.stateDigest = hex.EncodeToString(h.Sum(nil))

	if wt.head != zeroHash {
		targetName := tr("父工作树当前 HEAD")
		if branch, berr := runGit(ctx, parentDir, "symbolic-ref", "--quiet", "--short", "HEAD"); berr == nil {
			if b := strings.TrimSpace(string(branch)); b != "" {
				targetName = b
			}
		}
		check.compareTarget = targetName
		if _, err := runGit(ctx, parentDir, "merge-base", "--is-ancestor", hashHex(wt.head), "HEAD"); err != nil {
			if err.Error() == "exit status 1" {
				check.unmerged = true
			} else {
				check.err = trimMsg(err.Error())
			}
		}
	}
	return wt, check
}

func worktreeRemovalCheckChanged(prevWt, curWt repoWorktree, prevCheck, curCheck worktreeRemoveCheck) bool {
	return prevWt.prunable != curWt.prunable ||
		prevWt.locked != curWt.locked ||
		prevWt.head != curWt.head ||
		prevWt.branch != curWt.branch ||
		prevWt.adminDir != curWt.adminDir ||
		prevWt.adminID != curWt.adminID ||
		prevCheck.dirty != curCheck.dirty ||
		prevCheck.ignored != curCheck.ignored ||
		prevCheck.unmerged != curCheck.unmerged ||
		prevCheck.submodule != curCheck.submodule ||
		prevCheck.reflogUnreachable != curCheck.reflogUnreachable ||
		prevCheck.prunableStaged != curCheck.prunableStaged ||
		prevCheck.prunableDetached != curCheck.prunableDetached ||
		prevCheck.hasDraft != curCheck.hasDraft ||
		prevCheck.draftText != curCheck.draftText ||
		prevCheck.stateDigest != curCheck.stateDigest ||
		!slices.Equal(prevCheck.dirtyEntries, curCheck.dirtyEntries) ||
		!slices.Equal(prevCheck.ignoredEntries, curCheck.ignoredEntries) ||
		!slices.Equal(prevCheck.submoduleEntries, curCheck.submoduleEntries) ||
		curCheck.err != ""
}

func (a *app) worktreeCommitDraft(wtPath string) string {
	if wtPath == "" {
		return ""
	}
	if t := a.tabByPathMatching(wtPath); t != nil {
		if strings.TrimSpace(t.commitMsg) != "" {
			return t.commitMsg
		}
	}
	for _, r := range a.preservedRepos {
		if sameWorktreePath(r.Path, wtPath) && strings.TrimSpace(r.Draft) != "" {
			return r.Draft
		}
	}
	for _, t := range a.tabs {
		if t != nil && !t.closed && repoContains(wtPath, t.path) && strings.TrimSpace(t.commitMsg) != "" {
			return t.commitMsg
		}
	}
	for _, r := range a.preservedRepos {
		if repoContains(wtPath, r.Path) && strings.TrimSpace(r.Draft) != "" {
			return r.Draft
		}
	}
	return ""
}

func resolveLinkedWorktreeIdentity(wtPath string) (adminDir, adminID string) {
	if wtPath == "" || isDockerRepoPath(wtPath) {
		return "", ""
	}
	if _, _, isWSL := parseWSLUNCPath(wtPath); isWSL {
		return "", ""
	}
	dotGit := filepath.Join(wtPath, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil || !info.Mode().IsRegular() {
		return "", ""
	}
	f, err := os.Open(dotGit)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return "", ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	line = strings.TrimSuffix(line, "\r")
	if !strings.HasPrefix(line, "gitdir:") {
		return "", ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return "", ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(wtPath, target)
	}
	adminDir = evalPathPrefix(target)
	return adminDir, worktreeAdminIdentity(adminDir)
}

func findWorktreeInList(list []repoWorktree, wtPath string) (repoWorktree, bool) {
	for _, wt := range list {
		if sameWorktreePath(wt.path, wtPath) {
			return wt, true
		}
	}
	return repoWorktree{}, false
}

func (a *app) tabByPathMatching(path string) *repoTab {
	if path == "" {
		return nil
	}
	if tab := a.tabByPath(path); tab != nil {
		return tab
	}
	for _, t := range a.tabs {
		if t != nil && !t.closed && sameWorktreePath(t.path, path) {
			return t
		}
	}
	return nil
}

func (a *app) findWorktreeParent(wtPath string) string {
	if wtPath == "" || isDockerRepoPath(wtPath) {
		return ""
	}
	if tab := a.tabByPathMatching(wtPath); tab != nil && tab.worktreeParent != "" && !sameWorktreePath(tab.worktreeParent, wtPath) {
		return tab.worktreeParent
	}
	for _, tab := range a.tabs {
		if tab == nil || tab.closed || sameWorktreePath(tab.path, wtPath) {
			continue
		}
		if _, ok := findWorktreeInList(tab.worktrees, wtPath); ok {
			return tab.path
		}
	}
	ordered := a.repoItems()
	a.summaryMu.Lock()
	defer a.summaryMu.Unlock()
	for _, path := range ordered {
		if sameWorktreePath(path, wtPath) {
			continue
		}
		if s, ok := a.repoSummaries[path]; ok {
			if _, found := findWorktreeInList(s.worktrees, wtPath); found {
				return path
			}
		}
	}
	return ""
}

func filterWorktreesForSibling(linked []repoWorktree, selfPath, parentRepo string) []repoWorktree {
	out := make([]repoWorktree, 0, len(linked))
	for _, wt := range linked {
		if sameWorktreePath(wt.path, selfPath) || (parentRepo != "" && sameWorktreePath(wt.path, parentRepo)) {
			continue
		}
		out = append(out, wt)
	}
	return out
}

func scrubRemovedSetFromWorktrees(list []repoWorktree, removed *worktreeMembership) ([]repoWorktree, bool) {
	if len(list) == 0 || len(removed.list) == 0 {
		return list, false
	}
	changed := false
	for _, wt := range list {
		if removed.contains(wt.path) {
			changed = true
			break
		}
	}
	if !changed {
		return list, false
	}
	out := make([]repoWorktree, 0, len(list))
	for _, wt := range list {
		if removed.contains(wt.path) {
			continue
		}
		out = append(out, wt)
	}
	return out, true
}

func (a *app) applyParentWorktreeListAt(parentRepo string, linked []repoWorktree, checkedAt time.Time) bool {
	if parentRepo == "" {
		return false
	}
	if checkedAt.IsZero() {
		checkedAt = time.Now()
	}
	var parentTab *repoTab
	for _, tab := range a.tabs {
		if tab != nil && !tab.closed && sameWorktreePath(tab.path, parentRepo) {
			parentTab = tab
			break
		}
	}
	var prevWorktrees []repoWorktree
	hasPrev := false
	a.summaryMu.Lock()
	if a.repoSummaries == nil {
		a.repoSummaries = make(map[string]repoSummary)
	}
	var newerCutoff time.Time
	if parentTab != nil && parentTab.loaded {
		newerCutoff = parentTab.worktreesChecked
		prevWorktrees = parentTab.worktrees
		hasPrev = true
	}
	for path, old := range a.repoSummaries {
		if !sameWorktreePath(path, parentRepo) {
			continue
		}
		if old.worktreesChecked.After(newerCutoff) {
			newerCutoff = old.worktreesChecked
			if !hasPrev {
				prevWorktrees = old.worktrees
			}
		}
	}
	if !newerCutoff.IsZero() && checkedAt.Before(newerCutoff) {
		a.summaryMu.Unlock()
		return false
	}
	for _, tab := range a.tabs {
		if tab == nil || tab.closed || !tab.loaded {
			continue
		}
		if sameWorktreePath(tab.path, parentRepo) {
			tab.worktrees = linked
			tab.worktreesChecked = checkedAt
			continue
		}
		if tab.worktreeParent != "" && sameWorktreePath(tab.worktreeParent, parentRepo) {
			if tab.worktreesChecked.IsZero() || !checkedAt.Before(tab.worktreesChecked) {
				tab.worktrees = filterWorktreesForSibling(linked, tab.path, parentRepo)
				tab.worktreesChecked = checkedAt
			}
		}
	}
	summaryChanged := false
	for path, old := range a.repoSummaries {
		if sameWorktreePath(path, parentRepo) {
			if old.worktreesChecked.IsZero() || !checkedAt.Before(old.worktreesChecked) {
				next := old
				next.worktrees = linked
				next.worktreesChecked = checkedAt
				a.repoSummaries[path] = next
				summaryChanged = summaryChanged || !repoSummaryEqual(old, next)
			}
			continue
		}
		if tab := a.tabByPathMatching(path); tab != nil && tab.worktreeParent != "" && sameWorktreePath(tab.worktreeParent, parentRepo) {
			if old.worktreesChecked.IsZero() || !checkedAt.Before(old.worktreesChecked) {
				next := old
				next.worktrees = filterWorktreesForSibling(linked, path, parentRepo)
				next.worktreesChecked = checkedAt
				a.repoSummaries[path] = next
				summaryChanged = summaryChanged || !repoSummaryEqual(old, next)
			}
		}
	}
	a.summaryMu.Unlock()
	if summaryChanged {
		a.bumpRepoSummaryRev()
	}
	a.reconcileRemovedWorktrees(parentRepo, prevWorktrees, linked)
	return true
}

type worktreeMembership struct {
	canon map[string]struct{}
	eval  map[string]struct{}
	paths *worktreePathMemo
	list  []repoWorktree
}

// worktreePathMemo is scoped to one worktree update. Tab and sidebar lists
// often contain the same paths, so share the filesystem lookups across them.
type worktreePathMemo struct {
	canonical map[string]string
	prefixes  map[string]string
}

func (m *worktreePathMemo) canonicalPath(path string) string {
	if cached, ok := m.canonical[path]; ok {
		return cached
	}
	if m.canonical == nil {
		m.canonical = make(map[string]string)
	}
	clean := canonicalRepoDir(path)
	m.canonical[path] = clean
	return clean
}

func (m *worktreePathMemo) resolvePrefix(path string) string {
	clean := m.canonicalPath(path)
	if clean == "" || isDockerRepoPath(clean) {
		return clean
	}
	if _, _, isWSL := parseWSLUNCPath(clean); isWSL {
		return clean
	}
	if cached, ok := m.prefixes[clean]; ok {
		return cached
	}
	if m.prefixes == nil {
		m.prefixes = make(map[string]string)
	}
	if info, err := os.Lstat(clean); err == nil && info.Mode()&os.ModeSymlink != 0 {
		resolved := evalPathPrefix(clean)
		m.prefixes[clean] = resolved
		return resolved
	}
	parent := filepath.Dir(clean)
	if parent == clean {
		m.prefixes[clean] = clean
		return clean
	}
	resolvedParent, ok := m.prefixes[parent]
	if !ok {
		resolvedParent = m.resolvePrefix(parent)
	}
	resolved := filepath.Join(resolvedParent, filepath.Base(clean))
	m.prefixes[clean] = resolved
	return resolved
}

func newWorktreeMembership(list []repoWorktree, paths *worktreePathMemo) *worktreeMembership {
	canon := make(map[string]struct{}, len(list))
	for _, wt := range list {
		canon[paths.canonicalPath(wt.path)] = struct{}{}
	}
	return &worktreeMembership{canon: canon, paths: paths, list: list}
}

func newPathMembership(paths []string, memo *worktreePathMemo) *worktreeMembership {
	list := make([]repoWorktree, len(paths))
	for i, p := range paths {
		list[i] = repoWorktree{path: p}
	}
	return newWorktreeMembership(list, memo)
}

func (m *worktreeMembership) contains(path string) bool {
	if len(m.list) == 0 {
		return false
	}
	if _, ok := m.canon[m.paths.canonicalPath(path)]; ok {
		return true
	}
	if m.eval == nil {
		m.eval = make(map[string]struct{}, len(m.list))
		for _, wt := range m.list {
			m.eval[m.paths.resolvePrefix(wt.path)] = struct{}{}
		}
	}
	_, ok := m.eval[m.paths.resolvePrefix(path)]
	return ok
}

func matchMovedWorktreeTarget(oldWt repoWorktree, linked []repoWorktree) (repoWorktree, bool) {
	if oldWt.adminID == "" {
		return repoWorktree{}, false
	}
	var target repoWorktree
	for _, cand := range linked {
		if cand.adminID != oldWt.adminID || (oldWt.adminDir != "" && cand.adminDir != oldWt.adminDir) || !isGitWorkTree(cand.path) {
			continue
		}
		if target.path != "" {
			return repoWorktree{}, false
		}
		target = cand
	}
	return target, target.path != ""
}

func (a *app) moveWorktreeTab(tab *repoTab, index int, newPath, parentRepo, adminDir, adminID string) {
	if dest := a.tabByPathMatching(newPath); dest != nil && dest != tab {
		if strings.TrimSpace(tab.commitMsg) != "" {
			if strings.TrimSpace(dest.commitMsg) == "" {
				dest.commitMsg = tab.commitMsg
				dest.commitAmend = tab.commitAmend
				dest.commitProv = tab.commitProv
				dest.commitProvEdited = tab.commitProvEdited
			} else if dest.commitMsg != tab.commitMsg || dest.commitAmend != tab.commitAmend ||
				dest.commitProv != tab.commitProv || dest.commitProvEdited != tab.commitProvEdited {
				a.archiveWorktreeDraft(savedRepoForTab(tab))
			}
		}
		if a.activeTab() == tab {
			a.activate(a.tabIndex(dest.path))
		}
		tab.restorePending = false
		a.closeTab(index)
		return
	}
	tab.path = newPath
	tab.worktreeParent = parentRepo
	tab.worktreeAdminDir, tab.worktreeAdminID = adminDir, adminID
	tab.worktreeCache = nil
	tab.refWatch = nil
	tab.refsChecked = time.Time{}
	tab.wtParentCheckedAt = time.Time{}
	if tab.loaded || a.activeTab() == tab {
		a.reload(tab)
	}
}

func (a *app) migrateMovedWorktree(parentRepo, oldPath, newPath, adminDir, adminID string) {
	if oldPath == "" || newPath == "" || sameWorktreePath(oldPath, newPath) {
		return
	}
	oldRoot := evalPathPrefix(oldPath)
	newRoot := evalPathPrefix(newPath)
	var paths worktreePathMemo
	moveDir := func(path string) string {
		if path == "" || isDockerRepoPath(path) {
			return path
		}
		canonical := paths.resolvePrefix(path)
		if canonical == oldRoot {
			return newPath
		}
		if repoContains(oldRoot, canonical) {
			rel, err := filepath.Rel(oldRoot, canonical)
			if err == nil {
				return filepath.Join(newRoot, rel)
			}
		}
		return path
	}
	// The outer worktree identity is verified by the caller. A nested repository
	// follows only if its old path disappeared and Git still exists at its new path.
	moved := make(map[string]string)
	moveRepo := func(path string) string {
		if dest, ok := moved[path]; ok {
			return dest
		}
		dest := moveDir(path)
		if dest != path && dest != newPath && (isGitWorkTree(path) || !isGitWorkTree(dest)) {
			dest = path
		}
		moved[path] = dest
		return dest
	}
	for i := len(a.tabs) - 1; i >= 0; i-- {
		tab := a.tabs[i]
		if tab == nil || tab.closed {
			continue
		}
		if dest := moveRepo(tab.path); dest != tab.path {
			if dest == newPath {
				a.moveWorktreeTab(tab, i, dest, parentRepo, adminDir, adminID)
			} else {
				nestedAdmin, nestedID := resolveLinkedWorktreeIdentity(dest)
				a.moveWorktreeTab(tab, i, dest, moveDir(tab.worktreeParent), nestedAdmin, nestedID)
			}
		}
	}
	savedByPath := make(map[string]int, len(a.preservedRepos))
	updatedSaved := make([]savedRepo, 0, len(a.preservedRepos))
	for _, r := range a.preservedRepos {
		original := r
		r.Path = moveRepo(r.Path)
		if r.Path != original.Path {
			if r.Path == newPath {
				r.WorktreeParent, r.WorktreeAdminID = parentRepo, adminID
			} else {
				r.WorktreeParent = moveDir(r.WorktreeParent)
				_, r.WorktreeAdminID = resolveLinkedWorktreeIdentity(r.Path)
			}
			if tab := a.tabByPathMatching(r.Path); tab != nil && !tab.restorePending {
				live := savedRepoForTab(tab)
				if r.Draft != live.Draft || r.Amend != live.Amend ||
					r.Provenance != live.Provenance || r.ProvenanceEdited != live.ProvenanceEdited {
					a.archiveWorktreeDraft(original)
				}
				continue
			}
		}
		if i, ok := savedByPath[r.Path]; ok {
			if updatedSaved[i].Draft == "" {
				updatedSaved[i] = r
			} else if updatedSaved[i] != r {
				a.archiveWorktreeDraft(original)
			}
			continue
		}
		savedByPath[r.Path] = len(updatedSaved)
		updatedSaved = append(updatedSaved, r)
	}
	a.preservedRepos = updatedSaved

	movePaths := func(paths []string) []string {
		out := make([]string, 0, len(paths))
		seen := make(map[string]bool, len(paths))
		for _, path := range paths {
			dest := moveRepo(path)
			if !seen[dest] {
				out = append(out, dest)
				seen[dest] = true
			}
		}
		return out
	}
	a.found = movePaths(a.found)
	a.foundFrom = moveDir(a.foundFrom)
	a.preservedFound = movePaths(a.preservedFound)
	a.preservedFoundFrom = moveDir(a.preservedFoundFrom)
	a.preservedActive = moveRepo(a.preservedActive)
	if recent := movePaths(a.recent); !slices.Equal(recent, a.recent) {
		a.setRecent(recent)
	}
	if moveRepo(a.bannerPath) != a.bannerPath {
		a.setBanner("", "")
	}
	a.summaryMu.Lock()
	for path := range a.repoSummaries {
		if moveRepo(path) != path {
			delete(a.repoSummaries, path)
		}
	}
	a.summaryMu.Unlock()
	delete(a.wtProbedAt, oldRoot)
	delete(a.nestedScanGen, oldRoot)
}

func (a *app) reconcileRemovedWorktrees(parentRepo string, prev, next []repoWorktree) {
	if parentRepo == "" {
		return
	}
	var childTabs []*repoTab
	for _, tab := range a.tabs {
		if tab != nil && !tab.closed && tab.worktreeParent != "" && sameWorktreePath(tab.worktreeParent, parentRepo) {
			childTabs = append(childTabs, tab)
		}
	}
	sameList := len(prev) == len(next) && slices.Equal(prev, next)
	if (len(prev) == 0 || sameList) && len(childTabs) == 0 {
		return
	}

	var paths worktreePathMemo
	nextSet := newWorktreeMembership(next, &paths)
	var missing []repoWorktree
	seenMissing := make(map[string]int)
	addMissing := func(wt repoWorktree) {
		key := paths.canonicalPath(wt.path)
		if i, dup := seenMissing[key]; dup {
			if missing[i].adminID == "" && wt.adminID != "" {
				missing[i] = wt
			}
			return
		}
		seenMissing[key] = len(missing)
		missing = append(missing, wt)
	}
	if !sameList {
		for _, wt := range prev {
			if !nextSet.contains(wt.path) {
				addMissing(wt)
			}
		}
	}
	for _, tab := range childTabs {
		if !nextSet.contains(tab.path) {
			addMissing(repoWorktree{
				path:     tab.path,
				adminDir: tab.worktreeAdminDir,
				adminID:  tab.worktreeAdminID,
			})
		}
	}
	if len(missing) == 0 {
		return
	}

	var removed []string
	for _, wt := range missing {
		if wt.path == "" || isDockerRepoPath(wt.path) || isGitWorkTree(wt.path) {
			continue
		}
		if target, ok := matchMovedWorktreeTarget(wt, next); ok {
			a.migrateMovedWorktree(parentRepo, wt.path, target.path, target.adminDir, target.adminID)
			continue
		}
		removed = append(removed, wt.path)
	}
	if len(removed) > 0 {
		a.cleanupRemovedWorktreesState(parentRepo, removed, true, &paths)
	}
}

func (a *app) probeParentWorktreeRemoval(parentRepo, wtPath string, keepRunning func() bool, onDone func()) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		checkedAt := time.Now()
		linked, err := listWorktrees(ctx, parentRepo)
		a.post(func() {
			if onDone != nil {
				onDone()
			}
			if a.closed || (keepRunning != nil && !keepRunning()) || err != nil {
				return
			}
			if !a.applyParentWorktreeListAt(parentRepo, linked, checkedAt) {
				return
			}
			if _, ok := findWorktreeInList(linked, wtPath); !ok && !isGitWorkTree(wtPath) {
				a.cleanupRemovedWorktreeState(parentRepo, wtPath, true)
			}
		})
	}()
}

func (a *app) probeRemovedWorktreeForTab(t *repoTab) {
	if a.closed || t == nil || t.closed || t.wtParentChecking || isDockerRepoPath(t.path) {
		return
	}
	if !t.wtParentCheckedAt.IsZero() && time.Since(t.wtParentCheckedAt) < 10*time.Second {
		return
	}
	parentRepo := a.findWorktreeParent(t.path)
	if parentRepo == "" {
		return
	}
	t.wtParentChecking = true
	t.wtParentCheckedAt = time.Now()
	tabPath, gen := t.path, t.generation
	a.probeParentWorktreeRemoval(parentRepo, tabPath, func() bool {
		return !t.closed && t.generation == gen
	}, func() {
		t.wtParentChecking = false
	})
}

func (a *app) probeRemovedWorktreePath(parentRepo, wtPath string) {
	if a.closed || parentRepo == "" || wtPath == "" || isDockerRepoPath(wtPath) {
		return
	}
	wtKey := evalPathPrefix(wtPath)
	if a.wtProbing[wtKey] {
		return
	}
	if last, ok := a.wtProbedAt[wtKey]; ok && time.Since(last) < 10*time.Second {
		return
	}
	if a.wtProbing == nil {
		a.wtProbing = make(map[string]bool)
	}
	if a.wtProbedAt == nil {
		a.wtProbedAt = make(map[string]time.Time)
	}
	a.wtProbing[wtKey] = true
	a.wtProbedAt[wtKey] = time.Now()
	a.probeParentWorktreeRemoval(parentRepo, wtPath, nil, func() {
		delete(a.wtProbing, wtKey)
	})
}

func (a *app) cleanupRemovedWorktreeState(parentRepo, removedPath string, preserveDraft bool) {
	if removedPath == "" {
		return
	}
	a.cleanupRemovedWorktreesState(parentRepo, []string{removedPath}, preserveDraft, &worktreePathMemo{})
}

func (a *app) cleanupRemovedWorktreesState(parentRepo string, removedPaths []string, preserveDraft bool, paths *worktreePathMemo) {
	if len(removedPaths) == 0 {
		return
	}
	removedSet := newPathMembership(removedPaths, paths)
	activePath := ""
	if active := a.activeTab(); active != nil {
		activePath = active.path
	}
	wasActive := activePath != "" && removedSet.contains(activePath)

	if wasActive && parentRepo != "" {
		for i, tab := range a.tabs {
			if sameWorktreePath(tab.path, parentRepo) && !removedSet.contains(tab.path) {
				a.activate(i)
				break
			}
		}
	}

	isExactRemoved := func(p string) bool {
		return removedSet.contains(p)
	}
	isNestedUnderRemoved := func(p string) bool {
		if isGitWorkTree(p) {
			return false
		}
		for _, root := range removedPaths {
			if repoContains(root, p) {
				return true
			}
		}
		return false
	}
	isRemovedOrNested := func(p string) bool {
		return isExactRemoved(p) || isNestedUnderRemoved(p)
	}

	hadDraft := false
	for i := len(a.tabs) - 1; i >= 0; i-- {
		tab := a.tabs[i]
		exact := isExactRemoved(tab.path)
		if !exact && !isNestedUnderRemoved(tab.path) {
			continue
		}
		// Nested repo drafts were never confirmed in the outer worktree removal dialog.
		keepTabDraft := preserveDraft || !exact
		if keepTabDraft && strings.TrimSpace(tab.commitMsg) != "" {
			a.archiveWorktreeDraft(savedRepoForTab(tab))
			hadDraft = true
		}
		a.closeTab(i)
	}
	a.preservedRepos = slices.DeleteFunc(a.preservedRepos, func(r savedRepo) bool {
		exact := isExactRemoved(r.Path)
		if !exact && !isNestedUnderRemoved(r.Path) {
			return false
		}
		keepSavedDraft := preserveDraft || !exact
		if keepSavedDraft && strings.TrimSpace(r.Draft) != "" {
			a.archiveWorktreeDraft(r)
			hadDraft = true
		}
		return true
	})
	if slices.ContainsFunc(a.recent, isRemovedOrNested) {
		a.setRecent(slices.DeleteFunc(slices.Clone(a.recent), isRemovedOrNested))
	}
	a.found = slices.DeleteFunc(a.found, isRemovedOrNested)
	a.preservedFound = slices.DeleteFunc(a.preservedFound, isRemovedOrNested)
	if isRemovedOrNested(a.preservedActive) {
		a.preservedActive = parentRepo
	}
	if a.foundFrom != "" && isExactRemoved(a.foundFrom) {
		if len(a.found) == 0 {
			a.foundFrom = ""
		} else if parentRepo != "" {
			a.foundFrom = parentRepo
		}
	}
	if a.preservedFoundFrom != "" && isExactRemoved(a.preservedFoundFrom) {
		a.preservedFoundFrom = ""
		if len(a.preservedFound) > 0 {
			a.preservedFoundFrom = parentRepo
		}
	}
	if a.bannerPath != "" && isRemovedOrNested(a.bannerPath) {
		a.setBanner("", "")
	}
	checkedAt := time.Now()
	for _, tab := range a.tabs {
		if tab == nil || tab.closed {
			continue
		}
		if updated, changed := scrubRemovedSetFromWorktrees(tab.worktrees, removedSet); changed {
			tab.worktrees = updated
			tab.worktreesChecked = checkedAt
		}
		if parentRepo != "" && sameWorktreePath(tab.path, parentRepo) {
			tab.worktreesChecked = checkedAt
		}
	}
	summaryChanged := false
	a.summaryMu.Lock()
	if a.repoSummaries == nil {
		a.repoSummaries = make(map[string]repoSummary)
	}
	for k, s := range a.repoSummaries {
		if isRemovedOrNested(k) {
			delete(a.repoSummaries, k)
			summaryChanged = true
			continue
		}
		if updated, changed := scrubRemovedSetFromWorktrees(s.worktrees, removedSet); changed {
			s.worktrees = updated
			s.worktreesChecked = checkedAt
			a.repoSummaries[k] = s
			summaryChanged = true
		}
		if parentRepo != "" && sameWorktreePath(k, parentRepo) {
			s.worktreesChecked = checkedAt
			a.repoSummaries[k] = s
		}
	}
	if parentRepo != "" {
		s := a.repoSummaries[parentRepo]
		s.worktreesChecked = checkedAt
		a.repoSummaries[parentRepo] = s
	}
	a.summaryMu.Unlock()
	if summaryChanged {
		a.bumpRepoSummaryRev()
	}
	for _, rp := range removedPaths {
		key := paths.resolvePrefix(rp)
		delete(a.wtProbedAt, key)
		delete(a.nestedScanGen, key)
	}

	if hadDraft {
		a.pendingToast = tr("工作树已移除，提交草稿已保留")
	}

	if wasActive && parentRepo != "" && a.tabByPathMatching(parentRepo) == nil && isGitWorkTree(parentRepo) {
		a.openRoot(parentRepo)
	}
}

func (a *app) finishWorktreeCleanup(parentRepo, removedPath, toastMsg string) {
	a.cleanupRemovedWorktreeState(parentRepo, removedPath, false)
	a.summaryMu.Lock()
	if summary, ok := a.repoSummaries[parentRepo]; ok {
		summary.checked = time.Time{}
		a.repoSummaries[parentRepo] = summary
	}
	a.summaryMu.Unlock()
	if tab := a.tabByPathMatching(parentRepo); tab != nil {
		a.reload(tab)
	} else {
		a.refreshRepoSummary(parentRepo)
	}
	if toastMsg != "" {
		a.pendingToast = toastMsg
	}
}

func (a *app) runPruneWorktreeRecord(parentRepo, wtPath string) {
	if parentRepo == "" || wtPath == "" {
		return
	}
	if a.worktreeCommitDraft(wtPath) != "" {
		a.openWorktreeRemoveModal(parentRepo, repoWorktree{path: wtPath, prunable: "prunable"})
		return
	}
	w := a.startGitWrite("正在清理失效工作树")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := pruneWorktreeRecord(ctx, parentRepo, wtPath, false)
		a.post(func() {
			a.finishGitWrite(w)
			if a.closed {
				return
			}
			if err != nil {
				a.setBanner(tr("清理工作树失败：")+trimMsg(err.Error()), parentRepo)
				if tab := a.tabByPath(parentRepo); tab != nil {
					a.reload(tab)
				} else {
					a.refreshRepoSummary(parentRepo)
				}
				return
			}
			a.finishWorktreeCleanup(parentRepo, wtPath, tr("已清理失效工作树记录"))
		})
	}()
}

func (a *app) openWorktreeRemoveModal(parentRepo string, wt repoWorktree) {
	a.wtRemove.gen++
	gen := a.wtRemove.gen
	draft := a.worktreeCommitDraft(wt.path)
	a.wtRemove = worktreeDialog{
		parentRepo: parentRepo,
		wt:         wt,
		check:      worktreeRemoveCheck{checking: true, locked: wt.locked, hasDraft: draft != "", draftText: draft},
		gen:        gen,
	}
	a.showWorktreeRemove = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		freshWt, check := inspectWorktreeRemoval(ctx, parentRepo, wt)
		a.post(func() {
			if a.closed || !a.showWorktreeRemove || a.wtRemove.gen != gen {
				return
			}
			curDraft := a.worktreeCommitDraft(freshWt.path)
			check.hasDraft = curDraft != ""
			check.draftText = curDraft
			a.wtRemove.wt = freshWt
			a.wtRemove.check = check
		})
	}()
}

func (a *app) runRemoveWorktree() {
	d := a.wtRemove
	if d.busy || d.parentRepo == "" || d.wt.path == "" {
		return
	}
	if t := a.tabByPath(d.wt.path); t != nil && (t.commitBusy || t.anySyncBusy()) {
		a.wtRemove.err = tr("该工作树正在执行 Git 操作，请稍后再试。")
		return
	}
	curDraft := a.worktreeCommitDraft(d.wt.path)
	if (curDraft != "") != d.check.hasDraft || curDraft != d.check.draftText {
		a.wtRemove.check.hasDraft = curDraft != ""
		a.wtRemove.check.draftText = curDraft
		a.wtRemove.force = false
		a.wtRemove.err = tr("工作树状态已变化，请重新确认后再移除。")
		return
	}
	a.wtRemove.busy = true
	a.wtRemove.err = ""
	gen := d.gen
	writeLabel := "正在移除工作树"
	if d.wt.prunable != "" {
		writeLabel = "正在清理失效工作树"
	}
	w := a.startGitWrite(writeLabel)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ctx, release := acquireWorktreeLanes(ctx, d.parentRepo, d.wt.path)
		defer release()
		freshWt, freshCheck := inspectWorktreeRemoval(ctx, d.parentRepo, d.wt)
		freshCheck.hasDraft = d.check.hasDraft
		freshCheck.draftText = d.check.draftText
		if worktreeRemovalCheckChanged(d.wt, freshWt, d.check, freshCheck) {
			a.post(func() {
				a.finishGitWrite(w)
				if a.closed || a.wtRemove.gen != gen {
					return
				}
				latestDraft := a.worktreeCommitDraft(freshWt.path)
				freshCheck.hasDraft = latestDraft != ""
				freshCheck.draftText = latestDraft
				a.wtRemove.busy = false
				a.wtRemove.wt = freshWt
				a.wtRemove.check = freshCheck
				a.wtRemove.force = false
				a.wtRemove.err = tr("工作树状态已变化，请重新确认后再移除。")
			})
			return
		}

		if d.wt.prunable != "" {
			err := pruneWorktreeRecordLocked(ctx, d.parentRepo, freshWt.path, d.force)
			a.post(func() {
				a.finishGitWrite(w)
				if a.closed || a.wtRemove.gen != gen {
					return
				}
				a.wtRemove.busy = false
				if err != nil {
					a.wtRemove.err = trimMsg(err.Error())
					return
				}
				a.showWorktreeRemove = false
				a.finishWorktreeCleanup(d.parentRepo, d.wt.path, tr("已清理失效工作树记录"))
			})
			return
		}

		err := removeWorktree(ctx, d.parentRepo, freshWt.path, d.force)
		a.post(func() {
			a.finishGitWrite(w)
			if a.closed || a.wtRemove.gen != gen {
				return
			}
			a.wtRemove.busy = false
			if err != nil {
				a.wtRemove.err = trimMsg(err.Error())
				return
			}
			a.showWorktreeRemove = false
			a.finishWorktreeCleanup(d.parentRepo, d.wt.path, tr("已移除工作树"))
		})
	}()
}

func (a *app) worktreeRemoveModal() {
	if !a.showWorktreeRemove {
		return
	}

	d := &a.wtRemove
	wt := d.wt
	title := tr("移除工作树")
	confirmLabel := tr("移除工作树")
	if wt.prunable != "" {
		title = tr("清理失效工作树")
		confirmLabel = tr("清理记录")
	}
	hasRisk := d.check.dirty || d.check.ignored || d.check.unmerged || d.check.submodule || d.check.reflogUnreachable || d.check.prunableStaged || d.check.prunableDetached || d.check.hasDraft
	canConfirm := !d.busy && !d.check.checking && wt.locked == "" && d.check.err == "" && (!hasRisk || d.force)

	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("worktree-remove-modal", &a.showWorktreeRemove, title, 440, d.busy, func() {
		ui.Text(worktreeRowLabel(wt)).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text))
		ui.Text(wt.path).Style(style.FontSize(12), style.Font(currentMonoFont()), style.TextColor(style.Palette.TextMuted))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.check.checking {
			ui.Text(tr("正在检查工作树状态…")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		} else if wt.locked != "" {
			msg := tr("该工作树已锁定，请先解锁后再移除。")
			if wt.locked != worktreeMarkLocked {
				msg += " (" + wt.locked + ")"
			}
			ui.Text(msg).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		} else if d.check.err != "" {
			ui.Text(tr("安全检查失败，无法确认工作树是否安全移除。")).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		} else if wt.prunable != "" {
			if hasRisk {
				if d.check.prunableStaged {
					ui.Text(tr("该失效工作树的索引中仍包含仅暂存的改动，清理后将难以恢复。")).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
				}
				if d.check.prunableDetached {
					ui.Text(tr("该失效工作树包含未在任何分支上的游离提交或 reflog 记录，清理后将难以恢复。")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
				}
				if d.check.hasDraft {
					ui.Text(tr("应用内仍有未提交的提交说明草稿，清理后将一并清除。")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
				}
				// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.force in a *ui.Signal and pass it
				ui.Checkbox(draftSignal(&d.force), tr("强制清理（放弃索引、reflog 与草稿）")).Key("wt-force-remove")
			} else {
				ui.Text(tr("该工作树目录已不存在，清理仅移除 Git 中的失效记录。")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}
		} else if hasRisk {
			if d.check.dirty {
				ui.Text(tr("存在未提交或未跟踪的改动，强制移除将丢失这些改动。")).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
			if d.check.ignored {
				ui.Text(tr("存在被忽略的文件，移除工作树会一并删除它们。")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
			}
			if d.check.submodule {
				ui.Text(tr("包含已初始化的子模块，强制移除将删除子模块目录。")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
			}
			if d.check.unmerged {
				target := d.check.compareTarget
				if target == "" {
					target = tr("父工作树当前 HEAD")
				}
				ui.Textf(tr("该工作树的提交尚未合并到 %s。"), target).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
			}
			if d.check.reflogUnreachable {
				ui.Text(tr("该工作树的 reflog 中仍有未在任何分支上的提交，移除后将难以恢复。")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
			}
			if d.check.hasDraft {
				ui.Text(tr("应用内仍有未提交的提交说明草稿，移除后将一并清除。")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
			}
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.force in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.force), tr("强制移除（忽略上述风险并删除目录）")).Key("wt-force-remove")
		} else {
			ui.Text(tr("工作区干净且提交已合并，移除后将删除该工作树目录。")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.check.err != "" {
			ui.Text(d.check.err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.err != "" {
			ui.Text(d.err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
	}, func() {
		// TODO(mygo 1.0): this handler changes a.showWorktreeRemove, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("wt-remove-cancel").Disabled(d.busy).OnClick(func() {
			a.showWorktreeRemove = false
		})
		dangerButton("wt-remove-confirm", confirmLabel).Disabled(!canConfirm).OnClick(func() {
			a.runRemoveWorktree()
		})
	})
}
