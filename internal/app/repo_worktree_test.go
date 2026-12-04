package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// worktreeDump 是解析结果的快照形式：字段按固定顺序排，一行为一个工作树。
func worktreeDump(list []repoWorktree) string {
	var b strings.Builder
	for _, wt := range list {
		fmt.Fprintf(&b, "path=%s branch=%q head=%s detached=%v locked=%q prunable=%q bare=%v\n",
			wt.path, wt.branch, shortHash(wt.head), wt.detached, wt.locked, wt.prunable, wt.bare)
	}
	return b.String()
}

func TestParseWorktreeList(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	// 路径先过 canonicalRepoDir：Windows 会补盘符，分隔符也换成 \。
	path := func(p string) string { return "path=" + canonicalRepoDir(p) }
	line := func(p, branch, head, detached, locked, prunable, bare string) string {
		return path(p) + " branch=" + branch + " head=" + head + " detached=" + detached +
			" locked=" + locked + " prunable=" + prunable + " bare=" + bare + "\n"
	}
	plain := func(p, branch string) string {
		return line(p, strconv.Quote(branch), "0123456", "false", `""`, `""`, "false")
	}
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "普通",
			raw:  "worktree /repo/main\x00HEAD " + sha + "\x00branch refs/heads/main\x00\x00",
			want: plain("/repo/main", "main"),
		},
		{
			name: "分离头指针",
			raw:  "worktree /repo/main\x00HEAD " + sha + "\x00detached\x00\x00",
			want: line("/repo/main", `""`, "0123456", "true", `""`, `""`, "false"),
		},
		{
			name: "锁定（带与不带原因）",
			raw: "worktree /repo/main\x00HEAD " + sha + "\x00branch refs/heads/main\x00\x00" +
				"worktree /repo/locked\x00HEAD " + sha + "\x00branch refs/heads/side\x00locked\x00\x00" +
				"worktree /repo/reasoned\x00HEAD " + sha + "\x00branch refs/heads/other\x00locked user asked\x00\x00",
			want: plain("/repo/main", "main") +
				line("/repo/locked", `"side"`, "0123456", "false", `"locked"`, `""`, "false") +
				line("/repo/reasoned", `"other"`, "0123456", "false", `"user asked"`, `""`, "false"),
		},
		{
			name: "可清理",
			raw:  "worktree /repo/main\x00HEAD " + sha + "\x00branch refs/heads/main\x00\x00worktree /repo/gone\x00HEAD " + sha + "\x00branch refs/heads/side\x00prunable gitdir file points to non-existent location\x00\x00",
			want: plain("/repo/main", "main") +
				line("/repo/gone", `"side"`, "0123456", "false", `""`, `"gitdir file points to non-existent location"`, "false"),
		},
		{name: "空输出", raw: "", want: ""},
		{
			name: "含空格路径",
			raw:  "worktree /repo/my project\x00HEAD " + sha + "\x00branch refs/heads/feature branch\x00\x00worktree /repo/my project-wt\x00HEAD " + sha + "\x00detached\x00locked\x00\x00",
			want: plain("/repo/my project", "feature branch") +
				line("/repo/my project-wt", `""`, "0123456", "true", `"locked"`, `""`, "false"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := worktreeDump(parseWorktreeListForRepo("", []byte(tc.raw))); got != tc.want {
				t.Fatalf("parseWorktreeList:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestWorktreeListExcludesMainWorktree(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "first")
	side := filepath.Join(t.TempDir(), "side checkout")
	git("worktree", "add", side, "-b", "side")

	ctx := context.Background()
	list, err := listWorktrees(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].branch != "side" {
		t.Fatalf("linked worktrees = %+v", list)
	}
	if list[0].path != canonicalRepoDir(side) {
		t.Fatalf("path=%q want %q", list[0].path, canonicalRepoDir(side))
	}

	// 从工作树里读也一样：主工作树排第一条，不进子行。
	fromSide, err := listWorktrees(ctx, side)
	if err != nil {
		t.Fatal(err)
	}
	for _, wt := range fromSide {
		if wt.path == canonicalRepoDir(dir) || wt.path == canonicalRepoDir(side) {
			t.Fatalf("main or own worktree left in %+v", fromSide)
		}
	}

	// 侧栏里该仓库下正好多一行，主工作树不再单独出现。
	a := &app{}
	tab := newTab(1, dir)
	tab.loaded, tab.worktrees = true, list
	a.tabs = []*repoTab{tab}
	rows := a.sidebarRows(a.repoItems())
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].path != dir || rows[0].worktree != nil {
		t.Fatalf("first row = %+v", rows[0])
	}
	if rows[1].worktree == nil || rows[1].path != canonicalRepoDir(side) {
		t.Fatalf("child row = %+v", rows[1])
	}
	if label := worktreeRowLabel(*rows[1].worktree); label != "side" {
		t.Fatalf("child label = %q", label)
	}
}

func TestPruneAndRemoveWorktree(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "first")
	ctx := context.Background()

	// 1. 删除目录后变为 prunable，pruneWorktreeRecord 只清理指定记录，不影响同仓库其他失效记录。
	gone := filepath.Join(t.TempDir(), "gone-wt")
	goneOther := filepath.Join(t.TempDir(), "gone-wt-other")
	git("worktree", "add", gone, "-b", "gone-branch")
	git("worktree", "add", goneOther, "-b", "gone-other")
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(goneOther); err != nil {
		t.Fatal(err)
	}
	list, err := listWorktrees(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].prunable == "" || list[1].prunable == "" {
		t.Fatalf("expected 2 prunable worktrees, got %+v", list)
	}
	if err := pruneWorktreeRecord(ctx, dir, gone, false); err != nil {
		t.Fatalf("pruneWorktreeRecord: %v", err)
	}
	list, err = listWorktrees(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !sameWorktreePath(list[0].path, goneOther) {
		t.Fatalf("expected only goneOther left after single-record prune, got %+v", list)
	}
	if err := pruneWorktreeRecord(ctx, dir, goneOther, false); err != nil {
		t.Fatalf("pruneWorktreeRecord second: %v", err)
	}
	list, err = listWorktrees(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 worktrees after pruning second, got %+v", list)
	}

	// 2. 活跃工作树预检：干净且已合并 -> 脏 -> 强制移除。
	active := filepath.Join(t.TempDir(), "active-wt")
	git("worktree", "add", active, "-b", "active-branch")
	list, err = listWorktrees(ctx, dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("list active: %v %+v", err, list)
	}
	_, check := inspectWorktreeRemoval(ctx, dir, list[0])
	if check.dirty || check.ignored || check.unmerged || check.submodule || check.locked != "" || check.err != "" {
		t.Fatalf("expected clean check, got %+v", check)
	}
	if err := os.WriteFile(filepath.Join(active, "untracked.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, check = inspectWorktreeRemoval(ctx, dir, list[0])
	if !check.dirty {
		t.Fatalf("expected dirty check, got %+v", check)
	}
	if err := removeWorktree(ctx, dir, active, true); err != nil {
		t.Fatalf("removeWorktree force: %v", err)
	}
	if _, err := os.Stat(active); !os.IsNotExist(err) {
		t.Fatalf("expected removed directory, stat err=%v", err)
	}
}

func TestPruneRestoredWhileWaitingForLane(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "first")
	temp := canonicalRepoDir(t.TempDir())
	wt := filepath.Join(temp, "worktree")
	away := filepath.Join(temp, "away")
	git("worktree", "add", wt, "-b", "side")
	if err := os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("keep\n"), 0644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(wt, "keep")
	if err := os.WriteFile(marker, []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(wt, away); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	release := acquireGitLane(ctx, wt, true)
	defer release()
	done := make(chan error, 1)
	go func() { done <- pruneWorktreeRecord(ctx, dir, wt, false) }()
	for {
		gitLanes.Lock()
		waiting := len(gitLanes.ByKey[wt].Queue) > 0
		gitLanes.Unlock()
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("prune returned before waiting for the target lane: %v", err)
		case <-ctx.Done():
			t.Fatal("prune did not reach the target lane")
		case <-time.After(time.Millisecond):
		}
	}
	if err := os.Rename(away, wt); err != nil {
		t.Fatal(err)
	}
	release()
	if err := <-done; err == nil {
		t.Fatal("expected restored directory to block cleanup")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("restored file was removed: %v", err)
	}
	list, err := listWorktrees(context.Background(), dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("worktree record lost: %v %+v", err, list)
	}
}

func TestWorktreeSummaryAndModalUI(t *testing.T) {
	if !isTempWorktreePath("/tmp/agent-wt") || !isTempWorktreePath("/private/tmp/agent-wt") {
		t.Fatal("expected /tmp paths to be detected as temp worktree paths")
	}
	if isTempWorktreePath("/Users/dev/project-wt") {
		t.Fatal("unexpected temp path match for normal directory")
	}

	updates := make(chan func(), 16)
	a := &app{
		dispatch: func(fn func()) { updates <- fn },
		repoSummaries: map[string]repoSummary{
			"/repo/main": {
				branch: "main",
				worktrees: []repoWorktree{
					{path: "/private/tmp/gone", branch: "fix/gone", prunable: "gitdir missing"},
				},
			},
		},
	}
	if wts := a.repoWorktrees("/repo/main"); len(wts) != 1 || wts[0].branch != "fix/gone" {
		t.Fatalf("expected fallback to repoSummaries worktrees, got %+v", wts)
	}

	a.openWorktreeRemoveModal("/repo/main", repoWorktree{
		path:     "/private/tmp/gone",
		branch:   "fix/gone",
		prunable: "gitdir missing",
	})
	a.wtRemove.check = worktreeRemoveCheck{}
	tt := ui.NewTester(a.worktreeRemoveModal, 700, 500)
	if !tt.HasText("清理失效工作树") || !tt.HasText("清理记录") {
		t.Fatal("expected prunable modal title and confirm button")
	}

	a.openWorktreeRemoveModal("/repo/main", repoWorktree{
		path:   "/repo/wt",
		branch: "feat/side",
	})
	a.wtRemove.check = worktreeRemoveCheck{dirty: true, ignored: true, unmerged: true}
	tt = ui.NewTester(a.worktreeRemoveModal, 700, 500)
	if !tt.HasText("移除工作树") || !tt.HasText("存在未提交或未跟踪的改动，强制移除将丢失这些改动。") {
		t.Fatal("expected dirty warning in worktree remove modal")
	}
}

func TestSidebarFilterAndSiblingWorktrees(t *testing.T) {
	repoA := t.TempDir()
	repoB := t.TempDir()
	wtB := filepath.Join(t.TempDir(), "wt-b-prunable")
	a := &app{
		tabs: []*repoTab{
			{path: repoA, loaded: true, branch: "main"},
			{
				path:      repoB,
				loaded:    true,
				branch:    "main",
				worktrees: []repoWorktree{{path: wtB, branch: "feat/b", prunable: "gitdir missing"}},
			},
		},
		repoColors:      map[string]string{repoB: "blue"},
		repoColorFilter: "blue",
	}
	rows := a.sidebarRows(a.visibleRepoItems())
	if len(rows) != 2 || rows[1].parentRepo != repoB || rows[1].path != wtB {
		t.Fatalf("expected filtered worktree row to belong to %q, got %+v", repoB, rows)
	}
	if paths := a.visibleRepoPaths(); len(paths) != 2 || paths[0] != repoB || paths[1] != wtB {
		t.Fatalf("expected visibleRepoPaths to use filtered items, got %+v", paths)
	}

	// Sibling worktrees must not hide each other.
	wt1 := t.TempDir()
	wt2 := t.TempDir()
	b := &app{
		tabs: []*repoTab{
			{path: wt1, loaded: true, branch: "b1", worktrees: []repoWorktree{{path: wt2, branch: "b2"}}},
			{path: wt2, loaded: true, branch: "b2", worktrees: []repoWorktree{{path: wt1, branch: "b1"}}},
		},
	}
	sibRows := b.sidebarRows(b.repoItems())
	if len(sibRows) != 2 || sibRows[0].path != wt1 || sibRows[1].path != wt2 || sibRows[1].parentRepo != wt1 {
		t.Fatalf("expected wt1 as parent and wt2 as child, got %+v", sibRows)
	}
}

func TestWorktreeWSLPathAndCheckErrorDisablesConfirm(t *testing.T) {
	arg, err := resolveWorktreeGitArg(`\\wsl.localhost\Ubuntu\home\user\repo`, `\\wsl.localhost\Ubuntu\home\user\wt`)
	if err != nil || arg != "/home/user/wt" {
		t.Fatalf("expected /home/user/wt, got %q err=%v", arg, err)
	}
	if _, err := resolveWorktreeGitArg(`\\wsl.localhost\Ubuntu\home\user\repo`, `\\wsl.localhost\Debian\home\user\wt`); err == nil {
		t.Fatal("expected error for mismatched WSL distros")
	}

	updates := make(chan func(), 16)
	a := &app{dispatch: func(fn func()) { updates <- fn }}
	a.openWorktreeRemoveModal("/repo/main", repoWorktree{path: "/repo/wt", branch: "feat"})
	a.wtRemove.check = worktreeRemoveCheck{err: "status failed"}
	tt := ui.NewTester(a.worktreeRemoveModal, 700, 500)
	if !tt.HasText("安全检查失败，无法确认工作树是否安全移除。") {
		t.Fatal("expected safety check failure notice")
	}
	if err := tt.Click("移除工作树"); err == nil {
		// Disabled button click should not trigger removal.
		if a.wtRemove.busy {
			t.Fatal("expected confirm button to be disabled when check.err is set")
		}
	}
}

func TestOpenWorktreeRepoDoesNotPolluteFound(t *testing.T) {
	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "main-repo")
	otherDir := filepath.Join(workspace, "other-repo")
	initGitDir(t, mainDir)
	initGitDir(t, otherDir)
	ctx := context.Background()
	for _, d := range []string{mainDir, otherDir} {
		if _, err := runGit(ctx, d, "config", "user.name", "Tester"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, d, "config", "user.email", "tester@example.com"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, d, "config", "commit.gpgsign", "false"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, d, "commit", "--allow-empty", "-m", "init"); err != nil {
			t.Fatal(err)
		}
	}
	wtDir := filepath.Join(workspace, "main-repo-feat")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "feat", wtDir); err != nil {
		t.Fatal(err)
	}
	mainRoot, err := repoRoot(ctx, mainDir)
	if err != nil {
		t.Fatal(err)
	}
	otherRoot, err := repoRoot(ctx, otherDir)
	if err != nil {
		t.Fatal(err)
	}
	wtRoot, err := repoRoot(ctx, wtDir)
	if err != nil {
		t.Fatal(err)
	}
	wsRoot, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}

	updates := make(chan func(), 64)
	a := &app{
		found:     []string{mainRoot, otherRoot},
		foundFrom: wsRoot,
		dispatch:  func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.openWorktreeRepo(mainRoot, repoWorktree{path: wtRoot, branch: "feat"})
	waitUpdates(t, updates, func() bool { return a.tabByPath(wtRoot) != nil })

	if a.foundFrom != wsRoot {
		t.Fatalf("foundFrom overwritten: got %q, want %q", a.foundFrom, wsRoot)
	}
	if slices.Contains(a.found, wtRoot) {
		t.Fatalf("worktree path leaked into found: %v", a.found)
	}
	if tab := a.tabByPath(wtRoot); tab == nil || tab.worktreeParent != mainRoot {
		t.Fatalf("expected worktreeParent %q, got %+v", mainRoot, tab)
	}
}

func TestExternalWorktreeRemovalCleansUpTabAndFound(t *testing.T) {
	for _, activeSide := range []string{"parent", "worktree"} {
		t.Run(activeSide, func(t *testing.T) {
			workspace := t.TempDir()
			mainDir := filepath.Join(workspace, "demo-repo")
			otherDir := filepath.Join(workspace, "other-repo")
			initGitDir(t, mainDir)
			initGitDir(t, otherDir)
			ctx := context.Background()
			for _, d := range []string{mainDir, otherDir} {
				if _, err := runGit(ctx, d, "config", "user.name", "Tester"); err != nil {
					t.Fatal(err)
				}
				if _, err := runGit(ctx, d, "config", "user.email", "tester@example.com"); err != nil {
					t.Fatal(err)
				}
				if _, err := runGit(ctx, d, "config", "commit.gpgsign", "false"); err != nil {
					t.Fatal(err)
				}
				if _, err := runGit(ctx, d, "commit", "--allow-empty", "-m", "init"); err != nil {
					t.Fatal(err)
				}
			}
			wtDir := filepath.Join(workspace, "demo-repo-wt")
			if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "feat/demo", wtDir); err != nil {
				t.Fatal(err)
			}

			mainRoot, err := repoRoot(ctx, mainDir)
			if err != nil {
				t.Fatal(err)
			}
			otherRoot, err := repoRoot(ctx, otherDir)
			if err != nil {
				t.Fatal(err)
			}
			wtRoot, err := repoRoot(ctx, wtDir)
			if err != nil {
				t.Fatal(err)
			}

			updates := make(chan func(), 128)
			a := &app{
				found:     []string{mainRoot, otherRoot, wtRoot},
				foundFrom: workspace,
				recent:    []string{wtRoot, mainRoot},
				dispatch:  func(fn func()) { updates <- fn },
			}
			defer func() {
				a.closed = true
				for _, tab := range a.tabs {
					tab.closed = true
					tab.cancel()
				}
			}()

			a.openRoot(mainRoot)
			waitUpdates(t, updates, func() bool {
				p := a.tabByPath(mainRoot)
				return p != nil && p.loaded && !p.loading
			})
			a.openRoot(otherRoot)
			waitUpdates(t, updates, func() bool {
				o := a.tabByPath(otherRoot)
				return o != nil && o.loaded && !o.loading
			})
			a.openWorktreeRepo(mainRoot, repoWorktree{path: wtRoot, branch: "feat/demo"})
			waitUpdates(t, updates, func() bool {
				w := a.tabByPath(wtRoot)
				return w != nil && w.loaded && !w.loading
			})

			if activeSide == "parent" {
				a.activate(a.tabIndex(mainRoot))
			} else {
				a.activate(a.tabIndex(wtRoot))
			}

			// Simulate merging and externally deleting the worktree.
			if _, err := runGit(ctx, mainRoot, "worktree", "remove", wtRoot); err != nil {
				t.Fatal(err)
			}

			if activeSide == "parent" {
				p := a.tabByPath(mainRoot)
				p.refsChecked = time.Time{}
				a.checkActiveRepo()
			} else {
				a.checkActiveRepo()
			}

			waitUpdates(t, updates, func() bool {
				return a.tabByPath(wtRoot) == nil && !slices.Contains(a.found, wtRoot)
			})

			if slices.Contains(a.recent, wtRoot) {
				t.Fatalf("removed worktree remained in recent: %v", a.recent)
			}
			for _, row := range a.sidebarRows(a.repoItems()) {
				if sameWorktreePath(row.path, wtRoot) {
					t.Fatalf("removed worktree still in sidebar rows: %+v", row)
				}
			}
			if activeSide == "worktree" {
				if cur := a.activeTab(); cur == nil || cur.path != mainRoot {
					t.Fatalf("expected active tab to return to parent %q, got %+v", mainRoot, cur)
				}
			}
		})
	}
}

func TestFinishWorktreeCleanupMatchesSymlinkedPaths(t *testing.T) {
	base := t.TempDir()
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	linkBase := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(realBase, linkBase); err != nil {
		t.Fatal(err)
	}

	parentReal := filepath.Join(realBase, "main")
	wtReal := filepath.Join(realBase, "wt")
	wtLink := filepath.Join(linkBase, "wt")
	otherReal := filepath.Join(realBase, "other")

	updates := make(chan func(), 64)
	a := &app{
		tabs: []*repoTab{
			{id: 1, path: parentReal, loaded: true},
			{id: 2, path: otherReal, loaded: true},
			{id: 3, path: wtLink, loaded: true},
		},
		active:   2,
		found:    []string{parentReal, otherReal, wtLink},
		recent:   []string{wtLink, parentReal},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.finishWorktreeCleanup(parentReal, wtReal, "已移除工作树")

	if a.tabByPathMatching(wtReal) != nil {
		t.Fatalf("expected symlinked worktree tab closed, tabs=%+v", a.tabs)
	}
	if slices.ContainsFunc(a.found, func(p string) bool { return sameWorktreePath(p, wtReal) }) {
		t.Fatalf("expected symlinked worktree removed from found: %v", a.found)
	}
	if slices.ContainsFunc(a.recent, func(p string) bool { return sameWorktreePath(p, wtReal) }) {
		t.Fatalf("expected symlinked worktree removed from recent: %v", a.recent)
	}
	if cur := a.activeTab(); cur == nil || cur.path != parentReal {
		t.Fatalf("expected active tab switched to parent %q, got %+v", parentReal, cur)
	}
}

func TestWorktreeOpenedDirectlyDiscoversParentAndCleansUp(t *testing.T) {
	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "main-repo")
	initGitDir(t, mainDir)
	ctx := context.Background()
	if _, err := runGit(ctx, mainDir, "config", "user.name", "Tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "user.email", "tester@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "commit.gpgsign", "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "commit", "--allow-empty", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	wtDir := filepath.Join(workspace, "main-repo-side")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "side", wtDir); err != nil {
		t.Fatal(err)
	}
	mainRoot, err := repoRoot(ctx, mainDir)
	if err != nil {
		t.Fatal(err)
	}
	wtRoot, err := repoRoot(ctx, wtDir)
	if err != nil {
		t.Fatal(err)
	}

	updates := make(chan func(), 64)
	a := &app{
		found:    []string{mainRoot, wtRoot},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	// Open worktree directly without openWorktreeRepo (e.g. session restore or direct path).
	a.openRoot(wtRoot)
	waitUpdates(t, updates, func() bool {
		w := a.tabByPath(wtRoot)
		return w != nil && w.loaded && !w.loading
	})
	if got := a.tabByPath(wtRoot).worktreeParent; got != mainRoot {
		t.Fatalf("expected loadMeta to discover worktreeParent %q, got %q", mainRoot, got)
	}

	if _, err := runGit(ctx, mainRoot, "worktree", "remove", wtRoot); err != nil {
		t.Fatal(err)
	}
	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool {
		return a.tabByPath(wtRoot) == nil && !slices.Contains(a.found, wtRoot)
	})
	if cur := a.activeTab(); cur == nil || cur.path != mainRoot {
		t.Fatalf("expected active tab to fall back to parent %q, got %+v", mainRoot, cur)
	}
}

func TestInstallHistoryIgnoresNilWorktreesFromFailedQuery(t *testing.T) {
	wtPath := filepath.Join(t.TempDir(), "still-registered-wt")
	tab := newTab(1, "/repo/main")
	tab.loaded = true
	tab.worktrees = []repoWorktree{{path: wtPath, branch: "feat/keep"}}

	a := &app{
		tabs:  []*repoTab{tab},
		found: []string{"/repo/main", wtPath},
	}
	defer tab.cancel()

	// Simulated failed worktree query leaves meta.worktrees == nil.
	installHistoryForTest(a, tab, repoMeta{branch: "main", worktrees: nil}, nil, -1)

	if len(tab.worktrees) != 1 || tab.worktrees[0].path != wtPath {
		t.Fatalf("nil meta.worktrees cleared existing worktree list: %+v", tab.worktrees)
	}
	if !slices.Contains(a.found, wtPath) {
		t.Fatalf("nil meta.worktrees evicted worktree from found: %v", a.found)
	}
}

func TestExternalWorktreeMoveAndDeletePreserveDraft(t *testing.T) {
	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "demo-repo")
	initGitDir(t, mainDir)
	ctx := context.Background()
	if _, err := runGit(ctx, mainDir, "config", "user.name", "Tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "user.email", "tester@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "commit.gpgsign", "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "commit", "--allow-empty", "-m", "init"); err != nil {
		t.Fatal(err)
	}

	wtOld := filepath.Join(workspace, "demo-wt-old")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "feat/move", wtOld); err != nil {
		t.Fatal(err)
	}
	mainRoot, err := repoRoot(ctx, mainDir)
	if err != nil {
		t.Fatal(err)
	}
	oldRoot, err := repoRoot(ctx, wtOld)
	if err != nil {
		t.Fatal(err)
	}
	wtNew := filepath.Join(filepath.Dir(oldRoot), "demo-wt-new")
	scanKey := evalPathPrefix(oldRoot)

	updates := make(chan func(), 128)
	a := &app{
		found:    []string{mainRoot},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.openRoot(mainRoot)
	waitUpdates(t, updates, func() bool {
		p := a.tabByPath(mainRoot)
		return p != nil && p.loaded && !p.loading
	})
	a.openWorktreeRepo(mainRoot, repoWorktree{path: oldRoot, branch: "feat/move"})
	// Windows holds the directory open while Git reads its status.
	waitUpdates(t, updates, func() bool {
		w := a.tabByPath(oldRoot)
		return w != nil && w.loaded && !w.loading && w.worktreeCache != nil && a.nestedScanGen[scanKey] == 0
	})

	wtTab := a.tabByPath(oldRoot)
	wtTab.commitMsg = "wip: preserve me across move"

	// 1. Move worktree externally -> tab and draft migrate to wtNew.
	if _, err := runGit(ctx, mainRoot, "worktree", "move", oldRoot, wtNew); err != nil {
		t.Fatal(err)
	}
	newRoot, err := repoRoot(ctx, wtNew)
	if err != nil {
		t.Fatal(err)
	}
	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool {
		w := a.tabByPath(newRoot)
		return w != nil && w.loaded && !w.loading && w.worktreeCache != nil
	})
	if a.tabByPath(oldRoot) != nil {
		t.Fatalf("old worktree tab still exists after move: %+v", a.tabs)
	}
	if moved := a.tabByPath(newRoot); moved == nil || moved.commitMsg != "wip: preserve me across move" {
		t.Fatalf("expected draft preserved on moved tab, got %+v", moved)
	}

	// 2. Delete the worktree externally and keep its draft in the recovery archive.
	if _, err := runGit(ctx, mainRoot, "worktree", "remove", newRoot); err != nil {
		t.Fatal(err)
	}
	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool {
		return a.tabByPath(newRoot) == nil
	})
	kept := false
	for _, r := range a.recoveredDrafts {
		if sameWorktreePath(r.Path, newRoot) && r.Draft == "wip: preserve me across move" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("expected draft kept in the recovery archive after external removal, got %+v", a.recoveredDrafts)
	}
}

func TestExternalWorktreeRemovalOpensParentNotInFoundAndSkipsBareParent(t *testing.T) {
	ctx := context.Background()

	t.Run("non-bare parent not in found", func(t *testing.T) {
		workspace := t.TempDir()
		mainDir := filepath.Join(workspace, "main-repo")
		otherDir := filepath.Join(workspace, "other-repo")
		initGitDir(t, mainDir)
		initGitDir(t, otherDir)
		for _, d := range []string{mainDir, otherDir} {
			if _, err := runGit(ctx, d, "config", "user.name", "Tester"); err != nil {
				t.Fatal(err)
			}
			if _, err := runGit(ctx, d, "config", "user.email", "tester@example.com"); err != nil {
				t.Fatal(err)
			}
			if _, err := runGit(ctx, d, "config", "commit.gpgsign", "false"); err != nil {
				t.Fatal(err)
			}
			if _, err := runGit(ctx, d, "commit", "--allow-empty", "-m", "init"); err != nil {
				t.Fatal(err)
			}
		}
		wtDir := filepath.Join(workspace, "main-wt")
		if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "feat/switch", wtDir); err != nil {
			t.Fatal(err)
		}
		mainRoot, _ := repoRoot(ctx, mainDir)
		otherRoot, _ := repoRoot(ctx, otherDir)
		wtRoot, _ := repoRoot(ctx, wtDir)

		updates := make(chan func(), 64)
		a := &app{dispatch: func(fn func()) { updates <- fn }}
		defer func() {
			a.closed = true
			for _, tab := range a.tabs {
				tab.closed = true
				tab.cancel()
			}
		}()

		a.openRoot(otherRoot)
		waitUpdates(t, updates, func() bool { return a.tabByPath(otherRoot).loaded })
		a.openRoot(wtRoot)
		waitUpdates(t, updates, func() bool { return a.tabByPath(wtRoot).loaded })

		if _, err := runGit(ctx, mainRoot, "worktree", "remove", wtRoot); err != nil {
			t.Fatal(err)
		}
		a.checkActiveRepo()
		waitUpdates(t, updates, func() bool { return a.tabByPath(wtRoot) == nil })

		if cur := a.activeTab(); cur == nil || !sameWorktreePath(cur.path, mainRoot) {
			t.Fatalf("expected active tab to switch to parent %q even when not in found, got %+v", mainRoot, cur)
		}
	})

	t.Run("bare repo parent cleans up without opening bare tab", func(t *testing.T) {
		workspace := t.TempDir()
		seedDir := filepath.Join(workspace, "seed")
		bareDir := filepath.Join(workspace, "bare.git")
		initGitDir(t, seedDir)
		if _, err := runGit(ctx, seedDir, "config", "user.name", "Tester"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, seedDir, "config", "user.email", "tester@example.com"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, seedDir, "config", "commit.gpgsign", "false"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, seedDir, "commit", "--allow-empty", "-m", "init"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGit(ctx, workspace, "clone", "--bare", seedDir, bareDir); err != nil {
			t.Fatal(err)
		}
		wtDir := filepath.Join(workspace, "bare-wt")
		if _, err := runGit(ctx, bareDir, "worktree", "add", "-b", "feat/bare", wtDir); err != nil {
			t.Fatal(err)
		}
		wtRoot, err := repoRoot(ctx, wtDir)
		if err != nil {
			t.Fatal(err)
		}
		bareCanon, err := filepath.EvalSymlinks(bareDir)
		if err != nil {
			t.Fatal(err)
		}

		updates := make(chan func(), 64)
		a := &app{dispatch: func(fn func()) { updates <- fn }}
		defer func() {
			a.closed = true
			for _, tab := range a.tabs {
				tab.closed = true
				tab.cancel()
			}
		}()

		a.openRoot(wtRoot)
		waitUpdates(t, updates, func() bool {
			w := a.tabByPath(wtRoot)
			return w != nil && w.loaded && !w.loading
		})
		if got := a.tabByPath(wtRoot).worktreeParent; !sameWorktreePath(got, bareCanon) {
			t.Fatalf("expected bare parent %q recorded, got %q", bareCanon, got)
		}

		if _, err := runGit(ctx, bareDir, "worktree", "remove", wtRoot); err != nil {
			t.Fatal(err)
		}
		a.checkActiveRepo()
		waitUpdates(t, updates, func() bool { return a.tabByPath(wtRoot) == nil })

		if len(a.tabs) != 0 {
			t.Fatalf("expected no bare repo tab opened, got %+v", a.tabs)
		}
	})
}

func TestSessionRestoreCleansExternallyRemovedWorktree(t *testing.T) {
	config := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return config, nil }
	defer func() { userConfigDir = old }()

	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "main")
	initGitDir(t, mainDir)
	ctx := context.Background()
	if _, err := runGit(ctx, mainDir, "config", "user.name", "Tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "user.email", "tester@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "commit.gpgsign", "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "commit", "--allow-empty", "-m", "init"); err != nil {
		t.Fatal(err)
	}

	wtNoDraft := filepath.Join(workspace, "wt-clean")
	wtWithDraft := filepath.Join(workspace, "wt-draft")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "b1", wtNoDraft); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "b2", wtWithDraft); err != nil {
		t.Fatal(err)
	}
	mainRoot, _ := repoRoot(ctx, mainDir)
	wtCleanRoot, _ := repoRoot(ctx, wtNoDraft)
	wtDraftRoot, _ := repoRoot(ctx, wtWithDraft)

	// Remove both worktrees while app is closed.
	if _, err := runGit(ctx, mainRoot, "worktree", "remove", wtCleanRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainRoot, "worktree", "remove", wtDraftRoot); err != nil {
		t.Fatal(err)
	}

	p, err := configFile("session.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(p, savedSession{
		Repos: []savedRepo{
			{Path: mainRoot},
			{Path: wtCleanRoot, WorktreeParent: mainRoot},
			{Path: wtDraftRoot, WorktreeParent: mainRoot, Draft: "keep offline draft"},
		},
		Active: wtCleanRoot,
	}); err != nil {
		t.Fatal(err)
	}

	updates := make(chan func(), 64)
	a := &app{
		recent:   []string{wtCleanRoot, wtDraftRoot, mainRoot},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.restoreSessionWithRepos(true)
	waitUpdates(t, updates, func() bool {
		return a.sessionReady && a.tabByPath(wtCleanRoot) == nil && a.tabByPath(wtDraftRoot) == nil
	})

	if slices.Contains(a.recent, wtCleanRoot) || slices.Contains(a.recent, wtDraftRoot) {
		t.Fatalf("removed worktrees remained in recent: %v", a.recent)
	}
	for _, r := range a.preservedRepos {
		if sameWorktreePath(r.Path, wtCleanRoot) {
			t.Fatalf("clean removed worktree remained in preservedRepos: %+v", a.preservedRepos)
		}
	}
	if !slices.ContainsFunc(a.recoveredDrafts, func(r savedRepo) bool {
		return sameWorktreePath(r.Path, wtDraftRoot) && r.Draft == "keep offline draft"
	}) {
		t.Fatalf("expected draft of removed worktree kept in the recovery archive, got %+v", a.recoveredDrafts)
	}
}

func TestSiblingWorktreeRemovalScrubsSiblingCache(t *testing.T) {
	mainPath := filepath.Join(t.TempDir(), "main")
	wt1 := filepath.Join(t.TempDir(), "wt1")
	wt2 := filepath.Join(t.TempDir(), "wt2")

	tab1 := newTab(1, wt1)
	tab1.loaded = true
	tab1.worktreeParent = mainPath
	tab1.worktrees = []repoWorktree{{path: wt2, branch: "feat/2"}}

	tab2 := newTab(2, wt2)
	tab2.loaded = true
	tab2.worktreeParent = mainPath
	tab2.worktrees = []repoWorktree{{path: wt1, branch: "feat/1"}}

	updates := make(chan func(), 16)
	a := &app{
		tabs: []*repoTab{tab1, tab2},
		repoSummaries: map[string]repoSummary{
			wt1: {branch: "feat/1", worktrees: []repoWorktree{{path: wt2, branch: "feat/2"}}, worktreesChecked: time.Now()},
		},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		tab1.closed = true
		tab2.closed = true
		tab1.cancel()
		tab2.cancel()
	}()

	a.applyParentWorktreeListAt(mainPath, []repoWorktree{{path: wt1, branch: "feat/1"}}, time.Now())

	if len(tab1.worktrees) != 0 {
		t.Fatalf("sibling tab1 retained removed worktree: %+v", tab1.worktrees)
	}
	if len(a.repoSummaries[wt1].worktrees) != 0 {
		t.Fatalf("sibling summary retained removed worktree: %+v", a.repoSummaries[wt1].worktrees)
	}
	if a.tabByPath(wt2) != nil {
		t.Fatalf("removed sibling wt2 tab stayed open")
	}
}

func TestStaleSummaryDoesNotResurrectRemovedWorktree(t *testing.T) {
	mainPath := filepath.Join(t.TempDir(), "main")
	wt1 := filepath.Join(t.TempDir(), "wt1")
	wt2 := filepath.Join(t.TempDir(), "wt2")

	t0 := time.Now().Add(-5 * time.Second)
	t1 := time.Now()

	tab := newTab(1, mainPath)
	tab.loaded = true
	tab.worktrees = []repoWorktree{{path: wt1, branch: "b1"}, {path: wt2, branch: "b2"}}
	tab.worktreesChecked = t0

	a := &app{
		tabs: []*repoTab{tab},
		repoSummaries: map[string]repoSummary{
			mainPath: {branch: "main", worktrees: tab.worktrees, worktreesChecked: t0},
		},
	}
	defer tab.cancel()

	// Newer probe result at t1 removes wt2.
	a.applyParentWorktreeListAt(mainPath, []repoWorktree{{path: wt1, branch: "b1"}}, t1)
	if len(tab.worktrees) != 1 || tab.worktrees[0].path != wt1 {
		t.Fatalf("expected only wt1 after newer list, got %+v", tab.worktrees)
	}

	// Stale background summary queried at t0 arrives later.
	a.installRepoSummary(mainPath, repoSummary{
		branch:           "main",
		checked:          t1.Add(time.Millisecond),
		worktrees:        []repoWorktree{{path: wt1, branch: "b1"}, {path: wt2, branch: "b2"}},
		worktreesChecked: t0,
	})

	if len(tab.worktrees) != 1 || tab.worktrees[0].path != wt1 {
		t.Fatalf("stale summary resurrected removed worktree on tab: %+v", tab.worktrees)
	}
	if len(a.repoSummaries[mainPath].worktrees) != 1 {
		t.Fatalf("stale summary resurrected removed worktree in summary: %+v", a.repoSummaries[mainPath].worktrees)
	}
}

func TestUnavailableSummaryRetriesParentProbeAfterCooldown(t *testing.T) {
	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "main")
	initGitDir(t, mainDir)
	ctx := context.Background()
	if _, err := runGit(ctx, mainDir, "config", "user.name", "Tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "user.email", "tester@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "commit.gpgsign", "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "commit", "--allow-empty", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	wtDir := filepath.Join(workspace, "wt-gone")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "feat/gone", wtDir); err != nil {
		t.Fatal(err)
	}
	mainRoot, _ := repoRoot(ctx, mainDir)
	wtRoot, _ := repoRoot(ctx, wtDir)

	// Delete directory without pruning yet so first probe still sees prunable record.
	if err := os.RemoveAll(wtRoot); err != nil {
		t.Fatal(err)
	}

	updates := make(chan func(), 64)
	a := &app{
		found: []string{mainRoot, wtRoot},
		repoSummaries: map[string]repoSummary{
			mainRoot: {branch: "main", worktrees: []repoWorktree{{path: wtRoot, branch: "feat/gone"}}, worktreesChecked: time.Now()},
		},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() { a.closed = true }()

	// First unavailable summary sees prunable record -> keeps wtRoot.
	a.installRepoSummary(wtRoot, repoSummary{branch: "仓库不可用", checked: time.Now()})
	waitUpdates(t, updates, func() bool { return !a.wtProbing[evalPathPrefix(wtRoot)] })
	if !slices.Contains(a.found, wtRoot) {
		t.Fatalf("prunable worktree should still remain in found before prune: %v", a.found)
	}

	// Now prune externally and allow cooldown to elapse -> second unavailable summary retries and cleans up.
	if _, err := runGit(ctx, mainRoot, "worktree", "prune"); err != nil {
		t.Fatal(err)
	}
	a.wtProbedAt[evalPathPrefix(wtRoot)] = time.Now().Add(-15 * time.Second)
	a.installRepoSummary(wtRoot, repoSummary{branch: "仓库不可用", checked: time.Now()})
	waitUpdates(t, updates, func() bool { return !slices.Contains(a.found, wtRoot) })
}

func TestReconcileRemovedWorktreesFastPath(t *testing.T) {
	base := t.TempDir()
	list := make([]repoWorktree, 300)
	for i := range list {
		list[i] = repoWorktree{path: filepath.Join(base, fmt.Sprintf("wt-%03d", i)), branch: fmt.Sprintf("b-%03d", i)}
	}
	a := &app{}
	start := time.Now()
	a.reconcileRemovedWorktrees(filepath.Join(base, "main"), list, slices.Clone(list))
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("reconcile fast-path too slow for 300 worktrees: %v", elapsed)
	}
}

func TestOpenWorktreeRepoDiscoversNestedReposWithoutPollutingFound(t *testing.T) {
	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "main-repo")
	initGitDir(t, mainDir)
	ctx := context.Background()
	if _, err := runGit(ctx, mainDir, "config", "user.name", "Tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "user.email", "tester@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "config", "commit.gpgsign", "false"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainDir, "commit", "--allow-empty", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	wtDir := filepath.Join(workspace, "main-repo-wt")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "feat/nested", wtDir); err != nil {
		t.Fatal(err)
	}
	nestedDir := filepath.Join(wtDir, "packages", "sub-repo")
	initGitDir(t, nestedDir)

	mainRoot, _ := repoRoot(ctx, mainDir)
	wtRoot, _ := repoRoot(ctx, wtDir)
	nestedRoot, _ := repoRoot(ctx, nestedDir)
	wsRoot, _ := filepath.EvalSymlinks(workspace)

	updates := make(chan func(), 64)
	a := &app{
		found:     []string{mainRoot},
		foundFrom: wsRoot,
		dispatch:  func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.openWorktreeRepo(mainRoot, repoWorktree{path: wtRoot, branch: "feat/nested"})
	waitUpdates(t, updates, func() bool {
		return a.tabByPath(wtRoot) != nil && slices.Contains(a.found, nestedRoot)
	})

	if a.foundFrom != wsRoot {
		t.Fatalf("foundFrom overwritten: got %q, want %q", a.foundFrom, wsRoot)
	}
	if slices.Contains(a.found, wtRoot) {
		t.Fatalf("worktree itself should not be added to found: %v", a.found)
	}

	// Removing the worktree also removes its nested repo from found.
	if _, err := runGit(ctx, mainRoot, "worktree", "remove", "--force", wtRoot); err != nil {
		t.Fatal(err)
	}
	a.cleanupRemovedWorktreeState(mainRoot, wtRoot, true)
	if slices.Contains(a.found, nestedRoot) {
		t.Fatalf("nested repo under removed worktree remained in found: %v", a.found)
	}
}

func TestDeleteAndRecreateSameBranchNotMistakenForMove(t *testing.T) {
	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "main-repo")
	initGitDir(t, mainDir)
	ctx := context.Background()
	for _, args := range [][]string{
		{"config", "user.name", "Tester"},
		{"config", "user.email", "tester@example.com"},
		{"config", "commit.gpgsign", "false"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		if _, err := runGit(ctx, mainDir, args...); err != nil {
			t.Fatal(err)
		}
	}

	wtOld := filepath.Join(workspace, "wt-a")
	wtNew := filepath.Join(workspace, "wt-b")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "-b", "feat/reused", wtOld); err != nil {
		t.Fatal(err)
	}
	mainRoot, _ := repoRoot(ctx, mainDir)
	oldRoot, _ := repoRoot(ctx, wtOld)

	updates := make(chan func(), 64)
	a := &app{
		found:    []string{mainRoot},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.openRoot(mainRoot)
	waitUpdates(t, updates, func() bool {
		p := a.tabByPath(mainRoot)
		return p != nil && p.loaded && !p.loading
	})
	a.openWorktreeRepo(mainRoot, repoWorktree{path: oldRoot, branch: "feat/reused"})
	waitUpdates(t, updates, func() bool {
		w := a.tabByPath(oldRoot)
		return w != nil && w.loaded && !w.loading
	})
	a.tabByPath(oldRoot).commitMsg = "old deleted wt draft"

	// Remove wtOld, then create a brand-new worktree on the same branch.
	if _, err := runGit(ctx, mainRoot, "worktree", "remove", oldRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(ctx, mainRoot, "worktree", "add", wtNew, "feat/reused"); err != nil {
		t.Fatal(err)
	}
	newRoot, _ := repoRoot(ctx, wtNew)

	a.activate(a.tabIndex(mainRoot))
	a.tabByPath(mainRoot).refsChecked = time.Time{}
	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool { return a.tabByPath(oldRoot) == nil })

	if a.tabByPath(newRoot) != nil {
		t.Fatalf("recreated worktree on same branch was mistakenly migrated into an open tab: %+v", a.tabs)
	}
	for _, r := range a.preservedRepos {
		if sameWorktreePath(r.Path, newRoot) {
			t.Fatalf("old draft leaked onto newly created worktree path: %+v", r)
		}
	}
}

func TestManualWorktreeRemovalPreservesNestedRepoDraft(t *testing.T) {
	workspace := t.TempDir()
	mainRoot := filepath.Join(workspace, "main")
	wtRoot := filepath.Join(workspace, "wt")
	nestedRoot := filepath.Join(wtRoot, "packages", "sub")

	wtTab := newTab(1, wtRoot)
	wtTab.loaded = true
	nestedTab := newTab(2, nestedRoot)
	nestedTab.loaded = true
	nestedTab.commitMsg = "important nested draft"

	updates := make(chan func(), 16)
	a := &app{
		tabs:     []*repoTab{wtTab, nestedTab},
		active:   0,
		found:    []string{mainRoot, nestedRoot},
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	if got := a.worktreeCommitDraft(wtRoot); got != "important nested draft" {
		t.Fatalf("expected worktreeCommitDraft to detect nested draft, got %q", got)
	}

	a.finishWorktreeCleanup(mainRoot, wtRoot, "已移除工作树")

	if a.tabByPath(nestedRoot) != nil {
		t.Fatalf("nested tab under removed worktree remained open")
	}
	if !slices.ContainsFunc(a.recoveredDrafts, func(r savedRepo) bool {
		return sameWorktreePath(r.Path, nestedRoot) && r.Draft == "important nested draft"
	}) {
		t.Fatalf("expected nested repo draft preserved across outer worktree removal, got %+v", a.recoveredDrafts)
	}
}

func TestStaleParentSnapshotDoesNotCloseChildTab(t *testing.T) {
	workspace := t.TempDir()
	mainPath := filepath.Join(workspace, "main")
	wtPath := filepath.Join(workspace, "wt-temp-offline")

	t0 := time.Now().Add(-10 * time.Second)
	t1 := time.Now()

	mainTab := newTab(1, mainPath)
	mainTab.loaded = true
	mainTab.worktrees = []repoWorktree{{path: wtPath, branch: "feat/live"}}
	mainTab.worktreesChecked = t1

	wtTab := newTab(2, wtPath)
	wtTab.loaded = true
	wtTab.worktreeParent = mainPath

	a := &app{
		tabs: []*repoTab{mainTab, wtTab},
		repoSummaries: map[string]repoSummary{
			mainPath: {branch: "main", worktrees: mainTab.worktrees, worktreesChecked: t1},
		},
	}
	defer func() {
		mainTab.cancel()
		wtTab.cancel()
	}()

	// Stale snapshot queried at t0 (missing wtPath) must not close wtTab.
	if accepted := a.applyParentWorktreeListAt(mainPath, []repoWorktree{}, t0); accepted {
		t.Fatal("expected stale snapshot to be rejected")
	}
	if a.tabByPath(wtPath) == nil {
		t.Fatal("stale snapshot closed valid child tab")
	}
}

func TestMigrateMovedWorktreeMergesWithAlreadyOpenDestTab(t *testing.T) {
	workspace := t.TempDir()
	mainPath := filepath.Join(workspace, "main")
	oldPath := filepath.Join(workspace, "wt-old")
	newPath := filepath.Join(workspace, "wt-new")

	oldTab := newTab(1, oldPath)
	oldTab.loaded = true
	oldTab.worktreeParent = mainPath
	oldTab.commitMsg = "draft from old path"

	destTab := newTab(2, newPath)
	destTab.loaded = true
	destTab.worktreeParent = mainPath

	updates := make(chan func(), 16)
	a := &app{
		tabs:      []*repoTab{oldTab, destTab},
		active:    0,
		found:     []string{mainPath, oldPath, newPath},
		foundFrom: oldPath,
		recent:    []string{oldPath, newPath},
		dispatch:  func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.migrateMovedWorktree(mainPath, oldPath, newPath, "/repo/.git/worktrees/wt", "1:2")

	count := 0
	for _, tab := range a.tabs {
		if sameWorktreePath(tab.path, newPath) {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected single tab for %q, got %d (%+v)", newPath, count, a.tabs)
	}
	if destTab.commitMsg != "draft from old path" {
		t.Fatalf("expected draft transferred to already-open destination tab, got %q", destTab.commitMsg)
	}
	if a.foundFrom != newPath {
		t.Fatalf("expected foundFrom updated to %q, got %q", newPath, a.foundFrom)
	}
	countStr := func(list []string, target string) int {
		n := 0
		for _, item := range list {
			if item == target {
				n++
			}
		}
		return n
	}
	if countStr(a.found, newPath) != 1 || countStr(a.recent, newPath) != 1 {
		t.Fatalf("expected deduplicated found/recent: found=%v recent=%v", a.found, a.recent)
	}
}

func TestDetachedHeadWorktreeMoveMigratesDraft(t *testing.T) {
	workspace := t.TempDir()
	mainDir := filepath.Join(workspace, "main")
	initGitDir(t, mainDir)
	ctx := context.Background()
	for _, args := range [][]string{
		{"config", "user.name", "Tester"},
		{"config", "user.email", "tester@example.com"},
		{"config", "commit.gpgsign", "false"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		if _, err := runGit(ctx, mainDir, args...); err != nil {
			t.Fatal(err)
		}
	}

	wtOld := filepath.Join(workspace, "wt-detached-old")
	if _, err := runGit(ctx, mainDir, "worktree", "add", "--detach", wtOld); err != nil {
		t.Fatal(err)
	}
	mainRoot, err := repoRoot(ctx, mainDir)
	if err != nil {
		t.Fatal(err)
	}
	oldRoot, err := repoRoot(ctx, wtOld)
	if err != nil {
		t.Fatal(err)
	}
	wtNew := filepath.Join(filepath.Dir(oldRoot), "wt-detached-new")

	updates := make(chan func(), 64)
	a := &app{dispatch: func(fn func()) { updates <- fn }}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	// Only open the detached-HEAD worktree (not the parent).
	a.openRoot(oldRoot)
	waitUpdates(t, updates, func() bool {
		w := a.tabByPath(oldRoot)
		return w != nil && w.loaded && !w.loading && w.worktreeCache != nil
	})
	a.tabByPath(oldRoot).commitMsg = "detached draft"

	if _, err := runGit(ctx, mainRoot, "worktree", "move", oldRoot, wtNew); err != nil {
		t.Fatal(err)
	}
	newRoot, err := repoRoot(ctx, wtNew)
	if err != nil {
		t.Fatal(err)
	}

	a.checkActiveRepo()
	waitUpdates(t, updates, func() bool {
		w := a.tabByPath(newRoot)
		return w != nil && w.loaded && !w.loading
	})

	if moved := a.tabByPath(newRoot); moved == nil || moved.commitMsg != "detached draft" {
		t.Fatalf("expected detached worktree draft migrated, got %+v", moved)
	}
}

func TestSessionRestoreDoesNotCloseMigratedWorktreeTab(t *testing.T) {
	workspace := t.TempDir()
	mainPath := filepath.Join(workspace, "main")
	oldPath := filepath.Join(workspace, "wt-old")
	newPath := filepath.Join(workspace, "wt-new")
	initGitDir(t, mainPath)
	ctx := context.Background()
	for _, args := range [][]string{
		{"config", "user.name", "Tester"},
		{"config", "user.email", "tester@example.com"},
		{"config", "commit.gpgsign", "false"},
		{"commit", "--allow-empty", "-m", "init"},
		{"worktree", "add", "-b", "feat/restore-move", newPath},
	} {
		if _, err := runGit(ctx, mainPath, args...); err != nil {
			t.Fatal(err)
		}
	}
	mainRoot, _ := repoRoot(ctx, mainPath)
	newRoot, _ := repoRoot(ctx, newPath)
	adminDir, adminID := resolveLinkedWorktreeIdentity(newRoot)

	wtTab := newTab(1, oldPath)
	wtTab.restorePending = true
	wtTab.worktreeParent = mainRoot
	wtTab.worktreeAdminDir = adminDir
	wtTab.worktreeAdminID = adminID
	wtTab.commitMsg = "keep restored moved draft"

	mainTab := newTab(2, mainRoot)
	mainTab.loaded = true
	mainTab.worktrees = []repoWorktree{{path: oldPath, branch: "feat/restore-move", adminDir: adminDir, adminID: adminID}}

	updates := make(chan func(), 32)
	a := &app{
		tabs:     []*repoTab{wtTab, mainTab},
		active:   0,
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	parentLinked, err := listWorktrees(ctx, mainRoot)
	if err != nil {
		t.Fatal(err)
	}
	a.finishRestoredRepo(repoRestoreCheck{
		tab: wtTab, path: oldPath, parent: mainRoot, removedWorktree: true,
		parentWorktrees: parentLinked, parentCheckedAt: time.Now(),
	})

	if !sameWorktreePath(wtTab.path, newRoot) || wtTab.closed || a.tabByPathMatching(newRoot) == nil {
		t.Fatalf("expected migrated restored tab %q to stay open, got path=%q closed=%v", newRoot, wtTab.path, wtTab.closed)
	}
	if wtTab.commitMsg != "keep restored moved draft" {
		t.Fatalf("lost draft during restore migration: %q", wtTab.commitMsg)
	}
}

func TestNestedScanIsolatedFromImportAndInvalidatedOnRemoval(t *testing.T) {
	workspace := t.TempDir()
	wtDir := filepath.Join(workspace, "wt")
	nestedDir := filepath.Join(wtDir, "packages", "sub")
	initGitDir(t, wtDir)
	initGitDir(t, nestedDir)
	wtRoot, _ := repoRoot(context.Background(), wtDir)
	nestedRoot, _ := repoRoot(context.Background(), nestedDir)

	updates := make(chan func(), 32)
	a := &app{
		tabs:     []*repoTab{newTab(1, wtRoot)},
		foundGen: 7,
		dispatch: func(fn func()) { updates <- fn },
	}
	defer func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	}()

	a.scanWorktreeNestedRepos(wtRoot)
	if a.foundGen != 7 {
		t.Fatalf("nested scan mutated explicit import foundGen: got %d, want 7", a.foundGen)
	}

	// Simulate removal before the in-flight nested scan posts back.
	if err := os.RemoveAll(wtRoot); err != nil {
		t.Fatal(err)
	}
	a.cleanupRemovedWorktreeState("", wtRoot, true)
	drainUpdates(updates)

	if slices.Contains(a.found, nestedRoot) {
		t.Fatalf("late nested scan callback re-added deleted nested repo: %v", a.found)
	}
}

func TestBatchWorktreeRemovalPerformance(t *testing.T) {
	base := t.TempDir()
	prev := make([]repoWorktree, 300)
	for i := range prev {
		prev[i] = repoWorktree{path: filepath.Join(base, fmt.Sprintf("wt-%03d", i)), branch: fmt.Sprintf("b-%03d", i)}
	}
	next := slices.Clone(prev[100:]) // remove 100 entries

	sibling := filepath.Join(base, "sibling")
	a := &app{
		tabs: []*repoTab{
			{id: 1, path: sibling, loaded: true, worktrees: slices.Clone(prev)},
		},
		repoSummaries: map[string]repoSummary{
			sibling: {worktrees: slices.Clone(prev), worktreesChecked: time.Now()},
		},
	}
	defer a.tabs[0].cancel()

	start := time.Now()
	a.reconcileRemovedWorktrees(filepath.Join(base, "main"), prev, next)
	if elapsed := time.Since(start); elapsed > 250*time.Millisecond {
		t.Fatalf("batch removal of 100/300 worktrees too slow: %v", elapsed)
	}
	if !slices.Equal(a.tabs[0].worktrees, next) {
		t.Fatal("sibling tab worktrees differ from the remaining worktrees")
	}
	if !slices.Equal(a.repoSummaries[sibling].worktrees, next) {
		t.Fatal("cached sidebar worktrees differ from the remaining worktrees")
	}
}

func TestDraftRecoveryBannerAndAdminIDCollisionGuard(t *testing.T) {
	workspace := t.TempDir()
	wtPath := filepath.Join(workspace, "reused-path")
	initGitDir(t, wtPath) // plain repo at same path (not the removed linked worktree)

	a := &app{
		tabs: []*repoTab{
			{id: 1, path: wtPath, loaded: true, commitMsg: "old removed wt draft", worktreeAdminID: "99:888"},
		},
		active: 0,
	}
	a.cleanupRemovedWorktreeState("", wtPath, true)

	if len(a.recoveredDrafts) != 1 || a.recoveredDrafts[0].Draft != "old removed wt draft" {
		t.Fatalf("expected archived draft, got %+v", a.recoveredDrafts)
	}
	tt := ui.NewTester(a.recoveredDraftBanner, 900, 120)
	defer retireTester(tt)
	tt.Frame()
	if !tt.HasText("复制草稿") {
		t.Fatalf("expected 复制草稿 button in banner, texts=%q", tt.Texts())
	}

	// Opening an unrelated repo at the exact same path must NOT inherit the old worktree's draft.
	if _, ok := a.consumePreservedRepoForOpen(wtPath); ok {
		t.Fatal("unrelated repository at same path inherited removed worktree's draft")
	}
}

func TestRestoreWorktreeDraftAfterPathChange(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "moved"
		if replace {
			name = "replaced"
		}
		t.Run(name, func(t *testing.T) {
			config := t.TempDir()
			oldConfig := userConfigDir
			userConfigDir = func() (string, error) { return config, nil }
			t.Cleanup(func() { userConfigDir = oldConfig })

			main, git := initTestRepo(t)
			git("commit", "--allow-empty", "-m", "initial")
			workspace := t.TempDir()
			oldPath := filepath.Join(workspace, "old")
			newPath := filepath.Join(workspace, "new")
			git("worktree", "add", "-b", "side", oldPath)
			main = evalPathPrefix(main)
			oldPath, newPath = evalPathPrefix(oldPath), evalPathPrefix(newPath)
			_, adminID := resolveLinkedWorktreeIdentity(oldPath)
			if adminID == "" {
				t.Fatal("missing worktree identity")
			}
			draft := savedRepo{Path: oldPath, Draft: "original draft", Amend: true, WorktreeParent: main, WorktreeAdminID: adminID}
			sessionPath, err := configFile("session.json")
			if err != nil {
				t.Fatal(err)
			}
			if err := writeJSON(sessionPath, savedSession{Repos: []savedRepo{draft}, Active: oldPath, Found: []string{oldPath}, FoundFrom: oldPath}); err != nil {
				t.Fatal(err)
			}
			if replace {
				git("worktree", "remove", oldPath)
				initGitDir(t, oldPath)
			} else {
				git("worktree", "move", oldPath, newPath)
			}

			a, updates := worktreeTestApp(t)
			a.restoreSessionWithRepos(true)
			waitUpdates(t, updates, func() bool {
				tab := a.activeTab()
				return a.sessionReady && tab != nil && tab.loaded && !tab.loading
			})
			tab := a.activeTab()
			if !replace {
				if tab.path != newPath || tab.commitMsg != draft.Draft || !tab.commitAmend || a.foundFrom != newPath || !slices.Contains(a.found, newPath) {
					t.Fatalf("moved workspace or draft was not restored: path=%q draft=%q found=%v from=%q", tab.path, tab.commitMsg, a.found, a.foundFrom)
				}
				return
			}
			if tab.path != oldPath || tab.commitMsg != "" || tab.commitAmend || !slices.Contains(a.recoveredDrafts, draft) {
				t.Fatalf("replacement inherited an old draft or the archive lost it: path=%q draft=%q archive=%+v", tab.path, tab.commitMsg, a.recoveredDrafts)
			}
			a.persist = true
			a.sessionWrites = make(chan savedSession, 1)
			a.queueSession()
			select {
			case snapshot := <-a.sessionWrites:
				if !slices.Contains(snapshot.RecoveredDrafts, draft) {
					t.Fatalf("archive was not saved alongside the replacement tab: %+v", snapshot)
				}
			default:
				t.Fatal("session snapshot was not queued")
			}
		})
	}
}

func worktreeTestApp(t *testing.T) (*app, chan func()) {
	t.Helper()
	updates := make(chan func(), 64)
	a := &app{dispatch: func(fn func()) { updates <- fn }}
	t.Cleanup(func() {
		a.closed = true
		for _, tab := range a.tabs {
			tab.closed = true
			tab.cancel()
		}
	})
	return a, updates
}

func TestWorktreeMoveArchivesConflictingDraftAndRelocatesNestedRepo(t *testing.T) {
	main, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "initial")
	base := t.TempDir()
	oldPath, newPath := filepath.Join(base, "old"), filepath.Join(base, "new")
	git("worktree", "add", "-b", "side", oldPath)
	oldNested := filepath.Join(oldPath, "nested")
	newNested := filepath.Join(newPath, "nested")
	initGitDir(t, oldNested)

	a, _ := worktreeTestApp(t)
	oldTab, destTab, nestedTab := newTab(1, oldPath), newTab(2, newPath), newTab(3, oldNested)
	oldTab.commitMsg, destTab.commitMsg, nestedTab.commitMsg = "source draft", "destination draft", "nested draft"
	a.tabs, a.active = []*repoTab{oldTab, destTab, nestedTab}, 2
	a.found, a.recent = []string{oldNested}, []string{oldNested}
	git("worktree", "move", oldPath, newPath)
	adminDir, adminID := resolveLinkedWorktreeIdentity(newPath)
	a.migrateMovedWorktree(main, oldPath, newPath, adminDir, adminID)
	a.setBanner("another notice", "")
	if a.activeTab() != nestedTab || !sameWorktreePath(nestedTab.path, newNested) || nestedTab.commitMsg != "nested draft" ||
		len(a.found) != 1 || !sameWorktreePath(a.found[0], newNested) || len(a.recent) != 1 || !sameWorktreePath(a.recent[0], newNested) {
		t.Fatalf("nested repo did not follow the worktree: path=%q draft=%q found=%v recent=%v", nestedTab.path, nestedTab.commitMsg, a.found, a.recent)
	}
	if len(a.tabs) != 2 || destTab.commitMsg != "destination draft" || len(a.recoveredDrafts) != 1 || a.recoveredDrafts[0].Draft != "source draft" {
		t.Fatalf("conflicting drafts were not both retained: destination=%q archive=%+v", destTab.commitMsg, a.recoveredDrafts)
	}
}

func TestStaleWorktreeRestoreKeepsTabAndManualRemovalRejectsOldSummary(t *testing.T) {
	base := t.TempDir()
	main, worktree := filepath.Join(base, "main"), filepath.Join(base, "side")
	t0 := time.Now().Add(-time.Second)
	previous := repoSummary{worktrees: []repoWorktree{{path: worktree}}, worktreesChecked: t0}

	a, _ := worktreeTestApp(t)
	other, child := newTab(1, filepath.Join(base, "other")), newTab(2, worktree)
	other.loaded, child.restorePending, child.worktreeParent = true, true, main
	a.tabs, a.found = []*repoTab{other, child}, []string{main}
	a.repoSummaries = map[string]repoSummary{
		main: {worktrees: previous.worktrees, worktreesChecked: time.Now()},
	}
	a.finishRestoredRepo(repoRestoreCheck{
		tab: child, path: worktree, parent: main, removedWorktree: true, parentCheckedAt: t0,
	})
	if a.tabByPath(worktree) != child || child.restorePending {
		t.Fatal("an obsolete restore failure closed the tab")
	}
	a.finishWorktreeCleanup(main, worktree, "")
	a.installRepoSummary(main, previous)
	if list := a.repoWorktrees(main); len(list) != 0 {
		t.Fatalf("an old summary resurrected the removed worktree: %+v", list)
	}
}

func TestDraftRecoveryRemainsVisibleAfterOpeningFallback(t *testing.T) {
	main, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "initial")
	worktree := filepath.Join(t.TempDir(), "side")
	git("worktree", "add", "-b", "side", worktree)
	a, _ := worktreeTestApp(t)
	tab := newTab(1, worktree)
	tab.commitMsg = "keep this draft"
	a.tabs = []*repoTab{tab}
	git("worktree", "remove", worktree)
	a.cleanupRemovedWorktreeState(main, worktree, true)
	if a.activeTab() == nil || a.activeTab().path != main || len(a.recoveredDrafts) != 1 {
		t.Fatalf("expected active parent and archived draft, got tabs=%v archive=%+v", a.tabs, a.recoveredDrafts)
	}
	tt := ui.NewTester(a.recoveredDraftBanner, 900, 120)
	defer retireTester(tt)
	tt.Frame()
	if !tt.HasText("复制草稿") {
		t.Fatalf("copy action missing after opening fallback: %q", tt.Texts())
	}
	if err := tt.Click("复制草稿"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Clipboard() != tab.commitMsg {
		t.Fatalf("copied %q, want %q", tt.Clipboard(), tab.commitMsg)
	}
}

func TestRecreatedWorktreeRejectsOldNestedScan(t *testing.T) {
	_, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "initial")
	worktree := filepath.Join(t.TempDir(), "side")
	nested := filepath.Join(worktree, "deleted")
	git("worktree", "add", "-b", "side", worktree)
	initGitDir(t, nested)
	a, updates := worktreeTestApp(t)
	a.tabs = []*repoTab{newTab(1, worktree)}
	a.scanWorktreeNestedRepos(worktree)
	var oldScan func()
	select {
	case oldScan = <-updates:
	case <-time.After(10 * time.Second):
		t.Fatal("nested scan did not finish")
	}

	git("worktree", "remove", "--force", worktree)
	a.cleanupRemovedWorktreeState("", worktree, true)
	git("worktree", "add", worktree, "side")
	a.tabs = []*repoTab{newTab(2, worktree)}
	a.scanWorktreeNestedRepos(worktree)
	oldScan()
	if slices.ContainsFunc(a.found, func(path string) bool { return sameWorktreePath(path, nested) }) {
		t.Fatalf("old scan resurrected a deleted nested repo: %v", a.found)
	}
	// Drain the new result before releasing the temporary repository.
	waitUpdates(t, updates, func() bool { return len(a.nestedScanGen) == 0 })
}

func TestWorktreeRemovalRechecksIdentityWhenPathIsReused(t *testing.T) {
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "initial")
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "worktree")
	git("worktree", "add", "--detach", path, "HEAD")

	first, found, err := findLinkedWorktree(ctx, dir, path)
	if err != nil || !found || first.adminDir == "" {
		t.Fatalf("missing worktree identity: %+v, %v", first, err)
	}
	first, firstCheck := inspectWorktreeRemoval(ctx, dir, first)
	if firstCheck.err != "" {
		t.Fatal(firstCheck.err)
	}
	reflog, err := os.ReadFile(filepath.Join(first.adminDir, "logs", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}

	git("worktree", "move", path, filepath.Join(root, "moved"))
	git("worktree", "add", "--detach", path, "HEAD")
	second, found, err := findLinkedWorktree(ctx, dir, path)
	if err != nil || !found || second.adminDir == first.adminDir {
		t.Fatalf("expected a different worktree at the same path: %+v, %v", second, err)
	}
	if err := os.WriteFile(filepath.Join(second.adminDir, "logs", "HEAD"), reflog, 0o600); err != nil {
		t.Fatal(err)
	}
	second, secondCheck := inspectWorktreeRemoval(ctx, dir, second)
	if secondCheck.err != "" || first.head != second.head || firstCheck.dirty || secondCheck.dirty {
		t.Fatalf("expected two clean worktrees at the same commit: %+v, %+v", firstCheck, secondCheck)
	}
	if !worktreeRemovalCheckChanged(first, second, firstCheck, secondCheck) {
		t.Fatal("the removal confirmation accepted a different worktree at the original path")
	}
}
