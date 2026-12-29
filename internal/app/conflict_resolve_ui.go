package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const conflictContextFoldThreshold = 12
const conflictContextEdgeLines = 3

type conflictBatchUndo struct {
	choice  conflictChoice
	indices []int
}

type conflictFindMatch struct {
	partIdx  int // index into doc.Parts when blockIdx == -1
	blockIdx int // -1 for plain context part
	line     int // 1-based line inside part/block
}

type conflictResolveSession struct {
	repoKey   string
	relPath   string
	operation string

	loading    bool
	loadGen    uint64
	errText    string
	inspection *conflictInspection

	imageOurs   *imageInfo
	imageTheirs *imageInfo

	choices         map[int]conflictChoice
	confirmed       map[int]string
	editing         map[int]bool
	drafts          map[int]*ui.Signal[string]
	expandedContext map[int]bool
	activeBlock     int
	lastBatchUndo   *conflictBatchUndo

	externalChanged bool
	saving          bool
	saveErr         string

	pendingSideAction conflictFileSideChoice // 0, conflictFileSideOurs, conflictFileSideTheirs, conflictFileSideDelete

	findOpen    *ui.Signal[bool]
	findQuery   *ui.Signal[string]
	findInput   ui.Element
	findMatches []conflictFindMatch
	findCurrent int
	reveal      *conflictFindMatch

	scroll *ui.ScrollState
	rev    *ui.Signal[uint64]
}

func newConflictResolveSession(repoPath, relPath, operation string) *conflictResolveSession {
	return &conflictResolveSession{
		repoKey:         canonicalWorktreeKey(repoPath),
		relPath:         relPath,
		operation:       operation,
		choices:         make(map[int]conflictChoice),
		confirmed:       make(map[int]string),
		editing:         make(map[int]bool),
		drafts:          make(map[int]*ui.Signal[string]),
		expandedContext: make(map[int]bool),
		findOpen:        ui.NewSignal(false),
		findQuery:       ui.NewSignal(""),
		scroll:          ui.NewScrollState(),
		rev:             ui.NewSignal(uint64(0)),
	}
}

func (cs *conflictResolveSession) bump() {
	if cs != nil && cs.rev != nil {
		cs.rev.Set(cs.rev.Peek() + 1)
	}
}

func (cs *conflictResolveSession) releaseImages() {
	if cs == nil {
		return
	}
	if cs.imageOurs != nil {
		cs.imageOurs.releasePixels()
		cs.imageOurs = nil
	}
	if cs.imageTheirs != nil {
		cs.imageTheirs.releasePixels()
		cs.imageTheirs = nil
	}
}

func (cs *conflictResolveSession) resetChoicesAndDrafts() {
	clear(cs.choices)
	clear(cs.confirmed)
	cs.reveal = nil
	cs.findMatches = nil
	cs.findCurrent = 0
	cs.findQuery.Set("")
	clear(cs.editing)
	clear(cs.drafts)
	clear(cs.expandedContext)
	cs.activeBlock = 0
	cs.lastBatchUndo = nil
	cs.externalChanged = false
	cs.saveErr = ""
	cs.pendingSideAction = 0
}

func (cs *conflictResolveSession) hasUnsavedWork() bool {
	if cs == nil {
		return false
	}
	for _, ch := range cs.choices {
		if ch != conflictUnresolved {
			return true
		}
	}
	for _, ed := range cs.editing {
		if ed {
			return true
		}
	}
	return len(cs.drafts) > 0
}

func (cs *conflictResolveSession) hasUnconfirmedEdits() bool {
	if cs == nil {
		return false
	}
	for _, ed := range cs.editing {
		if ed {
			return true
		}
	}
	return false
}

func (cs *conflictResolveSession) blockCount() int {
	if cs == nil || cs.inspection == nil {
		return 0
	}
	return len(cs.inspection.Doc.Blocks)
}

func (cs *conflictResolveSession) remainingCount() int {
	n := cs.blockCount()
	rem := 0
	for i := 0; i < n; i++ {
		if cs.editing[i] || cs.choices[i] == conflictUnresolved {
			rem++
		}
	}
	return rem
}

func (cs *conflictResolveSession) blockByIndex(idx int) *conflictBlock {
	if cs == nil || cs.inspection == nil {
		return nil
	}
	if idx < 0 || idx >= len(cs.inspection.Doc.Blocks) {
		return nil
	}
	return &cs.inspection.Doc.Blocks[idx]
}

func (cs *conflictResolveSession) lineEnding() string {
	if cs != nil && cs.inspection != nil && cs.inspection.Doc.LineEnding != "" {
		return cs.inspection.Doc.LineEnding
	}
	return "\n"
}

func (cs *conflictResolveSession) draftSignalFor(idx int) *ui.Signal[string] {
	if sig, ok := cs.drafts[idx]; ok && sig != nil {
		return sig
	}
	initial := ""
	if blk := cs.blockByIndex(idx); blk != nil {
		switch cs.choices[idx] {
		case conflictOurs:
			initial = blk.OursText
		case conflictTheirs:
			initial = blk.TheirsText
		case conflictBoth:
			initial = joinConflictBoth(blk.OursText, blk.TheirsText, cs.lineEnding())
		case conflictBase:
			initial = blk.BaseText
		default:
			initial = blk.OursText
		}
	}
	sig := ui.NewSignal(initial)
	cs.drafts[idx] = sig
	return sig
}

func (cs *conflictResolveSession) resolvedBlockText(idx int) string {
	blk := cs.blockByIndex(idx)
	if blk == nil {
		return ""
	}
	switch cs.choices[idx] {
	case conflictOurs:
		return blk.OursText
	case conflictTheirs:
		return blk.TheirsText
	case conflictBoth:
		return joinConflictBoth(blk.OursText, blk.TheirsText, cs.lineEnding())
	case conflictBase:
		return blk.BaseText
	case conflictManual:
		return normalizeLineEnding(cs.confirmed[idx], cs.lineEnding())
	default:
		return ""
	}
}

func (cs *conflictResolveSession) assembleText() string {
	if cs == nil || cs.inspection == nil {
		return ""
	}
	doc := cs.inspection.Doc
	var b strings.Builder
	for i := range doc.Blocks {
		if i < len(doc.Parts) {
			b.WriteString(doc.Parts[i])
		}
		b.WriteString(cs.resolvedBlockText(i))
	}
	if len(doc.Parts) > len(doc.Blocks) {
		b.WriteString(doc.Parts[len(doc.Blocks)])
	}
	return b.String()
}

func (cs *conflictResolveSession) canSave(repoPath string) bool {
	if cs == nil || cs.inspection == nil || cs.inspection.Mode != conflictModeInline {
		return false
	}
	if isDockerRepoPath(repoPath) || cs.saving || cs.loading || cs.externalChanged {
		return false
	}
	if cs.blockCount() == 0 || cs.remainingCount() > 0 || cs.hasUnconfirmedEdits() {
		return false
	}
	return !hasMarkersOfSize(cs.assembleText(), cs.inspection.Snapshot.MarkerSize)
}

func (cs *conflictResolveSession) setChoice(idx int, choice conflictChoice) {
	if cs == nil || cs.saving || cs.loading || idx < 0 || idx >= cs.blockCount() {
		return
	}
	delete(cs.drafts, idx)
	delete(cs.confirmed, idx)
	cs.choices[idx] = choice
	cs.editing[idx] = false
	cs.activeBlock = idx
	cs.saveErr = ""
	cs.bump()
}

func (cs *conflictResolveSession) startEdit(idx int) {
	if cs == nil || cs.saving || cs.loading || idx < 0 || idx >= cs.blockCount() {
		return
	}
	_ = cs.draftSignalFor(idx)
	cs.editing[idx] = true
	cs.activeBlock = idx
	cs.saveErr = ""
	cs.bump()
}

func (cs *conflictResolveSession) confirmEdit(idx int) {
	if cs == nil || cs.saving || cs.loading || idx < 0 || idx >= cs.blockCount() {
		return
	}
	cs.confirmed[idx] = cs.draftSignalFor(idx).Peek()
	cs.editing[idx] = false
	cs.choices[idx] = conflictManual
	cs.activeBlock = idx
	cs.saveErr = ""
	cs.bump()
}

func (cs *conflictResolveSession) cancelEdit(idx int) {
	if cs == nil || cs.saving || cs.loading || idx < 0 || idx >= cs.blockCount() {
		return
	}
	if text, ok := cs.confirmed[idx]; ok {
		cs.draftSignalFor(idx).Set(text)
	} else {
		delete(cs.drafts, idx)
	}
	cs.editing[idx] = false
	cs.saveErr = ""
	cs.bump()
}

func (cs *conflictResolveSession) clearChoice(idx int) {
	if cs == nil || cs.saving || cs.loading || idx < 0 || idx >= cs.blockCount() {
		return
	}
	delete(cs.drafts, idx)
	delete(cs.confirmed, idx)
	cs.choices[idx] = conflictUnresolved
	cs.editing[idx] = false
	cs.activeBlock = idx
	cs.saveErr = ""
	cs.bump()
}

func (cs *conflictResolveSession) stepBlock(delta int) bool {
	n := cs.blockCount()
	if n == 0 || delta == 0 {
		return false
	}
	start := cs.activeBlock
	if start < 0 || start >= n {
		start = 0
	}
	// 优先在未决块中步进；若已全部决定，则在所有块之间循环。
	for step := 1; step <= n; step++ {
		cand := (start + delta*step + n*step) % n
		if cs.choices[cand] == conflictUnresolved || cs.editing[cand] {
			cs.reveal = &conflictFindMatch{blockIdx: cand}
			cs.activeBlock = cand
			cs.bump()
			return true
		}
	}
	cs.activeBlock = (start + delta + n) % n
	cs.reveal = &conflictFindMatch{blockIdx: cs.activeBlock}
	cs.bump()
	return true
}

func (cs *conflictResolveSession) applyBatchChoice(choice conflictChoice) int {
	n := cs.blockCount()
	if n == 0 || cs.saving || cs.loading || (choice != conflictOurs && choice != conflictTheirs) {
		return 0
	}
	var touched []int
	for i := 0; i < n; i++ {
		if cs.choices[i] != conflictUnresolved || cs.editing[i] {
			continue
		}
		if _, hasDraft := cs.drafts[i]; hasDraft {
			continue
		}
		cs.choices[i] = choice
		touched = append(touched, i)
	}
	if len(touched) > 0 {
		cs.lastBatchUndo = &conflictBatchUndo{choice: choice, indices: touched}
		cs.saveErr = ""
		cs.bump()
	}
	return len(touched)
}

func (cs *conflictResolveSession) undoBatchChoice() bool {
	if cs == nil || cs.saving || cs.loading || cs.lastBatchUndo == nil {
		return false
	}
	for _, idx := range cs.lastBatchUndo.indices {
		if cs.choices[idx] == cs.lastBatchUndo.choice && !cs.editing[idx] {
			cs.choices[idx] = conflictUnresolved
		}
	}
	cs.lastBatchUndo = nil
	cs.saveErr = ""
	cs.bump()
	return true
}

func (cs *conflictResolveSession) expandAllContext() {
	if cs == nil || cs.inspection == nil {
		return
	}
	for i := range cs.inspection.Doc.Parts {
		cs.expandedContext[i] = true
	}
	cs.bump()
}

func (cs *conflictResolveSession) collapseAllContext() {
	if cs == nil {
		return
	}
	clear(cs.expandedContext)
	cs.bump()
}

func (cs *conflictResolveSession) updateFindMatches() {
	if cs == nil {
		return
	}
	cs.findMatches = nil
	cs.findCurrent = 0
	q := strings.ToLower(strings.TrimSpace(cs.findQuery.Peek()))
	if q == "" || cs.inspection == nil {
		cs.bump()
		return
	}
	switch cs.inspection.Mode {
	case conflictModeInline:
		doc := cs.inspection.Doc
		for i := range doc.Blocks {
			if i < len(doc.Parts) {
				for lIdx, line := range strings.Split(doc.Parts[i], "\n") {
					if strings.Contains(strings.ToLower(line), q) {
						cs.findMatches = append(cs.findMatches, conflictFindMatch{
							partIdx:  i,
							blockIdx: -1,
							line:     lIdx + 1,
						})
					}
				}
			}
			blk := &doc.Blocks[i]
			combined := blk.OursText + "\n" + blk.BaseText + "\n" + blk.TheirsText
			if sig, ok := cs.drafts[blk.Index]; ok && sig != nil {
				combined += "\n" + sig.Peek()
			}
			for lIdx, line := range strings.Split(combined, "\n") {
				if strings.Contains(strings.ToLower(line), q) {
					cs.findMatches = append(cs.findMatches, conflictFindMatch{
						partIdx:  -1,
						blockIdx: blk.Index,
						line:     lIdx + 1,
					})
					break
				}
			}
		}
		if len(doc.Parts) > len(doc.Blocks) {
			lastIdx := len(doc.Blocks)
			for lIdx, line := range strings.Split(doc.Parts[lastIdx], "\n") {
				if strings.Contains(strings.ToLower(line), q) {
					cs.findMatches = append(cs.findMatches, conflictFindMatch{
						partIdx:  lastIdx,
						blockIdx: -1,
						line:     lIdx + 1,
					})
				}
			}
		}
	case conflictModePending:
		for lIdx, line := range strings.Split(cs.inspection.DiskText, "\n") {
			if strings.Contains(strings.ToLower(line), q) {
				cs.findMatches = append(cs.findMatches, conflictFindMatch{
					partIdx:  0,
					blockIdx: -1,
					line:     lIdx + 1,
				})
			}
		}
	}
	if len(cs.findMatches) > 0 {
		cs.focusFindMatch(0)
	} else {
		cs.bump()
	}
}

func (cs *conflictResolveSession) focusFindMatch(idx int) {
	if cs == nil || len(cs.findMatches) == 0 {
		return
	}
	n := len(cs.findMatches)
	cs.findCurrent = ((idx % n) + n) % n
	m := cs.findMatches[cs.findCurrent]
	cs.reveal = &m
	if m.blockIdx >= 0 {
		cs.activeBlock = m.blockIdx
	} else if m.partIdx >= 0 {
		// 命中折叠的未冲突上下文时自动展开。
		cs.expandedContext[m.partIdx] = true
	}
	cs.bump()
}

func (cs *conflictResolveSession) stepFindMatch(delta int) bool {
	if cs == nil || len(cs.findMatches) == 0 || delta == 0 {
		return false
	}
	cs.focusFindMatch(cs.findCurrent + delta)
	return true
}

func (t *repoTab) getConflictSession(relPath string) *conflictResolveSession {
	if t == nil || relPath == "" || t.conflictSessions == nil {
		return nil
	}
	return t.conflictSessions[relPath]
}

func (t *repoTab) ensureConflictSession(relPath string) *conflictResolveSession {
	if t == nil || relPath == "" {
		return nil
	}
	if t.conflictSessions == nil {
		t.conflictSessions = make(map[string]*conflictResolveSession)
	}
	cs, ok := t.conflictSessions[relPath]
	if !ok || cs == nil {
		cs = newConflictResolveSession(t.path, relPath, t.operation)
		t.conflictSessions[relPath] = cs
	} else {
		cs.operation = t.operation
	}
	return cs
}

func (t *repoTab) hasUnsavedConflictDrafts() bool {
	if t == nil || len(t.conflictSessions) == 0 {
		return false
	}
	for _, cs := range t.conflictSessions {
		if cs != nil && cs.hasUnsavedWork() {
			return true
		}
	}
	return false
}

func (t *repoTab) clearConflictSession(relPath string) {
	if t == nil || t.conflictSessions == nil {
		return
	}
	if cs, ok := t.conflictSessions[relPath]; ok && cs != nil {
		cs.releaseImages()
		delete(t.conflictSessions, relPath)
	}
}

func (t *repoTab) clearAllConflictSessions() {
	if t == nil || len(t.conflictSessions) == 0 {
		return
	}
	for _, cs := range t.conflictSessions {
		if cs != nil {
			cs.releaseImages()
		}
	}
	clear(t.conflictSessions)
}

func (t *repoTab) pruneResolvedConflictSessions(files []fileChange) {
	if t == nil || len(t.conflictSessions) == 0 {
		return
	}
	if len(files) == 0 {
		t.clearAllConflictSessions()
		return
	}
	active := make(map[string]bool)
	for _, f := range files {
		if f.extra == "冲突" || f.side == sideConflict {
			active[f.path] = true
		}
	}
	for relPath, cs := range t.conflictSessions {
		if !active[relPath] {
			if cs != nil {
				cs.releaseImages()
			}
			delete(t.conflictSessions, relPath)
		}
	}
}

func (a *app) hasAnyUnsavedConflictDrafts() bool {
	for _, tab := range a.tabs {
		if tab != nil && !tab.closed && tab.hasUnsavedConflictDrafts() {
			return true
		}
	}
	return false
}

func (a *app) activeConflictSession(tab *repoTab) *conflictResolveSession {
	if tab == nil || !a.isReviewMode(tab) {
		return nil
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview || cur.target.view != reviewViewConflict {
		return nil
	}
	return tab.getConflictSession(cur.target.path)
}

func (a *app) ensureConflictSessionLoaded(tab *repoTab, relPath string, forceReload bool) *conflictResolveSession {
	if tab == nil || relPath == "" {
		return nil
	}
	cs := tab.ensureConflictSession(relPath)
	if cs.saving || (!forceReload && (cs.loading || cs.inspection != nil || cs.errText != "")) {
		return cs
	}
	cs.loadGen++
	gen := cs.loadGen
	cs.loading = true
	cs.errText = ""
	if forceReload {
		cs.resetChoicesAndDrafts()
	}
	cs.bump()

	repoPath := tab.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		inspVal, err := inspectConflictFile(ctx, repoPath, relPath)
		var insp *conflictInspection
		var imgOurs, imgTheirs *imageInfo
		if err == nil {
			insp = &inspVal
			if insp.Mode == conflictModeDecision && insp.IsImage {
				if insp.Snapshot.Stage2.Present && insp.Snapshot.Stage2.OID != "" {
					if data, note, berr := readBlobSpec(ctx, repoPath, relPath, insp.Snapshot.Stage2.OID); berr == nil && note == "" && len(data) > 0 {
						imgOurs, _ = decodeImageInfo(data, relPath)
					}
				}
				if insp.Snapshot.Stage3.Present && insp.Snapshot.Stage3.OID != "" {
					if data, note, berr := readBlobSpec(ctx, repoPath, relPath, insp.Snapshot.Stage3.OID); berr == nil && note == "" && len(data) > 0 {
						imgTheirs, _ = decodeImageInfo(data, relPath)
					}
				}
			}
		}
		a.post(func() {
			if tab.closed || tab.path != repoPath || tab.getConflictSession(relPath) != cs || cs.loadGen != gen {
				if imgOurs != nil {
					imgOurs.releasePixels()
				}
				if imgTheirs != nil {
					imgTheirs.releasePixels()
				}
				return
			}
			cs.loading = false
			if err != nil {
				cs.errText = err.Error()
				cs.bump()
				a.updateWindowPage()
				return
			}
			cs.releaseImages()
			cs.inspection = insp
			cs.imageOurs = imgOurs
			cs.imageTheirs = imgTheirs
			cs.externalChanged = false
			cs.bump()
			a.updateWindowPage()
		})
	}()
	return cs
}

func (a *app) checkConflictSessionExternalChange(tab *repoTab, relPath string) {
	if tab == nil || relPath == "" {
		return
	}
	cs := tab.getConflictSession(relPath)
	if cs == nil || cs.loading || cs.saving || cs.inspection == nil {
		return
	}
	oldSnap := cs.inspection.Snapshot
	repoPath := tab.path
	tabGen := tab.generation
	loadGen := cs.loadGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		curSnap, err := captureConflictSnapshot(ctx, repoPath, relPath)
		if err != nil {
			return
		}
		if conflictSnapshotMatches(oldSnap, curSnap) {
			return
		}
		a.post(func() {
			if tab.closed || tab.generation != tabGen || tab.getConflictSession(relPath) != cs || cs.saving || cs.loadGen != loadGen {
				return
			}
			if !cs.hasUnsavedWork() {
				a.ensureConflictSessionLoaded(tab, relPath, true)
				return
			}
			cs.externalChanged = true
			cs.bump()
			a.updateWindowPage()
		})
	}()
}

func (a *app) canWriteConflict(tab *repoTab, cs *conflictResolveSession) bool {
	return tab != nil && !tab.closed && a.canWriteInReview(tab) && a.activeConflictSession(tab) == cs &&
		cs != nil && !cs.loading && !cs.saving && !cs.externalChanged && !isDockerRepoPath(tab.path) &&
		cs.inspection != nil && cs.inspection.Snapshot.RepoKey == canonicalWorktreeKey(tab.path)
}

func (a *app) saveConflictSession(tab *repoTab, cs *conflictResolveSession, stageAfter bool) {
	if tab == nil || cs == nil || cs.inspection == nil {
		return
	}
	if !a.canWriteConflict(tab, cs) || !cs.canSave(tab.path) {
		return
	}
	if a.write.busy || tab.commitBusy || tab.pullBusy || a.repoStageQueueBusy(tab) {
		return
	}
	content := cs.assembleText()
	if hasMarkersOfSize(content, cs.inspection.Snapshot.MarkerSize) {
		cs.saveErr = tr("合并结果仍包含冲突标记，请检查后再保存")
		cs.bump()
		return
	}
	snap := cs.inspection.Snapshot
	relPath := cs.relPath
	repoPath := tab.path
	actionLabel := "保存冲突文件"
	if stageAfter {
		actionLabel = "解决冲突"
	}
	rec, ok := a.beginRepoWrite(tab, actionLabel)
	if !ok {
		return
	}
	w := a.startGitWrite(tr("正在保存冲突文件"))
	cs.saving = true
	cs.saveErr = ""
	tab.commitBusy = true
	cs.bump()

	go func() {
		ctx, cancel := writeContext(repoPath, 15*time.Second)
		defer cancel()
		digest, err := resolveConflictText(ctx, snap, content)
		saved := err == nil
		if saved && stageAfter {
			err = markConflictResolved(ctx, snap, digest, false)
		}
		a.post(func() {
			a.finishDockerWrite(rec, err)
			a.finishGitWrite(w)
			cs.saving = false
			tab.commitBusy = false
			if tab.closed || tab.path != repoPath || tab.getConflictSession(relPath) != cs {
				return
			}
			if err != nil {
				if saved {
					// The atomic write succeeded. Reload from disk so staging can be retried with the new digest.
					a.ensureConflictSessionLoaded(tab, relPath, true)
					a.refreshWorktree(tab)
				} else if errors.Is(err, errConflictSnapshotStale) {
					cs.externalChanged = true
				}
				cs.saveErr = err.Error()
				cs.bump()
				a.updateWindowPage()
				return
			}
			if stageAfter {
				tab.clearConflictSession(relPath)
				a.pendingToast = tr("已保存并标记为已解决")
			} else {
				a.pendingToast = tr("已保存到工作区")
				a.ensureConflictSessionLoaded(tab, relPath, true)
			}
			a.refreshWorktree(tab)
			if tab.worktree {
				a.showWorktree(tab)
			}
			a.updateWindowPage()
		})
	}()
}

func (a *app) executeConflictSideResolution(tab *repoTab, cs *conflictResolveSession, side conflictFileSideChoice) {
	if tab == nil || cs == nil || cs.inspection == nil || side == 0 {
		return
	}
	if !a.canWriteConflict(tab, cs) || a.write.busy || tab.commitBusy || tab.pullBusy || a.repoStageQueueBusy(tab) {
		return
	}
	snap := cs.inspection.Snapshot
	relPath := cs.relPath
	repoPath := tab.path
	rec, ok := a.beginRepoWrite(tab, "解决冲突")
	if !ok {
		return
	}
	w := a.startGitWrite(tr("正在解决冲突"))
	cs.saving = true
	cs.saveErr = ""
	cs.pendingSideAction = 0
	tab.commitBusy = true
	cs.bump()

	go func() {
		ctx, cancel := writeContext(repoPath, 15*time.Second)
		defer cancel()
		err := resolveConflictSide(ctx, snap, side)
		a.post(func() {
			a.finishDockerWrite(rec, err)
			a.finishGitWrite(w)
			cs.saving = false
			tab.commitBusy = false
			if tab.closed || tab.path != repoPath || tab.getConflictSession(relPath) != cs {
				return
			}
			if err != nil {
				if errors.Is(err, errConflictSnapshotStale) {
					cs.externalChanged = true
				}
				cs.saveErr = err.Error()
				cs.bump()
				a.updateWindowPage()
				return
			}
			tab.clearConflictSession(relPath)
			a.pendingToast = tr("冲突已解决")
			a.refreshWorktree(tab)
			if tab.worktree {
				a.showWorktree(tab)
			}
			a.updateWindowPage()
		})
	}()
}

func (a *app) markCleanConflictSessionResolved(tab *repoTab, cs *conflictResolveSession) {
	if tab == nil || cs == nil || cs.inspection == nil {
		return
	}
	if !a.canWriteConflict(tab, cs) || a.write.busy || tab.commitBusy || tab.pullBusy || a.repoStageQueueBusy(tab) {
		return
	}
	snap := cs.inspection.Snapshot
	relPath := cs.relPath
	repoPath := tab.path
	rec, ok := a.beginRepoWrite(tab, "标记已解决")
	if !ok {
		return
	}
	w := a.startGitWrite(tr("正在标记已解决"))
	cs.saving = true
	cs.saveErr = ""
	tab.commitBusy = true
	cs.bump()

	go func() {
		ctx, cancel := writeContext(repoPath, 15*time.Second)
		defer cancel()
		err := markConflictResolved(ctx, snap, snap.SHA256, true)
		a.post(func() {
			a.finishDockerWrite(rec, err)
			a.finishGitWrite(w)
			cs.saving = false
			tab.commitBusy = false
			if tab.closed || tab.path != repoPath || tab.getConflictSession(relPath) != cs {
				return
			}
			if err != nil {
				if errors.Is(err, errConflictSnapshotStale) {
					cs.externalChanged = true
				}
				cs.saveErr = err.Error()
				cs.bump()
				a.updateWindowPage()
				return
			}
			tab.clearConflictSession(relPath)
			a.pendingToast = tr("已标记为已解决")
			a.refreshWorktree(tab)
			if tab.worktree {
				a.showWorktree(tab)
			}
			a.updateWindowPage()
		})
	}()
}

// ---------- UI Rendering ----------

func conflictBandColors(th *ui.Theme) (oursHeader, oursBg, oursBorder, baseHeader, baseBg, theirsHeader, theirsBg, theirsBorder s.Color) {
	if th.Dark {
		oursHeader = s.RGBA(16, 185, 129, 0.22)
		oursBg = s.RGBA(16, 185, 129, 0.10)
		oursBorder = s.RGBA(16, 185, 129, 0.45)
		baseHeader = s.RGBA(148, 163, 184, 0.20)
		baseBg = s.RGBA(148, 163, 184, 0.08)
		theirsHeader = s.RGBA(59, 130, 246, 0.24)
		theirsBg = s.RGBA(59, 130, 246, 0.11)
		theirsBorder = s.RGBA(59, 130, 246, 0.48)
		return
	}
	oursHeader = s.RGBA(16, 185, 129, 0.16)
	oursBg = s.RGBA(16, 185, 129, 0.07)
	oursBorder = s.RGBA(16, 185, 129, 0.36)
	baseHeader = s.RGBA(100, 116, 139, 0.14)
	baseBg = s.RGBA(100, 116, 139, 0.06)
	theirsHeader = s.RGBA(59, 130, 246, 0.16)
	theirsBg = s.RGBA(59, 130, 246, 0.07)
	theirsBorder = s.RGBA(59, 130, 246, 0.36)
	return
}

func (a *app) renderReviewConflictView(tab *repoTab, target reviewFileTarget) {
	cs := a.ensureConflictSessionLoaded(tab, target.path, false)
	if cs == nil {
		return
	}
	ui.Column().Key(fmt.Sprintf("conflict-root-%d-%s", tab.id, cs.relPath)).
		Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		a.renderConflictFindBar(cs)
		ui.DynamicOn(cs.rev.Get, func(uint64) {
			a.renderConflictSessionBody(tab, cs)
		})
	})
}

func (a *app) renderConflictSessionBody(tab *repoTab, cs *conflictResolveSession) {
	ui.Column().Key(fmt.Sprintf("conflict-view-%d-%s", tab.id, cs.relPath)).
		Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		if cs.saving {
			busyBlock("conflict-saving", tr("正在解决冲突"), "")
			return
		}
		if cs.loading {
			busyBlock("conflict-loading", tr("正在分析冲突文件…"), "").Style(s.Grow(1))
			return
		}
		if cs.errText != "" {
			ui.Column().Key("conflict-load-err").
				Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24), s.Gap(10)).Children(func() {
				ui.Text(trMessage(cs.errText)).Style(s.FontSize(13), s.TextColor(s.Palette.Danger), s.TextAlign(s.Center))
				ui.Button(tr("重试")).Key("conflict-load-retry").OnClick(func() {
					a.ensureConflictSessionLoaded(tab, cs.relPath, true)
				})
			})
			return
		}
		if cs.inspection == nil {
			return
		}

		if isDockerRepoPath(tab.path) {
			ui.Row().Key("conflict-docker-readonly").Style(
				s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.Background(s.Palette.Warning.Alpha(0.12)),
				s.BorderColor(s.Palette.Warning.Alpha(0.32)), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("容器仓库仅支持只读查看冲突，请在容器内解决后刷新")).
					Style(s.FontSize(12), s.TextColor(s.Palette.Warning), s.Grow(1))
			})
		}

		if cs.externalChanged {
			ui.Row().Key("conflict-external-changed").Style(
				s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.Background(s.Palette.Warning.Alpha(0.14)),
				s.BorderColor(s.Palette.Warning.Alpha(0.4)), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("文件已在外部修改，当前草稿已保留")).
					Style(s.FontSize(12), s.TextColor(s.Palette.Warning), s.Grow(1))
				ui.Button(tr("放弃草稿并重新加载")).Key("conflict-external-reload").
					Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
					a.ensureConflictSessionLoaded(tab, cs.relPath, true)
				})
			})
		}

		if cs.saveErr != "" {
			ui.Row().Key("conflict-save-err").Style(
				s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.Background(s.Palette.Danger.Alpha(0.12)),
				s.BorderColor(s.Palette.Danger.Alpha(0.32)), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(trMessage(cs.saveErr)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Grow(1))
				closeIconButton("conflict-save-err-close", tr("关闭提示")).OnClick(func() {
					cs.saveErr = ""
					cs.bump()
				})
			})
		}

		switch cs.inspection.Mode {
		case conflictModeInline:
			a.renderConflictModeA(tab, cs)
		case conflictModeDecision:
			a.renderConflictModeB(tab, cs)
		case conflictModePending:
			a.renderConflictModeC(tab, cs)
		default:
			emptyHint("conflict-already-resolved", emptyHintProps{
				Icon:  iconCheck,
				Title: tr("此文件已不在冲突状态"),
				Action: func() {
					ui.Button(tr("刷新工作区")).Key("conflict-resolved-refresh").OnClick(func() {
						a.refreshWorktree(tab)
					})
				},
			}).Style(s.Grow(1))
		}
	})
}

func (a *app) renderConflictFindBar(cs *conflictResolveSession) {
	ui.Show(cs.findOpen, func() {
		ui.Row().Key("conflict-find-bar").Style(
			s.Width(s.Fill), s.Padding(6, 12), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
			s.Background(s.Palette.Surface),
			s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			findIn := ui.TextInput(cs.findQuery).
				Placeholder(tr("在冲突文档中查找…")).
				OnChange(func() {
					cs.updateFindMatches()
				}).
				OnSubmit(func() {
					cs.stepFindMatch(1)
				})
			findIn.AutoFocus().Key("conflict-find-input").Ref(&cs.findInput).Style(s.Width(240))
			ui.DynamicOn(cs.rev.Get, func(uint64) {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					status := tr("无匹配")
					if strings.TrimSpace(cs.findQuery.Peek()) == "" {
						status = ""
					} else if len(cs.findMatches) > 0 {
						status = fmt.Sprintf("%d / %d", cs.findCurrent+1, len(cs.findMatches))
					}
					if status != "" {
						ui.Text(status).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					}
					ui.Button("↑").Key("conflict-find-prev").Tooltip(tr("上一处匹配")).Label(tr("上一处匹配")).Disabled(len(cs.findMatches) == 0).OnClick(func() {
						cs.stepFindMatch(-1)
					})
					ui.Button("↓").Key("conflict-find-next").Tooltip(tr("下一处匹配")).Label(tr("下一处匹配")).Disabled(len(cs.findMatches) == 0).OnClick(func() {
						cs.stepFindMatch(1)
					})
				})
			})
			ui.Box().Style(s.Grow(1))
			closeIconButton("conflict-find-close", tr("关闭查找")).OnClick(func() {
				cs.findOpen.Set(false)
			})
		})
	})
}

func (a *app) renderConflictModeA(tab *repoTab, cs *conflictResolveSession) {
	c := ui.Current()
	th := c.Theme()
	doc := cs.inspection.Doc
	oursLabel, theirsLabel := conflictSideLabels(tab.operation)
	rem := cs.remainingCount()
	total := cs.blockCount()
	container := isDockerRepoPath(tab.path)

	// 文件级工具条
	ui.Row().Key("conflict-toolbar").Style(
		s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
		s.Background(s.Palette.Surface.Alpha(0.35)),
		s.BorderColor(s.Palette.Border.Alpha(0.6)), s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		paneIconButton("conflict-prev-block", tr("上一处冲突 (p)"), iconChevronLeft).Disabled(total == 0).OnClick(func() {
			cs.stepBlock(-1)
		})
		countText := fmt.Sprintf(tr("剩余 %d 处"), rem)
		countColor := s.Palette.Warning
		if rem == 0 {
			countText = tr("已全部选择")
			countColor = s.Palette.Success
		}
		ui.Text(countText).Key("conflict-remaining-count").
			Style(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(countColor), s.NoShrink(true))
		paneIconButton("conflict-next-block", tr("下一处冲突 (n)"), iconChevronRight).Disabled(total == 0).OnClick(func() {
			cs.stepBlock(1)
		})

		if cs.lastBatchUndo != nil {
			ui.Button(tr("撤销批量选择")).Key("conflict-batch-undo").
				Style(s.Padding(2, 8), s.FontSize(12), s.NoShrink(true)).OnClick(func() {
				cs.undoBatchChoice()
			})
		}

		ui.Box().Style(s.Grow(1))

		findTip := "在文档中查找 (⌘F)"
		if runtime.GOOS != "darwin" {
			findTip = "在文档中查找 (Ctrl+F)"
		}
		paneIconButton("conflict-open-find", tr("在文档中查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
			cs.findOpen.Set(true)
			cs.findInput.Focus()
		})

		moreBtn := ui.Button("···").Key("conflict-more-menu").Label(tr("更多操作")).
			Style(s.Padding(2, 8), s.FontSize(12), s.NoShrink(true))
		moreBtn.Menu(func(m *ui.Menu) {
			m.Item(tr("剩余全部接受当前")).Disabled(rem == 0 || container).OnClick(func() {
				cs.applyBatchChoice(conflictOurs)
			})
			m.Item(tr("剩余全部接受传入")).Disabled(rem == 0 || container).OnClick(func() {
				cs.applyBatchChoice(conflictTheirs)
			})
			m.Separator()
			m.Item(tr("展开全部上下文")).OnClick(func() {
				cs.expandAllContext()
			})
			m.Item(tr("折叠未冲突上下文")).OnClick(func() {
				cs.collapseAllContext()
			})
			if !container {
				m.Separator()
				m.Item(tr("使用外部合并工具解决…")).OnClick(func() {
					a.openOperation("外部合并工具", "", cs.relPath)
				})
				m.Item(a.openEditorMenuLabelForContext(true)).OnClick(func() {
					fullPath := repoFilePath(tab.path, cs.relPath, true)
					if _, err := os.Stat(fullPath); err != nil {
						c.Toast(tr("工作区中不存在此文件"))
					} else if err := a.openInEditor(fullPath); err != nil {
						c.Toast(trMessage("打开失败: " + err.Error()))
					}
				})
			}
		})

		canSave := cs.canSave(tab.path)
		ui.PrimaryButton(tr("保存并标记已解决")).Key("conflict-save-stage").
			Style(s.Padding(3, 10), s.FontSize(12), s.NoShrink(true)).
			Disabled(!canSave).OnClick(func() {
			a.saveConflictSession(tab, cs, true)
		})
		saveMenuBtn := ui.Button("▾").Key("conflict-save-more").Label(tr("更多保存选项")).
			Style(s.Padding(3, 6), s.FontSize(12), s.NoShrink(true)).
			Disabled(!canSave)
		saveMenuBtn.Menu(func(m *ui.Menu) {
			m.Item(tr("仅保存")).Disabled(!canSave).OnClick(func() {
				a.saveConflictSession(tab, cs, false)
			})
		})
	})

	// 连续文档流
	oursHeader, oursBg, oursBorder, baseHeader, baseBg, theirsHeader, theirsBg, theirsBorder := conflictBandColors(th)
	mono := currentMonoFont()

	ui.ScrollView().Key("conflict-doc-scroll").TrackScroll(cs.scroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Key("conflict-doc-flow").Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(8)).Children(func() {
			lineNum := 1
			for i := range doc.Blocks {
				if i < len(doc.Parts) {
					lines := splitDisplayLines(doc.Parts[i])
					a.renderConflictPlainPart(cs, i, lines, lineNum, mono)
					lineNum += len(lines)
				}
				blk := &doc.Blocks[i]
				a.renderConflictBlockCard(
					tab, cs, blk, oursLabel, theirsLabel, mono, container,
					oursHeader, oursBg, oursBorder, baseHeader, baseBg, theirsHeader, theirsBg, theirsBorder,
				)
				lineNum += countBlockLines(blk)
			}
			if len(doc.Parts) > len(doc.Blocks) {
				lastIdx := len(doc.Blocks)
				lines := splitDisplayLines(doc.Parts[lastIdx])
				a.renderConflictPlainPart(cs, lastIdx, lines, lineNum, mono)
			}
		})
	})
}

func splitDisplayLines(text string) []string {
	if text == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if trimmed == "" {
		return []string{""}
	}
	return strings.Split(trimmed, "\n")
}

func countBlockLines(blk *conflictBlock) int {
	n := 2 + len(splitDisplayLines(blk.OursText)) + len(splitDisplayLines(blk.TheirsText)) + 1
	if blk.HasBase {
		n += 1 + len(splitDisplayLines(blk.BaseText))
	}
	return n
}

func (cs *conflictResolveSession) contextRow(part, line int) ui.Element {
	row := ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Padding(0, 4))
	if m := cs.reveal; m != nil && m.blockIdx < 0 && m.partIdx == part && m.line == line {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
		cs.reveal = nil
	}
	return row
}

func (a *app) renderConflictPlainPart(cs *conflictResolveSession, partIdx int, lines []string, startLine int, mono string) {
	if len(lines) == 0 {
		return
	}
	renderLines := func(slice []string, fromLine int) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
			for i, line := range slice {
				ln := fromLine + i
				cs.contextRow(partIdx, ln-startLine+1).Children(func() {
					ui.Textf("%4d", ln).Style(s.Font(mono), s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted.Alpha(0.6)), s.NoShrink(true))
					ui.Text(line).Style(s.Font(mono), s.FontSize(12), s.LineHeight(1.45), s.TextColor(s.Palette.Text.Alpha(0.88)), s.Grow(1), s.MinWidth(0))
				})
			}
		})
	}

	if len(lines) <= conflictContextFoldThreshold || cs.expandedContext[partIdx] {
		renderLines(lines, startLine)
		return
	}

	head := lines[:conflictContextEdgeLines]
	tail := lines[len(lines)-conflictContextEdgeLines:]
	hidden := len(lines) - 2*conflictContextEdgeLines
	renderLines(head, startLine)
	foldBtn := ui.ButtonBase().Key(fmt.Sprintf("conflict-expand-ctx-%d", partIdx)).
		Style(
			s.Width(s.Fill), s.Padding(4, 10), s.Margin(2, 0), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			s.Background(s.Palette.Surface.Alpha(0.65)),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
		).OnClick(func() {
		cs.expandedContext[partIdx] = true
		cs.bump()
	})
	foldBtn.Children(func() {
		ui.Textf(tr("展开 %d 行未冲突上下文"), hidden).
			Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
	})
	renderLines(tail, startLine+len(lines)-conflictContextEdgeLines)
}

func (a *app) renderConflictBlockCard(
	tab *repoTab,
	cs *conflictResolveSession,
	blk *conflictBlock,
	oursLabel, theirsLabel, mono string,
	container bool,
	oursHeader, oursBg, oursBorder, baseHeader, baseBg, theirsHeader, theirsBg, theirsBorder s.Color,
) {
	idx := blk.Index
	choice := cs.choices[idx]
	isEditing := cs.editing[idx]
	isActive := cs.activeBlock == idx

	borderCol := s.Palette.Border
	if isActive {
		borderCol = s.Palette.Accent.Alpha(0.75)
	} else if choice != conflictUnresolved && !isEditing {
		borderCol = s.Palette.Success.Alpha(0.45)
	}

	card := ui.Column().Key(fmt.Sprintf("conflict-block-%d", idx))
	if cs.reveal != nil && cs.reveal.blockIdx == idx {
		card.ScrollIntoView(ui.ScrollIntoViewOptions{})
		cs.reveal = nil
	}
	card.Style(
		s.Width(s.Fill), s.Radius(8), s.Overflow(s.Clip),
		s.BorderWidth(1), s.BorderColor(borderCol),
		s.Background(s.Palette.Surface.Alpha(0.25)),
	).Children(func() {
		// 块级操作条
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.Align(s.Center),
			s.Background(s.Palette.Surface.Alpha(0.75)),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border.Alpha(0.6)),
		).Children(func() {
			ui.Textf(tr("冲突 #%d"), idx+1).Style(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum"), s.NoShrink(true))
			if choice != conflictUnresolved && !isEditing {
				ui.Text(conflictChoiceBadgeLabel(choice, oursLabel, theirsLabel)).
					Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.Success), s.NoShrink(true))
			} else if isEditing {
				ui.Text(tr("编辑中")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.NoShrink(true))
			}
			ui.Box().Style(s.Grow(1))

			if container {
				return
			}
			if isEditing {
				ui.PrimaryButton(tr("确认编辑")).Key(fmt.Sprintf("conflict-edit-confirm-%d", idx)).
					Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
					cs.confirmEdit(idx)
				})
				ui.Button(tr("取消")).Key(fmt.Sprintf("conflict-edit-cancel-%d", idx)).
					Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
					cs.cancelEdit(idx)
				})
				return
			}
			if choice != conflictUnresolved {
				ui.Button(tr("编辑")).Key(fmt.Sprintf("conflict-edit-%d", idx)).
					Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
					cs.startEdit(idx)
				})
				ui.Button(tr("撤销")).Key(fmt.Sprintf("conflict-undo-%d", idx)).
					Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
					cs.clearChoice(idx)
				})
				return
			}
			ui.Button(tr("接受当前")).Key(fmt.Sprintf("conflict-accept-ours-%d", idx)).
				Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
				cs.setChoice(idx, conflictOurs)
			})
			ui.Button(tr("接受传入")).Key(fmt.Sprintf("conflict-accept-theirs-%d", idx)).
				Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
				cs.setChoice(idx, conflictTheirs)
			})
			ui.Button(tr("保留两者")).Key(fmt.Sprintf("conflict-accept-both-%d", idx)).
				Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
				cs.setChoice(idx, conflictBoth)
			})
			if blk.HasBase {
				ui.Button(tr("祖先")).Key(fmt.Sprintf("conflict-accept-base-%d", idx)).
					Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
					cs.setChoice(idx, conflictBase)
				})
			}
			ui.Button(tr("编辑")).Key(fmt.Sprintf("conflict-edit-%d", idx)).
				Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
				cs.startEdit(idx)
			})
		})

		// 手动编辑态：稳定 signal，绝不随按键重建
		if isEditing {
			draftSig := cs.draftSignalFor(idx)
			ui.Column().Key(fmt.Sprintf("conflict-edit-wrap-%d", idx)).Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6)).Children(func() {
				ui.TextAreaBase(draftSig).
					Key(fmt.Sprintf("conflict-edit-area-%d", idx)).
					Label(fmt.Sprintf(tr("编辑冲突 #%d"), idx+1)).
					Style(
						s.Width(s.Fill), s.MinHeight(110), s.Padding(8), s.Radius(6),
						s.Font(mono), s.FontSize(12), s.LineHeight(1.45),
						s.Background(s.Palette.Background),
						s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.55)),
					)
			})
			return
		}

		// 已决定态：展示结果预览
		if choice != conflictUnresolved {
			resolved := cs.resolvedBlockText(idx)
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Background(s.Palette.Success.Alpha(0.06))).Children(func() {
				if resolved == "" {
					ui.Text(tr("（空内容）")).Style(s.Font(mono), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				} else {
					ui.Text(strings.TrimSuffix(strings.ReplaceAll(resolved, "\r\n", "\n"), "\n")).Style(s.Font(mono), s.FontSize(12), s.LineHeight(1.45))
				}
			})
			return
		}

		// 未决态：VS Code 风格色带（当前 / 共同祖先 / 传入）
		renderBand := func(headerText, bodyText string, headerBg, bodyBg, accentBorder s.Color) {
			ui.Column().Style(
				s.Width(s.Fill),
				s.BorderWidth(0, 0, 0, 3), s.BorderColor(accentBorder),
			).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(3, 10), s.Background(headerBg)).Children(func() {
					ui.Text(headerText).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.Text))
				})
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 10), s.Background(bodyBg)).Children(func() {
					if bodyText == "" {
						ui.Text(tr("（空）")).Style(s.Font(mono), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					} else {
						ui.Text(strings.TrimSuffix(strings.ReplaceAll(bodyText, "\r\n", "\n"), "\n")).Style(s.Font(mono), s.FontSize(12), s.LineHeight(1.45))
					}
				})
			})
		}

		oursHead := tr(oursLabel)
		if blk.OursLabel != "" {
			oursHead += " · " + blk.OursLabel
		}
		renderBand(oursHead, blk.OursText, oursHeader, oursBg, oursBorder)

		if blk.HasBase {
			baseHead := tr("共同祖先")
			if blk.BaseLabel != "" {
				baseHead += " · " + blk.BaseLabel
			}
			renderBand(baseHead, blk.BaseText, baseHeader, baseBg, s.Palette.Border)
		}

		theirsHead := tr(theirsLabel)
		if blk.TheirsLbl != "" {
			theirsHead += " · " + blk.TheirsLbl
		}
		renderBand(theirsHead, blk.TheirsText, theirsHeader, theirsBg, theirsBorder)
	})
}

func conflictChoiceBadgeLabel(choice conflictChoice, oursLabel, theirsLabel string) string {
	switch choice {
	case conflictOurs:
		return tr("已选：") + tr(oursLabel)
	case conflictTheirs:
		return tr("已选：") + tr(theirsLabel)
	case conflictBoth:
		return tr("已选：保留两者")
	case conflictBase:
		return tr("已选：共同祖先")
	case conflictManual:
		return tr("已手动编辑")
	default:
		return ""
	}
}

// ---------- Mode B: Decision Cards ----------

func (a *app) renderConflictModeB(tab *repoTab, cs *conflictResolveSession) {
	c := ui.Current()
	insp := cs.inspection
	snap := insp.Snapshot
	oursLabel, theirsLabel := conflictSideLabels(tab.operation)
	container := isDockerRepoPath(tab.path)

	ui.ScrollView().Key("conflict-mode-b-scroll").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Key("conflict-mode-b").Style(s.Width(s.Fill), s.Padding(20, 24), s.Gap(14), s.MaxWidth(760)).Children(func() {
			title := conflictModeBTitle(insp)
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				if snap.XY != "" {
					chip("conflict-status-code", snap.XY, chipStyle{
						Text:       s.Palette.Danger,
						Background: s.Palette.Danger.Alpha(0.12),
						Border:     s.Palette.Danger.Alpha(0.35),
						Bold:       true,
					})
				}
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(600))
			})

			if insp.Reason != "" {
				ui.Text(trMessage(insp.Reason)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			}

			if insp.DecisionKind == conflictDecisionSymlink && snap.SymlinkTarget != "" {
				ui.Text(tr("符号链接目标：")+snap.SymlinkTarget).Style(s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}

			if insp.DecisionKind == conflictDecisionSubmodule {
				ui.Column().Style(s.Padding(10, 12), s.Radius(8), s.Gap(4), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
					if snap.Stage1.Present && snap.Stage1.OID != "" {
						ui.Text(tr("共同祖先提交：")+snap.Stage1.OID[:min(10, len(snap.Stage1.OID))]).Style(s.Font(currentMonoFont()), s.FontSize(12))
					}
					if snap.Stage2.Present && snap.Stage2.OID != "" {
						ui.Text(tr(oursLabel)+": "+snap.Stage2.OID[:min(10, len(snap.Stage2.OID))]).Style(s.Font(currentMonoFont()), s.FontSize(12))
					}
					if snap.Stage3.Present && snap.Stage3.OID != "" {
						ui.Text(tr(theirsLabel)+": "+snap.Stage3.OID[:min(10, len(snap.Stage3.OID))]).Style(s.Font(currentMonoFont()), s.FontSize(12))
					}
				})
			}

			if len(insp.RelatedPaths) > 0 {
				ui.Column().Style(s.Padding(10, 12), s.Radius(8), s.Gap(4), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Text(tr("关联冲突路径")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
					for _, rp := range insp.RelatedPaths {
						ui.Text(rp).Style(s.Font(currentMonoFont()), s.FontSize(12))
					}
				})
			}

			if insp.IsImage && (cs.imageOurs != nil || cs.imageTheirs != nil) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					if cs.imageOurs != nil {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(6), s.Padding(8), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text(tr(oursLabel)).Style(s.FontSize(12), s.FontWeight(600))
							a.imageSingleView(cs.imageOurs, cs.relPath, false)
						})
					}
					if cs.imageTheirs != nil {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(6), s.Padding(8), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text(tr(theirsLabel)).Style(s.FontSize(12), s.FontWeight(600))
							a.imageSingleView(cs.imageTheirs, cs.relPath, false)
						})
					}
				})
			}

			// 整文件决策确认条
			if cs.pendingSideAction != 0 && !container {
				confirmMsg := ""
				switch cs.pendingSideAction {
				case conflictFileSideOurs:
					confirmMsg = fmt.Sprintf(tr("确定使用「%s」覆盖 %s 并标记为已解决？"), tr(oursLabel), cs.relPath)
				case conflictFileSideTheirs:
					confirmMsg = fmt.Sprintf(tr("确定使用「%s」覆盖 %s 并标记为已解决？"), tr(theirsLabel), cs.relPath)
				case conflictFileSideDelete:
					confirmMsg = fmt.Sprintf(tr("确定从工作区和暂存区删除 %s 并标记为已解决？"), cs.relPath)
				}
				ui.Row().Key("conflict-side-confirm-bar").Style(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.Align(s.Center), s.Radius(8),
					s.Background(s.Palette.Warning.Alpha(0.14)),
					s.BorderWidth(1), s.BorderColor(s.Palette.Warning.Alpha(0.4)),
				).Children(func() {
					ui.Text(confirmMsg).Style(s.FontSize(12.5), s.Grow(1))
					ui.Button(tr("取消")).Key("conflict-side-cancel").OnClick(func() {
						cs.pendingSideAction = 0
						cs.bump()
					})
					act := cs.pendingSideAction
					if act == conflictFileSideDelete {
						dangerButton("conflict-side-confirm", tr("确认删除")).OnClick(func() {
							a.executeConflictSideResolution(tab, cs, act)
						})
					} else {
						ui.PrimaryButton(tr("确认执行")).Key("conflict-side-confirm").OnClick(func() {
							a.executeConflictSideResolution(tab, cs, act)
						})
					}
				})
			}

			// 操作按钮组
			if !container {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					if insp.CanKeepOurs {
						ui.Button(tr("保留当前版本")).Key("conflict-pick-ours").Disabled(cs.saving).OnClick(func() {
							cs.pendingSideAction = conflictFileSideOurs
							cs.bump()
						})
					}
					if insp.CanKeepTheirs {
						ui.Button(tr("采用传入版本")).Key("conflict-pick-theirs").Disabled(cs.saving).OnClick(func() {
							cs.pendingSideAction = conflictFileSideTheirs
							cs.bump()
						})
					}
					if insp.CanDelete {
						dangerButton("conflict-pick-delete", tr("删除此文件")).Disabled(cs.saving).OnClick(func() {
							cs.pendingSideAction = conflictFileSideDelete
							cs.bump()
						})
					}
					if insp.DecisionKind != conflictDecisionSubmodule && insp.DecisionKind != conflictDecisionSymlink {
						ui.Button(tr("使用外部合并工具解决…")).Key("conflict-b-mergetool").OnClick(func() {
							a.openOperation("外部合并工具", "", cs.relPath)
						})
						ui.Button(a.openEditorMenuLabelForContext(true)).Key("conflict-b-editor").OnClick(func() {
							fullPath := repoFilePath(tab.path, cs.relPath, true)
							if _, err := os.Stat(fullPath); err != nil {
								c.Toast(tr("工作区中不存在此文件"))
							} else if err := a.openInEditor(fullPath); err != nil {
								c.Toast(trMessage("打开失败: " + err.Error()))
							}
						})
					}
					ui.Button(tr("重新加载")).Key("conflict-b-reload").OnClick(func() {
						a.ensureConflictSessionLoaded(tab, cs.relPath, true)
					})
				})
			}
		})
	})
}

func conflictModeBTitle(insp *conflictInspection) string {
	switch insp.DecisionKind {
	case conflictDecisionSubmodule:
		return tr("子模块指针冲突")
	case conflictDecisionSymlink:
		return tr("符号链接冲突")
	case conflictDecisionBinary:
		if insp.IsImage {
			return tr("图片文件冲突")
		}
		return tr("二进制文件冲突")
	case conflictDecisionMalformed:
		return tr("冲突标记格式异常")
	case conflictDecisionUnsupported:
		return tr("暂不支持应用内编辑")
	case conflictDecisionDU:
		return tr("删除 / 修改冲突")
	case conflictDecisionUD:
		return tr("修改 / 删除冲突")
	case conflictDecisionDD:
		return tr("双方均已删除此文件")
	case conflictDecisionAU:
		return tr("新增 / 修改冲突")
	case conflictDecisionUA:
		return tr("修改 / 新增冲突")
	default:
		return tr("文件存在冲突")
	}
}

// ---------- Mode C: Clean Disk Text ----------

func (a *app) renderConflictModeC(tab *repoTab, cs *conflictResolveSession) {
	container := isDockerRepoPath(tab.path)
	ui.Row().Key("conflict-mode-c-toolbar").Style(
		s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
		s.Background(s.Palette.Surface.Alpha(0.35)),
		s.BorderColor(s.Palette.Border.Alpha(0.6)), s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Text(tr("文件中已无冲突标记")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Success))
		ui.Box().Style(s.Grow(1))
		ui.Button(tr("重新加载")).Key("conflict-c-reload").Style(s.Padding(2, 8), s.FontSize(12)).OnClick(func() {
			a.ensureConflictSessionLoaded(tab, cs.relPath, true)
		})
		if !container {
			ui.PrimaryButton(tr("标记已解决")).Key("conflict-c-mark-resolved").
				Style(s.Padding(3, 10), s.FontSize(12)).Disabled(cs.saving || cs.externalChanged).OnClick(func() {
				a.markCleanConflictSessionResolved(tab, cs)
			})
		}
	})

	mono := currentMonoFont()
	lines := splitDisplayLines(cs.inspection.DiskText)
	ui.ScrollView().Key("conflict-mode-c-scroll").TrackScroll(cs.scroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Key("conflict-mode-c-lines").Style(s.Width(s.Fill), s.Padding(10, 14), s.Gap(0)).Children(func() {
			for i, line := range lines {
				cs.contextRow(0, i+1).Children(func() {
					ui.Textf("%4d", i+1).Style(s.Font(mono), s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted.Alpha(0.6)), s.NoShrink(true))
					ui.Text(line).Style(s.Font(mono), s.FontSize(12), s.LineHeight(1.45), s.Grow(1), s.MinWidth(0))
				})
			}
		})
	})
}
