package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeReviewClock provides a deterministic virtual clock for testing loading
// indicator delays, timer cancellations, and highlight fade-outs.
type fakeReviewClock struct {
	mu     sync.Mutex
	now    time.Duration
	nextID int
	timers []*fakeReviewTimer
}

type fakeReviewTimer struct {
	id       int
	deadline time.Duration
	fn       func()
	stopped  bool
	fired    bool
}

func newFakeReviewClock() *fakeReviewClock {
	return &fakeReviewClock{}
}

func (c *fakeReviewClock) After(d time.Duration, fn func()) func() {
	c.mu.Lock()
	c.nextID++
	t := &fakeReviewTimer{
		id:       c.nextID,
		deadline: c.now + d,
		fn:       fn,
	}
	c.timers = append(c.timers, t)
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		t.stopped = true
		c.mu.Unlock()
	}
}

func (c *fakeReviewClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now += d
	targetNow := c.now
	c.mu.Unlock()

	for {
		c.mu.Lock()
		var next *fakeReviewTimer
		for _, t := range c.timers {
			if t.stopped || t.fired || t.deadline > targetNow {
				continue
			}
			if next == nil || t.deadline < next.deadline || (t.deadline == next.deadline && t.id < next.id) {
				next = t
			}
		}
		if next == nil {
			c.mu.Unlock()
			return
		}
		next.fired = true
		fn := next.fn
		c.mu.Unlock()
		fn()
	}
}

func (c *fakeReviewClock) PendingCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.stopped && !t.fired {
			n++
		}
	}
	return n
}

// testMainLoop queues a.post callbacks from background goroutines so tests can
// execute them deterministically on the test goroutine (matching the UI thread).
type testMainLoop struct {
	mu    sync.Mutex
	queue []func()
	ready chan struct{}
}

func newTestMainLoop() *testMainLoop {
	return &testMainLoop{ready: make(chan struct{}, 64)}
}

func (l *testMainLoop) Dispatch(fn func()) {
	l.mu.Lock()
	l.queue = append(l.queue, fn)
	l.mu.Unlock()
	select {
	case l.ready <- struct{}{}:
	default:
	}
}

func (l *testMainLoop) Drain() int {
	n := 0
	for {
		l.mu.Lock()
		if len(l.queue) == 0 {
			l.mu.Unlock()
			return n
		}
		fn := l.queue[0]
		l.queue = l.queue[1:]
		l.mu.Unlock()
		fn()
		n++
	}
}

func (l *testMainLoop) WaitAndDrain(t *testing.T) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for l.Drain() == 0 {
		select {
		case <-l.ready:
		case <-deadline:
			t.Fatal("timed out waiting for dispatched UI callback")
		}
	}
}

// waitReviewLoadSettled 等到 reader 结束当前加载。完成回调可能晚于一次 drain 才回到
// 主循环（复用中 prefetch 的场景要多经一次协程唤醒），所以按加载状态循环等待。
func waitReviewLoadSettled(t *testing.T, tab *repoTab, loop *testMainLoop) {
	t.Helper()
	for tab.reader.loading {
		loop.WaitAndDrain(t)
	}
}

// pendingReviewFetch represents one in-flight reader fetch held open by a test.
type pendingReviewFetch struct {
	path    string
	target  reviewFileTarget
	key     reviewCacheKey
	ctx     context.Context
	release chan *reviewCacheEntry
	done    chan struct{}
}

func (p *pendingReviewFetch) Complete(oldText, newText string) {
	p.release <- &reviewCacheEntry{
		key:        p.key,
		oldData:    []byte(oldText),
		newData:    []byte(newText),
		sourceData: []byte(newText),
		sizeBytes:  int64(len(oldText) + len(newText) + 64),
	}
	<-p.done
}

func (p *pendingReviewFetch) CompleteError(errText string) {
	p.release <- &reviewCacheEntry{
		key:     p.key,
		errText: errText,
	}
	<-p.done
}

// delayedReviewFetcher lets tests control the exact completion order and timing
// of background review reader fetches.
type delayedReviewFetcher struct {
	mu           sync.Mutex
	calls        []*pendingReviewFetch
	arrived      chan *pendingReviewFetch
	ignoreCancel bool
}

func newDelayedReviewFetcher() *delayedReviewFetcher {
	return &delayedReviewFetcher{
		arrived: make(chan *pendingReviewFetch, 64),
	}
}

func (f *delayedReviewFetcher) Fetch(ctx context.Context, _ string, target reviewFileTarget, key reviewCacheKey, _ bool, _ int) *reviewCacheEntry {
	req := &pendingReviewFetch{
		path:    target.path,
		target:  target,
		key:     key,
		ctx:     ctx,
		release: make(chan *reviewCacheEntry, 1),
		done:    make(chan struct{}),
	}
	f.mu.Lock()
	f.calls = append(f.calls, req)
	ignoreCancel := f.ignoreCancel
	f.mu.Unlock()
	f.arrived <- req
	defer close(req.done)
	if ignoreCancel {
		return <-req.release
	}
	select {
	case entry := <-req.release:
		return entry
	case <-ctx.Done():
		return &reviewCacheEntry{key: key, errText: ctx.Err().Error()}
	}
}

func (f *delayedReviewFetcher) WaitNext(t *testing.T) *pendingReviewFetch {
	t.Helper()
	select {
	case req := <-f.arrived:
		return req
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for delayed review fetch")
		return nil
	}
}

func (f *delayedReviewFetcher) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// buildReviewBenchmarkRepo creates a temporary Git repository matching the
// evaluation fixture in docs/审查体验优化优先级.md:
// 20 modified text files, 1 PNG image, 1 deleted file, 1 large file, and 1 dual-group file.
func buildReviewBenchmarkRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Demo Dev",
			"GIT_AUTHOR_EMAIL=demo@example.invalid",
			"GIT_COMMITTER_NAME=Demo Dev",
			"GIT_COMMITTER_EMAIL=demo@example.invalid",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}

	run("init")
	run("config", "user.name", "Demo Dev")
	run("config", "user.email", "demo@example.invalid")

	for i := 1; i <= 20; i++ {
		name := fmt.Sprintf("file_%02d.go", i)
		content := fmt.Sprintf("package demo\n\nfunc File%02d() int {\n\treturn %d\n}\n", i, i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "obsolete.go"), []byte("package demo\n\nfunc Obsolete() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dual.go"), []byte("package demo\n\nconst Dual = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "large_data.txt"), []byte(strings.Repeat("line-base-0123456789\n", 4000)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "logo.png"), makeReviewTestPNG(t, color.RGBA{R: 40, G: 120, B: 220, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}

	run("add", ".")
	run("commit", "-m", "chore: seed benchmark fixture")

	// Modify all 20 text files in worktree.
	for i := 1; i <= 20; i++ {
		name := fmt.Sprintf("file_%02d.go", i)
		content := fmt.Sprintf("package demo\n\nfunc File%02d() int {\n\treturn %d\n}\n", i, i+100)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Delete obsolete.go.
	if err := os.Remove(filepath.Join(dir, "obsolete.go")); err != nil {
		t.Fatal(err)
	}
	// Modify image.
	if err := os.WriteFile(filepath.Join(dir, "assets", "logo.png"), makeReviewTestPNG(t, color.RGBA{R: 220, G: 80, B: 60, A: 255}), 0o644); err != nil {
		t.Fatal(err)
	}
	// Modify large file (> 256 KB).
	if err := os.WriteFile(filepath.Join(dir, "large_data.txt"), []byte(strings.Repeat("line-next-0123456789abcdef\n", 12000)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Dual-group file: stage one change, then write another unstaged change.
	if err := os.WriteFile(filepath.Join(dir, "dual.go"), []byte("package demo\n\nconst Dual = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "dual.go")
	if err := os.WriteFile(filepath.Join(dir, "dual.go"), []byte("package demo\n\nconst Dual = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func makeReviewTestPNG(t *testing.T, col color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
