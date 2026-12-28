package app

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
)

const (
	fsWatchDebounce     = 300 * time.Millisecond
	fsWatchMaxDirs      = 512
	fsWatchMaxErrors    = 8
	fullCheckInterval   = 5 * time.Minute
	dockerFullCheckTime = 30 * time.Second
)

var errWatchLimitExceeded = errors.New("watch directory limit exceeded")

var fsWatchIgnoredWorktreeDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	".venv":        true,
	"venv":         true,
	".cache":       true,
	"__pycache__":  true,
	"target":       true,
	"dist":         true,
	"build":        true,
	".next":        true,
	".nuxt":        true,
	".turbo":       true,
	".gradle":      true,
}

type localRepoWatcher struct {
	repo      string
	gitDir    string
	commonDir string
	debounce  time.Duration
	maxDirs   int
	onEvent   func(gitMetaChanged bool)

	watcher *fsnotify.Watcher
	done    chan struct{}
	stopped chan struct{}
	once    sync.Once
	closed  atomic.Bool
	failed  atomic.Bool

	skippedTracked atomic.Bool

	mu          sync.Mutex
	watched     map[string]struct{}
	skippedDirs []string
}

// newLocalRepoWatcher starts an fsnotify watcher covering the worktree, index,
// HEAD, and ref directories of a local repository. It returns (nil, nil) for
// Docker and WSL repositories so callers keep using polling.
func newLocalRepoWatcher(dir string, debounce time.Duration, onEvent func(gitMetaChanged bool)) (*localRepoWatcher, error) {
	return newLocalRepoWatcherWithLimit(dir, debounce, fsWatchMaxDirs, onEvent)
}

func newLocalRepoWatcherWithLimit(dir string, debounce time.Duration, maxDirs int, onEvent func(gitMetaChanged bool)) (*localRepoWatcher, error) {
	if dir == "" || isDockerRepoPath(dir) {
		return nil, nil
	}
	if _, _, isWSL := parseWSLUNCPath(dir); isWSL {
		return nil, nil
	}
	gitDir, commonDir, ok := localGitDirs(dir)
	if !ok {
		return nil, errors.New("local .git directory unavailable")
	}
	if debounce <= 0 {
		debounce = fsWatchDebounce
	}
	if maxDirs <= 0 {
		maxDirs = fsWatchMaxDirs
	}
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	w := &localRepoWatcher{
		repo:      filepath.Clean(dir),
		gitDir:    filepath.Clean(gitDir),
		commonDir: filepath.Clean(commonDir),
		debounce:  debounce,
		maxDirs:   maxDirs,
		onEvent:   onEvent,
		watcher:   fw,
		done:      make(chan struct{}),
		stopped:   make(chan struct{}),
		watched:   make(map[string]struct{}),
	}
	if err := w.registerInitial(); err != nil {
		_ = fw.Close()
		return nil, err
	}
	if len(w.skippedDirs) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		tracked := hasTrackedFilesInDirs(ctx, w.repo, w.skippedDirs)
		cancel()
		w.skippedTracked.Store(tracked)
	}
	go w.loop()
	return w, nil
}

func hasTrackedFilesInDirs(ctx context.Context, repo string, relDirs []string) bool {
	if len(relDirs) == 0 {
		return false
	}
	args := make([]string, 0, len(relDirs)+2)
	args = append(args, "--literal-pathspecs", "ls-files", "--")
	args = append(args, relDirs...)
	out, err := runGit(ctx, repo, args...)
	if err != nil {
		// On error, conservatively keep lightweight polling enabled.
		return true
	}
	return len(bytes.TrimSpace(out)) > 0
}

func (w *localRepoWatcher) hasSkippedTrackedFiles() bool {
	return w != nil && w.skippedTracked.Load()
}

func (w *localRepoWatcher) active() bool {
	return w != nil && !w.closed.Load() && !w.failed.Load()
}

func (w *localRepoWatcher) watchCount() int {
	if w == nil {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.watched)
}

func (w *localRepoWatcher) close() {
	if w == nil {
		return
	}
	w.once.Do(func() {
		w.closed.Store(true)
		close(w.done)
		_ = w.watcher.Close()
		<-w.stopped
	})
}

func (w *localRepoWatcher) addDir(path string) error {
	clean := filepath.Clean(path)
	w.mu.Lock()
	if _, exists := w.watched[clean]; exists {
		w.mu.Unlock()
		return nil
	}
	if len(w.watched) >= w.maxDirs {
		w.mu.Unlock()
		return errWatchLimitExceeded
	}
	w.mu.Unlock()
	if err := w.watcher.Add(clean); err != nil {
		return err
	}
	w.mu.Lock()
	w.watched[clean] = struct{}{}
	w.mu.Unlock()
	return nil
}

func (w *localRepoWatcher) removeDir(path string) {
	clean := filepath.Clean(path)
	w.mu.Lock()
	delete(w.watched, clean)
	w.mu.Unlock()
}

func (w *localRepoWatcher) walkGitSubtree(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			return nil
		}
		return w.addDir(p)
	})
}

func (w *localRepoWatcher) registerGitTree(root string) error {
	if err := w.addDir(root); err != nil {
		return err
	}
	for _, sub := range []string{"refs", "reftable"} {
		dir := filepath.Join(root, sub)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		if err := w.walkGitSubtree(dir); err != nil {
			return err
		}
	}
	return nil
}

func (w *localRepoWatcher) registerWorktree(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if filepath.Clean(p) != w.repo && fsWatchIgnoredWorktreeDirs[d.Name()] {
			if d.Name() != ".git" {
				if rel, relErr := filepath.Rel(w.repo, p); relErr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
					w.skippedDirs = append(w.skippedDirs, filepath.ToSlash(rel))
				}
			}
			return filepath.SkipDir
		}
		return w.addDir(p)
	})
}

func (w *localRepoWatcher) registerInitial() error {
	if err := w.registerGitTree(w.gitDir); err != nil {
		return err
	}
	if w.commonDir != w.gitDir {
		if err := w.registerGitTree(w.commonDir); err != nil {
			return err
		}
	}
	return w.registerWorktree(w.repo)
}

func isWithinDir(path, dir string) bool {
	if dir == "" {
		return false
	}
	clean := filepath.Clean(path)
	return clean == dir || strings.HasPrefix(clean, dir+string(filepath.Separator))
}

func (w *localRepoWatcher) classifyEvent(ev fsnotify.Event) (relevant, gitMeta bool) {
	p := filepath.Clean(ev.Name)
	base := filepath.Base(p)
	if isWithinDir(p, w.gitDir) || isWithinDir(p, w.commonDir) {
		if strings.HasSuffix(base, ".lock") {
			return false, false
		}
		rel := p
		if isWithinDir(p, w.gitDir) {
			rel, _ = filepath.Rel(w.gitDir, p)
		} else {
			rel, _ = filepath.Rel(w.commonDir, p)
		}
		rel = filepath.ToSlash(rel)
		switch rel {
		case "HEAD", "index", "packed-refs", "shallow", "commondir",
			"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD",
			"rebase-merge", "rebase-apply", "info/grafts":
			return true, rel != "index"
		}
		if strings.HasPrefix(rel, "refs/") || rel == "refs" ||
			strings.HasPrefix(rel, "reftable/") || rel == "reftable" ||
			strings.HasPrefix(rel, "rebase-merge/") || strings.HasPrefix(rel, "rebase-apply/") {
			return true, true
		}
		return false, false
	}
	// Worktree event: ignore noisy generated/dependency directories.
	if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename|fsnotify.Chmod) == 0 {
		return false, false
	}
	if fsWatchIgnoredWorktreeDirs[base] {
		return false, false
	}
	return true, false
}

func (w *localRepoWatcher) maybeAddCreatedDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return true
	}
	clean := filepath.Clean(path)
	if isWithinDir(clean, w.gitDir) || isWithinDir(clean, w.commonDir) {
		base := filepath.Base(clean)
		// Watch newly created ref/reftable/rebase subtrees recursively inside .git.
		rel, _ := filepath.Rel(w.gitDir, clean)
		if isWithinDir(clean, w.commonDir) && !isWithinDir(clean, w.gitDir) {
			rel, _ = filepath.Rel(w.commonDir, clean)
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "refs") || strings.HasPrefix(rel, "reftable") ||
			strings.HasPrefix(rel, "rebase-merge") || strings.HasPrefix(rel, "rebase-apply") ||
			base == "refs" || base == "reftable" {
			if err := w.walkGitSubtree(clean); errors.Is(err, errWatchLimitExceeded) {
				return false
			}
		}
		return true
	}
	if fsWatchIgnoredWorktreeDirs[filepath.Base(clean)] {
		if filepath.Base(clean) != ".git" {
			if rel, err := filepath.Rel(w.repo, clean); err == nil {
				w.skippedDirs = append(w.skippedDirs, filepath.ToSlash(rel))
			}
		}
		return true
	}
	if err := w.registerWorktree(clean); errors.Is(err, errWatchLimitExceeded) {
		return false
	}
	return true
}

func (w *localRepoWatcher) loop() {
	defer close(w.stopped)
	var timer *time.Timer
	var timerC <-chan time.Time
	pending := false
	pendingGitMeta := false
	recheckSkipped := false
	var trackedResult <-chan bool
	errCount := 0

	stopTimer := func() {
		if timer == nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timerC = nil
	}
	defer stopTimer()

	schedule := func(gitMeta bool) {
		pending = true
		if gitMeta {
			pendingGitMeta = true
		}
		if timer == nil {
			timer = time.NewTimer(w.debounce)
		} else {
			stopTimer()
			timer.Reset(w.debounce)
		}
		timerC = timer.C
	}

	fail := func() {
		w.failed.Store(true)
		_ = w.watcher.Close()
	}

	for {
		select {
		case <-w.done:
			return
		case tracked := <-trackedResult:
			trackedResult = nil
			if !recheckSkipped {
				w.skippedTracked.Store(tracked)
			}
		case <-timerC:
			timerC = nil
			if !pending {
				continue
			}
			gitMeta := pendingGitMeta
			pending = false
			pendingGitMeta = false
			if recheckSkipped {
				recheckSkipped = false
				result := make(chan bool, 1)
				trackedResult = result
				go func(dirs []string) {
					ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
					defer cancel()
					result <- hasTrackedFilesInDirs(ctx, w.repo, dirs)
				}(append([]string(nil), w.skippedDirs...))
			}
			if !w.closed.Load() && w.onEvent != nil {
				w.onEvent(gitMeta)
			}
		case ev, ok := <-w.watcher.Events:
			if !ok {
				return
			}
			if ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
				w.removeDir(ev.Name)
			}
			before := len(w.skippedDirs)
			if ev.Op&fsnotify.Create != 0 {
				if !w.maybeAddCreatedDir(ev.Name) {
					fail()
					return
				}
			}
			relevant, gitMeta := w.classifyEvent(ev)
			if len(w.skippedDirs) != before || (len(w.skippedDirs) > 0 && filepath.Clean(ev.Name) == filepath.Join(w.gitDir, "index")) {
				w.skippedTracked.Store(true)
				recheckSkipped, relevant = true, true
			}
			if relevant {
				schedule(gitMeta)
			}
		case err, ok := <-w.watcher.Errors:
			if !ok {
				return
			}
			errCount++
			if errors.Is(err, fsnotify.ErrEventOverflow) || errCount >= fsWatchMaxErrors {
				fail()
				return
			}
		}
	}
}
