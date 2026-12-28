package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestStashViewFailureRequiresConfirmation(t *testing.T) {
	for _, confirmed := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchecked", true: "checked"}[confirmed], func(t *testing.T) {
			dir, git := initTestRepo(t)
			path := filepath.Join(dir, "file.txt")
			if err := os.WriteFile(path, []byte("base\n"), 0600); err != nil {
				t.Fatal(err)
			}
			git("add", ".")
			git("commit", "-m", "base")
			if err := os.WriteFile(path, []byte(strings.Repeat("x", (1<<20)+100)), 0600); err != nil {
				t.Fatal(err)
			}
			git("stash", "push", "-m", "large")
			updates := make(chan func(), 32)
			repo := newTab(1, dir)
			a := &app{tabs: []*repoTab{repo}, dispatch: func(f func()) { updates <- f }}
			t.Cleanup(func() { a.closed = true; repo.closed = true; repo.cancel() })
			a.openOperation("Stash", "", "")
			nextDialogUpdate(t, updates)()
			a.op.confirmed = confirmed
			a.runHubAction("查看 Stash", false)
			if a.op.confirmed != confirmed {
				t.Fatal("view changed the user's confirmation")
			}
			nextDialogUpdate(t, updates)()
			if !strings.Contains(a.op.err, "Git 输出超过") || a.op.confirmed {
				t.Fatalf("failed view retained confirmation: %+v", a.op)
			}
			a.runHubAction("删除 Stash", true)
			if a.op.busy || a.op.err != "请先确认再执行" {
				t.Fatal("delete ran without a fresh confirmation")
			}
			entries, err := listStashes(context.Background(), dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("stash was lost: %v %v", entries, err)
			}
			a.op.confirmed = true
			a.runHubAction("删除 Stash", true)
			nextDialogUpdate(t, updates)()
			entries, err = listStashes(context.Background(), dir)
			if err != nil || len(entries) != 0 || a.op.confirmed {
				t.Fatalf("explicit delete failed: %v %v", entries, err)
			}
		})
	}
}

func TestRemoteHubRequiresTagName(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	git("tag", "main")
	git("tag", "release")
	remote := filepath.Join(t.TempDir(), "remote.git")
	git("init", "--bare", remote)
	git("remote", "add", "origin", remote)
	updates := make(chan func(), 32)
	repo := newTab(1, dir)
	repo.branch = "main"
	a := &app{tabs: []*repoTab{repo}, dispatch: func(f func()) { updates <- f }}
	t.Cleanup(func() { a.closed = true; repo.closed = true; repo.cancel() })
	a.openOperation("远程", "", "")
	nextDialogUpdate(t, updates)()
	for _, name := range []string{"", "   "} {
		a.op.refName = name
		a.runHubAction("推送标签", false)
		if a.op.busy || a.op.err != "请填写标签名" {
			t.Fatalf("empty tag input accepted: %+v", a.op)
		}
	}
	if refs := git("ls-remote", "--tags", "origin"); len(refs) != 0 {
		t.Fatalf("unrequested tag pushed: %s", refs)
	}
	a.op.refName = "release"
	a.runHubAction("推送标签", false)
	nextDialogUpdate(t, updates)()
	refs := string(git("ls-remote", "--tags", "origin"))
	if a.op.err != "" || !strings.Contains(refs, "refs/tags/release") || strings.Contains(refs, "refs/tags/main") {
		t.Fatalf("wrong tag pushed: %q, error=%q", refs, a.op.err)
	}
}

func TestSessionRestoresDraftProvenance(t *testing.T) {
	for _, p := range []provenance{{Agent: "Cindy", Model: "exact-model", Attribution: "stamp"}, {}} {
		t.Run(p.Agent, func(t *testing.T) {
			config := t.TempDir()
			old := userConfigDir
			userConfigDir = func() (string, error) { return config, nil }
			defer func() { userConfigDir = old }()
			dir, git := initTestRepo(t)
			git("commit", "--allow-empty", "-m", "base")
			dir, err := filepath.EvalSymlinks(dir)
			if err != nil {
				t.Fatal(err)
			}
			repo := newTab(1, dir)
			repo.commitMsg = "draft\n\nAI-Agent: old\nAI-Model: old-model"
			repo.commitAmend = true
			a := &app{tabs: []*repoTab{repo}, persist: true, sessionReady: true}
			a.queueSession()
			previous := a.lastSession
			repo.commitProv, repo.commitProvEdited = p, true
			a.queueSession()
			if a.lastSession == previous {
				t.Fatal("provenance-only edit did not queue a snapshot")
			}
			close(a.sessionWrites)
			<-a.sessionDone
			updates := make(chan func(), 32)
			restored := &app{dispatch: func(f func()) { updates <- f }}
			t.Cleanup(func() {
				restored.closed = true
				for _, tab := range restored.tabs {
					tab.closed = true
					tab.cancel()
				}
			})
			restored.restoreSessionWithRepos(true)
			nextDialogUpdate(t, updates)()
			if len(restored.tabs) != 1 {
				t.Fatal("draft repository not restored")
			}
			got := restored.tabs[0]
			if got.commitMsg != repo.commitMsg || !got.commitAmend || got.commitProv != p || !got.commitProvEdited {
				t.Fatalf("draft provenance lost: %+v edited=%t", got.commitProv, got.commitProvEdited)
			}
			msg, err := applyProvenanceTrailers(context.Background(), dir, got.commitMsg, got.commitProv)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := messageProvenance(context.Background(), dir, msg)
			if err != nil || parsed.Agent != p.Agent || parsed.Model != p.Model || parsed.Attribution != p.Attribution {
				t.Fatalf("restored draft changed attribution: %+v %v", parsed, err)
			}
		})
	}
}

func TestAmendLoadRespectsProvenanceEdits(t *testing.T) {
	for _, edit := range []string{"none", "clear", "replace"} {
		t.Run(edit, func(t *testing.T) {
			dir, git := initTestRepo(t)
			git("commit", "--allow-empty", "-m", "original\n\nAI-Agent: Cindy\nAI-Model: exact-model")
			head, err := resolveCommit(context.Background(), dir, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			repo := newTab(1, dir)
			repo.head, repo.commitAmend = head, true
			updates := make(chan func(), 8)
			a := &app{dispatch: func(f func()) { updates <- f }}
			a.loadAmendMessage(repo)
			want := provenance{Agent: "Cindy", Model: "exact-model"}
			switch edit {
			case "clear":
				repo.commitProvEdited = true
				want = provenance{}
			case "replace":
				repo.commitProv = provenance{Agent: "Other", Model: "other-model"}
				repo.commitProvEdited = true
				want = repo.commitProv
			}
			nextDialogUpdate(t, updates)()
			if repo.commitProv != want {
				t.Fatalf("amend overwrote user edit: %+v, want %+v", repo.commitProv, want)
			}
		})
	}
}

func TestImageCacheCountsSharedImagesAndRestoresSnapshot(t *testing.T) {
	data := makeTestPNG(64, 48)
	info, err := decodeImageInfo(data, "image.png")
	if err != nil {
		t.Fatal(err)
	}
	repo := newTab(1, "/unused")
	snapshot := &fileDiffTab{file: fileChange{path: "image.png"}, fullFile: true, fullImage: info}
	repo.fileTabs = []*fileDiffTab{snapshot}
	want := int64(len(data) + 64*48*4)
	if got := repo.cachedBytes(); got != want {
		t.Fatalf("image budget = %d, want %d", got, want)
	}
	repo.imageDiff = &imageDiff{old: info, new: info}
	repo.diffSource = &fileDiffSource{old: data, new: data}
	repo.historyBack = &historyLocation{imageDiff: repo.imageDiff, source: repo.diffSource}
	if got := repo.cachedBytes(); got != want {
		t.Fatalf("shared image counted twice: %d, want %d", got, want)
	}
	repo.imageDiff, repo.diffSource, repo.historyBack = nil, nil, nil
	active := newTab(2, "/active")
	updates := make(chan func(), 16)
	a := &app{tabs: []*repoTab{repo, active}, active: 1, dispatch: func(f func()) { updates <- f }}
	t.Cleanup(func() { a.closeAllFileTabs(repo) })
	// Use the shared budget with a small real image to avoid large allocations.
	repo.historyBytes = historyMemoryStep
	a.trimInactiveHistory()
	waitUpdates(t, updates, func() bool { return snapshot.evicted })
	if snapshot.fullImage != nil || snapshot.backing == "" || repo.cachedBytes() != historyMemoryStep {
		t.Fatal("inactive image did not spill")
	}
	a.active, repo.contentTab = 0, 1
	a.restoreFileTab(repo, snapshot)
	waitUpdates(t, updates, func() bool { return snapshot.fullImage != nil })
	if snapshot.fullImage.width != 64 || snapshot.fullImage.height != 48 || string(snapshot.fullImage.data) != string(data) {
		t.Fatal("restored image differs from snapshot")
	}
	backing := snapshot.backing
	a.closeFileTab(repo, 0)
	if _, err := os.Stat(backing); !os.IsNotExist(err) {
		t.Fatalf("image snapshot not cleaned up: %v", err)
	}
}

func TestTreeEmptyStateClearsActualFilter(t *testing.T) {
	repo := newTab(1, "/unused")
	repo.compareFiles = []fileChange{{path: "a.go"}}
	repo.setFileFilter("absent")
	a := &app{}
	tt := ui.NewTester(func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { a.fileTreeList(repo) })
	}, 500, 400)
	defer retireTester(tt)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if repo.fileFilter != "" || !tt.HasText("a.go") || tt.HasText("无匹配文件") {
		t.Fatalf("filter not cleared: %q, visible=%q", repo.fileFilter, tt.Texts())
	}
}

func TestHumanStampAppliesWithoutAIFields(t *testing.T) {
	for _, agent := range []string{"human", " HUMAN "} {
		t.Run(agent, func(t *testing.T) {
			dir, git := ringTestRepo(t)
			ctx := context.Background()
			if err := installRingHook(ctx, dir); err != nil {
				t.Fatal(err)
			}
			if err := installProvenanceHook(ctx, dir, "commit-msg", strictHookMarker, strictRingScript); err != nil {
				t.Fatal(err)
			}
			if err := writeStamp(ctx, dir, ringStamp{p: provenance{Agent: agent}, expires: time.Now().Add(time.Minute).Unix(), once: true}); err != nil {
				t.Fatal(err)
			}
			git("commit", "--allow-empty", "-m", "manual sample")
			p, err := messageProvenance(ctx, dir, string(git("log", "-1", "--format=%B")))
			if err != nil || p.Agent != "human" || p.Model != "" || p.Attribution != "" {
				t.Fatalf("invalid human attribution: %+v %v", p, err)
			}
			s, err := readStamp(ctx, dir)
			if err != nil || s.p.Agent != "" {
				t.Fatalf("single-use human stamp retained: %+v %v", s, err)
			}
		})
	}
}

func TestFullFilePreviewShowsReadFailures(t *testing.T) {
	for _, test := range []struct{ name, path, rev, content, notice string }{
		{"oversized", "large.txt", "worktree", strings.Repeat("x", maxDiffBytes+1), "文件过大"},
		{"binary", "data.bin", "worktree", "\x00binary", "二进制文件"},
		{"invalid revision", "file.txt", "invalid-revision", "text", "invalid"},
		{"empty text", "empty.txt", "worktree", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, git := initTestRepo(t)
			git("commit", "--allow-empty", "-m", "base")
			if err := os.WriteFile(filepath.Join(dir, test.path), []byte(test.content), 0600); err != nil {
				t.Fatal(err)
			}
			repo := newTab(1, dir)
			updates := make(chan func(), 16)
			a := &app{tabs: []*repoTab{repo}, dispatch: func(f func()) { updates <- f }}
			a.openFullFileTab(repo, test.path, test.rev, "version")
			nextDialogUpdate(t, updates)()
			tab := repo.fileTabs[0]
			tt := ui.NewTester(func() { a.fullFileTabPane(repo, tab) }, 800, 600)
			defer retireTester(tt)
			tt.Frame()
			tt.Frame()
			if test.notice == "" {
				if tab.note != "" || tab.fullContent.Buffer == nil {
					t.Fatal("valid empty file was treated as a read failure")
				}
			} else if tab.fullContent.Buffer != nil || !strings.Contains(tab.note, test.notice) || !tt.HasText(tab.note) {
				t.Fatalf("read failure hidden: %q, visible=%q", tab.note, tt.Texts())
			}
		})
	}
}

func TestRestoredSelectedFileClickOpensDiff(t *testing.T) {
	for _, view := range []struct {
		name     string
		fileView int
	}{
		{"list", 0},
		{"tree", 1},
	} {
		t.Run(view.name, func(t *testing.T) {
			tab := graphTabForWrite()
			tab.inspecting = tab.head
			tab.compareFiles = []fileChange{{status: "M", path: "only.go"}}
			tab.fileSel = 0
			tab.diffOpen = false
			tab.diffNote = "已加载"
			a := &app{tabs: []*repoTab{tab}, fileView: view.fileView, dispatch: func(func()) {}}
			tt := ui.NewTester(a.view, 1100, 720)
			defer retireTester(tt)
			tt.Frame()
			if err := tt.Click(tab.compareFiles[0].label()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tab.diffOpen || tab.fileSel != 0 {
				t.Fatalf("clicking restored selected file did not open diff: diffOpen=%v fileSel=%d", tab.diffOpen, tab.fileSel)
			}
		})
	}
}

func TestDiffLoadingAndErrorKeepBackToGraphHeader(t *testing.T) {
	for _, tc := range []struct {
		name    string
		loading bool
		errMsg  string
	}{
		{"loading", true, ""},
		{"error", false, "读取提交差异失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tab := graphTabForWrite()
			tab.inspecting = tab.head
			tab.diffOpen = true
			tab.compareLoading = tc.loading
			tab.compareErr = tc.errMsg
			a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
			tt := ui.NewTester(a.view, 1100, 720)
			defer retireTester(tt)
			tt.Frame()
			if err := tt.Click("关闭详情"); err != nil {
				t.Fatalf("missing close-diff button in %s state: %v", tc.name, err)
			}
			tt.Frame()
			if tab.diffOpen {
				t.Fatalf("expected close-diff button to exit diff review in %s state", tc.name)
			}
		})
	}
}

func TestRightInspectorDoubleClickOpensFileTabAndFocusesList(t *testing.T) {
	for _, view := range []struct {
		name     string
		fileView int
	}{
		{"list", 0},
		{"tree", 1},
	} {
		t.Run(view.name+"/double-click", func(t *testing.T) {
			tab := graphTabForWrite()
			tab.inspecting = tab.head
			tab.compareFiles = []fileChange{
				{status: "M", path: "a.go"},
				{status: "M", path: "b.go"},
			}
			tab.fileSel = -1
			tab.diffOpen = false
			tab.diffNote = "已加载"
			a := &app{tabs: []*repoTab{tab}, fileView: view.fileView, dispatch: func(func()) {}}
			tt := ui.NewTester(a.view, 1200, 720)
			defer retireTester(tt)
			tt.Frame()
			r, ok := tt.Find(tab.compareFiles[0].label())
			if !ok {
				t.Fatal("missing file row in right inspector")
			}
			cx, cy := r.X+r.W/2, r.Y+r.H/2
			point := ui.Point{X: cx, Y: cy}
			tt.ClickAt(point)
			tt.PressButton(point, 0, 2)
			tt.ReleaseButton(point, 0)
			tt.Frame()
			if len(tab.fileTabs) != 1 && tab.pendingFileTabKey == "" {
				t.Fatalf("double-click from right inspector did not open/queue file tab: tabs=%d pending=%q", len(tab.fileTabs), tab.pendingFileTabKey)
			}
		})

		t.Run(view.name+"/arrow-focus", func(t *testing.T) {
			tab := graphTabForWrite()
			tab.inspecting = tab.head
			tab.compareFiles = []fileChange{
				{status: "M", path: "a.go"},
				{status: "M", path: "b.go"},
			}
			tab.fileSel = -1
			tab.diffOpen = false
			tab.diffNote = "已加载"
			a := &app{tabs: []*repoTab{tab}, fileView: view.fileView, dispatch: func(func()) {}}
			tt := ui.NewTester(a.view, 1200, 720)
			defer retireTester(tt)
			tt.Frame()
			if err := tt.Click(tab.compareFiles[0].label()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tab.diffOpen || tab.fileSel != 0 {
				t.Fatalf("expected diff review on file 0, got diffOpen=%v fileSel=%d", tab.diffOpen, tab.fileSel)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if tab.fileSel != 1 {
				t.Fatalf("arrow down after entering diff review did not move selection: fileSel=%d", tab.fileSel)
			}
		})
	}
}

func TestGlobalSearchShortcutsExitDiffReview(t *testing.T) {
	t.Run("cmd-k-command-palette", func(t *testing.T) {
		tab := graphTabForWrite()
		tab.inspecting = tab.head
		tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
		tab.fileSel = 0
		tab.diffOpen = true
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(a.view, 900, 700)
		defer retireTester(tt)
		tt.Frame()
		tt.Key(commandModifier(), ui.KeyK)
		tt.Frame()
		if !a.ensureCommandPalette().open.Peek() {
			t.Fatal("cmd-k did not open command palette")
		}
	})
	t.Run("cmd-p-quick-open", func(t *testing.T) {
		tab := graphTabForWrite()
		tab.inspecting = tab.head
		tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
		tab.fileSel = 0
		tab.diffOpen = true
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(a.view, 900, 700)
		defer retireTester(tt)
		tt.Frame()
		tt.Key(commandModifier(), ui.KeyP)
		tt.Frame()
		if !a.ensureQuickOpen().open.Peek() {
			t.Fatal("cmd-p did not open quick-open file jump")
		}
	})
	t.Run("cmd-f-no-diff", func(t *testing.T) {
		tab := graphTabForWrite()
		tab.inspecting = tab.head
		tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
		tab.fileSel = 0
		tab.diffOpen = true
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(a.view, 900, 700)
		defer retireTester(tt)
		tt.Frame()
		tt.Key(commandModifier(), ui.KeyF)
		tt.Frame()
		if tab.diffOpen {
			t.Fatal("cmd-f-no-diff did not exit diff review")
		}
		if !tab.searchSuggestOpen {
			t.Fatal("cmd-f-no-diff did not open search suggestions")
		}
		if _, ok := tt.Find("搜索提交、代码、分支、作者或路径"); !ok {
			t.Fatal("cmd-f-no-diff did not reveal search input in graph toolbar")
		}
		tt.Type("abc")
		tt.Frame()
		if tab.searchText != "abc" {
			t.Fatalf("cmd-f-no-diff did not focus search input: searchText=%q", tab.searchText)
		}
	})
}

func TestConflictOperationBannerStaysVisibleInDiffReview(t *testing.T) {
	for _, maximized := range []bool{false, true} {
		name := "normal"
		if maximized {
			name = "maximized"
		}
		t.Run(name, func(t *testing.T) {
			tab := graphTabForWrite()
			tab.worktree = true
			tab.operation = "merge"
			tab.compareFiles = []fileChange{{status: "U", path: "conflict.go", extra: "冲突"}}
			tab.fileSel = 0
			tab.diffOpen = true
			tab.diffMaximized = maximized
			tab.diffNote = "冲突内容"
			a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
			tt := ui.NewTester(a.view, 1100, 720)
			defer retireTester(tt)
			tt.Frame()
			if !tt.HasText("继续操作") || !tt.HasText("中止操作") {
				t.Fatalf("operation banner missing in %s diff review: %q", name, tt.Texts())
			}
		})
	}
}

func TestDoubleClickAThenClickBDoesNotOpenBTab(t *testing.T) {
	for _, view := range []struct {
		name     string
		fileView int
	}{
		{"list", 0},
		{"tree", 1},
	} {
		t.Run(view.name, func(t *testing.T) {
			dir, git := initTestRepo(t)
			if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\nfunc a() {}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package main\nfunc b() {}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			git("add", ".")
			git("commit", "-m", "add a and b")
			head, err := resolveCommit(context.Background(), dir, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			updates := make(chan func(), 64)
			tab := newTab(1, dir)
			tab.loaded = true
			tab.branch = "main"
			tab.head = head
			tab.commits = []commit{{hash: head, author: "Ada", subject: "add a and b", when: 1700000000}}
			tab.graph.add(&tab.commits[0])
			tab.inspecting = head
			tab.diffTo = head
			tab.compareFiles = []fileChange{
				{status: "A", path: "a.go"},
				{status: "A", path: "b.go"},
			}
			a := &app{tabs: []*repoTab{tab}, fileView: view.fileView, dispatch: func(fn func()) { updates <- fn }}
			t.Cleanup(func() { a.closed = true; tab.closed = true; tab.cancel() })
			tt := ui.NewTester(a.view, 1200, 720)
			defer retireTester(tt)
			tt.Frame()

			rA, ok := tt.Find(tab.compareFiles[0].label())
			if !ok {
				t.Fatal("missing a.go in right inspector")
			}
			// Double-click A (A's diff load starts async, open tab request is queued):
			// the first press records the row, the second is the double click.
			tt.ClickAt(ui.Point{X: rA.X + rA.W/2, Y: rA.Y + rA.H/2})
			tt.PressButton(ui.Point{X: rA.X + rA.W/2, Y: rA.Y + rA.H/2}, 0, 2)
			tt.ReleaseButton(ui.Point{X: rA.X + rA.W/2, Y: rA.Y + rA.H/2}, 0)
			tt.Frame()
			if !tab.diffLoading || tab.pendingFileTabKey != tab.compareFiles[0].rowKey() {
				t.Fatalf("expected pending file tab for a.go while loading, got loading=%v pending=%q", tab.diffLoading, tab.pendingFileTabKey)
			}
			// Quickly single-click B before A finishes loading.
			if err := tt.Click(tab.compareFiles[1].label()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			// Drain all async diff completions.
			waitUpdates(t, updates, func() bool { return !tab.diffLoading })
			tt.Frame()
			if len(tab.fileTabs) != 0 || tab.contentTab != 0 {
				t.Fatalf("switching preview to B wrongly opened a new tab: tabs=%d contentTab=%d", len(tab.fileTabs), tab.contentTab)
			}
			if tab.fileSel != 1 {
				t.Fatalf("expected preview to stay on B (fileSel=1), got %d", tab.fileSel)
			}

			// Positive check: double-clicking A and letting it finish opens A's tab.
			a.exitInspectDiff(tab)
			tt.Frame()
			rA, ok = tt.Find(tab.compareFiles[0].label())
			if !ok {
				t.Fatal("missing a.go after returning to right inspector")
			}
			tt.ClickAt(ui.Point{X: rA.X + rA.W/2, Y: rA.Y + rA.H/2})
			tt.PressButton(ui.Point{X: rA.X + rA.W/2, Y: rA.Y + rA.H/2}, 0, 2)
			tt.ReleaseButton(ui.Point{X: rA.X + rA.W/2, Y: rA.Y + rA.H/2}, 0)
			tt.Frame()
			waitUpdates(t, updates, func() bool { return !tab.diffLoading })
			tt.Frame()
			if len(tab.fileTabs) != 1 || tab.contentTab != 1 || tab.fileTabs[0].file.path != "a.go" {
				t.Fatalf("expected A to open in new tab after async load: tabs=%d contentTab=%d", len(tab.fileTabs), tab.contentTab)
			}
		})
	}
}

func TestRightInspectorDoubleClickEdgeCases(t *testing.T) {
	t.Run("independent-double-click-in-diff-does-not-reopen-file", func(t *testing.T) {
		tab := graphTabForWrite()
		tab.inspecting = tab.head
		tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
		tab.fileSel = -1
		tab.diffOpen = false
		tab.diffNote = "已加载"
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(a.view, 1200, 720)
		defer retireTester(tt)
		tt.Frame()
		r, ok := tt.Find(tab.compareFiles[0].label())
		if !ok {
			t.Fatal("missing a.go")
		}
		// Click 1 in right inspector enters diff review.
		tt.ClickAt(ui.Point{X: r.X + 20, Y: r.Y + r.H/2})
		tt.Frame()
		if !tab.diffOpen {
			t.Fatal("expected diff review to open")
		}
		// Move ~30px horizontally inside old row rect and perform a brand-new double-click sequence (Clicks=1 then Clicks=2).
		a.handleRightInspectorDoubleClick(ui.InputEvent{
			Kind: ui.InputPointerDown, Button: 0, Clicks: 1, X: r.X + 50, Y: r.Y + r.H/2,
		})
		a.handleRightInspectorDoubleClick(ui.InputEvent{
			Kind: ui.InputPointerDown, Button: 0, Clicks: 2, X: r.X + 50, Y: r.Y + r.H/2,
		})
		if len(tab.fileTabs) != 0 || tab.pendingFileTabKey != "" {
			t.Fatalf("independent double-click in diff pane wrongly opened file tab: tabs=%d pending=%q", len(tab.fileTabs), tab.pendingFileTabKey)
		}
	})

	t.Run("slow-platform-double-click-700ms-still-opens-file", func(t *testing.T) {
		tab := graphTabForWrite()
		tab.inspecting = tab.head
		tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
		tab.fileSel = -1
		tab.diffOpen = false
		tab.diffNote = "已加载"
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(a.view, 1200, 720)
		defer retireTester(tt)
		tt.Frame()
		r, ok := tt.Find(tab.compareFiles[0].label())
		if !ok {
			t.Fatal("missing a.go")
		}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		tt.ClickAt(ui.Point{X: cx, Y: cy})
		tt.Frame()
		tab.diffLoading = false
		tab.diffNote = "已加载"
		// Platform recognizes a slow double-click 700ms later (Clicks=2).
		tt.Advance(700 * time.Millisecond)
		a.handleRightInspectorDoubleClick(ui.InputEvent{
			Kind: ui.InputPointerDown, Button: 0, Clicks: 2, X: cx, Y: cy,
		})
		if len(tab.fileTabs) != 1 || tab.fileTabs[0].file.path != "a.go" {
			t.Fatalf("slow platform double-click (700ms) was dropped: tabs=%d pending=%q", len(tab.fileTabs), tab.pendingFileTabKey)
		}
	})
}

func TestDiffMaximizeWidensDiffAndRestoresCustomRightWidth(t *testing.T) {
	tab := graphTabForWrite()
	tab.inspecting = tab.head
	tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
	tab.fileSel = 0
	tab.diffOpen = true
	tab.diffNote = "内容"
	tab.inspectSplit = 410
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1200, 720)
	defer retireTester(tt)
	tt.Frame()

	maxBtnBefore, ok := tt.AccessByRole(ui.RoleButton, "放大阅读")
	if !ok {
		t.Fatal("missing 放大阅读 button")
	}
	filterBefore, ok := tt.AccessByRole(ui.RoleTextField, "过滤文件")
	if !ok {
		t.Fatal("missing 过滤文件 field before maximize")
	}

	if err := tt.Click("放大阅读"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	restoreBtn, ok := tt.AccessByRole(ui.RoleButton, "还原布局")
	if !ok {
		t.Fatal("missing 还原布局 button")
	}
	if restoreBtn.Bounds.X <= maxBtnBefore.Bounds.X+300 {
		t.Fatalf("expected diff header to widen by ~410px, before.X=%v after.X=%v", maxBtnBefore.Bounds.X, restoreBtn.Bounds.X)
	}

	if err := tt.Click("还原布局"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	filterAfter, ok := tt.AccessByRole(ui.RoleTextField, "过滤文件")
	if !ok {
		t.Fatal("missing 过滤文件 field after restore")
	}
	if tab.inspectSplit != 410 {
		t.Fatalf("expected custom inspectSplit=410 preserved, got %v", tab.inspectSplit)
	}
	if diff := filterAfter.Bounds.W - filterBefore.Bounds.W; diff < -1 || diff > 1 {
		t.Fatalf("right pane width changed after restore: before=%v after=%v", filterBefore.Bounds.W, filterAfter.Bounds.W)
	}
}

func TestStepInspectFileSkipsCollapsedDirs(t *testing.T) {
	tab := graphTabForWrite()
	tab.inspecting = tab.head
	tab.compareFiles = []fileChange{
		{status: "M", path: "a.go"},
		{status: "M", path: "sub/hidden.go"},
		{status: "M", path: "z.go"},
	}
	tab.fileSel = 0
	tab.diffOpen = true
	tab.diffNote = "内容"
	a := &app{tabs: []*repoTab{tab}, fileView: 1, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1200, 720)
	defer retireTester(tt)
	tt.Frame()

	tree := tab.prepareFileTree()
	if !tab.fileOutline.Open.Has("sub/") {
		t.Fatal("expected sub/ to start expanded")
	}
	tab.fileOutline.Open.Delete("sub/")
	tt.Frame()

	if !a.stepInspectFile(tab, 1) {
		t.Fatal("expected stepInspectFile to advance to z.go")
	}
	if tab.fileSel != 2 {
		t.Fatalf("expected fileSel=2 (z.go) skipping collapsed sub/, got %d (%s)", tab.fileSel, tab.compareFiles[tab.fileSel].path)
	}
	row := tree.rowOf(tab.compareFiles[tab.fileSel].treeKey(tab.groupedFileSides()), tab.fileOutline.Open)
	if row < 0 {
		t.Fatalf("expected selected file to be visible in tree, got row=%d", row)
	}
}

func TestStepInspectFileListModeScrollsIntoView(t *testing.T) {
	tab := graphTabForWrite()
	tab.inspecting = tab.head
	files := make([]fileChange, 35)
	for i := range files {
		files[i] = fileChange{status: "M", path: fmt.Sprintf("file_%02d.go", i)}
	}
	tab.compareFiles = files
	tab.fileSel = 0
	tab.diffOpen = true
	tab.diffNote = "内容"
	a := &app{tabs: []*repoTab{tab}, fileView: 0, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1200, 500)
	defer retireTester(tt)
	tt.Frame()

	first0, last0 := tab.fileList.Visible()
	if first0 != 0 || last0 >= 25 {
		t.Fatalf("expected initial visible range starting at 0 before row 25, got [%d, %d]", first0, last0)
	}
	for i := 0; i < 25; i++ {
		if !a.stepInspectFile(tab, 1) {
			t.Fatalf("stepInspectFile failed at step %d", i)
		}
	}
	tt.Frame()
	if tab.fileSel != 25 {
		t.Fatalf("expected fileSel=25, got %d", tab.fileSel)
	}
	first, last := tab.fileList.Visible()
	if first == 0 || 25 < first || 25 > last {
		t.Fatalf("expected fileList to scroll row 25 into view, got visible [%d, %d]", first, last)
	}
}
