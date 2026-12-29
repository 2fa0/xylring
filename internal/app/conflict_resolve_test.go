package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestConflictParserEnhancements(t *testing.T) {
	t.Run("custom marker size 9", func(t *testing.T) {
		raw := []byte("head\n<<<<<<<<< HEAD\nours\n||||||||| base\nancestor\n=========\ntheirs\n>>>>>>>>> feat\ntail\n")
		doc, err := parseConflictDocument(raw)
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		if len(doc.Blocks) != 1 {
			t.Fatalf("expected 1 block, got %d", len(doc.Blocks))
		}
		blk := doc.Blocks[0]
		if blk.MarkerLen != 9 || !blk.HasBase || blk.BaseText != "ancestor\n" || blk.OursText != "ours\n" || blk.TheirsText != "theirs\n" {
			t.Fatalf("unexpected block: %+v", blk)
		}
		unresolved, rem := renderResolvedConflict(doc)
		if rem != 1 || !strings.Contains(unresolved, "||||||||| base\nancestor\n") {
			t.Fatalf("unresolved render lost base or marker len: rem=%d out=%q", rem, unresolved)
		}
		if !hasConflictMarkers("||||||||| base\n") {
			t.Fatal("hasConflictMarkers must detect 9-char base marker")
		}
	})

	t.Run("empty base segment preserved", func(t *testing.T) {
		raw := []byte("<<<<<<< HEAD\nours\n||||||| base\n=======\ntheirs\n>>>>>>> feat\n")
		doc, err := parseConflictDocument(raw)
		if err != nil {
			t.Fatalf("parse failed: %v", err)
		}
		if len(doc.Blocks) != 1 || !doc.Blocks[0].HasBase || doc.Blocks[0].BaseText != "" {
			t.Fatalf("expected HasBase=true with empty BaseText, got %+v", doc.Blocks)
		}
		out, rem := renderResolvedConflict(doc)
		if rem != 1 || !strings.Contains(out, "||||||| base\n") {
			t.Fatalf("expected empty base marker preserved in unresolved output: %q", out)
		}
	})

	t.Run("nested markers rejected", func(t *testing.T) {
		raw := []byte("<<<<<<< HEAD\n<<<<<<< inner\nours\n=======\ntheirs\n>>>>>>> feat\n")
		_, err := parseConflictDocument(raw)
		if !errors.Is(err, errConflictNestedMarkers) {
			t.Fatalf("expected errConflictNestedMarkers, got %v", err)
		}
	})

	t.Run("both joins without trailing newline", func(t *testing.T) {
		raw := []byte("<<<<<<< HEAD\nleft=======\n=======\nright\n>>>>>>> feat\n")
		_ = raw
		doc := conflictDocument{
			LineEnding: "\n",
			Parts:      []string{"", ""},
			Blocks: []conflictBlock{{
				OursText:   "left",
				TheirsText: "right",
				Choice:     conflictBoth,
			}},
		}
		out, rem := renderResolvedConflict(doc)
		if rem != 0 || out != "left\nright" {
			t.Fatalf("expected newline inserted between EOF sides, got rem=%d out=%q", rem, out)
		}
	})

	t.Run("CRLF line ending preserved", func(t *testing.T) {
		raw := []byte("top\r\n<<<<<<< HEAD\r\nours\r\n=======\r\ntheirs\r\n>>>>>>> feat\r\nbottom\r\n")
		doc, err := parseConflictDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		if doc.LineEnding != "\r\n" {
			t.Fatalf("expected CRLF, got %q", doc.LineEnding)
		}
		doc.Blocks[0].Choice = conflictManual
		doc.Blocks[0].ManualText = "line1\nline2\n"
		out, rem := renderResolvedConflict(doc)
		if rem != 0 || out != "top\r\nline1\r\nline2\r\nbottom\r\n" {
			t.Fatalf("CRLF not preserved: rem=%d out=%q", rem, out)
		}
	})

	t.Run("non-marker lines ignored", func(t *testing.T) {
		if hasConflictMarkers("<<<<<<<foo\n=======bar\n|||||||baz\n>>>>>>>qux\n") {
			t.Fatal("non-marker lines must not trigger hasConflictMarkers")
		}
	})
}

func makeMergeConflictRepo(t *testing.T, fileName, baseText, mainText, featText string) (string, func(...string) string) {
	t.Helper()
	dir, run := initTestGitRepo(t)
	write := func(name, content string, perm os.FileMode) {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), perm); err != nil {
			t.Fatal(err)
		}
	}
	write(fileName, baseText, 0o755)
	run("add", fileName)
	run("commit", "-m", "base")

	run("checkout", "-b", "feat")
	write(fileName, featText, 0o755)
	run("add", fileName)
	run("commit", "-m", "feat")

	run("checkout", "main")
	write(fileName, mainText, 0o755)
	run("add", fileName)
	run("commit", "-m", "main")

	cmd := exec.Command("git", "merge", "feat")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("expected merge conflict, but succeeded: %s", out)
	}
	return dir, run
}

func TestConflictSnapshotResolveMarkAndProtections(t *testing.T) {
	ctx := context.Background()
	dir, run := makeMergeConflictRepo(t, "run.sh", "base\n", "main\n", "feat\n")

	// 1. stageAll must refuse while unmerged entries exist.
	if err := unstageAll(ctx, dir); !errors.Is(err, errWorktreeHasConflicts) {
		t.Fatalf("unstage all: %v", err)
	}
	if err := stageAll(ctx, dir); !errors.Is(err, errWorktreeHasConflicts) {
		t.Fatalf("expected errWorktreeHasConflicts from stageAll, got %v", err)
	}

	// 2. Capture snapshot and inspect -> Mode A.
	insp, err := inspectConflictFile(ctx, dir, "run.sh")
	if err != nil {
		t.Fatalf("inspectConflictFile failed: %v", err)
	}
	if insp.Mode != conflictModeInline || len(insp.Doc.Blocks) != 1 || insp.Snapshot.XY != "UU" {
		t.Fatalf("unexpected inspection: mode=%v blocks=%d xy=%q", insp.Mode, len(insp.Doc.Blocks), insp.Snapshot.XY)
	}

	// 3. External edit invalidates snapshot.
	snap := insp.Snapshot
	abs := filepath.Join(dir, "run.sh")
	origBytes, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, append(origBytes, []byte("extra\n")...), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveConflictText(ctx, snap, "resolved\n"); !errors.Is(err, errConflictSnapshotStale) {
		t.Fatalf("expected stale snapshot error after external edit, got %v", err)
	}
	// Restore original bytes for save-only -> Mode C -> mark resolved flow.
	if err := os.WriteFile(abs, origBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	// 4. Save-only writes file, preserves exec bit, and transitions to Mode C.
	digest, err := resolveConflictText(ctx, snap, "resolved\n")
	if err != nil {
		t.Fatalf("resolveConflictText failed: %v", err)
	}
	if digest != sha256.Sum256([]byte("resolved\n")) {
		t.Fatalf("unexpected digest")
	}
	info, err := os.Stat(abs)
	if err != nil {
		t.Fatal(err)
	}
	// Windows 没有可执行位，文件权限恒为 0666，无法验证保留。
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected executable permission preserved, got %v", info.Mode().Perm())
	}
	inspC, err := inspectConflictFile(ctx, dir, "run.sh")
	if err != nil {
		t.Fatal(err)
	}
	if inspC.Mode != conflictModePending {
		t.Fatalf("expected Mode C (pending) after save-only, got %v", inspC.Mode)
	}

	// 5. markConflictResolved stages and verifies stage 0.
	if err := markConflictResolved(ctx, inspC.Snapshot, inspC.Snapshot.SHA256, true); err != nil {
		t.Fatalf("markConflictResolved failed: %v", err)
	}
	inConflict, err := isFileInConflict(ctx, dir, "run.sh")
	if err != nil || inConflict {
		t.Fatalf("expected file no longer in conflict, got (%v, %v)", inConflict, err)
	}
	if got := strings.TrimSpace(run("show", ":run.sh")); got != "resolved" {
		t.Fatalf("expected staged content 'resolved', got %q", got)
	}
}

func TestConflictSideResolutionDUAndUD(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "base-a\n")
	write("b.txt", "base-b\n")
	run("add", ".")
	run("commit", "-m", "base")

	run("checkout", "-b", "feat")
	write("a.txt", "feat-a\n")
	run("rm", "b.txt")
	run("add", "-A")
	run("commit", "-m", "feat")

	run("checkout", "main")
	run("rm", "a.txt")
	write("b.txt", "main-b\n")
	run("add", "-A")
	run("commit", "-m", "main")

	cmd := exec.Command("git", "merge", "feat")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("expected conflict: %s", out)
	}

	// a.txt is DU: can keep theirs or delete, cannot keep ours.
	inspA, err := inspectConflictFile(ctx, dir, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if inspA.Mode != conflictModeDecision || inspA.DecisionKind != conflictDecisionDU || inspA.CanKeepOurs || !inspA.CanKeepTheirs || !inspA.CanDelete {
		t.Fatalf("unexpected DU inspection: %+v", inspA)
	}
	if err := resolveConflictSide(ctx, inspA.Snapshot, conflictFileSideOurs); err == nil {
		t.Fatal("expected keeping ours to fail on DU")
	}
	if err := resolveConflictSide(ctx, inspA.Snapshot, conflictFileSideTheirs); err != nil {
		t.Fatalf("keep theirs on DU failed: %v", err)
	}
	if got := strings.TrimSpace(run("show", ":a.txt")); got != "feat-a" {
		t.Fatalf("expected feat-a staged, got %q", got)
	}

	// b.txt is UD: delete removes from index and worktree.
	inspB, err := inspectConflictFile(ctx, dir, "b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if inspB.Mode != conflictModeDecision || inspB.DecisionKind != conflictDecisionUD || !inspB.CanKeepOurs || inspB.CanKeepTheirs || !inspB.CanDelete {
		t.Fatalf("unexpected UD inspection: %+v", inspB)
	}
	if err := resolveConflictSide(ctx, inspB.Snapshot, conflictFileSideDelete); err != nil {
		t.Fatalf("delete on UD failed: %v", err)
	}
	if in, _ := isFileInConflict(ctx, dir, "b.txt"); in {
		t.Fatal("b.txt must no longer be unmerged after delete")
	}
}

func TestConflictResolveSessionBatchUndoFindAndContext(t *testing.T) {
	longCtx := strings.Repeat("ctx line\n", 15) + "needle_in_folded_ctx\n" + strings.Repeat("ctx tail\n", 15)
	raw := []byte(
		longCtx +
			"<<<<<<< HEAD\nours-1\n||||||| base\nbase-1\n=======\ntheirs-1\n>>>>>>> feat\n" +
			"middle\n" +
			"<<<<<<< HEAD\nours-2\n=======\ntheirs-2\n>>>>>>> feat\n" +
			"<<<<<<< HEAD\nours-3\n=======\ntheirs-3\n>>>>>>> feat\n",
	)
	doc, err := parseConflictDocument(raw)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	cs := newConflictResolveSession("/tmp/repo", "app.go", "merge")
	cs.inspection = &conflictInspection{
		Mode: conflictModeInline,
		Doc:  doc,
	}

	if cs.blockCount() != 3 || cs.remainingCount() != 3 {
		t.Fatalf("unexpected counts: blocks=%d rem=%d", cs.blockCount(), cs.remainingCount())
	}
	if cs.canSave("/tmp/repo") {
		t.Fatal("must not allow save while unresolved blocks remain")
	}

	// Pick base on block 0 and draft on block 2; batch accept theirs should touch only block 1.
	cs.setChoice(0, conflictBase)
	cs.draftSignalFor(2).Set("custom-3\n")
	touched := cs.applyBatchChoice(conflictTheirs)
	if touched != 1 {
		t.Fatalf("expected batch choice to touch 1 untouched block, got %d", touched)
	}
	if cs.choices[0] != conflictBase || cs.choices[1] != conflictTheirs || cs.choices[2] != conflictUnresolved {
		t.Fatalf("unexpected choices after batch: %+v", cs.choices)
	}

	// Single-step undo reverts only block 1.
	if !cs.undoBatchChoice() {
		t.Fatal("expected undoBatchChoice to succeed")
	}
	if cs.choices[1] != conflictUnresolved || cs.choices[0] != conflictBase {
		t.Fatalf("unexpected choices after batch undo: %+v", cs.choices)
	}

	// Find inside folded context part 0 auto-expands part 0.
	if cs.expandedContext[0] {
		t.Fatal("part 0 should start collapsed")
	}
	cs.findQuery.Set("needle_in_folded_ctx")
	cs.updateFindMatches()
	if len(cs.findMatches) != 1 || !cs.expandedContext[0] {
		t.Fatalf("expected find to match and expand folded context part 0: matches=%d expanded=%v", len(cs.findMatches), cs.expandedContext[0])
	}

	cs.collapseAllContext()
	if len(cs.expandedContext) != 0 {
		t.Fatal("collapseAllContext did not clear expanded map")
	}
	cs.expandAllContext()
	if !cs.expandedContext[0] {
		t.Fatal("expandAllContext did not expand part 0")
	}

	// Step through unresolved blocks (1 -> 2 -> 1).
	cs.activeBlock = 0
	cs.stepBlock(1)
	if cs.activeBlock != 1 {
		t.Fatalf("expected stepBlock(+1) to jump to unresolved block 1, got %d", cs.activeBlock)
	}

	// Confirm remaining choices -> canSave becomes true and assembleText has no markers.
	cs.setChoice(1, conflictOurs)
	cs.confirmEdit(2)
	if !cs.canSave("/tmp/repo") {
		t.Fatal("expected canSave=true once all blocks resolved without markers")
	}
	assembled := cs.assembleText()
	if hasConflictMarkers(assembled) || !strings.Contains(assembled, "base-1") || !strings.Contains(assembled, "ours-2") || !strings.Contains(assembled, "custom-3") {
		t.Fatalf("unexpected assembled output: %q", assembled)
	}
	// Docker repo must remain read-only.
	dockerKey := dockerRepoKey(repoTarget{
		context:   "default",
		endpoint:  "unix:///var/run/docker.sock",
		container: strings.Repeat("a", 64),
		path:      "/workspace/repo",
	})
	if cs.canSave(dockerKey) {
		t.Fatal("docker repo must never allow in-app conflict save")
	}
}

func TestConflictModeAInlineEditPreservesFocus(t *testing.T) {
	raw := []byte("top\n<<<<<<< HEAD\nours\n=======\ntheirs\n>>>>>>> feat\nbottom\n")
	doc, err := parseConflictDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	tab := newTab(1, "/tmp/work/conflict-focus")
	tab.loaded = true
	tab.operation = "merge"
	cs := tab.ensureConflictSession("a.txt")
	cs.inspection = &conflictInspection{
		Mode: conflictModeInline,
		Doc:  doc,
	}
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	tt := ui.NewTester(func() {
		ui.DynamicOn(cs.rev.Get, func(uint64) {
			a.renderConflictSessionBody(tab, cs)
		})
	}, 960, 700)
	tt.Frame()

	if err := tt.Click(tr("编辑")); err != nil {
		t.Fatalf("click edit: %v", err)
	}
	tt.Frame()
	if !cs.editing[0] {
		t.Fatal("block 0 should be in editing state")
	}
	if err := tt.Click(fmt.Sprintf(tr("编辑冲突 #%d"), 1)); err != nil {
		t.Fatalf("focus textarea: %v", err)
	}
	tt.Type("XYZ")
	tt.Frame()
	if got := cs.draftSignalFor(0).Peek(); !strings.Contains(got, "XYZ") {
		t.Fatalf("expected typed text preserved in stable draft signal, got %q", got)
	}
	if err := tt.Click(tr("确认编辑")); err != nil {
		t.Fatalf("click confirm edit: %v", err)
	}
	tt.Frame()
	if cs.editing[0] || cs.choices[0] != conflictManual || !cs.canSave(tab.path) {
		t.Fatalf("expected confirmed manual edit ready to save: editing=%v choice=%v canSave=%v", cs.editing[0], cs.choices[0], cs.canSave(tab.path))
	}
}

func TestConflictReviewDefaultViewAndSessionIsolation(t *testing.T) {
	tab := newTab(1, "/tmp/work/conflict-nav")
	tab.loaded = true
	tab.worktree = true
	tab.operation = "merge"
	tab.worktreeFiles = []fileChange{
		{status: "U", path: "a.txt", extra: "冲突", indexStatus: 'U', workStatus: 'U'},
		{status: "M", path: "b.txt", extra: "未暂存", indexStatus: ' ', workStatus: 'M'},
	}
	tab.setCompareFiles(expandWorktreeRows(tab.worktreeFiles))
	a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

	// Simulate an active conflict session with user choices and verify default view + session preservation.
	cs := tab.ensureConflictSession("a.txt")
	doc, err := parseConflictDocument([]byte("<<<<<<< HEAD\nx\n=======\ny\n>>>>>>> feat\n"))
	if err != nil {
		t.Fatal(err)
	}
	cs.inspection = &conflictInspection{Mode: conflictModeInline, Doc: doc}
	cs.setChoice(0, conflictOurs)

	a.openReviewFromInspectFile(tab, 0)
	cur, ok := tab.nav.currentEntry()
	if !ok || cur.target.view != reviewViewConflict {
		t.Fatalf("expected review mode to open conflict file in reviewViewConflict, got ok=%v view=%v", ok, cur.target.view)
	}

	// Switch to Diff and back to Conflict -> choice must remain intact.
	a.reviewSetView(tab, reviewViewDiff)
	a.reviewSetView(tab, reviewViewConflict)
	if tab.getConflictSession("a.txt").choices[0] != conflictOurs {
		t.Fatal("switching views lost conflict choice")
	}

	// Switch to normal unstaged file (defaults to Diff) and back -> choice must still be intact.
	a.openReviewFromInspectFile(tab, 1)
	if cur2, ok2 := tab.nav.currentEntry(); !ok2 || cur2.target.view != reviewViewDiff {
		t.Fatalf("expected normal unstaged file to default to reviewViewDiff, got ok=%v view=%v", ok2, cur2.target.view)
	}
	a.openReviewFromInspectFile(tab, 0)
	if tab.getConflictSession("a.txt").choices[0] != conflictOurs {
		t.Fatal("switching files lost conflict choice")
	}
}

func TestConflictOperationBannerStatesAndCloseGuard(t *testing.T) {
	t.Run("merge with unresolved conflicts disables continue", func(t *testing.T) {
		tab := newTab(1, "/tmp/work/banner-merge")
		tab.loaded = true
		tab.worktree = true
		tab.operation = "merge"
		tab.worktreeFiles = []fileChange{
			{status: "U", path: "a.txt", extra: "冲突", indexStatus: 'U', workStatus: 'U'},
		}
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(func() { a.operationBanner(tab) }, 900, 120)
		tt.Frame()
		if !tt.HasText(tr("继续合并")) || !tt.HasText(tr("中止")) {
			t.Fatalf("expected merge continue & abort buttons: %q", tt.Texts())
		}
		if tt.HasText(tr("跳过")) {
			t.Fatalf("merge must not show skip button: %q", tt.Texts())
		}
	})

	t.Run("rebase with all conflicts resolved enables continue and shows skip", func(t *testing.T) {
		tab := newTab(1, "/tmp/work/banner-rebase")
		tab.loaded = true
		tab.worktree = true
		tab.operation = "rebase"
		tab.worktreeFiles = []fileChange{
			{status: "M", path: "a.txt", extra: "已暂存", indexStatus: 'M', workStatus: ' '},
		}
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(func() { a.operationBanner(tab) }, 900, 120)
		tt.Frame()
		if !tt.HasText(tr("继续变基")) || !tt.HasText(tr("跳过")) || !tt.HasText(tr("中止")) {
			t.Fatalf("expected rebase continue/skip/abort buttons: %q", tt.Texts())
		}
		if !tt.HasText(fmt.Sprintf(tr("%s冲突已全部解决，可继续操作"), tr("变基"))) {
			t.Fatalf("expected all-resolved banner headline: %q", tt.Texts())
		}
	})

	t.Run("stash pop conflict without operation shows warning only", func(t *testing.T) {
		tab := newTab(1, "/tmp/work/banner-stash")
		tab.loaded = true
		tab.worktree = true
		tab.operation = ""
		tab.worktreeFiles = []fileChange{
			{status: "U", path: "a.txt", extra: "冲突", indexStatus: 'U', workStatus: 'U'},
		}
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}
		tt := ui.NewTester(func() { a.operationBanner(tab) }, 900, 120)
		tt.Frame()
		if !tt.HasText(tr("工作区存在冲突")) {
			t.Fatalf("expected generic conflict banner: %q", tt.Texts())
		}
		if tt.HasText(tr("中止")) || tt.HasText(tr("跳过")) {
			t.Fatalf("must not show operation buttons when operation is empty: %q", tt.Texts())
		}
	})

	t.Run("close guard reports unsaved conflict drafts", func(t *testing.T) {
		tab := newTab(1, "/tmp/work/close-guard")
		cs := tab.ensureConflictSession("a.txt")
		cs.choices[0] = conflictOurs
		a := &app{tabs: []*repoTab{tab}}
		busy := a.quitBusy()
		if !a.hasAnyUnsavedConflictDrafts() || busy != unsavedConflictDrafts {
			t.Fatalf("expected quitBusy()=%q, got %q", unsavedConflictDrafts, busy)
		}
		if got := closeGuardText(busy, false); !strings.Contains(got, "冲突解决草稿") {
			t.Fatalf("expected closeGuardText to mention conflict drafts, got %q", got)
		}
		tab.clearAllConflictSessions()
		if a.hasAnyUnsavedConflictDrafts() || a.quitBusy() != "" {
			t.Fatal("expected quitBusy() empty after clearing conflict sessions")
		}
	})
}

func TestConflictModeBSpecialTypes(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	writeBin := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeBin("bin.dat", []byte{0x00, 0x01, 0x02, 0x03})
	run("add", "bin.dat")
	run("commit", "-m", "base")

	run("checkout", "-b", "feat")
	writeBin("bin.dat", []byte{0x00, 0x09, 0x08, 0x07})
	run("add", "bin.dat")
	run("commit", "-m", "feat")

	run("checkout", "main")
	writeBin("bin.dat", []byte{0x00, 0x04, 0x05, 0x06})
	run("add", "bin.dat")
	run("commit", "-m", "main")

	cmd := exec.Command("git", "merge", "feat")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("expected binary conflict: %s", out)
	}

	insp, err := inspectConflictFile(ctx, dir, "bin.dat")
	if err != nil {
		t.Fatalf("inspect binary conflict: %v", err)
	}
	if insp.Mode != conflictModeDecision || insp.DecisionKind != conflictDecisionBinary || !insp.CanKeepOurs || !insp.CanKeepTheirs {
		t.Fatalf("unexpected binary inspection: %+v", insp)
	}
}

func TestConflictAuditRegressions(t *testing.T) {
	t.Run("find bar typing stays mounted and updates match count", func(t *testing.T) {
		raw := []byte("alpha\n<<<<<<< HEAD\nbeta\n=======\ngamma\n>>>>>>> feat\nalpha\n")
		doc, err := parseConflictDocument(raw)
		if err != nil {
			t.Fatal(err)
		}
		tab := newTab(1, "/tmp/work/conflict-find")
		tab.loaded = true
		cs := tab.ensureConflictSession("a.txt")
		cs.inspection = &conflictInspection{Mode: conflictModeInline, Doc: doc}
		cs.findOpen.Set(true)
		a := &app{tabs: []*repoTab{tab}, dispatch: func(func()) {}}

		tt := ui.NewTester(func() {
			a.renderReviewConflictView(tab, reviewFileTarget{path: "a.txt", view: reviewViewConflict})
		}, 960, 700)
		tt.Frame()
		tt.Type("alpha")
		tt.Frame()
		if cs.findQuery.Peek() != "alpha" || len(cs.findMatches) != 2 {
			t.Fatalf("expected findQuery='alpha' with 2 matches, got query=%q matches=%d", cs.findQuery.Peek(), len(cs.findMatches))
		}
		if !tt.HasText("1 / 2") {
			t.Fatalf("expected match counter '1 / 2' in find bar: %q", tt.Texts())
		}
	})

	t.Run("pruneResolvedConflictSessions clears stale drafts after external resolve", func(t *testing.T) {
		tab := newTab(1, "/tmp/work/conflict-prune")
		csA := tab.ensureConflictSession("a.txt")
		csA.choices[0] = conflictOurs
		csB := tab.ensureConflictSession("b.txt")
		csB.choices[0] = conflictTheirs

		// a.txt resolved (staged), b.txt still conflicted.
		tab.pruneResolvedConflictSessions([]fileChange{
			{path: "a.txt", extra: "已暂存", indexStatus: 'M', workStatus: ' '},
			{path: "b.txt", extra: "冲突", indexStatus: 'U', workStatus: 'U'},
		})
		if tab.getConflictSession("a.txt") != nil {
			t.Fatal("resolved conflict session for a.txt should be pruned")
		}
		if tab.getConflictSession("b.txt") == nil {
			t.Fatal("active conflict session for b.txt should remain")
		}
		// All files resolved.
		tab.pruneResolvedConflictSessions(nil)
		if tab.hasUnsavedConflictDrafts() {
			t.Fatal("all conflict sessions should be cleared when worktree is clean")
		}
	})

	t.Run("delete resolution succeeds on DU conflict", func(t *testing.T) {
		ctx := context.Background()
		dir, run := initTestGitRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "du.txt"), []byte("base\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", "du.txt")
		run("commit", "-m", "base")
		run("checkout", "-b", "feat")
		if err := os.WriteFile(filepath.Join(dir, "du.txt"), []byte("feat\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", "du.txt")
		run("commit", "-m", "feat")
		run("checkout", "main")
		run("rm", "du.txt")
		run("commit", "-m", "delete")
		cmd := exec.Command("git", "merge", "feat")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("expected DU conflict: %s", out)
		}
		insp, err := inspectConflictFile(ctx, dir, "du.txt")
		if err != nil {
			t.Fatal(err)
		}
		if err := resolveConflictSide(ctx, insp.Snapshot, conflictFileSideDelete); err != nil {
			t.Fatalf("delete on DU failed: %v", err)
		}
		if in, _ := isFileInConflict(ctx, dir, "du.txt"); in {
			t.Fatal("du.txt must not remain in conflict after delete")
		}
	})
}

func TestConflictDraftCancellationAndClose(t *testing.T) {
	tab := newTab(1, "/home/alice/projects/demo-app")
	a := &app{tabs: []*repoTab{tab}}
	cs := tab.ensureConflictSession("a.txt")
	doc, err := parseConflictDocument([]byte("one\r\n<<<<<<< HEAD\nleft\n=======\nright\n>>>>>>> feat\ntail\n"))
	if err != nil {
		t.Fatal(err)
	}
	cs.inspection = &conflictInspection{Mode: conflictModeInline, Doc: doc}
	cs.startEdit(0)
	cs.drafts[0].Set("discard\n")
	cs.cancelEdit(0)
	if cs.hasUnsavedWork() || cs.applyBatchChoice(conflictOurs) != 1 {
		t.Fatal("canceled draft still blocks batch")
	}
	cs.startEdit(0)
	cs.drafts[0].Set("keep\n")
	cs.confirmEdit(0)
	cs.startEdit(0)
	cs.drafts[0].Set("discard\n")
	cs.cancelEdit(0)
	if got := cs.assembleText(); got != "one\r\nkeep\ntail\n" {
		t.Fatalf("unexpected result %q", got)
	}
	a.closeRepoTree(tab.path)
	if !a.quitGuard.open || tab.closed || a.quitGuard.repo != tab.path {
		t.Fatal("missing close confirmation")
	}
	cs.clearChoice(0)
	if cs.hasUnsavedWork() {
		t.Fatal("undo left draft")
	}
}

func TestConflictLoadingSurvivesTabSwitch(t *testing.T) {
	dir, _ := makeMergeConflictRepo(t, "a.txt", "base\n", "one\n", "two\n")
	tab := newTab(1, dir)
	updates := make(chan func(), 4)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	cs := a.ensureConflictSessionLoaded(tab, "a.txt", false)
	tab.generation++
	waitUpdates(t, updates, func() bool { return !cs.loading })
	if cs.inspection == nil || cs.inspection.Mode != conflictModeInline {
		t.Fatalf("load failed: %s", cs.errText)
	}
}

func TestConflictOversizeExternalEdit(t *testing.T) {
	ctx := context.Background()
	dir, _ := makeMergeConflictRepo(t, "a.txt", "base\n", "one\n", "two\n")
	p := filepath.Join(dir, "a.txt")
	data := make([]byte, maxDiffBytes+1)
	if err := os.WriteFile(p, data, 0644); err != nil {
		t.Fatal(err)
	}
	snap, err := captureConflictSnapshot(ctx, dir, "a.txt")
	if err != nil || !snap.OverLimit {
		t.Fatalf("snapshot: %v", err)
	}
	data[0] = 1
	if err := os.WriteFile(p, data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := resolveConflictSide(ctx, snap, conflictFileSideOurs); !errors.Is(err, errConflictSnapshotStale) {
		t.Fatalf("external change missed: %v", err)
	}
}

func TestConflictJumpScrollsToMatch(t *testing.T) {
	tab := newTab(1, "/home/alice/projects/demo-app")
	cs := tab.ensureConflictSession("a.txt")
	doc, err := parseConflictDocument([]byte("<<<<<<< HEAD\nleft\n=======\nright\n>>>>>>> feat\n" + strings.Repeat("context\n", 80) + "needle\n"))
	if err != nil {
		t.Fatal(err)
	}
	cs.inspection = &conflictInspection{Mode: conflictModeInline, Doc: doc}
	a := &app{tabs: []*repoTab{tab}}
	tt := ui.NewTester(func() { a.renderReviewConflictView(tab, reviewFileTarget{path: "a.txt", view: reviewViewConflict}) }, 900, 400)
	defer retireTester(tt)
	tt.Frame()
	cs.findQuery.Set("needle")
	cs.updateFindMatches()
	tt.Frame()
	tt.Frame()
	if cs.scroll.Y() <= 0 {
		t.Fatal("match stayed off screen")
	}
}

func TestShortConflictMarkerAttribute(t *testing.T) {
	dir, _ := makeMergeConflictRepo(t, "a.txt", "base\n", "one\n", "two\n")
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("a.txt conflict-marker-size=5\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("<<<<< HEAD\none\n=====\ntwo\n>>>>> feat\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	insp, err := inspectConflictFile(ctx, dir, "a.txt")
	if err != nil || insp.Mode != conflictModeInline {
		t.Fatalf("mode=%v err=%v", insp.Mode, err)
	}
	if err := markConflictResolved(ctx, insp.Snapshot, insp.Snapshot.SHA256, true); !errors.Is(err, errConflictHasMarkers) {
		t.Fatalf("short markers staged: %v", err)
	}
}
