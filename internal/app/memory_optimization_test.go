package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestHistoryTrackingSetsSurvivePagingAndReleaseOnEviction(t *testing.T) {
	tab := newTab(1, "/unused")
	hash := [20]byte{1}
	tab.branch, tab.ahead = "main", 1
	outgoing := map[[20]byte]bool{hash: true}
	tab.outgoing = outgoing
	a := &app{tabs: []*repoTab{tab}}

	a.installHistoryPage(tab, preparedHistory{})
	outgoing[[20]byte{2}] = true
	if !tab.outgoing[hash] || !tab.outgoing[[20]byte{2}] || tab.cachedBytes() == 0 {
		t.Fatal("paging replaced the tracking set or the budget ignored it")
	}
	tab.evictHistory()
	if tab.outgoing != nil || tab.incoming != nil || tab.ahead != 1 || tab.branch != "main" {
		t.Fatal("eviction failed to release detailed tracking while preserving the sidebar summary")
	}
}

func TestFileTabBudgetCountsSharedBuffersOnce(t *testing.T) {
	buf := editor.NewBuffer(strings.Repeat("x", 4<<20))
	shared := newTab(1, "/unused")
	shared.diff = &editor.DiffState{Old: buf, New: buf}
	shared.reader.diff = shared.diff

	distinct := newTab(2, "/unused")
	other := editor.NewBuffer(strings.Repeat("x", 4<<20))
	distinct.diff = &editor.DiffState{Old: buf, New: other}

	sharedBytes, distinctBytes := shared.cachedBytes(), distinct.cachedBytes()
	if sharedBytes < 4<<20 {
		t.Fatalf("buffer is missing from the budget: %d", sharedBytes)
	}
	if sharedBytes >= distinctBytes {
		t.Fatalf("a shared buffer was counted twice: shared=%d distinct=%d", sharedBytes, distinctBytes)
	}
}

func TestWorktreePollCachesUnchangedContentAndChecksIndex(t *testing.T) {
	dir, git := initTestRepo(t)
	path := filepath.Join(dir, "a.txt")
	os.WriteFile(path, []byte("base\n"), 0600)
	git("add", ".")
	git("commit", "-m", "base")
	os.WriteFile(path, []byte("first\n"), 0600)
	ctx := context.Background()
	files, cache, err := pollWorktreeStatus(ctx, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, cached, err := pollWorktreeStatus(ctx, dir, cache)
	if err != nil || cached != cache {
		t.Fatal("unchanged worktree was reread", err)
	}
	info, _ := os.Stat(path)
	os.WriteFile(path, []byte("other\n"), 0600)
	os.Chtimes(path, info.ModTime(), info.ModTime())
	cache.checked = time.Now().Add(-(worktreeFullCheckInterval + time.Second))
	changed, cache, err := pollWorktreeStatus(ctx, dir, cache)
	if err != nil || changed[0].worktreeVersion == files[0].worktreeVersion {
		t.Fatal("periodic check missed preserved timestamps", err)
	}
	git("add", ".")
	staged, next, err := pollWorktreeStatus(ctx, dir, cache)
	if err != nil || next == cache || staged[0].extra != "已暂存" {
		t.Fatal("index change was not reflected", err)
	}
}

func TestFileTreeCacheInvalidatesOnReplacementAndFilter(t *testing.T) {
	tab := newTab(1, "/unused")
	tab.compareFiles = []fileChange{{path: "dir/one.go"}, {path: "dir/two.go"}}
	tab.prepareFileTree()
	tab.setFileFilter("two")
	if tree := tab.prepareFileTree(); len(tree.nodes) != 2 {
		t.Fatalf("filter did not invalidate tree: %+v", tree.nodes)
	}
	tab.compareFiles = []fileChange{{path: "dir/new.go"}, {path: "dir/another.go"}}
	tab.setFileFilter("new")
	if tree := tab.prepareFileTree(); tree.nodes["dir/new.go"].dir || len(tree.nodes) != 2 {
		t.Fatal("replacement did not invalidate tree")
	}
}

func TestSidebarSummaryBatchOnlyChecksVisibleRepos(t *testing.T) {
	a := &app{dispatch: func(func()) {}}
	for i := range 500 {
		a.found = append(a.found, fmt.Sprintf("/repo/%d", i))
	}
	tt := ui.NewTester(func() {
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		rows := make([]sidebarRow, len(a.found))
		for i, path := range a.found {
			rows[i].path = path
		}
		a.repoListState.view = ui.List(rows, func(row sidebarRow) string { return row.path }, func(row sidebarRow, _ ui.ListRow) { ui.Text(row.path) })
		a.repoListState.view.Style(s.Height(s.Fill))
	}, 300, 200)
	tt.Frame()
	paths := a.visibleRepoPaths()
	if len(paths) == 0 || len(paths) > 32 {
		t.Fatalf("visible summary batch has %d paths", len(paths))
	}
	first, last := a.repoListState.Visible()
	if len(paths) != last-first+1 || paths[len(paths)-1] != a.found[last] {
		t.Fatal("summary batch omitted the last visible repository")
	}
	// An in-flight batch prevents additional workers, including repeated UI builds.
	a.summaryRunning = map[string]bool{"/busy": true}
	a.refreshRepoSummaries()
	if len(a.summaryRunning) != 1 {
		t.Fatal("overlapping summary workers")
	}
}

func TestTreeRefreshPreservesCollapsedDirectories(t *testing.T) {
	for _, worktree := range []bool{false, true} {
		t.Run(fmt.Sprint(worktree), func(t *testing.T) {
			tab := newTab(1, "/unused")
			tab.worktree = worktree
			files := []fileChange{{status: "M", path: "dir/a.go"}, {status: "M", path: "dir/b.go"}}
			tab.compareFiles = files
			tab.prepareFileTree()
			tab.fileOutline.Open.Clear()
			tab.compareFiles = append([]fileChange(nil), files...)
			if worktree {
				tab.compareFiles[0].worktreeVersion = "new contents"
			} else {
				tab.compareFiles[0].added = 42
			}
			tab.prepareFileTree()
			if tab.fileOutline.Open.Has("dir/") {
				t.Fatal("refresh reopened a collapsed directory")
			}
			tab.compareFiles = []fileChange{{status: "A", path: "new/a.go"}}
			if _, ok := tab.prepareFileTree().nodes["new/a.go"]; !ok {
				t.Fatal("structural change was ignored")
			}
		})
	}
}



func BenchmarkCachedFileTree(b *testing.B) {
	tab := newTab(1, "/unused")
	for i := range 50000 {
		tab.compareFiles = append(tab.compareFiles, fileChange{path: fmt.Sprintf("src/dir%05d/file%05d.go", i/10, i)})
	}
	tab.prepareFileTree()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tab.prepareFileTree()
	}
}

func BenchmarkUnchangedWorktreePoll(b *testing.B) {
	dir := b.TempDir()
	// Use a real repository and large dirty files, matching the review workload.
	ctx := context.Background()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Test"}, {"config", "user.email", "test@example.com"}, {"config", "commit.gpgsign", "false"}} {
		if _, err := runGit(ctx, dir, args...); err != nil {
			b.Fatal(err)
		}
	}
	data := []byte(strings.Repeat("a", (1<<20)-1) + "\n")
	for i := range 20 {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), data, 0600)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-qm", "base"}} {
		if _, err := runGit(ctx, dir, args...); err != nil {
			b.Fatal(err)
		}
	}
	data[0] = 'b'
	for i := range 20 {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), data, 0600)
	}
	_, cache, err := pollWorktreeStatus(ctx, dir, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, _, err := pollWorktreeStatus(ctx, dir, cache); err != nil {
			b.Fatal(err)
		}
	}
}
