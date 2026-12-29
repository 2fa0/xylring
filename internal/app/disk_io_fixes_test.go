package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDedupeFileHandlerSuppressesMygoFlood(t *testing.T) {
	var fileBuf, stderrBuf bytes.Buffer
	state := &dedupeLogState{}
	fh := &dedupeFileHandler{
		next:     slog.NewTextHandler(&fileBuf, nil),
		interval: 10 * time.Minute,
		maxKeys:  4,
		state:    state,
	}
	sh := slog.NewTextHandler(&stderrBuf, nil)
	logger := slog.New(&splitLogHandler{file: fh, stderr: sh})

	for i := 0; i < 5; i++ {
		logger.Info("mygo: signal read outside binding")
	}
	logger.Info("mygo: another warning")
	logger.Info("normal log message")
	logger.Info("normal log message")

	if got := strings.Count(fileBuf.String(), "mygo: signal read outside binding"); got != 1 {
		t.Fatalf("expected deduplicated mygo line count=1 in file, got %d:\n%s", got, fileBuf.String())
	}
	if got := strings.Count(fileBuf.String(), "mygo: another warning"); got != 1 {
		t.Fatalf("expected distinct mygo warning to be kept, got %d", got)
	}
	if got := strings.Count(fileBuf.String(), "normal log message"); got != 2 {
		t.Fatalf("expected normal logs not to be suppressed, got %d", got)
	}
	if got := strings.Count(stderrBuf.String(), "mygo: signal read outside binding"); got != 5 {
		t.Fatalf("expected stderr to keep all 5 warnings, got %d", got)
	}
}

func TestExpectedGitProbeFailureFiltered(t *testing.T) {
	exit1 := makeExitError(t, 1, nil)
	exit128 := makeExitError(t, 128, nil)
	exit2 := makeExitError(t, 2, nil)

	if !isExpectedGitProbeFailure([]string{"--no-optional-locks", "config", "--get", "user.email"}, exit1, nil) {
		t.Fatal("expected config --get exit 1 to be filtered")
	}
	if !isExpectedGitProbeFailure([]string{"rev-parse", "--abbrev-ref", "@{u}"}, exit128, []byte("fatal: no upstream configured for branch 'main'")) {
		t.Fatal("expected missing upstream rev-parse to be filtered")
	}
	if !isExpectedGitProbeFailure([]string{"cat-file", "-e", ":foo.go"}, exit128, []byte("fatal: path 'foo.go' exists on disk, but not in the index")) {
		t.Fatal("expected untracked cat-file probe to be filtered")
	}
	if isExpectedGitProbeFailure([]string{"config", "--get", "user.email"}, exit1, []byte("error: cannot read config")) {
		t.Fatal("config diagnostics must still be logged")
	}
	if isExpectedGitProbeFailure([]string{"status"}, exit128, []byte("fatal: not a git repository")) {
		t.Fatal("real git failure must still be logged")
	}
	if isExpectedGitProbeFailure([]string{"config", "--get", "user.email"}, exit2, nil) {
		t.Fatal("config exit 2 must still be logged")
	}
	if isExpectedGitProbeFailure([]string{"config", "--get", "user.email"}, &gitUnavailableError{Message: "missing"}, nil) {
		t.Fatal("git unavailable must still be logged")
	}
}

func TestGitFailureLogAllowedEvictsOldest(t *testing.T) {
	gitFailureLog.Lock()
	old := gitFailureLog.last
	gitFailureLog.last = make(map[string]time.Time)
	gitFailureLog.Unlock()
	t.Cleanup(func() {
		gitFailureLog.Lock()
		gitFailureLog.last = old
		gitFailureLog.Unlock()
	})

	if !gitFailureLogAllowed("oldest-key") {
		t.Fatal("expected first call to be allowed")
	}
	for i := 0; i < gitFailureLogMaxKeys; i++ {
		_ = gitFailureLogAllowed("k-" + string(rune('a'+i%26)) + "-" + time.Duration(i).String())
	}
	// The most recent key must remain suppressed instead of getting wiped by clear().
	lastKey := "k-" + string(rune('a'+(gitFailureLogMaxKeys-1)%26)) + "-" + time.Duration(gitFailureLogMaxKeys-1).String()
	if gitFailureLogAllowed(lastKey) {
		t.Fatal("expected recent key to stay rate-limited after eviction")
	}
}

func TestAnnualDeltaCacheMergeAndNoOpSkip(t *testing.T) {
	withTempBoardConfig(t)
	h1, h2 := hashN(10), hashN(11)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		mergeSaveAnnualDeltaCache(map[[20]byte]lineDelta{h1: {added: 3, deleted: 1}})
	}()
	go func() {
		defer wg.Done()
		mergeSaveAnnualDeltaCache(map[[20]byte]lineDelta{h2: {added: 7, deleted: 2}})
	}()
	wg.Wait()

	got := loadAnnualDeltaCache()
	if len(got) != 2 || got[h1] != (lineDelta{added: 3, deleted: 1}) || got[h2] != (lineDelta{added: 7, deleted: 2}) {
		t.Fatalf("concurrent merge lost entries: %+v", got)
	}
	p, err := annualDeltaCachePath()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p, string(filepath.Separator)+appConfigName+string(filepath.Separator)) {
		t.Fatalf("expected canonical config dir %q in path %q", appConfigName, p)
	}
	past := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(p, past, past); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	past = before.ModTime()
	mergeSaveAnnualDeltaCache(map[[20]byte]lineDelta{h1: {added: 3, deleted: 1}})
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(past) {
		t.Fatalf("expected unchanged merge to skip rewriting file, modtime changed from %v to %v", past, info.ModTime())
	}
}

func TestDefaultReviewInboxPathUsesCanonicalConfigDir(t *testing.T) {
	withTempBoardConfig(t)
	p := defaultReviewInboxPath()
	if !strings.Contains(p, string(filepath.Separator)+appConfigName+string(filepath.Separator)) {
		t.Fatalf("expected canonical config dir %q in path %q", appConfigName, p)
	}
}

func TestSessionWriterBackoffDoesNotResetOnNewEdits(t *testing.T) {
	ch := make(chan savedSession, 1)
	results := make(chan error, 1)
	done := make(chan struct{})
	var attempts atomic.Int32
	go func() {
		defer close(done)
		writeSessionQueue(ch, results, func(s savedSession) error {
			attempts.Add(1)
			return errors.New("disk full")
		})
	}()
	ch <- savedSession{Active: "a"}
	// Wait for the initial debounced attempt to fail and enter backoff (1s).
	select {
	case <-results:
	case <-time.After(2 * time.Second):
		t.Fatal("expected initial attempt")
	}
	before := attempts.Load()
	// Sending new edits while retrying must NOT collapse backoff back to 250ms.
	ch <- savedSession{Active: "b"}
	time.Sleep(450 * time.Millisecond)
	if got := attempts.Load(); got != before {
		t.Fatalf("backoff reset on new edit: attempts went from %d to %d", before, got)
	}
	close(ch)
	<-done
	// Closing still attempts one final flush with the latest snapshot.
	if got := attempts.Load(); got <= before {
		t.Fatalf("expected final flush attempt on close, got %d", got)
	}
}

func TestReviewInboxUpdatePreservesLegacyCursors(t *testing.T) {
	withTempBoardConfig(t)
	cfg, err := userConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(cfg, "xylring", "review_inbox.json")
	repo := filepath.Join(cfg, "demo-app")
	if err := updateReviewCursorFile(legacy, repo, "main", "abc"); err != nil {
		t.Fatal(err)
	}
	path := defaultReviewInboxPath()
	if err := updateReviewCursorFile(path, repo, "topic", "def"); err != nil {
		t.Fatal(err)
	}
	got, err := loadReviewCursors(path)
	if err != nil || got[reviewCursorKey(repo, "main")].BaseCommit != "abc" || got[reviewCursorKey(repo, "topic")].BaseCommit != "def" {
		t.Fatalf("unexpected cursors %v, err %v", got, err)
	}
}

func TestDockerNamesSaveFlushesLatestSnapshot(t *testing.T) {
	waitDockerNamesSave()
	withTempBoardConfig(t)
	dockerNames.Lock()
	old := dockerNames.byID
	dockerNames.byID = nil
	dockerNames.Unlock()
	t.Cleanup(func() {
		waitDockerNamesSave()
		dockerNames.Lock()
		dockerNames.byID = old
		dockerNames.Unlock()
	})
	rememberDockerContainer("demo", "web-app")
	rememberDockerContainer("demo", "service-api")
	waitDockerNamesSave()
	data, err := os.ReadFile(dockerNamesPath())
	if err != nil {
		t.Fatal(err)
	}
	var names map[string]string
	if err := json.Unmarshal(data, &names); err != nil || names["demo"] != "service-api" {
		t.Fatalf("saved names = %v, err = %v", names, err)
	}
}
