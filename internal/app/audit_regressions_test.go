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

func TestImageCacheCountsSharedImages(t *testing.T) {
	data := makeTestPNG(64, 48)
	info, err := decodeImageInfo(data, "image.png")
	if err != nil {
		t.Fatal(err)
	}
	repo := newTab(1, "/unused")
	repo.imageDiff = &imageDiff{old: info, new: info}
	repo.diffSource = &fileDiffSource{old: data, new: data}
	repo.historyBack = &historyLocation{imageDiff: repo.imageDiff, source: repo.diffSource}
	want := int64(len(data) + 64*48*4)
	if got := repo.cachedBytes(); got != want {
		t.Fatalf("shared image counted twice: %d, want %d", got, want)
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
			a.openReviewFileAtLine(repo, test.path, test.rev, "version", 0)
			waitUpdates(t, updates, func() bool { return !repo.reader.loading })
			tt := ui.NewTester(func() { a.reviewScreen(repo) }, 800, 600)
			defer retireTester(tt)
			tt.Frame()
			tt.Frame()
			if test.notice == "" {
				if repo.reader.note != "" || repo.reader.errText != "" || repo.reader.sourceState.Buffer == nil {
					t.Fatalf("valid empty file was treated as a read failure: note=%q err=%q", repo.reader.note, repo.reader.errText)
				}
			} else {
				combined := repo.reader.note + " " + repo.reader.errText
				if repo.reader.sourceState.Buffer != nil || !strings.Contains(combined, test.notice) {
					t.Fatalf("read failure hidden: combined=%q, visible=%q", combined, tt.Texts())
				}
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
			if tab.nav.mode != workspaceModeReview || tab.fileSel != 0 {
				t.Fatalf("clicking restored selected file did not open review mode: mode=%v fileSel=%d", tab.nav.mode, tab.fileSel)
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
			tt.Frame()
			if tab.nav.mode != workspaceModeReview {
				t.Fatalf("clicking file from right inspector did not enter review mode: mode=%v", tab.nav.mode)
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
			if tab.nav.mode != workspaceModeReview || tab.fileSel != 0 {
				t.Fatalf("expected review mode on file 0, got mode=%v fileSel=%d", tab.nav.mode, tab.fileSel)
			}
			tt.Key(0, ui.KeyDown)
			tt.Frame()
			if tab.fileSel != 1 {
				t.Fatalf("arrow down after entering review mode did not move selection: fileSel=%d", tab.fileSel)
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
	t.Run("cmd-f-timeline-search", func(t *testing.T) {
		tab := graphTabForWrite()
		tab.inspecting = tab.head
		tab.compareFiles = []fileChange{{status: "M", path: "a.go"}}
		tab.fileSel = 0
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(a.view, 900, 700)
		defer retireTester(tt)
		tt.Frame()
		tt.Key(commandModifier(), ui.KeyF)
		tt.Frame()
		if !tab.searchSuggestOpen {
			t.Fatal("cmd-f did not open search suggestions")
		}
		if _, ok := tt.Find("搜索提交、代码、分支、作者或路径"); !ok {
			t.Fatal("cmd-f did not reveal search input in graph toolbar")
		}
		tt.Type("abc")
		tt.Frame()
		if tab.searchText != "abc" {
			t.Fatalf("cmd-f did not focus search input: searchText=%q", tab.searchText)
		}
	})
}

func TestConflictOperationBannerStaysVisibleInDiffReview(t *testing.T) {
	tab := graphTabForWrite()
	tab.worktree = true
	tab.operation = "merge"
	tab.compareFiles = []fileChange{{status: "U", path: "conflict.go", extra: "冲突"}}
	tab.fileSel = 0
	tab.nav.pushReview(
		reviewSource{kind: reviewSourceWorktree},
		reviewFileTarget{path: "conflict.go", view: reviewViewDiff},
		reviewReadingPos{},
		nil,
	)
	tab.reader.note = "冲突内容"
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	tt.Frame()
	if !tt.HasText("继续操作") || !tt.HasText("中止操作") {
		t.Fatalf("operation banner missing in review mode: %q", tt.Texts())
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
