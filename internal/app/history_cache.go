package app

import (
	"os"
	"path/filepath"
	"sort"
	"unsafe"

	"github.com/egoist/mygo/ui/editor"
)

// Trial 160 MiB budget broken down by cache category for evaluating eviction
// behavior before tightening active history pagination.
const (
	trialActiveHistoryBudget = 48 << 20
	trialInactiveReposBudget = 32 << 20
	trialDiffAndFilesBudget  = 48 << 20
	trialImagesBudget        = 24 << 20
	trialSearchOtherBudget   = 8 << 20
)

type memoryUsageReport struct {
	ActiveHistory    int64
	InactiveRepos    int64
	DiffAndFiles     int64
	Images           int64
	SearchAndOther   int64
	SnapshotInFlight int64
	SnapshotPeak     int64
}

func (r memoryUsageReport) Total() int64 {
	return r.ActiveHistory + r.InactiveRepos + r.DiffAndFiles + r.Images + r.SearchAndOther
}

type memoryAccounting struct {
	seenDiffs   map[*editor.DiffState]bool
	seenBuffers map[*editor.Buffer]bool
	seenData    map[*byte]bool
	seenImages  map[*imageInfo]bool
	seenSources map[*fileDiffSource]bool
	seenFiles   map[*fileChange]bool
	seenDetails map[*commitDetails]bool
}

func newMemoryAccounting() *memoryAccounting {
	return &memoryAccounting{
		seenDiffs:   map[*editor.DiffState]bool{},
		seenBuffers: map[*editor.Buffer]bool{},
		seenData:    map[*byte]bool{},
		seenImages:  map[*imageInfo]bool{},
		seenSources: map[*fileDiffSource]bool{},
		seenFiles:   map[*fileChange]bool{},
		seenDetails: map[*commitDetails]bool{},
	}
}

func (m *memoryAccounting) addBuffer(b *editor.Buffer) int64 {
	if b == nil || m.seenBuffers[b] {
		return 0
	}
	m.seenBuffers[b] = true
	// Reserve per-line space for diff/syntax indexes owned by MyGo.
	return int64(b.Len()) + int64(unsafe.Sizeof(*b)) + int64(b.LineCount())*32
}

func (m *memoryAccounting) addData(data []byte) int64 {
	if len(data) == 0 || m.seenData[&data[0]] {
		return 0
	}
	m.seenData[&data[0]] = true
	return int64(len(data))
}

func (m *memoryAccounting) addImage(info *imageInfo) int64 {
	if info == nil || m.seenImages[info] {
		return 0
	}
	m.seenImages[info] = true
	n := m.addData(info.data)
	// Reserve RGBA pixels as well as the compressed source bytes.
	if info.img != nil {
		n += int64(info.width) * int64(info.height) * 4
	}
	return n
}

func (m *memoryAccounting) addImageDiff(diff *imageDiff) int64 {
	if diff == nil {
		return 0
	}
	return m.addImage(diff.old) + m.addImage(diff.new)
}

func (m *memoryAccounting) addTabDiffsAndFiles(t *repoTab) (diffBytes, imageBytes int64) {
	for _, tab := range t.fileTabs {
		diffBytes += m.addBuffer(tab.fullContent.Buffer)
	}
	diffs := []*editor.DiffState{t.diff, savedDiff(t.historyBack), savedDiff(t.fileBack), savedDiff(t.restoreDiff)}
	for _, tab := range t.fileTabs {
		diffs = append(diffs, tab.diff)
	}
	for _, d := range diffs {
		if d == nil || m.seenDiffs[d] {
			continue
		}
		m.seenDiffs[d] = true
		diffBytes += m.addBuffer(d.Old) + m.addBuffer(d.New)
	}
	imageBytes += m.addImageDiff(t.imageDiff)
	for _, saved := range []*historyLocation{t.historyBack, t.fileBack, t.restoreDiff, t.restore} {
		if saved != nil {
			imageBytes += m.addImageDiff(saved.imageDiff)
		}
	}
	for _, tab := range t.fileTabs {
		imageBytes += m.addImage(tab.fullImage)
		imageBytes += m.addImageDiff(tab.imageDiff)
	}
	sources := []*fileDiffSource{t.diffSource}
	for _, saved := range []*historyLocation{t.historyBack, t.fileBack, t.restoreDiff} {
		if saved != nil {
			sources = append(sources, saved.source)
		}
	}
	for _, tab := range t.fileTabs {
		sources = append(sources, tab.source)
	}
	for _, source := range sources {
		if source == nil || m.seenSources[source] {
			continue
		}
		m.seenSources[source] = true
		diffBytes += m.addData(source.old) + m.addData(source.new)
	}
	return diffBytes, imageBytes
}

func (m *memoryAccounting) addTabMetadata(t *repoTab) int64 {
	n := t.provenance.Bytes() + int64(len(t.incoming)+len(t.outgoing)+len(t.historyStats))*32
	for _, files := range [][]fileChange{t.compareFiles, t.worktreeFiles} {
		if len(files) == 0 || m.seenFiles[&files[0]] {
			continue
		}
		m.seenFiles[&files[0]] = true
		n += int64(cap(files)) * int64(unsafe.Sizeof(fileChange{}))
		for _, f := range files {
			n += int64(len(f.path) + len(f.oldPath) + len(f.worktreeVersion) + len(f.indexVersion))
		}
	}
	n += int64(cap(t.fileRows.indices)+cap(t.fileRows.rowByFile)) * int64(unsafe.Sizeof(int(0)))
	n += int64(cap(t.fileRows.rows)) * int64(unsafe.Sizeof(fileListRow{}))
	for key := range t.fileReviewCounts.byKey {
		n += int64(len(key)) + 32
	}
	tree := t.fileTreeData
	n += int64(cap(tree.roots)) * 16
	for key, node := range tree.nodes {
		n += int64(len(key)+len(node.name)) + int64(unsafe.Sizeof(node)) + 48
	}
	for key, kids := range tree.kids {
		n += int64(len(key) + cap(kids)*16 + 64)
	}
	for _, refs := range t.refs {
		n += 64 + int64(cap(refs))*int64(unsafe.Sizeof(refInfo{}))
		for _, ref := range refs {
			n += int64(len(ref.name))
		}
	}
	details := []*commitDetails{t.details}
	for _, saved := range []*historyLocation{t.historyBack, t.fileBack, t.restoreDiff, t.restore} {
		if saved != nil {
			details = append(details, saved.details)
		}
	}
	for _, d := range details {
		if d == nil || m.seenDetails[d] {
			continue
		}
		m.seenDetails[d] = true
		n += int64(unsafe.Sizeof(*d)) + int64(len(d.formatted)+len(d.message)+len(d.viewText))
	}
	return n
}

func (a *app) searchAndOtherBytes() int64 {
	var n int64
	if a.repoSearchState != nil {
		for _, match := range a.repoSearchState.matches.Peek() {
			n += int64(unsafe.Sizeof(match)) + int64(len(match.Path)+len(match.Text))
		}
	}
	if a.quickOpenState != nil {
		for _, f := range a.quickOpenState.files.Peek() {
			n += 16 + int64(len(f))
		}
	}
	for dir, entry := range a.scanCache {
		n += int64(len(dir)) + 64
		for _, child := range entry.children {
			n += 16 + int64(len(child))
		}
	}
	return n
}

// memoryReport computes deduplicated cache usage across all repositories and
// categories, counting shared buffers, sources, and images exactly once.
func (a *app) memoryReport() memoryUsageReport {
	acc := newMemoryAccounting()
	var rep memoryUsageReport
	active := a.activeTab()
	if active != nil {
		rep.ActiveHistory += active.historyBytes + acc.addTabMetadata(active)
		diffBytes, imgBytes := acc.addTabDiffsAndFiles(active)
		rep.DiffAndFiles += diffBytes
		rep.Images += imgBytes
	}
	for _, t := range a.tabs {
		if t == active {
			continue
		}
		rep.InactiveRepos += t.historyBytes + acc.addTabMetadata(t)
		diffBytes, imgBytes := acc.addTabDiffsAndFiles(t)
		rep.DiffAndFiles += diffBytes
		rep.Images += imgBytes
	}
	rep.SearchAndOther = a.searchAndOtherBytes()
	rep.SnapshotInFlight, rep.SnapshotPeak = snapshotMemoryStats()
	return rep
}

func (a *app) visibleImages() map[*imageInfo]bool {
	visible := map[*imageInfo]bool{}
	active := a.activeTab()
	if active == nil {
		return visible
	}
	addDiff := func(d *imageDiff) {
		if d == nil {
			return
		}
		if d.old != nil {
			visible[d.old] = true
		}
		if d.new != nil {
			visible[d.new] = true
		}
	}
	if active.contentTab == 0 {
		addDiff(active.imageDiff)
	} else if active.contentTab > 0 && active.contentTab <= len(active.fileTabs) {
		ft := active.fileTabs[active.contentTab-1]
		if ft.fullImage != nil {
			visible[ft.fullImage] = true
		}
		addDiff(ft.imageDiff)
	}
	return visible
}

func (a *app) trimHiddenImagePixels(visible map[*imageInfo]bool) int64 {
	var freed int64
	releaseDiff := func(d *imageDiff) {
		if d == nil {
			return
		}
		if d.old != nil && !visible[d.old] {
			freed += d.old.releasePixels()
		}
		if d.new != nil && !visible[d.new] {
			freed += d.new.releasePixels()
		}
	}
	active := a.activeTab()
	for _, t := range a.tabs {
		if t != active {
			releaseDiff(t.imageDiff)
		}
		for _, saved := range []*historyLocation{t.historyBack, t.fileBack, t.restoreDiff, t.restore} {
			if saved != nil {
				releaseDiff(saved.imageDiff)
			}
		}
		for _, ft := range t.fileTabs {
			if a.fileTabVisible(t, ft) {
				continue
			}
			if ft.fullImage != nil && !visible[ft.fullImage] {
				freed += ft.fullImage.releasePixels()
			}
			releaseDiff(ft.imageDiff)
		}
	}
	return freed
}

func (a *app) trimSearchCaches() {
	if a.repoSearchState != nil && !a.repoSearchState.open.Peek() {
		a.repoSearchState.matches.Set(nil)
	}
	if a.quickOpenState != nil && !a.quickOpenState.open.Peek() {
		a.quickOpenState.files.Set(nil)
	}
}

// Keep repository caches within the tiered 160 MiB trial budget, releasing
// cheapest-to-rebuild hidden data before evicting inactive repositories.
// Positions survive eviction so switching back reloads the same query,
// selection, and file.
func (a *app) trimInactiveHistory() {
	rep := a.memoryReport()

	// 1. Release closed search/quick-open caches if over the 8 MiB budget.
	if rep.SearchAndOther > trialSearchOtherBudget {
		a.trimSearchCaches()
	}

	// 2. Release decoded RGBA pixels for hidden images when image memory exceeds 24 MiB.
	if rep.Images > trialImagesBudget {
		visible := a.visibleImages()
		if a.trimHiddenImagePixels(visible) > 0 {
			rep = a.memoryReport()
		}
	}

	// 3. Reclaim already-backed or hidden diff/file contents before spilling new snapshots.
	active := a.activeTab()
	if rep.DiffAndFiles > trialDiffAndFilesBudget {
		for _, t := range a.tabs {
			for _, ft := range t.fileTabs {
				if !a.fileTabVisible(t, ft) && !ft.evicted && ft.backing != "" {
					ft.releaseContent()
				}
			}
		}
		if active != nil {
			a.spillFileTabs(active)
		}
		for _, t := range a.tabs {
			if t == active {
				continue
			}
			for _, saved := range []*historyLocation{t.historyBack, t.fileBack, t.restoreDiff} {
				if saved != nil {
					saved.diff, saved.simpleDiff, saved.source, saved.details = nil, nil, nil, nil
				}
			}
		}
	}

	// 4. Evict least-recently-used inactive repositories when exceeding 32 MiB combined,
	// deduplicating shared objects already accounted for by the active tab.
	acc := newMemoryAccounting()
	if active != nil {
		acc.addTabMetadata(active)
		acc.addTabDiffsAndFiles(active)
	}
	var tabs []*repoTab
	for _, t := range a.tabs {
		if t != active {
			tabs = append(tabs, t)
		}
	}
	sort.Slice(tabs, func(i, j int) bool { return tabs[i].usedAt.After(tabs[j].usedAt) })
	var kept int64
	for _, t := range tabs {
		diffBytes, imgBytes := acc.addTabDiffsAndFiles(t)
		unique := t.historyBytes + acc.addTabMetadata(t) + diffBytes + imgBytes
		kept += unique
		if kept > trialInactiveReposBudget {
			if t.loaded {
				t.evictHistory()
			}
			a.spillFileTabs(t)
			kept -= unique
		}
	}
}

func (t *repoTab) cachedBytes() int64 {
	acc := newMemoryAccounting()
	diffBytes, imgBytes := acc.addTabDiffsAndFiles(t)
	return t.historyBytes + acc.addTabMetadata(t) + diffBytes + imgBytes
}

// This is a cache estimate, not a process heap limit. Shared objects are counted once.
func (t *repoTab) metadataBytes() int64 {
	return newMemoryAccounting().addTabMetadata(t)
}

func savedDiff(l *historyLocation) *editor.DiffState {
	if l == nil {
		return nil
	}
	return l.diff
}

func (t *repoTab) evictHistory() {
	l := t.location()
	if t.restore != nil {
		l = t.restore
	}
	t.cancel()
	for _, saved := range []*historyLocation{l, t.historyBack, t.fileBack} {
		if saved != nil {
			saved.diff, saved.simpleDiff, saved.imageDiff, saved.source, saved.details = nil, nil, nil, nil, nil
		}
	}
	t.restore = l
	t.restoreDiff, t.restoreFile = nil, ""
	t.commits, t.authors, t.commitIndex = nil, nil, nil
	t.refs, t.historyTips = nil, nil
	t.incoming, t.outgoing = nil, nil
	// Keep only the repository identity so a rebuild while evicted resets old queries.
	if t.refWatch != nil {
		if t.refWatch.docker != nil {
			// 容器仓库只保留身份和已知摘要；重建时旧摘要仍然算数。
			sig := *t.refWatch.docker
			t.refWatch = &refWatch{docker: &sig}
		} else {
			marker := filepath.Join(t.path, ".git")
			t.refWatch = &refWatch{files: map[string]os.FileInfo{marker: t.refWatch.files[marker]}}
		}
	}
	t.metaKey = ""
	t.graph = graph{}
	t.historyBytes = 0
	t.historyStats = nil
	t.historyStatsCapability = historyStatsCapability{}
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	t.list, t.fileList = commitListState{}, fileListState{}
	t.selected, t.fileSel = -1, -1
	t.resetFileTree()
	t.selection.Clear()
	t.inspecting = zeroHash
	t.worktree = false
	t.comparison = nil
	t.diff, t.simpleDiff, t.imageDiff, t.diffSource, t.details = nil, nil, nil, nil, nil
	t.setCompareFiles(nil)
	t.worktreeFiles, t.stagedCountInput, t.stagedCount = nil, nil, 0
	t.worktreeCount = 0
	t.worktreeCache = nil
	t.loading, t.loaded, t.compareLoading, t.diffLoading, t.detailsLoading = false, false, false, false, false
}
