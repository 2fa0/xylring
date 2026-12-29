package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestMemoryReportDeduplicatesAcrossReposAndTracksSnapshotPeak(t *testing.T) {
	sharedBuf := editor.NewBuffer(strings.Repeat("a", 2<<20))
	sharedData := bytes.Repeat([]byte("z"), 512<<10)
	pngBytes := makeTestPNG(64, 48)
	sharedImg, err := decodeImageInfo(pngBytes, "pic.png")
	if err != nil {
		t.Fatal(err)
	}
	sharedSource := &fileDiffSource{old: sharedData, new: sharedData}

	tabA := newTab(1, "/repo-a")
	tabA.historyBytes = 10 << 20
	tabA.diff = &editor.DiffState{Old: sharedBuf, New: sharedBuf}
	tabA.diffSource = sharedSource
	tabA.imageDiff = &imageDiff{old: sharedImg, new: sharedImg}

	tabB := newTab(2, "/repo-b")
	tabB.historyBytes = 5 << 20
	tabB.diff = &editor.DiffState{Old: sharedBuf, New: sharedBuf}
	tabB.diffSource = sharedSource
	tabB.imageDiff = &imageDiff{old: sharedImg, new: sharedImg}

	a := &app{tabs: []*repoTab{tabA, tabB}, active: 0}
	a.ensureRepoSearch().matches.Set([]repoSearchMatch{{Path: "a.go", Line: 1, Text: "needle"}})
	a.ensureQuickOpen().files.Set([]string{"src/main.go"})

	rep := a.memoryReport()
	if rep.ActiveHistory != 10<<20 {
		t.Fatalf("ActiveHistory=%d want=%d", rep.ActiveHistory, 10<<20)
	}
	if rep.InactiveRepos != 5<<20 {
		t.Fatalf("InactiveRepos=%d want=%d", rep.InactiveRepos, 5<<20)
	}
	wantImg := int64(len(pngBytes) + 64*48*4)
	if rep.Images != wantImg {
		t.Fatalf("shared image counted wrong: got=%d want=%d", rep.Images, wantImg)
	}
	// sharedBuf + sharedData should appear once across BOTH tabs.
	oneTabDiff := tabA.cachedBytes() - tabA.historyBytes - wantImg
	if rep.DiffAndFiles != oneTabDiff {
		t.Fatalf("shared diff/buffer counted more than once: got=%d want=%d", rep.DiffAndFiles, oneTabDiff)
	}
	if rep.SearchAndOther == 0 {
		t.Fatal("expected SearchAndOther > 0")
	}
}

func TestTieredEvictionOrderPreservesVisibleImagesAndSearch(t *testing.T) {
	pngBytes := makeTestPNG(64, 48)
	visImg, err := decodeImageInfo(pngBytes, "vis.png")
	if err != nil {
		t.Fatal(err)
	}
	hidImg, err := decodeImageInfo(pngBytes, "hid.png")
	if err != nil {
		t.Fatal(err)
	}
	// Pretend hidden image occupies > 24 MiB of decoded pixels to trigger tier-2 trimming.
	hidImg.width, hidImg.height = 3000, 3000

	active := newTab(1, "/active")
	active.imageDiff = &imageDiff{new: visImg}
	active.historyBack = &historyLocation{imageDiff: &imageDiff{new: hidImg}}

	a := &app{tabs: []*repoTab{active}, active: 0}
	search := a.ensureRepoSearch()
	search.open.Set(false)
	search.matches.Set([]repoSearchMatch{{Path: "big.txt", Line: 1, Text: strings.Repeat("x", 9<<20)}})
	qo := a.ensureQuickOpen()
	qo.open.Set(true)
	qo.files.Set([]string{"keep.go"})

	a.trimInactiveHistory()

	// Closed search cache released; open quick-open cache preserved.
	if len(search.matches.Peek()) != 0 {
		t.Fatal("closed search cache over budget was not released")
	}
	if len(qo.files.Peek()) != 1 {
		t.Fatal("open quick-open cache should be preserved")
	}
	// Visible image keeps decoded pixels; hidden image releases pixels and re-decodes lazily.
	if visImg.img == nil {
		t.Fatal("visible image pixels were evicted")
	}
	if hidImg.img != nil {
		t.Fatal("hidden image pixels over budget were not released")
	}
	hidImg.ensureDecoded()
	if hidImg.img == nil {
		t.Fatal("hidden image failed to re-decode from raw data")
	}

	// Inactive tab's historyBack.source is cleared when DiffAndFiles > 48 MiB.
	inactive := newTab(2, "/inactive")
	inactive.diffSource = &fileDiffSource{new: bytes.Repeat([]byte("i"), 49<<20)}
	inactive.historyBack = &historyLocation{
		diff:   &editor.DiffState{},
		source: &fileDiffSource{new: []byte("stale source")},
	}
	a.tabs = append(a.tabs, inactive)
	a.trimInactiveHistory()
	if inactive.historyBack.diff != nil || inactive.historyBack.source != nil {
		t.Fatal("inactive historyBack diff/source was not released under diff budget")
	}
}

func TestActiveHistoryEvictionRestorePreservesGraphRenameAndSelection(t *testing.T) {
	dir, git := initTestRepo(t)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Create base commit with old.go, branch merge for graph lanes, then rename old.go -> new.go.
	write("old.go", "package main\nfunc old() {}\n")
	git("add", ".")
	git("commit", "-m", "add old.go")
	oldCommit := strings.TrimSpace(string(git("rev-parse", "HEAD")))

	git("checkout", "-b", "side")
	write("side.txt", "side\n")
	git("add", ".")
	git("commit", "-m", "side commit")
	git("checkout", "main")
	write("main.txt", "main\n")
	git("add", ".")
	git("commit", "-m", "main commit")
	git("merge", "--no-ff", "side", "-m", "merge side")

	git("mv", "old.go", "new.go")
	git("commit", "-m", "rename old to new")
	renameCommit := strings.TrimSpace(string(git("rev-parse", "HEAD")))

	// 1. Full graph restore preserves lanes, reading position, and selection.
	tab, other := newTab(1, dir), newTab(2, "/other")
	other.loaded = true
	updates := make(chan func(), 128)
	a := &app{tabs: []*repoTab{tab, other}, active: 0, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	defer other.cancel()

	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	if len(tab.commits) < 5 {
		t.Fatalf("expected at least 5 commits, got %d", len(tab.commits))
	}
	wantHash, err := parseHash(renameCommit)
	if err != nil {
		t.Fatal(err)
	}
	origGraphLanes := tab.graph.maxLanes
	tab.inspecting = wantHash
	tab.selected = tab.indexOf(wantHash)
	tab.selection.Add(wantHash)

	tab.evictHistory()
	a.active = 1
	a.activate(0)
	waitUpdates(t, updates, func() bool { return !tab.loading && !tab.compareLoading && !tab.diffLoading })
	if tab.inspecting != wantHash || tab.indexOf(wantHash) != tab.selected {
		t.Fatalf("restore lost selection: inspecting=%x want=%x selected=%d", tab.inspecting, wantHash, tab.selected)
	}
	if tab.graph.maxLanes != origGraphLanes {
		t.Fatalf("restore changed graph maxLanes: got=%d want=%d", tab.graph.maxLanes, origGraphLanes)
	}

	// 2. Rename-tracking (--follow) history survives eviction and restore.
	a.changeHistory(tab, historyQuery{filePath: "new.go", fileAt: wantHash})
	waitUpdates(t, updates, func() bool { return !tab.loading })
	oldHash, _ := parseHash(oldCommit)
	if tab.indexOf(oldHash) < 0 {
		t.Fatalf("expected --follow history to include pre-rename commit %s", oldCommit)
	}
	tab.inspecting = oldHash
	tab.selected = tab.indexOf(oldHash)
	tab.evictHistory()
	a.active = 1
	a.activate(0)
	waitUpdates(t, updates, func() bool { return !tab.loading && !tab.compareLoading && !tab.diffLoading })
	if tab.query.filePath != "new.go" || tab.indexOf(oldHash) < 0 || tab.inspecting != oldHash {
		t.Fatalf("restore lost rename tracking or selection: path=%q idx=%d inspecting=%x", tab.query.filePath, tab.indexOf(oldHash), tab.inspecting)
	}
}

func currentProcessRSSBytes() int64 {
	cmd := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid()))
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return 0
	}
	return kb * 1024
}

// Run with: XYLRING_MEM_PROBE=1 go test ./internal/app -run '^TestMemoryChurnEvaluation$' -v
func TestMemoryChurnEvaluation(t *testing.T) {
	if os.Getenv("XYLRING_MEM_PROBE") != "1" {
		t.Skip("set XYLRING_MEM_PROBE=1 to run multi-round memory churn evaluation")
	}
	ctx := context.Background()
	pngLarge := makeTestPNG(1024, 1024)
	bigText := strings.Repeat("0123456789abcdef\n", 256*1024) // ~4.25 MiB

	for round := 1; round <= 3; round++ {
		var tabs []*repoTab
		for i := range 4 {
			tab := newTab(i+1, t.TempDir())
			tab.loaded = true
			tab.usedAt = time.Now().Add(time.Duration(i) * time.Second)
			tab.historyBytes = 12 << 20
			img, err := decodeImageInfo(pngLarge, fmt.Sprintf("img-%d.png", i))
			if err != nil {
				t.Fatal(err)
			}
			buf := editor.NewBuffer(bigText)
			tab.reader.sourceState = editor.State{Buffer: buf}
			tab.reader.imageDiff = &imageDiff{new: img}
			tab.imageDiff = &imageDiff{new: img}
			tabs = append(tabs, tab)
		}
		updates := make(chan func(), 64)
		a := &app{tabs: tabs, active: len(tabs) - 1, dispatch: func(fn func()) { updates <- fn }}
		before := a.memoryReport()
		a.trimInactiveHistory()
		after := a.memoryReport()

		// Close all tabs and force GC to measure retained live heap and RSS.
		for _, tab := range tabs {
			tab.reader.clearContent()
			tab.evictHistory()
		}
		a.tabs = nil
		_ = ctx
		_ = ui.NewSignal(0)
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		rss := currentProcessRSSBytes()

		t.Logf("round=%d beforeTotal=%.1fMiB(inactive=%.1fMiB diff=%.1fMiB img=%.1fMiB) afterTotal=%.1fMiB(inactive=%.1fMiB diff=%.1fMiB img=%.1fMiB) liveHeap=%.1fMiB rss=%.1fMiB",
			round,
			float64(before.Total())/(1<<20), float64(before.InactiveRepos)/(1<<20), float64(before.DiffAndFiles)/(1<<20), float64(before.Images)/(1<<20),
			float64(after.Total())/(1<<20), float64(after.InactiveRepos)/(1<<20), float64(after.DiffAndFiles)/(1<<20), float64(after.Images)/(1<<20),
			float64(ms.HeapAlloc)/(1<<20),
			float64(rss)/(1<<20),
		)
	}
}
