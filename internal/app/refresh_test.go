package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestOpenRepoRevealsWorktreeAtTop(t *testing.T) {
	dir, git := initTestRepo(t)
	for range 20 {
		git("commit", "--allow-empty", "-m", "commit")
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("change\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		top  int
	}{
		{"initial view", 0},
		{"already scrolled", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tab := newTab(1, dir)
			updates := make(chan func(), 64)
			a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
			defer tab.cancel()
			a.reload(tab)
			waitUpdates(t, updates, func() bool { return !tab.loading })

			tt := ui.NewTester(a.view, 1100, 560)
			tt.Frame()
			if tc.top > 0 {
				tab.list.ScrollTo(tc.top, s.Start)
				tt.Frame()
			}
			first, _ := tab.list.Visible()
			if first != tc.top {
				t.Fatalf("initial top row = %d, want %d", first, tc.top)
			}
			want := worktreeHash
			if tc.top > 0 {
				want = tab.commits[first].hash
			}

			waitUpdates(t, updates, tab.hasWorktreeRow)
			tt.Frame()
			first, _ = tab.list.Visible()
			if row := tab.rowData(first); row == nil || row.hash != want {
				t.Fatalf("top row after loading the worktree = %+v, want %x", row, want)
			}
		})
	}
}

func TestAutoRefreshKeepsReadingContext(t *testing.T) {
	dir, git := initTestRepo(t)
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o600)
	git("add", ".")
	git("commit", "-m", "first")
	for range 12 {
		git("commit", "--allow-empty", "-m", "later")
	}
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	a.openCommitDiff(tab, len(tab.commits)-1)
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	diff, selected := tab.diff, tab.inspecting
	if diff == nil || tab.fileSel != 0 {
		t.Fatal("missing initial diff")
	}
	tab.diffOpen = false
	tt := ui.NewTester(a.view, 1100, 560)
	tt.Frame()
	tab.list.ScrollTo(5, s.Start)
	tt.Frame()
	first, _ := tab.list.Visible()
	top := tab.commits[first].hash
	rBefore, _ := tt.Find(shortHash(top))
	git("commit", "--allow-empty", "-m", "external commit")
	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool { return !tab.checking && !tab.loading })
	tt.Frame()
	if tab.commits[0].subject != "external commit" || tab.inspecting != selected || tab.diff != diff || tab.fileSel != 0 || !tab.selection.Has(selected) {
		t.Fatalf("reading context changed: inspecting=%x file=%d diffSame=%v", tab.inspecting, tab.fileSel, tab.diff == diff)
	}
	first, _ = tab.list.Visible()
	rAfter, _ := tt.Find(shortHash(top))
	if rAfter.Y != rBefore.Y {
		t.Fatalf("scroll offset moved: %v -> %v", rBefore.Y, rAfter.Y)
	}
	// The anchor holds while the list scrolls: one whose rows all fit shows
	// its first row, which the new commit becomes.
	if tab.list.scroll.MaxY() > 0 && tab.commits[first].hash != top {
		t.Fatalf("scroll anchor moved: %x -> %x", top, tab.commits[first].hash)
	}
	gen := tab.generation
	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool { return !tab.checking })
	if tab.generation != gen {
		t.Fatal("unchanged repository unnecessarily reloaded")
	}
	git("checkout", "-b", "new-branch")
	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool { return !tab.checking && !tab.loading })
	if tab.branch != "new-branch" || tab.diff != diff {
		t.Fatalf("checkout not reflected: %s", tab.branch)
	}
	a.refresh(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	if tab.inspecting != selected || tab.diff != diff {
		t.Fatal("manual refresh lost the current diff")
	}
}

func TestHistoryIgnoresClosedAndObsoleteLoads(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "first")
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	a.reload(tab)
	a.changeHistory(tab, historyQuery{term: "not found", kind: "说明"})
	waitUpdates(t, updates, func() bool { return !tab.loading })
	if len(tab.commits) != 0 || tab.query.term != "not found" {
		t.Fatal("obsolete load replaced the new search")
	}
	a.reload(tab)
	a.closeTab(0)
	fn := <-updates
	fn()
	if len(a.tabs) != 0 || !tab.closed {
		t.Fatal("closed repository was restored")
	}
}

func TestAutoRefreshUpdatesSameFileContents(t *testing.T) {
	for _, untracked := range []bool{false, true} {
		t.Run(fmt.Sprint(untracked), func(t *testing.T) {
			dir, git := initTestRepo(t)
			path := filepath.Join(dir, "a.txt")
			os.WriteFile(path, []byte("base\n"), 0o600)
			git("add", ".")
			git("commit", "-m", "base")
			if untracked {
				path = filepath.Join(dir, "new.txt")
			}
			os.WriteFile(path, []byte("first\n"), 0o600)
			os.WriteFile(filepath.Join(dir, "0-other.txt"), []byte("other dirty file\n"), 0o600)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			tab := newTab(1, dir)
			updates := make(chan func(), 64)
			a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
			defer tab.cancel()
			a.reload(tab)
			waitUpdates(t, updates, func() bool { return !tab.loading })
			a.showWorktree(tab)
			waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
			for i, f := range tab.compareFiles {
				if f.path == filepath.Base(path) {
					tab.fileSel = i
					a.loadFileDiff(tab, i)
					break
				}
			}
			waitUpdates(t, updates, func() bool { return !tab.diffLoading })
			// Equal-length edits and preserved timestamps must still refresh the preview.
			for _, content := range []string{"other\n", "other\nmore\n"} {
				os.WriteFile(path, []byte(content), 0o600)
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
				a.checkActiveRepo()
				waitUpdates(t, updates, func() bool { return !tab.checking && !tab.loading && !tab.compareLoading && !tab.diffLoading })
				if tab.diff == nil || tab.diff.New.String() != content {
					t.Fatalf("preview did not update to %q", content)
				}
			}
			diff := tab.diff
			a.checkActiveRepo()
			waitUpdates(t, updates, func() bool { return !tab.checking })
			if tab.diff != diff {
				t.Fatal("unchanged worktree rebuilt its diff")
			}
		})
	}
}

func TestHistoryRefreshScrollEdgeCases(t *testing.T) {
	t.Run("partial top row and in-flight user scroll preserved", func(t *testing.T) {
		dir, git := initTestRepo(t)
		for i := range 30 {
			git("commit", "--allow-empty", "-m", fmt.Sprintf("commit-%02d", i))
		}
		tab := newTab(1, dir)
		updates := make(chan func(), 64)
		a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
		defer tab.cancel()
		a.reload(tab)
		waitUpdates(t, updates, func() bool { return !tab.loading })

		tt := ui.NewTester(a.view, 1100, 560)
		tt.Frame()
		// Scroll to a mid-row pixel offset so the top row is partially clipped.
		tab.list.scroll.ScrollTo(0, 47)
		tt.Frame()
		first, _ := tab.list.Visible()
		if first < 0 || tab.list.scroll.Y() <= 0.5 {
			t.Fatalf("expected scrolled list, first=%d y=%v", first, tab.list.scroll.Y())
		}
		anchor := tab.commits[first].hash
		rBefore, ok := tt.Find(shortHash(anchor))
		if !ok {
			t.Fatalf("anchor row %s not visible before refresh", shortHash(anchor))
		}

		git("commit", "--allow-empty", "-m", "external-new-1")
		a.reload(tab)
		// User scrolls further down while reload is still in flight.
		tab.list.scroll.ScrollTo(0, 135)
		tt.Frame()
		firstAfterUserScroll, _ := tab.list.Visible()
		userAnchor := tab.commits[firstAfterUserScroll].hash
		rUserBefore, ok := tt.Find(shortHash(userAnchor))
		if !ok {
			t.Fatalf("user-scrolled anchor %s not visible", shortHash(userAnchor))
		}

		waitUpdates(t, updates, func() bool { return !tab.loading })
		tt.Frame()
		rUserAfter, ok := tt.Find(shortHash(userAnchor))
		if !ok {
			t.Fatalf("user-scrolled anchor %s disappeared after reload", shortHash(userAnchor))
		}
		if rUserAfter.Y != rUserBefore.Y {
			t.Fatalf("in-flight user scroll position drifted: %v -> %v (old pre-refresh Y=%v)", rUserBefore.Y, rUserAfter.Y, rBefore.Y)
		}
	})

	t.Run("short list at top shows new commits at top", func(t *testing.T) {
		dir, git := initTestRepo(t)
		for i := range 3 {
			git("commit", "--allow-empty", "-m", fmt.Sprintf("short-%d", i))
		}
		tab := newTab(1, dir)
		updates := make(chan func(), 64)
		a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
		defer tab.cancel()
		a.reload(tab)
		waitUpdates(t, updates, func() bool { return !tab.loading })

		tt := ui.NewTester(a.view, 1100, 560)
		tt.Frame()
		git("commit", "--allow-empty", "-m", "short-newest")
		a.reload(tab)
		waitUpdates(t, updates, func() bool { return !tab.loading })
		tt.Frame()
		first, _ := tab.list.Visible()
		if first != 0 || tab.commits[0].subject != "short-newest" {
			t.Fatalf("expected newest commit at top of short list, first=%d top=%q", first, tab.commits[0].subject)
		}
	})

	t.Run("disappeared anchor falls back to nearest neighbor", func(t *testing.T) {
		dir, git := initTestRepo(t)
		for i := range 30 {
			git("commit", "--allow-empty", "-m", fmt.Sprintf("base-%02d", i))
		}
		tab := newTab(1, dir)
		updates := make(chan func(), 64)
		a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
		defer tab.cancel()
		a.reload(tab)
		waitUpdates(t, updates, func() bool { return !tab.loading })

		tt := ui.NewTester(a.view, 1100, 560)
		tt.Frame()
		tab.list.ScrollTo(2, s.Start)
		tt.Frame()
		// Drop the top 5 commits so the anchored commit disappears.
		git("reset", "--hard", "HEAD~5")
		a.reload(tab)
		waitUpdates(t, updates, func() bool { return !tab.loading })
		tt.Frame()
		first, _ := tab.list.Visible()
		if first < 0 || first >= len(tab.commits) {
			t.Fatalf("invalid top row after anchor vanished: %d (commits=%d)", first, len(tab.commits))
		}
	})
}
