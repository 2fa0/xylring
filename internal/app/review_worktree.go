package app

import (
	"context"
	"time"
)

// reviewWriteStamp captures the exact worktree target identity before a write starts.
type reviewWriteStamp struct {
	repoKey         string
	side            fileSide
	path            string
	head            [20]byte
	indexVersion    string
	worktreeVersion string
	status          string
}

func captureReviewWriteStamp(tab *repoTab, fc fileChange) reviewWriteStamp {
	if tab == nil {
		return reviewWriteStamp{}
	}
	return reviewWriteStamp{
		repoKey:         canonicalWorktreeKey(tab.path),
		side:            fc.side,
		path:            fc.path,
		head:            tab.head,
		indexVersion:    fc.indexVersion,
		worktreeVersion: fc.worktreeVersion,
		status:          fc.status,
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
	if cur.target.leftPane == reviewLeftHistory || cur.target.historySnapshotKind != "" {
		return false
	}
	if tab.reader.staleSelectionLocked {
		return false
	}
	return true
}

func reviewWorktreeRowChanged(prev, next fileChange) bool {
	if prev.status != next.status || prev.oldPath != next.oldPath || prev.extra != next.extra {
		return true
	}
	if prev.side == sideStaged {
		if prev.indexVersion == "" && next.indexVersion == "" {
			return true
		}
		return prev.indexVersion != next.indexVersion
	}
	if prev.worktreeVersion == "" && next.worktreeVersion == "" && prev.indexVersion == "" && next.indexVersion == "" {
		return true
	}
	return prev.worktreeVersion != next.worktreeVersion || prev.indexVersion != next.indexVersion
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
	if !found || curFile.indexVersion != expected.indexVersion || curFile.status != expected.status ||
		((expected.side == sideUnstaged || expected.side == sideUntracked) && curFile.worktreeVersion != expected.worktreeVersion) {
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
	// 冲突文件解决后若后方已无剩余冲突，回绕到冲突分组中的第一个剩余冲突文件。
	if prevFile.side == sideConflict {
		for i, f := range nextFiles {
			if f.side == sideConflict {
				return i
			}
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

	prevByKey := make(map[string]fileChange, len(prevFiles))
	for _, f := range prevFiles {
		prevByKey[f.rowKey()] = f
	}
	nextByKey := make(map[string]fileChange, len(nextFiles))
	for _, f := range nextFiles {
		nextByKey[f.rowKey()] = f
	}
	changedKeys := make(map[string]bool)
	for k, prev := range prevByKey {
		if next, exists := nextByKey[k]; !exists || reviewWorktreeRowChanged(prev, next) || (prev.side == sideStaged && (tab.reviewWorktreeHead != tab.head || (cur.target.side == sideStaged && cur.target.baseRev.hash != tab.head))) {
			changedKeys[k] = true
		}
	}
	for k := range nextByKey {
		if _, exists := prevByKey[k]; !exists {
			changedKeys[k] = true
		}
	}

	// Evict only changed live worktree entries; keep immutable commit snapshots intact.
	if len(changedKeys) > 0 {
		tab.reader.cancelPrefetch()
		tab.reader.ensureCache().invalidateLiveEntries(tab.nav.repoKey, changedKeys)
	}

	// A background refresh must not dismiss or reload a fixed snapshot / dual compare.
	if cur.target.compareActive || cur.target.historySnapshotKind != "" {
		return
	}
	if len(nextFiles) == 0 {
		tab.reader.staleSelectionLocked = false
		tab.reader.ensureCache().invalidateLiveEntries(tab.nav.repoKey, nil)
		tab.nav.bumpDataRev()
		a.exitReviewMode(tab)
		return
	}

	prevKey := cur.target.fileIdentityKey()
	nextIdx := selectNextReviewWorktreeFile(prevFiles, nextFiles, prevKey)
	if nextIdx < 0 || nextIdx >= len(nextFiles) {
		tab.reader.staleSelectionLocked = false
		a.exitReviewMode(tab)
		return
	}
	chosen := nextFiles[nextIdx]

	// Active file A still present and provably unchanged (only B changed): keep A's editor & focus untouched.
	if chosen.rowKey() == prevKey && !changedKeys[prevKey] {
		tab.fileSel = nextIdx
		if tab.fileList.selected != nil && tab.fileList.selected.Peek() != prevKey {
			tab.fileList.selected.Set(prevKey)
		}
		return
	}

	tab.nav.bumpDataRev()

	// Active conflict file changed externally while in Resolve view: check session snapshot without wiping drafts.
	if chosen.rowKey() == prevKey && cur.target.view == reviewViewConflict {
		tab.fileSel = nextIdx
		a.checkConflictSessionExternalChange(tab, chosen.path)
		a.updateWindowPage()
		return
	}

	// Active file A changed while user holds an active text selection: hold read-only stale view with banner.
	if chosen.rowKey() == prevKey && tab.reader.hasActiveSelection() {
		tab.fileSel = nextIdx
		tab.reader.staleSelectionLocked = true
		a.updateWindowPage()
		return
	}

	tab.reader.staleSelectionLocked = false
	tab.nav.bumpContentRev()
	target := a.buildReviewTargetForChange(tab, cur.source, chosen)
	if chosen.rowKey() == prevKey && target.allowsView(cur.target.view) {
		target.view = cur.target.view
	}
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
	a.loadReviewTarget(tab)
}

// reverifyReviewedWorktreeChanges checks only previously-read rows whose metadata changed
// on a worktree refresh. Unchanged rows and unread rows are skipped; mtime-only changes
// preserve read state because the real content stamp still matches.
func (a *app) reverifyReviewedWorktreeChanges(tab *repoTab, prevRaw, nextRaw []fileChange) {
	if tab == nil {
		return
	}
	records := tab.reviewed
	active := tab.reviewCtx == "worktree"
	if !active {
		records = tab.reviewedByCtx["worktree"]
	}
	if len(records) == 0 {
		return
	}
	prevRows := expandWorktreeRows(prevRaw)
	nextRows := expandWorktreeRows(nextRaw)
	prevByKey := make(map[string]fileChange, len(prevRows))
	for _, r := range prevRows {
		prevByKey[r.rowKey()] = r
	}
	nextByKey := make(map[string]fileChange, len(nextRows))
	for _, r := range nextRows {
		nextByKey[r.rowKey()] = r
	}

	tab.reviewStampCheckGen++
	checkGen := tab.reviewStampCheckGen
	var candidates []fileChange
	for k, rec := range records {
		prev, wasPresent := prevByKey[k]
		next, present := nextByKey[k]
		baselineChanged := next.side == sideStaged && tab.reviewWorktreeHead != tab.head
		if !present && !wasPresent || present && wasPresent && !baselineChanged && !reviewWorktreeRowChanged(prev, next) {
			continue
		}
		if active && rec.viewed {
			tab.toggleFileReviewed(k)
		}
		delete(records, k)
		if !present || !active {
			continue
		}
		if rec.viewed {
			rec.previousStamp = rec.stamp
		}
		if rec.previousStamp == "" {
			continue
		}
		records[k] = fileReview{pendingCheck: checkGen, previousStamp: rec.previousStamp}
		candidates = append(candidates, next)
	}
	if len(candidates) == 0 {
		return
	}
	gen := tab.generation
	repoPath := tab.path
	head := tab.head
	headHex := ""
	if head != zeroHash {
		headHex = hashHex(head)
	}

	type stampResult struct {
		key   string
		stamp string
		err   error
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		results := make([]stampResult, 0, len(candidates))
		for _, fc := range candidates {
			src, err := readFileDiffSource(ctx, repoPath, headHex, "", fc, true)
			st := ""
			if err == nil {
				st = fileContentStamp(src)
			}
			results = append(results, stampResult{key: fc.rowKey(), stamp: st, err: err})
		}
		a.post(func() {
			if tab.closed || tab.generation != gen || tab.head != head {
				return
			}
			for _, res := range results {
				if records[res.key].pendingCheck != checkGen {
					continue
				}
				if tab.reviewCtx != "worktree" || res.err != nil || res.stamp == "" {
					delete(records, res.key)
					continue
				}
				if tab.reviewed[res.key].pendingCheck == checkGen {
					tab.applyFileStamp(res.key, res.stamp)
				}
			}
			a.updateWindowPage()
		})
	}()
}
