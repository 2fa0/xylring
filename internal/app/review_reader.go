package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	reviewCacheMaxEntries   = 24
	reviewCacheMaxBytes     = 12 << 20
	reviewLoadingDelay      = 120 * time.Millisecond
	reviewHighlightDuration = 800 * time.Millisecond
	reviewPrefetchMaxBytes  = 512 << 10
)

type reviewCacheKey struct {
	repoKey          string
	targetKey        string
	contentGen       uint64
	ignoreWhitespace bool
	diffLayout       int
}

type reviewCacheEntry struct {
	key          reviewCacheKey
	fileKey      string
	stamp        string
	oldData      []byte
	newData      []byte
	sourceData   []byte
	note         string
	errText      string
	imageDiff    *imageDiff
	singleImage  *imageInfo
	mdAssets     map[string][]byte
	blameLines   []blameLine
	blameRev     string
	blamePath    string
	sizeBytes    int64
	fromPrefetch bool
	used         bool
}

func (e *reviewCacheEntry) releaseImages() {
	if e == nil {
		return
	}
	if e.imageDiff != nil {
		e.imageDiff.old.releasePixels()
		e.imageDiff.new.releasePixels()
	}
	if e.singleImage != nil {
		e.singleImage.releasePixels()
	}
}

func imageInfoPixelBytes(info *imageInfo) int64 {
	if info == nil || info.img == nil || info.width <= 0 || info.height <= 0 {
		return 0
	}
	return int64(info.width) * int64(info.height) * 4
}

type reviewPrefetchMetrics struct {
	started            int
	completed          int
	hits               int
	reusedInFlight     int
	evictedUnusedBytes int64
	peakBytes          int64
}

type reviewContentCache struct {
	maxEntries int
	maxBytes   int64
	totalBytes int64
	entries    []*reviewCacheEntry // MRU at index 0
	metrics    reviewPrefetchMetrics
}

func newReviewContentCache(maxEntries int, maxBytes int64) *reviewContentCache {
	if maxEntries <= 0 {
		maxEntries = reviewCacheMaxEntries
	}
	if maxBytes <= 0 {
		maxBytes = reviewCacheMaxBytes
	}
	return &reviewContentCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
	}
}

func (c *reviewContentCache) get(key reviewCacheKey) (*reviewCacheEntry, bool) {
	if c == nil {
		return nil, false
	}
	for i, e := range c.entries {
		if e.key == key {
			if i > 0 {
				copy(c.entries[1:i+1], c.entries[0:i])
				c.entries[0] = e
			}
			if e.fromPrefetch && !e.used {
				e.used = true
				c.metrics.hits++
			}
			return e, true
		}
	}
	return nil, false
}

func (c *reviewContentCache) has(key reviewCacheKey) bool {
	if c == nil {
		return false
	}
	for _, e := range c.entries {
		if e.key == key {
			return true
		}
	}
	return false
}

func (c *reviewContentCache) put(entry *reviewCacheEntry) {
	if c == nil || entry == nil {
		return
	}
	if entry.sizeBytes <= 0 {
		entry.sizeBytes = int64(len(entry.oldData)) + int64(len(entry.newData)) + int64(len(entry.sourceData)) + int64(len(entry.note)) + 256
	}
	for i, existing := range c.entries {
		if existing.key == entry.key {
			if existing != entry {
				existing.releaseImages()
			}
			c.totalBytes -= existing.sizeBytes
			c.entries = slices.Delete(c.entries, i, i+1)
			break
		}
	}
	c.entries = slices.Insert(c.entries, 0, entry)
	c.totalBytes += entry.sizeBytes
	if c.totalBytes > c.metrics.peakBytes {
		c.metrics.peakBytes = c.totalBytes
	}
	for len(c.entries) > c.maxEntries || (len(c.entries) > 1 && c.totalBytes > c.maxBytes) {
		last := c.entries[len(c.entries)-1]
		if last.fromPrefetch && !last.used {
			c.metrics.evictedUnusedBytes += last.sizeBytes
		}
		last.releaseImages()
		c.totalBytes -= last.sizeBytes
		c.entries = c.entries[:len(c.entries)-1]
	}
}

func (c *reviewContentCache) invalidateRepo(repoKey string) {
	if c == nil {
		return
	}
	kept := c.entries[:0]
	var total int64
	for _, e := range c.entries {
		if e.key.repoKey == repoKey {
			if e.fromPrefetch && !e.used {
				c.metrics.evictedUnusedBytes += e.sizeBytes
			}
			e.releaseImages()
			continue
		}
		kept = append(kept, e)
		total += e.sizeBytes
	}
	c.entries = kept
	c.totalBytes = total
}

// invalidateLiveEntries evicts live worktree/index entries for repoKey (preserving immutable commit snapshots).
// When fileKeys is non-nil, only entries matching those file identity keys are evicted.
func (c *reviewContentCache) invalidateLiveEntries(repoKey string, fileKeys map[string]bool) {
	if c == nil {
		return
	}
	kept := c.entries[:0]
	var total int64
	for _, e := range c.entries {
		if e.key.repoKey == repoKey && e.key.contentGen != 0 {
			if fileKeys == nil || fileKeys[e.fileKey] {
				if e.fromPrefetch && !e.used {
					c.metrics.evictedUnusedBytes += e.sizeBytes
				}
				e.releaseImages()
				continue
			}
		}
		kept = append(kept, e)
		total += e.sizeBytes
	}
	c.entries = kept
	c.totalBytes = total
}

type reviewPrefetchInFlight struct {
	key    reviewCacheKey
	cancel context.CancelFunc
	done   chan struct{}
	entry  *reviewCacheEntry
}

type reviewReaderState struct {
	loading              bool
	showLoading          bool
	loadingStop          func()
	loadCancel           context.CancelFunc
	targetKey            string
	view                 reviewViewKind
	diff                 *editor.DiffState
	simpleDiff           *simpleDiff
	imageDiff            *imageDiff
	sourceState          editor.State
	singleImage          *imageInfo
	mdFileKey            string
	mdDoc                string
	mdOpts               *markdown.Options
	mdScroll             *ui.ScrollState
	mdIsMarkdown         bool
	mdShowSource         bool
	blame                *blameTabState
	note                 string
	errText              string
	contentVer           uint64
	cache                *reviewContentCache
	lastLine             int
	imageMode            int
	imageActual          bool
	staleSelectionLocked bool
	prefetchGen          uint64
	prefetchInFlight     *reviewPrefetchInFlight
	lastStepDir          int
	highlightLine        int
	highlightSide        reviewSide
	highlightStop        func()
	readerPaneEl         ui.Element
}

func (r *reviewReaderState) hasActiveSelection() bool {
	if r == nil {
		return false
	}
	if r.diff != nil {
		if _, ok := r.diff.SelectedLines(); ok || r.diff.DraggingLines() {
			return true
		}
	}
	if r.simpleDiff != nil {
		if sel := r.simpleDiff.old.Selection(); sel.Head != sel.Anchor {
			return true
		}
		if sel := r.simpleDiff.new.Selection(); sel.Head != sel.Anchor {
			return true
		}
	}
	if r.sourceState.Buffer != nil {
		if sel := r.sourceState.Selection(); sel.Head != sel.Anchor {
			return true
		}
	}
	return false
}

func (r *reviewReaderState) ensureCache() *reviewContentCache {
	if r.cache == nil {
		r.cache = newReviewContentCache(reviewCacheMaxEntries, reviewCacheMaxBytes)
	}
	return r.cache
}

func (r *reviewReaderState) cancelLoadingTimer() {
	if r.loadingStop != nil {
		r.loadingStop()
		r.loadingStop = nil
	}
	r.showLoading = false
}

func (r *reviewReaderState) cancelPrefetch() {
	r.prefetchGen++
	if r.prefetchInFlight != nil {
		if r.prefetchInFlight.cancel != nil {
			r.prefetchInFlight.cancel()
		}
		r.prefetchInFlight = nil
	}
}

func (r *reviewReaderState) cancelHighlight() {
	if r.highlightStop != nil {
		r.highlightStop()
		r.highlightStop = nil
	}
	if r.highlightLine > 0 && r.diff != nil {
		r.diff.SetExtraSelectedLines(nil)
	}
	r.highlightLine = 0
	r.highlightSide = reviewSideAuto
}

func (r *reviewReaderState) cancelLoad() {
	r.cancelLoadingTimer()
	r.cancelPrefetch()
	r.cancelHighlight()
	if r.loadCancel != nil {
		r.loadCancel()
		r.loadCancel = nil
	}
}

func (r *reviewReaderState) clearContent() {
	r.cancelHighlight()
	r.lastLine = 0
	r.diff = nil
	r.simpleDiff = nil
	r.imageDiff = nil
	r.sourceState = editor.State{}
	r.singleImage = nil
	r.mdDoc = ""
	r.mdOpts = nil
	r.mdIsMarkdown = false
	r.blame = nil
	r.note = ""
	r.errText = ""
}

// resolveReviewSourceVersion returns which version of the file should be shown in Source/Blame.
// For deleted files, Source and Blame point to the old side (baseRev).
func resolveReviewSourceVersion(target reviewFileTarget) reviewVersionRef {
	if target.status == "D" || target.currentSide == reviewSideOld {
		if target.baseRev.kind != "" && target.baseRev.kind != "empty" {
			return target.baseRev
		}
	}
	if target.targetRev.kind != "" && target.targetRev.kind != "empty" {
		return target.targetRev
	}
	return target.baseRev
}

func resolveReviewDiffEndpoints(target reviewFileTarget) (base, head reviewVersionRef) {
	if target.compareActive {
		return target.compareBase, target.compareTarget
	}
	return target.baseRev, target.targetRev
}

func readReviewVersion(ctx context.Context, repoPath string, ref reviewVersionRef) ([]byte, string, error) {
	switch ref.kind {
	case "", "empty":
		return nil, "", nil
	case "worktree":
		return readWorktreeFile(ctx, repoPath, ref.path)
	case "index":
		return readIndexBlob(ctx, repoPath, ref.path)
	case "commit":
		refSpec := ref.rev
		if ref.hash != zeroHash {
			refSpec = hashHex(ref.hash)
		}
		if refSpec == "" {
			return nil, "", nil
		}
		return readBlob(ctx, repoPath, refSpec, ref.path)
	default:
		return nil, "", nil
	}
}

// mapDiffLineAcrossHunks maps a 1-based line number between old and new sides using diff hunks.
// It returns the mapped 1-based line (0 if destination is empty) and whether the source line
// belonged to a pure deletion (when fromOld=true) or pure insertion (when fromOld=false).
func mapDiffLineAcrossHunks(hunks []editor.DiffHunk, fromOld bool, line1Based int, oldCount, newCount int) (int, bool) {
	dstCount := newCount
	if !fromOld {
		dstCount = oldCount
	}
	if dstCount <= 0 {
		return 0, true
	}
	if line1Based < 1 {
		line1Based = 1
	}
	idx := line1Based - 1
	offset := 0
	for _, h := range hunks {
		srcStart, srcEnd := h.OldStart, h.OldEnd
		dstStart, dstEnd := h.NewStart, h.NewEnd
		if !fromOld {
			srcStart, srcEnd = h.NewStart, h.NewEnd
			dstStart, dstEnd = h.OldStart, h.OldEnd
		}
		if idx < srcStart {
			mapped := idx + offset + 1
			return max(1, min(dstCount, mapped)), false
		}
		if idx < srcEnd {
			dstLen := dstEnd - dstStart
			if dstLen <= 0 {
				// Pure deletion (old->new) or pure insertion (new->old): nearest valid context line.
				return max(1, min(dstCount, dstStart+1)), true
			}
			rel := idx - srcStart
			if rel >= dstLen {
				rel = dstLen - 1
			}
			return max(1, min(dstCount, dstStart+rel+1)), false
		}
		offset += (dstEnd - dstStart) - (srcEnd - srcStart)
	}
	mapped := idx + offset + 1
	return max(1, min(dstCount, mapped)), false
}

func (a *app) startReviewLineHighlight(tab *repoTab, line int, side reviewSide) {
	if tab == nil || line <= 0 {
		return
	}
	tab.reader.cancelHighlight()
	tab.reader.highlightLine = line
	tab.reader.highlightSide = side
	if d := tab.reader.diff; d != nil {
		diffSide := editor.DiffNew
		buf := d.New
		if side == reviewSideOld {
			diffSide = editor.DiffOld
			buf = d.Old
		}
		if buf != nil && buf.LineCount() > 0 {
			l0 := max(0, min(buf.LineCount()-1, line-1))
			d.SetExtraSelectedLines([]editor.DiffLineRange{{Side: diffSide, Start: l0, End: l0}})
		}
	}
	contentVer := tab.reader.contentVer
	tab.reader.highlightStop = a.scheduleReviewAfter(reviewHighlightDuration, func() {
		if tab.closed || tab.reader.contentVer != contentVer {
			return
		}
		tab.reader.highlightStop = nil
		if tab.reader.diff != nil {
			tab.reader.diff.SetExtraSelectedLines(nil)
		}
		tab.reader.highlightLine = 0
		tab.reader.highlightSide = reviewSideAuto
		a.updateWindowPage()
	})
}

func (a *app) captureReviewReadingPos(tab *repoTab) reviewReadingPos {
	if tab == nil {
		return reviewReadingPos{}
	}
	pos := reviewReadingPos{}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return pos
	}
	if tab.reader.loading || tab.reader.errText != "" {
		return cur.pos.clone()
	}
	pos = cur.pos.clone()
	pos.highlight = false
	if tab.reader.lastLine > 0 {
		pos.line = tab.reader.lastLine
	}
	switch cur.target.view {
	case reviewViewDiff:
		if d := tab.reader.diff; d != nil {
			// Priority 1: explicit line selection or visible cursor.
			if sel, hasSel := d.SelectedLines(); hasSel {
				pos.line = sel.Start + 1
				if sel.Side == editor.DiffOld {
					pos.side = reviewSideOld
				} else {
					pos.side = reviewSideNew
				}
				if d.ViewportHeight() > 0 {
					pos.pixelOffset = float32(d.ScrollY())
				}
			} else {
				activeSide := d.ActiveSide()
				side, buf := editor.DiffNew, d.New
				posSide := reviewSideNew
				if cur.target.currentSide == reviewSideOld || activeSide == editor.DiffOld {
					side, buf = editor.DiffOld, d.Old
					posSide = reviewSideOld
				}
				pos.side = posSide
				y, vh := d.ScrollY(), d.ViewportHeight()
				picked := false
				if buf != nil && buf.LineCount() > 0 {
					cursorLine := d.CursorPos().Line
					if cursorLine >= 0 && cursorLine < buf.LineCount() {
						if vh <= 0 {
							if cursorLine > 0 || d.Cursor() > 0 {
								pos.line = cursorLine + 1
								picked = true
							}
						} else {
							top := d.LineTop(side, cursorLine)
							if top >= y && top < y+vh && (cursorLine > 0 || d.Cursor() > 0) {
								pos.line = cursorLine + 1
								pos.pixelOffset = float32(y)
								picked = true
							}
						}
					}
					// Priority 2: first visible hunk start line.
					if !picked && vh > 0 {
						for _, h := range d.Hunks() {
							hLine := h.NewStart
							if side == editor.DiffOld {
								hLine = h.OldStart
							}
							if hLine >= 0 && hLine < buf.LineCount() {
								top := d.LineTop(side, hLine)
								if top >= y && top < y+vh {
									pos.line = hLine + 1
									pos.pixelOffset = float32(y)
									picked = true
									break
								}
							}
						}
					}
					// Priority 3: first visible text line.
					if !picked && vh > 0 {
						line := sort.Search(buf.LineCount(), func(i int) bool { return d.LineTop(side, i+1) > y })
						if line < buf.LineCount() {
							pos.line = line + 1
							pos.pixelOffset = float32(y)
						}
					}
				}
			}
		}
	case reviewViewSource:
		if tab.reader.mdIsMarkdown && !tab.reader.mdShowSource {
			pos.line = 0
		} else if tab.reader.sourceState.Buffer != nil {
			st := &tab.reader.sourceState
			if st.Buffer.LineCount() > 0 {
				pos.line = st.Buffer.Pos(st.Cursor()).Line + 1
				if y, h := st.ScrollY(), st.ViewportHeight(); h > 0 {
					top := st.LineTop(pos.line - 1)
					if top < y || top >= y+h {
						pos.line = min(st.Buffer.LineCount(), 1+sort.Search(st.Buffer.LineCount(), func(i int) bool { return st.LineTop(i) >= y }))
					}
				}
			}
		}
	case reviewViewBlame:
		if tab.reader.blame != nil && tab.reader.blame.focusLine != nil {
			if fl := tab.reader.blame.focusLine.Peek(); fl > 0 {
				pos.line = fl
			}
		}
	}
	if pos.line > 0 {
		tab.reader.lastLine = pos.line
	}
	return pos
}

// Persist the live cursor in the entry before navigation saves or replaces it.
func (a *app) checkpointReview(tab *repoTab) {
	if cur, ok := tab.nav.currentEntry(); ok && cur.mode == workspaceModeReview {
		cur.pos = a.captureReviewReadingPos(tab)
		tab.nav.saveReadingPos(cur.source, cur.target, cur.pos)
	}
}

func (a *app) applyReviewReadingPos(tab *repoTab, pos reviewReadingPos) {
	if tab == nil || pos.line <= 0 {
		return
	}
	tab.reader.lastLine = pos.line
	if d := tab.reader.diff; d != nil {
		if pos.pixelOffset > 0 {
			d.SetScrollY(float64(pos.pixelOffset))
		} else if d.ViewportHeight() > 0 {
			side, buf := editor.DiffNew, d.New
			if pos.side == reviewSideOld {
				side, buf = editor.DiffOld, d.Old
			}
			if buf != nil && buf.LineCount() > 0 {
				l0 := max(0, min(buf.LineCount()-1, pos.line-1))
				top := d.LineTop(side, l0)
				d.SetScrollY(max(0, top-d.ViewportHeight()/2))
			}
		}
	}
	targetLine := pos.line - 1
	if tab.reader.sourceState.Buffer != nil && tab.reader.sourceState.Buffer.LineCount() > 0 {
		clamped := max(0, min(tab.reader.sourceState.Buffer.LineCount()-1, targetLine))
		tab.reader.sourceState.GoTo(editor.Pos{Line: clamped})
		tab.reader.sourceState.ScrollTo(clamped)
	}
	if tab.reader.blame != nil {
		if tab.reader.blame.focusLine != nil {
			tab.reader.blame.focusLine.Set(pos.line)
		}
		tab.reader.blame.scrollToLine(pos.line)
	}
	if pos.highlight {
		a.startReviewLineHighlight(tab, pos.line, pos.side)
	}
}

func reviewVersionIsLive(ref reviewVersionRef) bool {
	return ref.kind == "worktree" || ref.kind == "index"
}

func reviewTargetUsesLiveData(target reviewFileTarget) bool {
	switch target.view {
	case reviewViewDiff:
		base, head := resolveReviewDiffEndpoints(target)
		return reviewVersionIsLive(base) || reviewVersionIsLive(head)
	case reviewViewSource, reviewViewBlame:
		return reviewVersionIsLive(resolveReviewSourceVersion(target))
	default:
		return true
	}
}

func reviewCacheContentGen(tab *repoTab, target reviewFileTarget) uint64 {
	if tab == nil || !reviewTargetUsesLiveData(target) {
		return 0
	}
	return tab.nav.dataRev + 1
}

func (a *app) reviewCacheKeyFor(tab *repoTab, target reviewFileTarget, ignoreWS bool, _ int) reviewCacheKey {
	return reviewCacheKey{
		repoKey:          tab.nav.repoKey,
		targetKey:        target.key(),
		contentGen:       reviewCacheContentGen(tab, target),
		ignoreWhitespace: target.view == reviewViewBlame && ignoreWS,
	}
}

func (a *app) loadReviewTarget(tab *repoTab) {
	if tab == nil {
		return
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	if cur.source.kind == reviewSourceRepoTree {
		a.ensureReviewTree(tab, *cur)
	}
	target := cur.target
	if target.view == reviewViewConflict {
		tab.reader.cancelLoad()
		tab.reader.loading = false
		tab.reader.showLoading = false
		tab.reader.staleSelectionLocked = false
		tab.reader.clearContent()
		tab.reader.targetKey = target.key()
		tab.reader.view = reviewViewConflict
		tab.reader.contentVer++
		a.ensureConflictSessionLoaded(tab, target.path, false)
		a.updateWindowPage()
		return
	}
	layout := a.reviewLayoutFor(0, tab)
	contentGen := reviewCacheContentGen(tab, target)
	req := tab.nav.beginLoad(tab.id, target.key(), contentGen, a.diffIgnoreWhitespace, layout.effectiveDiffLayout)
	cacheKey := a.reviewCacheKeyFor(tab, target, a.diffIgnoreWhitespace, layout.effectiveDiffLayout)

	// Reuse an in-flight prefetch if it is already fetching this exact cache key.
	var reusedPrefetch *reviewPrefetchInFlight
	if pf := tab.reader.prefetchInFlight; pf != nil && pf.key == cacheKey {
		reusedPrefetch = pf
		tab.reader.prefetchInFlight = nil
		tab.reader.prefetchGen++
	}
	tab.reader.cancelLoad()
	tab.reader.targetKey = target.key()
	tab.reader.view = target.view

	// Cache hit path: apply synchronously without flashing loading state.
	if cached, hit := tab.reader.ensureCache().get(cacheKey); hit {
		if reusedPrefetch != nil && reusedPrefetch.cancel != nil {
			reusedPrefetch.cancel()
		}
		tab.reader.loading = false
		tab.reader.showLoading = false
		a.applyReviewCacheEntry(tab, target, cached, cur.pos, layout)
		a.scheduleReviewPrefetch(tab)
		a.updateWindowPage()
		return
	}

	// Immediately clear previous content/selection so old code cannot be copied or written.
	tab.reader.loading = true
	tab.reader.showLoading = false
	tab.reader.clearContent()
	tab.reader.loadingStop = a.scheduleReviewAfter(reviewLoadingDelay, func() {
		if tab.closed || !tab.nav.matchesLoad(req) || !tab.reader.loading || tab.nav.mode != workspaceModeReview {
			return
		}
		tab.reader.loadingStop = nil
		if !tab.reader.showLoading {
			tab.reader.showLoading = true
			a.updateWindowPage()
		}
	})
	a.updateWindowPage()

	repoPath := tab.path
	ignoreWS := a.diffIgnoreWhitespace
	diffLayout := layout.effectiveDiffLayout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	if reusedPrefetch != nil {
		origCancel := cancel
		cancel = func() {
			origCancel()
			if reusedPrefetch.cancel != nil {
				reusedPrefetch.cancel()
			}
		}
	}
	tab.reader.loadCancel = cancel

	fetch := a.fetchReviewCacheEntry
	if a.reviewFetchFn != nil {
		fetch = a.reviewFetchFn
	}
	go func() {
		defer cancel()
		var entry *reviewCacheEntry
		reused := false
		if reusedPrefetch != nil {
			select {
			case <-reusedPrefetch.done:
				if reusedPrefetch.entry != nil && reusedPrefetch.entry.errText == "" {
					entry = reusedPrefetch.entry
					reused = true
				}
			case <-ctx.Done():
				return
			}
		}
		if entry == nil {
			entry = fetch(ctx, repoPath, target, cacheKey, ignoreWS, diffLayout)
		}
		a.post(func() {
			if tab.closed || !tab.nav.matchesLoad(req) || tab.nav.mode != workspaceModeReview {
				return
			}
			tab.reader.cancelLoadingTimer()
			tab.reader.loading = false
			if reused {
				tab.reader.ensureCache().metrics.reusedInFlight++
			}
			if entry.errText == "" {
				entry.fromPrefetch = false
				entry.used = true
				tab.reader.ensureCache().put(entry)
			}
			a.applyReviewCacheEntry(tab, target, entry, cur.pos, a.reviewLayoutFor(0, tab))
			a.scheduleReviewPrefetch(tab)
			a.updateWindowPage()
		})
	}()
}

func reviewPrefetchEntryAcceptable(entry *reviewCacheEntry) bool {
	if entry == nil || entry.errText != "" || entry.note != "" {
		return false
	}
	if entry.imageDiff != nil || entry.singleImage != nil {
		return false
	}
	total := int64(len(entry.oldData) + len(entry.newData) + len(entry.sourceData))
	if total > reviewPrefetchMaxBytes || entry.sizeBytes > reviewPrefetchMaxBytes {
		return false
	}
	if bytes.IndexByte(entry.oldData, 0) >= 0 || bytes.IndexByte(entry.newData, 0) >= 0 || bytes.IndexByte(entry.sourceData, 0) >= 0 {
		return false
	}
	return true
}

func reviewPrefetchWorktreeFileTooLarge(repoPath string, target reviewFileTarget) bool {
	checkRef := func(ref reviewVersionRef) bool {
		if ref.kind != "worktree" || ref.path == "" {
			return false
		}
		info, err := os.Stat(filepath.Join(repoPath, filepath.FromSlash(ref.path)))
		return err == nil && info.Size() > reviewPrefetchMaxBytes
	}
	if target.view == reviewViewDiff {
		base, head := resolveReviewDiffEndpoints(target)
		return checkRef(base) || checkRef(head)
	}
	return checkRef(resolveReviewSourceVersion(target))
}

func (a *app) scheduleReviewPrefetch(tab *repoTab) {
	a.prefetchReviewNeighbors(tab, make(map[reviewCacheKey]bool, 2))
}
func (a *app) prefetchReviewNeighbors(tab *repoTab, attempted map[reviewCacheKey]bool) {
	if a.reviewPrefetchDisabled || tab == nil || tab.closed || tab.reader.loading || tab.reader.errText != "" || tab.reader.note != "" {
		return
	}
	if isDockerRepoPath(tab.path) {
		return
	}
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview {
		return
	}
	if cur.source.kind == reviewSourceRepoTree || cur.target.leftPane == reviewLeftHistory || cur.target.compareActive || cur.target.historySnapshotKind != "" {
		return
	}
	if cur.target.view != reviewViewDiff && cur.target.view != reviewViewSource {
		return
	}
	order := a.visibleFileOrder(tab)
	if len(order) < 2 {
		return
	}
	curPos := slices.Index(order, tab.fileSel)
	if curPos < 0 {
		curKey := cur.target.fileIdentityKey()
		for i, idx := range order {
			if idx >= 0 && idx < len(tab.compareFiles) && tab.compareFiles[idx].rowKey() == curKey {
				curPos = i
				break
			}
		}
	}
	if curPos < 0 {
		return
	}

	offsets := []int{1, -1}
	if tab.reader.lastStepDir < 0 {
		offsets = []int{-1, 1}
	}
	layout := a.reviewLayoutFor(0, tab)
	cache := tab.reader.ensureCache()
	for _, off := range offsets {
		neighborPos := curPos + off
		if neighborPos < 0 || neighborPos >= len(order) {
			continue
		}
		fileIdx := order[neighborPos]
		if fileIdx < 0 || fileIdx >= len(tab.compareFiles) {
			continue
		}
		fc := tab.compareFiles[fileIdx]
		if isImageFile(fc.path) || isImageFile(fc.oldPath) {
			continue
		}
		candTarget := a.buildReviewTargetForChange(tab, cur.source, fc)
		candTarget.view = cur.target.view
		candTarget.leftPane = cur.target.leftPane
		if !candTarget.allowsView(candTarget.view) {
			continue
		}
		if reviewPrefetchWorktreeFileTooLarge(tab.path, candTarget) {
			continue
		}
		candKey := a.reviewCacheKeyFor(tab, candTarget, a.diffIgnoreWhitespace, layout.effectiveDiffLayout)
		if attempted[candKey] || cache.has(candKey) {
			continue
		}
		if pf := tab.reader.prefetchInFlight; pf != nil && pf.key == candKey {
			return
		}
		tab.reader.cancelPrefetch()
		gen := tab.reader.prefetchGen
		repoKey := tab.nav.repoKey
		sourceKey := cur.source.key()
		repoPath := tab.path
		ignoreWS := a.diffIgnoreWhitespace
		diffLayout := layout.effectiveDiffLayout
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		pf := &reviewPrefetchInFlight{
			key:    candKey,
			cancel: cancel,
			done:   make(chan struct{}),
		}
		tab.reader.prefetchInFlight = pf
		attempted[candKey] = true
		cache.metrics.started++

		fetch := a.fetchReviewCacheEntry
		if a.reviewFetchFn != nil {
			fetch = a.reviewFetchFn
		}
		go func() {
			defer cancel()
			entry := fetch(ctx, repoPath, candTarget, candKey, ignoreWS, diffLayout)
			pf.entry = entry
			close(pf.done)
			a.post(func() {
				if tab.reader.prefetchInFlight == pf {
					tab.reader.prefetchInFlight = nil
				}
				if tab.closed || tab.nav.mode != workspaceModeReview || tab.reader.prefetchGen != gen || tab.nav.repoKey != repoKey {
					return
				}
				nowCur, nowOK := tab.nav.currentEntry()
				if !nowOK || nowCur.source.key() != sourceKey {
					return
				}
				if reviewCacheContentGen(tab, candTarget) != candKey.contentGen {
					return
				}
				if reviewPrefetchEntryAcceptable(entry) {
					entry.fromPrefetch = true
					entry.used = false
					tab.reader.ensureCache().put(entry)
					tab.reader.ensureCache().metrics.completed++
				}
				// After directional neighbor finishes, prefetch the opposite neighbor if uncached.
				a.prefetchReviewNeighbors(tab, attempted)
			})
		}()
		return
	}
}

func (a *app) scheduleReviewAfter(d time.Duration, fn func()) func() {
	if a.reviewAfterFn != nil {
		return a.reviewAfterFn(d, fn)
	}
	t := time.AfterFunc(d, func() {
		a.post(fn)
	})
	return func() {
		t.Stop()
	}
}

func (a *app) fetchReviewCacheEntry(ctx context.Context, repoPath string, target reviewFileTarget, key reviewCacheKey, ignoreWS bool, diffLayout int) *reviewCacheEntry {
	entry := &reviewCacheEntry{key: key, fileKey: target.fileIdentityKey()}
	switch target.view {
	case reviewViewDiff:
		baseRef, headRef := resolveReviewDiffEndpoints(target)
		oldBytes, oldNote, oldErr := readReviewVersion(ctx, repoPath, baseRef)
		if oldErr != nil {
			entry.errText = oldErr.Error()
			return entry
		}
		newBytes, newNote, newErr := readReviewVersion(ctx, repoPath, headRef)
		if newErr != nil {
			entry.errText = newErr.Error()
			return entry
		}
		if oldNote != "" {
			entry.note = oldNote
			return entry
		}
		if newNote != "" {
			entry.note = newNote
			return entry
		}
		entry.stamp = fileContentStamp(&fileDiffSource{old: oldBytes, new: newBytes})
		if isImageFile(target.path) || isImageFile(target.oldPath) {
			var oldInfo, newInfo *imageInfo
			if len(oldBytes) > 0 {
				oldInfo, _ = decodeImageInfo(oldBytes, target.oldPath)
			}
			if len(newBytes) > 0 {
				newInfo, _ = decodeImageInfo(newBytes, target.path)
			}
			entry.imageDiff = &imageDiff{
				old: oldInfo,
				new: newInfo,
			}
			entry.sizeBytes = int64(len(oldBytes)+len(newBytes)) + imageInfoPixelBytes(oldInfo) + imageInfoPixelBytes(newInfo)
			return entry
		}
		entry.oldData = oldBytes
		entry.newData = newBytes
		entry.sizeBytes = int64(len(oldBytes) + len(newBytes))
		return entry

	case reviewViewSource:
		ver := resolveReviewSourceVersion(target)
		data, note, err := readReviewVersion(ctx, repoPath, ver)
		if err != nil {
			entry.errText = err.Error()
			return entry
		}
		if note != "" {
			entry.note = note
			return entry
		}
		if isImageFile(ver.path) && len(data) > 0 {
			info, decErr := decodeImageInfo(data, ver.path)
			if decErr != nil {
				entry.note = fmt.Sprintf(tr("图片解码失败：%v"), decErr)
				return entry
			}
			entry.singleImage = info
			entry.sizeBytes = int64(len(data)) + imageInfoPixelBytes(info)
			return entry
		}
		// Source and diff share a two-sided review stamp.
		if !target.compareActive && target.historySnapshotKind == "" {
			old, newData := []byte(nil), data
			var stampNote string
			var stampErr error
			if target.status == "D" {
				old, newData = data, nil
			} else if target.currentSide == reviewSideOld {
				old = data
				newData, stampNote, stampErr = readReviewVersion(ctx, repoPath, target.targetRev)
			} else if target.status != "A" && target.status != "?" {
				old, stampNote, stampErr = readReviewVersion(ctx, repoPath, target.baseRev)
			}
			if stampErr == nil && stampNote == "" {
				entry.stamp = fileContentStamp(&fileDiffSource{old: old, new: newData})
			}
		}
		entry.sourceData = data
		entry.sizeBytes = int64(len(data))
		if isMarkdownFile(ver.path) && len(data) > 0 {
			entry.mdAssets = readMarkdownAssets(ctx, repoPath, ver, data)
			for _, ab := range entry.mdAssets {
				entry.sizeBytes += int64(len(ab))
			}
		}
		return entry

	case reviewViewBlame:
		ver := resolveReviewSourceVersion(target)
		rev := ""
		if ver.kind == "commit" {
			if ver.hash != zeroHash {
				rev = hashHex(ver.hash)
			} else {
				rev = ver.rev
			}
		}
		lines, err := queryInlineBlame(ctx, repoPath, rev, ver.path, ignoreWS, true)
		if err != nil {
			entry.errText = err.Error()
			return entry
		}
		entry.blameLines = lines
		entry.blameRev = rev
		entry.blamePath = ver.path
		entry.sizeBytes = int64(len(lines) * 96)
		return entry
	}
	return entry
}

func (a *app) applyReviewCacheEntry(tab *repoTab, target reviewFileTarget, entry *reviewCacheEntry, pos reviewReadingPos, layout reviewLayoutPlan) {
	tab.reader.clearContent()
	tab.reader.staleSelectionLocked = false
	tab.reader.targetKey = target.key()
	tab.reader.view = target.view
	tab.reader.note = entry.note
	tab.reader.errText = entry.errText
	tab.reader.contentVer++
	if entry.fileKey == "" {
		entry.fileKey = target.fileIdentityKey()
	}

	if entry.errText != "" || entry.note != "" {
		return
	}
	if !target.compareActive && target.historySnapshotKind == "" {
		stamp := entry.stamp
		if stamp == "" && target.view == reviewViewDiff {
			stamp = fileContentStamp(&fileDiffSource{old: entry.oldData, new: entry.newData})
		}
		if stamp != "" {
			tab.applyFileStamp(target.fileIdentityKey(), stamp)
		}
	}

	switch target.view {
	case reviewViewDiff:
		if entry.imageDiff != nil {
			tab.reader.imageDiff = entry.imageDiff
			return
		}
		src := fileDiffSource{
			old: entry.oldData,
			new: entry.newData,
		}
		payload, prepErr := src.prepareData(context.Background(), target.path, a.diffIgnoreWhitespace)
		if prepErr != nil {
			tab.reader.errText = prepErr.Error()
			return
		}
		d, simple, img, note := payload.materialize()
		if note != "" {
			tab.reader.note = note
			return
		}
		if img != nil {
			tab.reader.imageDiff = img
			return
		}
		if d != nil {
			a.prepareDiffState(d)
			// Plain j/k belong to the review file list. Keep platform hunk shortcuts.
			d.Bindings = slices.DeleteFunc(d.Bindings, func(b editor.Binding) bool {
				return b.Mods == 0 && (b.Key == ui.KeyJ || b.Key == ui.KeyK)
			})
			if layout.effectiveDiffLayout == 1 {
				d.Layout = editor.DiffUnified
			} else {
				d.Layout = editor.DiffSplit
			}
			tab.reader.diff = d
		}
		tab.reader.simpleDiff = simple

	case reviewViewSource:
		if entry.singleImage != nil {
			tab.reader.singleImage = entry.singleImage
			return
		}
		ver := resolveReviewSourceVersion(target)
		docText := string(entry.sourceData)
		buf := editor.NewBuffer(docText)
		buf.SetLanguage(editor.LanguageFor(ver.path))
		tab.reader.sourceState = editor.State{
			Buffer:        buf,
			Bindings:      []editor.Binding{{Key: ui.KeyEscape, Command: editor.NoCommand}},
			ReadOnly:      true,
			Label:         ver.path,
			RenderFindBar: renderFindBar,
		}
		if isMarkdownFile(ver.path) {
			fileKey := target.fileIdentityKey()
			sameFile := tab.reader.mdFileKey == fileKey
			tab.reader.mdFileKey = fileKey
			tab.reader.mdIsMarkdown = true
			tab.reader.mdDoc = docText
			if tab.reader.mdScroll == nil || !sameFile {
				tab.reader.mdScroll = ui.NewScrollState()
			}
			if !sameFile {
				tab.reader.mdShowSource = false
			}
			if pos.line > 0 {
				tab.reader.mdShowSource = true
			}
			verCopy := ver
			tab.reader.mdOpts = sourceMarkdownOptions(ver.path, entry.mdAssets, func(dest string) bool {
				return a.openMarkdownLinkInReview(tab, verCopy, dest)
			})
		} else {
			tab.reader.mdFileKey = ""
			tab.reader.mdShowSource = false
		}

	case reviewViewBlame:
		b := newBlameTabState(tab.path, entry.blameRev, entry.blamePath, pos.line)
		b.busy.Set(false)
		b.lines.Set(entry.blameLines)
		minT, maxT := computeBlameGroups(entry.blameLines)
		b.minTime.Set(minT)
		b.maxTime.Set(maxT)
		b.maxCols.Set(maxDisplayLineCols(entry.blameLines, 4))
		tab.reader.blame = b
	}

	a.applyReviewReadingPos(tab, pos)
}

func (a *app) renderReviewReader(tab *repoTab, layout reviewLayoutPlan) {
	if a.reviewBuildCounters != nil {
		a.reviewBuildCounters.reader++
	}
	c := ui.Current()
	th := c.Theme()
	cur, hasCur := tab.nav.currentEntry()
	if !hasCur || cur.mode != workspaceModeReview || cur.target.path == "" {
		emptyHint("review-reader-empty", emptyHintProps{
			Icon:  iconFileText,
			Title: tr("选择一个文件开始审查"),
		}).Style(style.Grow(1))
		return
	}

	if tab.reader.loading {
		if tab.reader.showLoading {
			busyBlock("review-reader-loading", tr("正在读取文件…"), "").Style(style.Grow(1))
		} else {
			ui.Box().Key("review-reader-placeholder").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
		}
		return
	}
	if tab.reader.errText != "" {
		ui.Column().Key("review-reader-err").Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(24), style.Gap(10)).Children(func() {
			ui.Text(trMessage(tab.reader.errText)).Style(style.FontSize(13), style.TextColor(style.Palette.Danger), style.TextAlign(style.Center))
			ui.Button(tr("重试")).Key("review-reader-retry").OnClick(func() {
				a.loadReviewTarget(tab)
			})
		})
		return
	}
	if tab.reader.note != "" {
		emptyHint("review-reader-note", emptyHintProps{
			Icon:  iconFileText,
			Title: trMessage(tab.reader.note),
		}).Style(style.Grow(1))
		return
	}

	if tab.reader.staleSelectionLocked {
		ui.Row().Key(fmt.Sprintf("review-stale-banner-%d", tab.id)).Style(
			style.Width(style.Fill), style.Padding(6, 12), style.Gap(8), style.Align(style.Center), style.NoShrink(true),
			style.Background(style.Palette.Warning.Alpha(0.14)),
			style.BorderColor(style.Palette.Warning.Alpha(0.4)), style.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			ui.Text(tr("文件已在外部修改，当前视图为旧版本")).Style(style.FontSize(12), style.TextColor(style.Palette.Warning), style.Grow(1))
			ui.Button(tr("重新加载")).Key("review-stale-reload").Style(style.Padding(2, 8), style.FontSize(12)).OnClick(func() {
				if current, ok := tab.nav.currentEntry(); ok && current.source.kind == reviewSourceWorktree {
					if _, row, found := tab.findCompareFileByKey(current.target.fileIdentityKey()); found {
						target := a.buildReviewTargetForChange(tab, current.source, row)
						if target.allowsView(current.target.view) {
							target.view = current.target.view
						}
						target.leftPane = current.target.leftPane
						tab.nav.updateReviewInPlace(target, a.captureReviewReadingPos(tab), false)
					}
				}
				tab.reader.staleSelectionLocked = false
				a.loadReviewTarget(tab)
			})
		})
	}

	switch cur.target.view {
	case reviewViewConflict:
		a.renderReviewConflictView(tab, cur.target)
		return
	case reviewViewDiff:
		renderLeftMeta := func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if cur.target.status != "" || cur.target.extra != "" {
					fileStatusMark(fileChange{status: cur.target.status, extra: cur.target.extra, side: cur.target.side})
				}
				if cur.target.side != sideNone {
					ui.Text(fileSideTitle(cur.target.side)).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
				}
				if tab.reader.diff != nil {
					diffStatsSummary(tab.reader.diff)
				}
			})
		}
		if tab.reader.imageDiff != nil {
			ui.Row().Key(fmt.Sprintf("review-diff-controls-%d", tab.id)).Style(style.Width(style.Fill), style.Padding(4, 10), style.Gap(8), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.Surface.Alpha(0.3)), style.BorderColor(style.Palette.Border.Alpha(0.5)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				renderLeftMeta()
				ui.Box().Style(style.Grow(1))
				a.imageDiffControls(tab.id, tab.reader.imageDiff, &tab.reader.imageMode, &tab.reader.imageActual)
			})
			a.imageDiffView(tab.reader.imageDiff, tab.reader.imageMode, tab.reader.imageActual)
			return
		}
		if tab.reader.diff != nil || tab.reader.simpleDiff != nil {
			ui.Row().Key(fmt.Sprintf("review-diff-controls-%d", tab.id)).Style(style.Width(style.Fill), style.Padding(4, 10), style.Gap(8), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.Surface.Alpha(0.3)), style.BorderColor(style.Palette.Border.Alpha(0.5)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				renderLeftMeta()
				ui.Box().Style(style.Grow(1))
				if tab.reader.diff != nil {
					diffHunkNavControls(tab.reader.diff)
					diffExpandToggle(tab.reader.diff)
				}
				a.diffLayoutToggle()
				a.diffDisplayOptionsMenu(tab, layout.effectiveDiffLayout)
				findTip := "在 Diff 中查找 (⌘F)"
				if runtime.GOOS != "darwin" {
					findTip = "在 Diff 中查找 (Ctrl+F)"
				}
				paneIconButton("find-in-diff", tr("在 Diff 中查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
					a.handleReviewFind(tab)
				})
			})
		}
		if tab.reader.diff != nil {
			if layout.effectiveDiffLayout == 1 {
				tab.reader.diff.Layout = editor.DiffUnified
			} else {
				tab.reader.diff.Layout = editor.DiffSplit
			}
			tab.reader.diff.Wrap = a.diffWrap
			tab.reader.diff.Connectors = a.diffConnectors && layout.effectiveDiffLayout == 0
			editor.DiffView(tab.reader.diff).
				Key(fmt.Sprintf("review-diff-%d-%d", tab.id, tab.reader.contentVer)).
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
			return
		}
		if tab.reader.simpleDiff != nil {
			ui.Row().Key(fmt.Sprintf("review-simple-diff-%d-%d", tab.id, tab.reader.contentVer)).Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Gap(1)).Children(func() {
				editor.View(&tab.reader.simpleDiff.old).Key("review-large-old").Style(style.Grow(1), style.Basis(0), style.Height(style.Fill), style.MinWidth(0))
				editor.View(&tab.reader.simpleDiff.new).Key("review-large-new").Style(style.Grow(1), style.Basis(0), style.Height(style.Fill), style.MinWidth(0))
			})
			return
		}
		// Fallback while migrating.
		a.fileDiffPane(tab)

	case reviewViewSource:
		if tab.reader.singleImage != nil {
			ui.Row().Key(fmt.Sprintf("review-source-img-controls-%d", tab.id)).Style(style.Width(style.Fill), style.Padding(4, 10), style.Gap(8), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.Surface.Alpha(0.3)), style.BorderColor(style.Palette.Border.Alpha(0.5)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Box().Style(style.Grow(1))
				a.imageFitToggleButton(fmt.Sprintf("review-source-img-fit-%d", tab.id), &tab.reader.imageActual, func() {
					tab.reader.imageActual = !tab.reader.imageActual
				})
			})
			a.imageSingleView(tab.reader.singleImage, cur.target.path, tab.reader.imageActual)
			return
		}
		if tab.reader.mdIsMarkdown {
			ui.Row().Key(fmt.Sprintf("review-source-md-controls-%d", tab.id)).Style(style.Width(style.Fill), style.Padding(4, 10), style.Gap(8), style.Align(style.Center), style.NoShrink(true), style.Background(style.Palette.Surface.Alpha(0.3)), style.BorderColor(style.Palette.Border.Alpha(0.5)), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Box().Style(style.Grow(1))
				if tab.reader.mdShowSource && tab.reader.sourceState.Buffer != nil {
					findTip := "在文件中查找 (⌘F)"
					if runtime.GOOS != "darwin" {
						findTip = "在文件中查找 (Ctrl+F)"
					}
					paneIconButton("review-source-md-find", tr("在文件中查找"), iconSearch).Tooltip(tr(findTip)).OnClick(func() {
						a.handleReviewFind(tab)
					})
				}
				markdownModeSwitch(fmt.Sprintf("review-source-md-toggle-%d", tab.id), tab.reader.mdShowSource, func(showSource bool) {
					tab.reader.mdShowSource = showSource
					a.updateWindowPage()
				})
			})
			if !tab.reader.mdShowSource {
				renderMarkdownPreview(fmt.Sprintf("review-md-%d-%d", tab.id, tab.reader.contentVer), tab.reader.mdDoc, tab.reader.mdOpts, tab.reader.mdScroll)
				return
			}
		}
		if tab.reader.sourceState.Buffer != nil {
			editor.View(&tab.reader.sourceState).
				Key(fmt.Sprintf("review-source-%d-%d", tab.id, tab.reader.contentVer)).
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0))
			return
		}
		emptyHint("review-source-empty", emptyHintProps{
			Icon:  iconFileText,
			Title: tr("文件内容为空"),
		}).Style(style.Grow(1))

	case reviewViewBlame:
		b := tab.reader.blame
		if b == nil {
			emptyHint("review-blame-empty", emptyHintProps{
				Icon:  iconFileText,
				Title: tr("暂无行追溯信息"),
			}).Style(style.Grow(1))
			return
		}
		keyID := fmt.Sprintf("review-blame-%d", tab.id)
		panelW := func(winW float32) float32 {
			return a.reviewLayoutFor(winW, tab).codeWidth
		}
		a.blameFindBar(b, keyID)
		a.blameLinesListWithWidth(b, keyID, th, panelW)
		a.blameHorizBarWithWidth(b, keyID, c.Size(), panelW)
		a.blameInspectorBarWithWidth(tab, b, keyID, th, nil)
	}
}

// quickOpenMatchesForTab puts the current worktree's recent files first on empty query,
// using relative paths and deduplicating against repo files.
func quickOpenMatchesForTab(tab *repoTab, files []string, rawQuery string, limit int) []string {
	if limit <= 0 {
		limit = 80
	}
	pathQuery, _ := parseFileJumpTarget(rawQuery)
	if strings.TrimSpace(pathQuery) != "" || tab == nil || len(tab.nav.recent) == 0 {
		return filterRepoFiles(files, rawQuery, limit)
	}
	out := make([]string, 0, limit)
	seen := make(map[string]bool, limit)
	for _, r := range tab.nav.recent {
		if r.path == "" || seen[r.path] {
			continue
		}
		seen[r.path] = true
		out = append(out, r.path)
		if len(out) >= limit {
			return out
		}
	}
	for _, f := range files {
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
		if len(out) >= limit {
			return out
		}
	}
	return out
}

// openQuickOpenFileInReview opens a relative worktree file in Review Source mode.
// If the file no longer exists on disk, it reports a clear notice without silently substituting another file.
func (a *app) openQuickOpenFileInReview(tab *repoTab, filePath string, line int) bool {
	defer a.updateWindowPage()
	if tab == nil || filePath == "" {
		return false
	}
	if !isDockerRepoPath(tab.path) {
		full := filepath.Join(tab.path, filepath.FromSlash(filePath))
		if _, err := os.Stat(full); err != nil {
			tab.notice = tr("文件不存在：") + filePath
			a.pendingToast = tab.notice
			return false
		}
	}
	tab.nav.ensureInit(tab.path)
	src := reviewSource{kind: reviewSourceRepoTree, toLabel: "worktree"}
	target := reviewFileTarget{
		path:      filePath,
		oldPath:   filePath,
		targetRev: reviewVersionRef{kind: "worktree", path: filePath, label: tr("工作区")},
		view:      reviewViewSource,
		leftPane:  reviewLeftFiles,
	}
	pos := reviewReadingPos{line: line}
	if tab.nav.mode == workspaceModeTimeline {
		rp := a.captureTimelineReturnPoint(tab)
		tab.nav.updateTimeline(rp, false)
		tab.nav.pushReview(src, target, pos, &rp)
		tab.nav.sidebarDrawerOpen = false
		tab.nav.fileDrawerOpen = false
	} else {
		a.checkpointReview(tab)
		tab.nav.pushReview(src, target, pos, nil)
	}
	a.loadReviewTarget(tab)
	return true
}

func (a *app) openReviewFileAtLine(tab *repoTab, filePath, rev, revLabel string, line int) bool {
	if tab == nil || filePath == "" {
		return false
	}
	if rev == "" || rev == "worktree" {
		return a.openQuickOpenFileInReview(tab, filePath, line)
	}
	defer a.updateWindowPage()
	tab.nav.ensureInit(tab.path)
	var h [20]byte
	if parsed, ok := parseHashHex(rev); ok {
		h = parsed
	}
	src := reviewSource{kind: reviewSourceRepoTree, to: h, toLabel: revLabel}
	target := reviewFileTarget{
		path:      filePath,
		oldPath:   filePath,
		targetRev: reviewVersionRef{kind: "commit", hash: h, rev: rev, path: filePath, label: revLabel},
		view:      reviewViewSource,
		leftPane:  reviewLeftFiles,
	}
	pos := reviewReadingPos{line: line}
	if tab.nav.mode == workspaceModeTimeline {
		rp := a.captureTimelineReturnPoint(tab)
		tab.nav.updateTimeline(rp, false)
		tab.nav.pushReview(src, target, pos, &rp)
		tab.nav.sidebarDrawerOpen = false
		tab.nav.fileDrawerOpen = false
	} else {
		a.checkpointReview(tab)
		tab.nav.pushReview(src, target, pos, nil)
	}
	a.loadReviewTarget(tab)
	return true
}

func (a *app) openReviewBlame(tab *repoTab, targetRev, filePath string, line int) bool {
	defer a.updateWindowPage()
	if tab == nil || filePath == "" {
		return false
	}
	tab.nav.ensureInit(tab.path)
	var src reviewSource
	var target reviewFileTarget
	if targetRev == "" || targetRev == "worktree" {
		src = reviewSource{kind: reviewSourceWorktree}
		target = reviewFileTarget{
			path:      filePath,
			oldPath:   filePath,
			targetRev: reviewVersionRef{kind: "worktree", path: filePath, label: tr("工作区")},
			view:      reviewViewBlame,
			leftPane:  reviewLeftFiles,
		}
	} else {
		var h [20]byte
		if parsed, ok := parseHashHex(targetRev); ok {
			h = parsed
		}
		src = reviewSource{kind: reviewSourceCommit, to: h}
		label := targetRev
		if h != zeroHash {
			label = shortHash(h)
		}
		target = reviewFileTarget{
			path:      filePath,
			oldPath:   filePath,
			targetRev: reviewVersionRef{kind: "commit", hash: h, rev: targetRev, path: filePath, label: label},
			view:      reviewViewBlame,
			leftPane:  reviewLeftFiles,
		}
	}
	pos := reviewReadingPos{line: line}
	if tab.nav.mode == workspaceModeTimeline {
		rp := a.captureTimelineReturnPoint(tab)
		tab.nav.updateTimeline(rp, false)
		tab.nav.pushReview(src, target, pos, &rp)
		tab.nav.sidebarDrawerOpen = false
		tab.nav.fileDrawerOpen = false
	} else {
		a.checkpointReview(tab)
		tab.nav.pushReview(src, target, pos, nil)
	}
	a.loadReviewTarget(tab)
	return true
}

func (a *app) reviewSwapRecentFile(tab *repoTab) bool {
	if tab == nil {
		return false
	}
	curPos := a.captureReviewReadingPos(tab)
	chosen, ok := tab.nav.swapRecentFile(&curPos)
	if !ok {
		return false
	}
	if entry, ok := tab.nav.currentEntry(); ok {
		a.applyReviewNavEntry(tab, *entry)
	}
	_ = chosen
	a.updateWindowPage()
	return true
}

func (t reviewFileTarget) isConflict() bool {
	return t.extra == "冲突" || t.side == sideConflict
}

func (t reviewFileTarget) allowsView(view reviewViewKind) bool {
	if t.compareActive {
		return view == reviewViewDiff
	}
	if view == reviewViewConflict {
		return t.historySnapshotKind == "" && t.isConflict()
	}
	if view == reviewViewDiff {
		return t.baseRev.kind != ""
	}
	// Git blame without a revision reads the working copy, not the index.
	return view != reviewViewBlame || resolveReviewSourceVersion(t).kind != "index"
}

func (a *app) ensureReviewTree(tab *repoTab, entry reviewNavEntry) *sourceViewState {
	sv := tab.ensureSourceView()
	rev := entry.target.targetRev.rev
	if entry.source.to != zeroHash {
		rev = hashHex(entry.source.to)
	}
	if sv.rev != rev {
		sv.rev, sv.revLabel = rev, entry.source.toLabel
		sv.files, sv.filesLoaded, sv.filesLoading, sv.filesErr = nil, false, false, ""
		sv.treeKey = ""
	}
	if sv.selectedPath != entry.target.path {
		sv.selectedPath = entry.target.path
		sv.revealPathInTree(sv.selectedPath)
	}
	if !sv.filesLoaded && !sv.filesLoading && sv.filesErr == "" {
		a.loadSourceFiles(tab)
	}
	return sv
}

func (a *app) selectReviewTreeFile(tab *repoTab, path string, mode sourceSubMode) bool {
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.mode != workspaceModeReview || cur.source.kind != reviewSourceRepoTree {
		return false
	}
	a.checkpointReview(tab)
	target := a.buildReviewTargetForChange(tab, cur.source, fileChange{path: path})
	if cur.target.targetRev.rev != "" && cur.source.to == zeroHash {
		target.targetRev = cur.target.targetRev
		target.targetRev.path = path
	}
	if mode == sourceSubBlame {
		target.view = reviewViewBlame
	}
	if !target.allowsView(target.view) {
		target.view = reviewViewSource
	}
	pos, _ := tab.nav.readingPosFor(cur.source, target)
	tab.nav.updateReviewInPlace(target, pos, true)
	tab.nav.fileDrawerOpen = false
	a.loadReviewTarget(tab)
	if mode == sourceSubHistory {
		a.reviewSetLeftPane(tab, reviewLeftHistory)
	}
	a.updateWindowPage()
	return true
}

func (a *app) toggleReviewSourceTree(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	if cur, ok := tab.nav.currentEntry(); ok && cur.mode == workspaceModeReview && cur.source.kind == reviewSourceRepoTree {
		a.exitReviewMode(tab)
		return
	}
	tab.nav.ensureInit(tab.path)
	src := reviewSource{kind: reviewSourceRepoTree, toLabel: "worktree"}
	target := reviewFileTarget{
		view:     reviewViewSource,
		leftPane: reviewLeftFiles,
	}
	if last := tab.nav.lastFileForSource(src); last != "" {
		target.path = last
		target.oldPath = last
		target.targetRev = reviewVersionRef{kind: "worktree", path: last, label: tr("工作区")}
	}
	if tab.nav.mode == workspaceModeTimeline {
		rp := a.captureTimelineReturnPoint(tab)
		tab.nav.updateTimeline(rp, false)
		tab.nav.pushReview(src, target, reviewReadingPos{}, &rp)
		tab.nav.sidebarDrawerOpen = false
		tab.nav.fileDrawerOpen = false
	} else {
		a.checkpointReview(tab)
		tab.nav.pushReview(src, target, reviewReadingPos{}, nil)
	}
	if target.path != "" {
		a.loadReviewTarget(tab)
	} else if cur, ok := tab.nav.currentEntry(); ok {
		a.ensureReviewTree(tab, *cur)
	}
	a.updateWindowPage()
}
