package app

import (
	"slices"
)

// reviewWriteStamp captures the exact worktree target identity before a write starts.
type reviewWriteStamp struct {
	repoKey      string
	side         fileSide
	path         string
	head         [20]byte
	indexVersion string
	status       string
}

func captureReviewWriteStamp(tab *repoTab, fc fileChange) reviewWriteStamp {
	if tab == nil {
		return reviewWriteStamp{}
	}
	return reviewWriteStamp{
		repoKey:      canonicalWorktreeKey(tab.path),
		side:         fc.side,
		path:         fc.path,
		head:         tab.head,
		indexVersion: fc.indexVersion,
		status:       fc.status,
	}
}

// canWriteInReview reports whether workspace write operations (stage/unstage/discard/commit)
// are currently permitted on the active Review target.
func (a *app) canWriteInReview(tab *repoTab) bool {
	if tab == nil || tab.unavailable || a.write.busy || tab.commitBusy {
		return false
	}
	if !a.isReviewMode(tab) {
		return tab.worktree
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return false
	}
	if cur.source.kind != reviewSourceWorktree {
		return false
	}
	if cur.target.compareActive {
		return false
	}
	if cur.target.historySnapshotKind == "commit" {
		return false
	}
	return true
}

// verifyReviewWriteStamp checks that the worktree, HEAD, group, path, and file stamp
// still match before applying a worktree write. If stale, it aborts and refreshes.
func (a *app) verifyReviewWriteStamp(tab *repoTab, expected reviewWriteStamp) bool {
	if !a.canWriteInReview(tab) {
		return false
	}
	if canonicalWorktreeKey(tab.path) != expected.repoKey || tab.head != expected.head {
		tab.notice = tr("工作区已变化，请刷新后再操作")
		a.pendingToast = tab.notice
		a.refreshWorktree(tab)
		return false
	}
	key := fileChange{path: expected.path, side: expected.side}.rowKey()
	_, curFile, found := tab.findCompareFileByKey(key)
	if !found || curFile.indexVersion != expected.indexVersion || curFile.status != expected.status {
		tab.notice = tr("文件状态已变化，已自动刷新")
		a.pendingToast = tab.notice
		a.refreshWorktree(tab)
		return false
	}
	return true
}

// selectNextReviewWorktreeFile implements the 6-step post-refresh neighbor selection priority:
//  1. Original key (same side + path)
//  2. Next item in the same group (side)
//  3. Previous item in the same group (side)
//  4. Same path in the other group (staged <-> unstaged)
//  5. First item in any other non-empty group
//  6. Return -1 (all cleared -> exit review to timeline)
func selectNextReviewWorktreeFile(prevFiles, nextFiles []fileChange, prevKey string) int {
	if len(nextFiles) == 0 {
		return -1
	}
	if prevKey == "" {
		return 0
	}
	// 1. Original key still present.
	for i, f := range nextFiles {
		if f.rowKey() == prevKey {
			return i
		}
	}
	// Find previous file metadata (group + position in group).
	var prevFile fileChange
	prevIdx := -1
	for i, f := range prevFiles {
		if f.rowKey() == prevKey {
			prevFile = f
			prevIdx = i
			break
		}
	}
	if prevIdx < 0 {
		return 0
	}

	// Build previous group order and find index of prevKey inside its group.
	prevGroupKeys := make([]string, 0, len(prevFiles))
	prevPosInGroup := -1
	for _, f := range prevFiles {
		if f.side == prevFile.side {
			if f.rowKey() == prevKey {
				prevPosInGroup = len(prevGroupKeys)
			}
			prevGroupKeys = append(prevGroupKeys, f.rowKey())
		}
	}

	nextByKey := make(map[string]int, len(nextFiles))
	for i, f := range nextFiles {
		nextByKey[f.rowKey()] = i
	}

	// 2. Next item in the same group.
	for i := prevPosInGroup + 1; i < len(prevGroupKeys); i++ {
		if idx, ok := nextByKey[prevGroupKeys[i]]; ok {
			return idx
		}
	}
	// 3. Previous item in the same group.
	for i := prevPosInGroup - 1; i >= 0; i-- {
		if idx, ok := nextByKey[prevGroupKeys[i]]; ok {
			return idx
		}
	}
	// Any remaining item in the same group (if list reordered).
	for i, f := range nextFiles {
		if f.side == prevFile.side {
			return i
		}
	}
	// 4. Same path in the other group.
	for i, f := range nextFiles {
		if f.path == prevFile.path && f.side != prevFile.side {
			return i
		}
	}
	// 5. First item in any other non-empty group.
	return 0
}

// syncReviewWorktreeAfterRefresh keeps the active Review worktree target consistent after
// staging, unstaging, discarding, committing, or external edits.
func (a *app) syncReviewWorktreeAfterRefresh(tab *repoTab, prevFiles, nextFiles []fileChange) {
	if tab == nil || !a.isReviewMode(tab) {
		return
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview || cur.source.kind != reviewSourceWorktree {
		return
	}
	// Invalidate cached blobs for this worktree since disk/index changed.
	tab.reader.ensureCache().invalidateRepo(tab.nav.repoKey)
	tab.nav.bumpContentRev()

	if len(nextFiles) == 0 {
		a.exitReviewMode(tab)
		return
	}

	// If user is inspecting a historical snapshot or dual compare, do not hijack their view.
	if cur.target.compareActive || cur.target.historySnapshotKind == "commit" {
		return
	}

	prevKey := cur.target.fileIdentityKey()
	nextIdx := selectNextReviewWorktreeFile(prevFiles, nextFiles, prevKey)
	if nextIdx < 0 || nextIdx >= len(nextFiles) {
		a.exitReviewMode(tab)
		return
	}
	chosen := nextFiles[nextIdx]
	target := a.buildReviewTargetForChange(tab, cur.source, chosen)
	target.leftPane = cur.target.leftPane
	pos := a.captureReviewReadingPos(tab)
	if chosen.rowKey() != prevKey {
		pos, _ = tab.nav.readingPosFor(cur.source, target)
	}
	tab.nav.updateReviewInPlace(target, pos, false)
	tab.fileSel = nextIdx
	if tab.fileList.selected != nil {
		tab.fileList.selected.Set(chosen.rowKey())
	}
	if !slices.Equal(prevFiles, nextFiles) || chosen.rowKey() != prevKey {
		a.loadReviewTarget(tab)
	}
}
