package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

var errDiscardTargetChanged = errors.New("文件状态已变化，未执行丢弃")

type discardEntry struct {
	rel     string
	mode    os.FileMode
	size    int64
	sha256  string
	link    string
	missing bool
	info    os.FileInfo
	// Docker container metadata (used when repo is a container path).
	dockerMeta dockerFileMeta
	dockerHash string
}

type discardPlan struct {
	repo         string
	file         fileChange
	untracked    bool
	isDir        bool
	indexStatus  byte
	workStatus   byte
	indexVersion string
	// For tracked files: snapshot of the single path.
	trackedEntry discardEntry
	// For untracked files/dirs: exact confirmed non-ignored files outside nested repos.
	targets []discardEntry
	// Parent directories (within the confirmed untracked root) that may be pruned if empty.
	pruneDirs []string
	// Whether ignored files or nested repos exist under an untracked directory.
	skippedCount int
}

func discardTargetChangedError(detail string) error {
	if detail == "" {
		return errDiscardTargetChanged
	}
	return fmt.Errorf("%w：%s", errDiscardTargetChanged, detail)
}

func normalizeDiscardPath(dir, rel string) (string, error) {
	if isDockerRepoPath(dir) {
		return safeRepoRelPath(rel)
	}
	if rel == "" {
		return "", errors.New("文件路径为空")
	}
	base, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return "", err
	}
	if !pathWithinBase(base, abs) {
		return "", errors.New("路径超出仓库")
	}
	cleaned := strings.TrimSuffix(rel, "/")
	if cleaned == "" || cleaned == "." {
		return "", errors.New("路径超出仓库")
	}
	return cleaned, nil
}

func queryLiveFileStatus(ctx context.Context, dir, rel string) (indexStatus, workStatus byte, untracked, found bool, err error) {
	out, err := runGit(ctx, dir, "--no-optional-locks", "--literal-pathspecs", "status", "--porcelain=v1", "-z", "--untracked-files=normal", "--", rel)
	if err != nil {
		return 0, 0, false, false, err
	}
	files := parsePorcelainZ(out)
	trimmed := strings.TrimSuffix(rel, "/")
	for _, f := range files {
		ft := strings.TrimSuffix(f.path, "/")
		if f.path == rel || ft == trimmed {
			return f.indexStatus, f.workStatus, f.extra == "未跟踪", true, nil
		}
	}
	return 0, 0, false, false, nil
}

func listUntrackedFiles(ctx context.Context, dir, rel string) (files []string, skipped int, err error) {
	raw, err := runGit(ctx, dir, "--no-optional-locks", "--literal-pathspecs", "ls-files", "--others", "--exclude-standard", "-z", "--", rel)
	if err != nil {
		return nil, 0, err
	}
	for _, rec := range bytes.Split(raw, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		p := string(rec)
		// Trailing slash indicates a nested git repository or unexpanded directory.
		if strings.HasSuffix(p, "/") {
			skipped++
			continue
		}
		if !isDockerRepoPath(dir) && hasNestedGitRepo(dir, p) {
			skipped++
			continue
		}
		files = append(files, p)
	}
	slices.Sort(files)
	return files, skipped, nil
}

func hasNestedGitRepo(repoDir, rel string) bool {
	parts := strings.Split(strings.TrimSuffix(rel, "/"), "/")
	// Check every intermediate directory between repoDir and the file itself.
	cur := repoDir
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "" {
			continue
		}
		cur = filepath.Join(cur, parts[i])
		if _, err := os.Lstat(filepath.Join(cur, ".git")); err == nil {
			return true
		}
	}
	return false
}

func snapshotLocalEntry(dir, rel string) (discardEntry, error) {
	entry := discardEntry{rel: rel}
	base, err := filepath.Abs(dir)
	if err != nil {
		return entry, err
	}
	abs, err := filepath.Abs(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		return entry, err
	}
	if !pathWithinBase(base, abs) {
		return entry, errors.New("路径超出仓库")
	}
	info, err := os.Lstat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			entry.missing = true
			return entry, nil
		}
		return entry, err
	}
	entry.info = info
	entry.mode = info.Mode()
	entry.size = info.Size()
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(abs)
		if err != nil {
			return entry, err
		}
		entry.link = target
		return entry, nil
	}
	if info.Mode().IsRegular() {
		f, err := os.Open(abs)
		if err != nil {
			return entry, err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return entry, err
		}
		entry.sha256 = hex.EncodeToString(h.Sum(nil))
	}
	return entry, nil
}

func sameLocalEntry(a, b discardEntry) bool {
	if a.missing != b.missing {
		return false
	}
	if a.missing {
		return true
	}
	if a.mode != b.mode || a.size != b.size {
		return false
	}
	if a.info != nil && b.info != nil && !os.SameFile(a.info, b.info) {
		return false
	}
	if a.mode&os.ModeSymlink != 0 {
		return a.link == b.link
	}
	if a.mode.IsRegular() {
		return a.sha256 == b.sha256
	}
	return true
}

func collectPruneDirs(rootRel string, fileRels []string) []string {
	rootTrim := strings.TrimSuffix(rootRel, "/")
	seen := map[string]bool{}
	var dirs []string
	for _, rel := range fileRels {
		d := path.Dir(rel)
		for d != "." && d != "/" && d != "" && (d == rootTrim || strings.HasPrefix(d, rootTrim+"/")) {
			if !seen[d] {
				seen[d] = true
				dirs = append(dirs, d)
			}
			next := path.Dir(d)
			if next == d {
				break
			}
			d = next
		}
	}
	// Sort deepest paths first so rmdir can prune bottom-up.
	slices.SortFunc(dirs, func(a, b string) int {
		da := strings.Count(a, "/")
		db := strings.Count(b, "/")
		if da != db {
			return db - da
		}
		return strings.Compare(b, a)
	})
	return dirs
}

func prepareDiscardPlan(ctx context.Context, dir string, f fileChange) (*discardPlan, error) {
	cleanRel, err := normalizeDiscardPath(dir, f.path)
	if err != nil {
		return nil, err
	}
	untracked := f.extra == "未跟踪"
	isDir := strings.HasSuffix(f.path, "/")
	indexStatus, workStatus, liveUntracked, found, err := queryLiveFileStatus(ctx, dir, cleanRel)
	if err != nil {
		return nil, err
	}
	if found {
		untracked = liveUntracked
	}
	plan := &discardPlan{
		repo:        dir,
		file:        f,
		untracked:   untracked,
		isDir:       isDir,
		indexStatus: indexStatus,
		workStatus:  workStatus,
	}
	if !untracked {
		versions := worktreeIndexVersions(ctx, dir, []string{cleanRel})
		plan.indexVersion = versions[cleanRel]
		if !isDockerRepoPath(dir) {
			entry, err := snapshotLocalEntry(dir, cleanRel)
			if err != nil {
				return nil, err
			}
			plan.trackedEntry = entry
			plan.isDir = !entry.missing && entry.mode.IsDir()
		} else {
			meta, err := dockerStatOne(ctx, dir, cleanRel)
			if err == nil {
				plan.trackedEntry = discardEntry{rel: cleanRel, dockerMeta: meta}
				plan.isDir = meta.kind == 'D'
				if meta.regular() {
					if hashes, hErr := dockerHashFiles(ctx, dir, []string{cleanRel}); hErr == nil && len(hashes) == 1 {
						plan.trackedEntry.dockerHash = hashes[0]
					}
				}
			} else {
				plan.trackedEntry = discardEntry{rel: cleanRel, missing: true}
			}
		}
		return plan, nil
	}

	// Untracked path: expand to confirmed non-ignored files outside nested git repos.
	targetList, skipped, err := listUntrackedFiles(ctx, dir, cleanRel)
	if err != nil {
		return nil, err
	}
	plan.skippedCount = skipped
	if !isDockerRepoPath(dir) {
		abs := filepath.Join(dir, filepath.FromSlash(cleanRel))
		if info, statErr := os.Lstat(abs); statErr == nil && info.Mode().IsDir() {
			plan.isDir = true
		}
		for _, rel := range targetList {
			entry, err := snapshotLocalEntry(dir, rel)
			if err != nil {
				return nil, err
			}
			if entry.missing || entry.mode.IsDir() {
				continue
			}
			plan.targets = append(plan.targets, entry)
		}
		if plan.isDir {
			plan.pruneDirs = collectPruneDirs(cleanRel, targetList)
		}
		return plan, nil
	}

	if len(targetList) > 0 {
		metas, err := dockerStatPaths(ctx, dir, targetList)
		if err != nil {
			return nil, err
		}
		var regPaths []string
		var regIdx []int
		for i, rel := range targetList {
			entry := discardEntry{rel: rel, dockerMeta: metas[i]}
			if metas[i].kind == 'D' {
				continue
			}
			if metas[i].regular() {
				regPaths = append(regPaths, rel)
				regIdx = append(regIdx, len(plan.targets))
			}
			plan.targets = append(plan.targets, entry)
		}
		if len(regPaths) > 0 {
			if hashes, hErr := dockerHashFiles(ctx, dir, regPaths); hErr == nil && len(hashes) == len(regPaths) {
				for j, idx := range regIdx {
					plan.targets[idx].dockerHash = hashes[j]
				}
			}
		}
		if plan.isDir || (len(targetList) == 1 && targetList[0] != cleanRel) {
			plan.isDir = true
			plan.pruneDirs = collectPruneDirs(cleanRel, targetList)
		}
	}
	return plan, nil
}

func executeDiscardPlan(ctx context.Context, dir string, plan *discardPlan) error {
	if plan == nil {
		return errors.New("缺少丢弃确认信息")
	}
	cleanRel, err := normalizeDiscardPath(dir, plan.file.path)
	if err != nil {
		return err
	}
	indexStatus, workStatus, liveUntracked, found, err := queryLiveFileStatus(ctx, dir, cleanRel)
	if err != nil {
		return err
	}
	if !found {
		return discardTargetChangedError("目标已不存在或不再有改动")
	}
	if liveUntracked != plan.untracked || indexStatus != plan.indexStatus || workStatus != plan.workStatus {
		return discardTargetChangedError("暂存或跟踪状态已变化")
	}
	if !plan.untracked {
		versions := worktreeIndexVersions(ctx, dir, []string{cleanRel})
		if versions[cleanRel] != plan.indexVersion {
			return discardTargetChangedError("暂存区内容已变化")
		}
		if !isDockerRepoPath(dir) {
			cur, err := snapshotLocalEntry(dir, cleanRel)
			if err != nil {
				return err
			}
			if !sameLocalEntry(plan.trackedEntry, cur) {
				return discardTargetChangedError("工作区文件类型或内容已变化")
			}
			if !cur.missing && cur.mode.IsDir() {
				return discardTargetChangedError("目标已变为目录")
			}
		} else {
			curMeta, curErr := dockerStatOne(ctx, dir, cleanRel)
			if curErr != nil {
				if !plan.trackedEntry.missing {
					return discardTargetChangedError("容器文件状态已变化")
				}
			} else {
				if plan.trackedEntry.missing || curMeta.version() != plan.trackedEntry.dockerMeta.version() {
					return discardTargetChangedError("容器文件状态已变化")
				}
				if plan.trackedEntry.dockerHash != "" && curMeta.regular() {
					hashes, hErr := dockerHashFiles(ctx, dir, []string{cleanRel})
					if hErr != nil || len(hashes) != 1 || hashes[0] != plan.trackedEntry.dockerHash {
						return discardTargetChangedError("容器文件内容已变化")
					}
				}
			}
		}
		_, err = runGit(ctx, dir, "--literal-pathspecs", "restore", "--worktree", "--", plan.file.path)
		if err != nil && !dockerCommandGone(err, "") {
			_, err = runGit(ctx, dir, "--literal-pathspecs", "checkout", "--", plan.file.path)
		}
		return err
	}

	// Untracked path: re-list and require exact match with confirmed files.
	liveFiles, _, err := listUntrackedFiles(ctx, dir, cleanRel)
	if err != nil {
		return err
	}
	wantFiles := make([]string, len(plan.targets))
	for i, e := range plan.targets {
		wantFiles[i] = e.rel
	}
	if !slices.Equal(liveFiles, wantFiles) {
		return discardTargetChangedError("目录或文件列表已变化")
	}

	if isDockerRepoPath(dir) {
		if len(plan.targets) == 0 {
			return nil
		}
		metas, err := dockerStatPaths(ctx, dir, wantFiles)
		if err != nil {
			return err
		}
		var regPaths []string
		var regIdx []int
		for i, want := range plan.targets {
			if metas[i].kind == 'D' || metas[i].version() != want.dockerMeta.version() {
				return discardTargetChangedError("容器内待删文件已变化")
			}
			if want.dockerHash != "" && metas[i].regular() {
				regPaths = append(regPaths, want.rel)
				regIdx = append(regIdx, i)
			}
		}
		if len(regPaths) > 0 {
			hashes, hErr := dockerHashFiles(ctx, dir, regPaths)
			if hErr != nil || len(hashes) != len(regPaths) {
				return discardTargetChangedError("无法核验容器文件内容")
			}
			for j, idx := range regIdx {
				if hashes[j] != plan.targets[idx].dockerHash {
					return discardTargetChangedError("容器文件内容已变化")
				}
			}
		}
		return dockerRemoveExact(ctx, dir, wantFiles, plan.pruneDirs)
	}

	// Local removal: verify every file before deleting any file.
	base, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	absTargets := make([]string, len(plan.targets))
	for i, want := range plan.targets {
		cur, err := snapshotLocalEntry(dir, want.rel)
		if err != nil {
			return err
		}
		if cur.missing || cur.mode.IsDir() || !sameLocalEntry(want, cur) {
			return discardTargetChangedError("待删除文件类型或内容已变化")
		}
		if hasNestedGitRepo(dir, want.rel) {
			return discardTargetChangedError("目标位于嵌套仓库中")
		}
		abs := filepath.Join(dir, filepath.FromSlash(want.rel))
		if !pathWithinBase(base, abs) {
			return errors.New("路径超出仓库")
		}
		absTargets[i] = abs
	}
	for _, abs := range absTargets {
		if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	// Only prune empty directories; os.Remove refuses non-empty dirs so ignored
	// files, nested repos, and unconfirmed files are always preserved.
	for _, d := range plan.pruneDirs {
		absDir := filepath.Join(dir, filepath.FromSlash(d))
		if !pathWithinBase(base, absDir) {
			continue
		}
		_ = os.Remove(absDir)
	}
	return nil
}

func dockerRemoveExact(ctx context.Context, key string, files, pruneDirs []string) error {
	target, err := dockerTargetForCommand(key)
	if err != nil {
		return err
	}
	const batchSize = 100
	for start := 0; start < len(files); start += batchSize {
		end := min(len(files), start+batchSize)
		argv := append([]string{"rm", "--"}, files[start:end]...)
		if _, err := dockerRun(ctx, target, target.path, nil, 1<<20, "", argv...); err != nil {
			return err
		}
	}
	for _, d := range pruneDirs {
		// Ignore rmdir failure: non-empty directories may hold ignored files or nested repos.
		_, _ = dockerRun(ctx, target, target.path, nil, 1<<20, "", "rmdir", "--", d)
	}
	return nil
}
