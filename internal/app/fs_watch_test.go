package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalRepoWatcherTracksNewIndexEntryInSkippedDirectory(t *testing.T) {
	dir, git := initTestGitRepo(t)
	build := filepath.Join(dir, "build")
	if err := os.Mkdir(build, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(build, "tracked.txt"), []byte("demo"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := newLocalRepoWatcher(dir, 30*time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if w.hasSkippedTrackedFiles() {
		t.Fatal("untracked build output should not require polling")
	}
	git("add", "-f", "build/tracked.txt")
	deadline := time.Now().Add(5 * time.Second)
	for !w.hasSkippedTrackedFiles() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !w.hasSkippedTrackedFiles() {
		t.Fatal("newly tracked build output requires polling")
	}
}

func TestLocalGitDirsWithoutSubprocess(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	git("commit", "-m", "initial")

	gitDir, commonDir, ok := localGitDirs(dir)
	if !ok {
		t.Fatal("expected localGitDirs to resolve main repo")
	}
	if gitDir != filepath.Join(dir, ".git") || commonDir != gitDir {
		t.Fatalf("unexpected dirs: git=%q common=%q", gitDir, commonDir)
	}

	wt := filepath.Join(t.TempDir(), "wt")
	git("worktree", "add", "-b", "wt-branch", wt)
	wtGitDir, wtCommonDir, ok := localGitDirs(wt)
	if !ok {
		t.Fatal("expected localGitDirs to resolve linked worktree")
	}
	if wtGitDir == wtCommonDir {
		t.Fatalf("linked worktree should have distinct gitDir and commonDir: %q", wtGitDir)
	}
	if want, got := filepath.Clean(wtCommonDir), filepath.Clean(commonDir); got != want {
		// Handle macOS /var -> /private/var symlink differences.
		realWant, _ := filepath.EvalSymlinks(want)
		realGot, _ := filepath.EvalSymlinks(got)
		if realGot != realWant {
			t.Fatalf("commonDir=%q want=%q", got, want)
		}
	}

	if _, _, ok := localGitDirs(t.TempDir()); ok {
		t.Fatal("non-repo directory should return ok=false")
	}
	if _, _, ok := localGitDirs(`\\wsl$\Ubuntu\home\alice\repo`); ok {
		t.Fatal("WSL path should return ok=false")
	}
}

func TestLocalRepoWatcherEventsDebounceAndGitMeta(t *testing.T) {
	dir, git := initTestRepo(t)
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "init")

	type watchEvt struct {
		gitMeta bool
	}
	events := make(chan watchEvt, 16)
	var count atomic.Int64
	w, err := newLocalRepoWatcher(dir, 120*time.Millisecond, func(gitMeta bool) {
		count.Add(1)
		events <- watchEvt{gitMeta: gitMeta}
	})
	if err != nil {
		t.Fatalf("newLocalRepoWatcher failed: %v", err)
	}
	defer w.close()

	waitEvt := func(wantGitMeta bool, desc string) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		gotAny := false
		for {
			select {
			case ev := <-events:
				gotAny = true
				if !wantGitMeta || ev.gitMeta {
					return
				}
			case <-deadline:
				t.Fatalf("timed out waiting for %s (gotAny=%v)", desc, gotAny)
			}
		}
	}

	// 1. Burst of writes coalesces into a single debounced callback.
	before := count.Load()
	for i := range 10 {
		if err := os.WriteFile(file, fmt.Appendf(nil, "burst-%d\n", i), 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	waitEvt(false, "coalesced write burst")
	time.Sleep(250 * time.Millisecond)
	if delta := count.Load() - before; delta > 2 {
		t.Fatalf("expected debounced burst, got %d callbacks", delta)
	}

	// 2. Drain any trailing event, then create new subdir + untracked file.
	for len(events) > 0 {
		<-events
	}
	sub := filepath.Join(dir, "nested")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	waitEvt(false, "new directory event")
	if err := os.WriteFile(filepath.Join(sub, "new.txt"), []byte("untracked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitEvt(false, "write inside new subdir")

	// 3. Nested branch creation registers leaf dir and triggers gitMeta=true.
	for len(events) > 0 {
		<-events
	}
	git("checkout", "-b", "feature/nested/watch-test")
	waitEvt(true, "nested branch checkout gitMeta event")

	// 4. Removing a watched directory frees its slot from watchCount.
	beforeRemove := w.watchCount()
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if w.watchCount() < beforeRemove {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if w.watchCount() >= beforeRemove {
		t.Fatalf("removed directory leaked watch slot: before=%d after=%d", beforeRemove, w.watchCount())
	}
}

func TestLocalRepoWatcherCapAndFallback(t *testing.T) {
	dir, _ := initTestRepo(t)
	for i := range 6 {
		if err := os.MkdirAll(filepath.Join(dir, fmt.Sprintf("d%d", i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := newLocalRepoWatcherWithLimit(dir, 50*time.Millisecond, 3, func(bool) {}); !errors.Is(err, errWatchLimitExceeded) {
		t.Fatalf("expected errWatchLimitExceeded, got %v", err)
	}

	// WSL and Docker return (nil, nil) so callers keep polling.
	if w, err := newLocalRepoWatcher(`\\wsl$\Ubuntu\home\alice\repo`, 50*time.Millisecond, func(bool) {}); w != nil || err != nil {
		t.Fatalf("expected (nil, nil) for WSL path, got (%v, %v)", w, err)
	}
	dockerKey := "xylring-docker:v1:eyJ2IjoiMSIsImMiOiJjIiwiZSI6InVuaXg6Ly8vYS5zb2NrIiwiaSI6ImFiYWJhYmFiYWJhYmFiYWJhYmFiYWJhYmFiYWJhYmFiYWJhYmFiYWJhYmFiYWJhYmFiYWJhYmFiYWJhYmFiYWIiLCJwIjoiL3dvcmtzcGFjZS9hcGkifQ"
	if w, err := newLocalRepoWatcher(dockerKey, 50*time.Millisecond, func(bool) {}); w != nil || err != nil {
		t.Fatalf("expected (nil, nil) for Docker path, got (%v, %v)", w, err)
	}
}

func TestShouldCheckActiveRepoWithWatcherAndSafetyNet(t *testing.T) {
	dir, _ := initTestRepo(t)
	w, err := newLocalRepoWatcher(dir, 200*time.Millisecond, func(bool) {})
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()

	now := time.Now()
	tab := newTab(1, dir)
	tab.fsWatcher = w
	tab.refsChecked = now
	tab.worktreeCache = &worktreeStatusCache{checked: now}
	tab.nextRepoCheck = now.Add(-time.Minute) // Polling timer expired, but watcher is healthy.

	a := &app{tabs: []*repoTab{tab}}
	if a.shouldCheckActiveRepo(tab, now) {
		t.Fatal("healthy idle watcher should skip periodic status poll")
	}

	tab.fsWatchDirty = true
	if !a.shouldCheckActiveRepo(tab, now) {
		t.Fatal("dirty watcher event should trigger check")
	}
	tab.fsWatchDirty = false

	// Safety-net full check recovers from missed events / restored timestamps.
	tab.refsChecked = now.Add(-fullCheckInterval)
	if !a.shouldCheckActiveRepo(tab, now) {
		t.Fatal("expired fullCheckInterval should trigger safety-net check")
	}
	tab.refsChecked = now
	tab.worktreeCache.checked = now.Add(-worktreeFullCheckInterval)
	if !a.shouldCheckActiveRepo(tab, now) {
		t.Fatal("expired worktreeFullCheckInterval should trigger safety-net check")
	}

	// Fallback to polling when watcher is closed/unavailable.
	tab.stopFSWatcher()
	if !a.shouldCheckActiveRepo(tab, now) {
		t.Fatal("without watcher, expired nextRepoCheck should trigger poll")
	}
}
