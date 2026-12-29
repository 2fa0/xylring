package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBoardRestoreNoteReinsertsAtOriginalIndex(t *testing.T) {
	withTempBoardConfig(t)
	_, task, err := boardAddTask("note undo task", "", boardTodo, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = boardAddNote(task.ID, "first", "human", "")
	if err != nil {
		t.Fatal(err)
	}
	_, task, err = boardAddNote(task.ID, "second", "human", "")
	if err != nil {
		t.Fatal(err)
	}
	_, task, err = boardAddNote(task.ID, "third", "human", "")
	if err != nil {
		t.Fatal(err)
	}
	deleted := task.Notes[1]
	if _, _, err := boardDeleteNote(task.ID, deleted.ID); err != nil {
		t.Fatal(err)
	}
	_, afterRestore, err := boardRestoreNote(task.ID, deleted, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRestore.Notes) != 3 {
		t.Fatalf("expected 3 notes after restore, got %d", len(afterRestore.Notes))
	}
	if afterRestore.Notes[1].ID != deleted.ID || afterRestore.Notes[1].Text != "second" {
		t.Fatalf("unexpected restored note at index 1: %+v", afterRestore.Notes[1])
	}
	// Repeating restore is idempotent.
	_, again, err := boardRestoreNote(task.ID, deleted, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Notes) != 3 {
		t.Fatalf("expected idempotent restore, got %d notes", len(again.Notes))
	}
}

func TestDiscardUndoSnapshotTrackedAndUntracked(t *testing.T) {
	dir, git := initTestRepo(t)
	file := filepath.Join(dir, "tracked.txt")
	if err := os.WriteFile(file, []byte("original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "tracked.txt")
	git("commit", "-m", "initial")

	// Modify tracked file (including perm change), snapshot, discard, fingerprint, and undo.
	if err := os.Chmod(file, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("edited locally\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	plan, err := prepareDiscardPlan(ctx, dir, fileChange{path: "tracked.txt"})
	if err != nil {
		t.Fatal(err)
	}
	snap, ok := captureDiscardUndoSnapshot(plan)
	if !ok {
		t.Fatal("expected tracked regular file to be snappable for undo")
	}
	if err := executeDiscardPlan(ctx, dir, plan); err != nil {
		t.Fatal(err)
	}
	if err := recordPostDiscardState(snap); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != "original\n" {
		t.Fatalf("expected discarded content restored to original, got %q", got)
	}
	// Editing after discard must prevent undo from clobbering the new content.
	if err := os.WriteFile(file, []byte("saved after discard\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := restoreDiscardUndoSnapshot(snap); err == nil {
		t.Fatal("expected tracked undo to refuse overwriting post-discard edits")
	}
	// Restore the post-discard file state so undo succeeds and restores content + perm.
	if err := os.WriteFile(file, []byte("original\n"), snap.files[0].postMode.Perm()); err != nil {
		t.Fatal(err)
	}
	if err := restoreDiscardUndoSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != "edited locally\n" {
		t.Fatalf("expected undo to restore edited content, got %q", got)
	}
	// Windows 没有可执行位，文件权限恒为 0666，无法验证恢复。
	if info, err := os.Stat(file); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected undo to restore executable permission, got %o", info.Mode().Perm())
	}

	// Multi-file untracked directories must fall back to confirmation modal.
	subDir := filepath.Join(dir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "one.txt"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "two.txt"), []byte("2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dPlan, err := prepareDiscardPlan(ctx, dir, fileChange{path: "sub/", extra: "未跟踪"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := captureDiscardUndoSnapshot(dPlan); ok {
		t.Fatal("expected multi-file untracked directory to fall back to confirmation modal")
	}

	// Untracked file snapshot + undo + refuse to overwrite recreated file.
	untracked := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(untracked, []byte("draft\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	uPlan, err := prepareDiscardPlan(ctx, dir, fileChange{path: "notes.txt", extra: "未跟踪"})
	if err != nil {
		t.Fatal(err)
	}
	uSnap, ok := captureDiscardUndoSnapshot(uPlan)
	if !ok {
		t.Fatal("expected untracked regular file to be snappable for undo")
	}
	if err := executeDiscardPlan(ctx, dir, uPlan); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(untracked); !os.IsNotExist(err) {
		t.Fatalf("expected untracked file removed, err=%v", err)
	}
	if err := restoreDiscardUndoSnapshot(uSnap); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(untracked); string(got) != "draft\n" {
		t.Fatalf("expected untracked undo content, got %q", got)
	}
	if err := restoreDiscardUndoSnapshot(uSnap); err == nil {
		t.Fatal("expected untracked undo to refuse overwriting existing file")
	}

	// Files over maxDiscardUndoBytes must NOT claim undoability.
	big := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(big, make([]byte, maxDiscardUndoBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	bPlan, err := prepareDiscardPlan(ctx, dir, fileChange{path: "big.bin", extra: "未跟踪"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := captureDiscardUndoSnapshot(bPlan); ok {
		t.Fatal("expected oversized file to fall back to confirmation modal")
	}
}

func TestWorktreeHunkDiscardWithPatchIsReversible(t *testing.T) {
	dir, git := initTestRepo(t)
	file := filepath.Join(dir, "hunk.txt")
	if err := os.WriteFile(file, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "hunk.txt")
	git("commit", "-m", "initial")
	if err := os.WriteFile(file, []byte("a\nb-modified\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	origPatch, err := readIndexPatch(ctx, dir, "hunk.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	discarded, err := applyWorktreeHunkDiscardWithPatch(ctx, dir, "hunk.txt", origPatch, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(discarded) == 0 {
		t.Fatal("expected discarded patch bytes to be returned")
	}
	if got, _ := os.ReadFile(file); string(got) != "a\nb\nc\n" {
		t.Fatalf("expected hunk discarded, got %q", got)
	}
	if _, err := runGitExtraInput(ctx, dir, 16<<20, nil, discarded, "apply", "--whitespace=nowarn", "-"); err != nil {
		t.Fatalf("failed to re-apply discarded patch: %v", err)
	}
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), "b-modified") {
		t.Fatalf("expected patch undo to restore change, got %q", got)
	}
}

func TestCheckoutGuardFollowsTiers(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	git("commit", "-m", "init")
	git("branch", "feature")
	git("branch", "other")

	tab := newTab(1, dir)
	defer tab.cancel()
	tab.loaded = true
	tab.branch = "main"

	done := make(chan func(), 4)
	a := &app{
		tabs:          []*repoTab{tab},
		windowPage:    ui.NewSignal(windowPage{}),
		windowDrawer:  ui.NewSignal(windowDrawer{}),
		workspaceView: ui.NewSignal(workspaceView{}),
		windowDialogs: ui.NewSignal(windowDialogs{}),
		dispatch:      func(fn func()) { done <- fn },
	}
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.mountDialogs()
		})
	}, 800, 600)
	defer retireTester(tt)
	tt.Frame()

	// Clean tree branch switch executes directly without opening the guard modal.
	a.requestCheckoutBranch(tab, "feature")
	tt.Frame()
	if a.showCheckoutGuard || tt.HasText("确认切换分支？") {
		t.Fatal("expected clean branch switch to execute without confirmation modal")
	}
	select {
	case fn := <-done:
		fn()
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for clean branch checkout")
	}
	if got := strings.TrimSpace(string(git("branch", "--show-current"))); got != "feature" {
		t.Fatalf("expected branch feature after clean checkout, got %q", got)
	}

	// Dirty tree branch switch opens the mounted guard modal.
	tab.branch = "feature"
	tab.worktreeFiles = []fileChange{{path: "a.txt"}}
	a.requestCheckoutBranch(tab, "other")
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("确认切换分支？") || !tt.HasText("切换分支") || !tt.HasText("取消") {
		t.Fatalf("expected dirty checkout guard modal visible, got %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if a.showCheckoutGuard || tt.HasText("确认切换分支？") {
		t.Fatal("expected cancel to dismiss checkout guard modal")
	}
	if got := strings.TrimSpace(string(git("branch", "--show-current"))); got != "feature" {
		t.Fatalf("expected branch unchanged after cancel, got %q", got)
	}

	// Detaching HEAD via commit checkout always mounts the guard modal.
	tab.worktreeFiles = nil
	a.requestCheckoutCommit(tab, [20]byte{1})
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("检出为游离 HEAD？") {
		t.Fatalf("expected detached HEAD checkout modal visible, got %q", tt.Texts())
	}
}

func TestUndoToastActionTriggersAndDismisses(t *testing.T) {
	a := &app{}
	called := false
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			a.undoToastOverlay()
		})
	}, 640, 200)
	defer retireTester(tt)
	tt.Frame()

	a.showUndo("已删除备注", func() { called = true })
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("已删除备注") || !tt.HasText("撤销") {
		t.Fatalf("expected undo toast visible, got %q", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !called {
		t.Fatal("expected undo callback to run")
	}
	if tt.HasText("已删除备注") {
		t.Fatalf("expected undo toast dismissed after undo, got %q", tt.Texts())
	}
}
