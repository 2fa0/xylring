package board

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTestBoardPath(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(BoardEnvDirKey, filepath.Join(dir, "board"))
	oldCfg := UserConfigDir
	UserConfigDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { UserConfigDir = oldCfg })
	path, err := BoardConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func TestBoardStatusCanonicalization(t *testing.T) {
	dir, path := setupTestBoardPath(t)

	_, task, err := BoardAddTaskWithOptions(BoardAddTaskOptions{
		Title:  "canonical add",
		Status: "completed",
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != BoardDone {
		t.Fatalf("add status = %q, want %q", task.Status, BoardDone)
	}

	if _, task, err = BoardUpdateTask(task.ID, BoardTaskPatch{Status: statusPtr("in_progress")}); err != nil {
		t.Fatal(err)
	} else if task.Status != BoardDoing {
		t.Fatalf("update status = %q, want %q", task.Status, BoardDoing)
	}

	if _, task, err = BoardMoveTask(task.ID, "已完成", "", false); err != nil {
		t.Fatal(err)
	} else if task.Status != BoardDone {
		t.Fatalf("move status = %q, want %q", task.Status, BoardDone)
	}

	raw := `{
  "version": 1,
  "next_seq": 3,
  "tasks": [
    {"id": "T-1", "title": "done task", "status": "completed"},
    {"id": "T-2", "title": "wip task", "status": "in_progress"}
  ]
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	bf, err := ReadBoardFileAt(path)
	if err != nil {
		t.Fatal(err)
	}
	if bf.Tasks[0].Status != BoardDone || bf.Tasks[1].Status != BoardDoing {
		t.Fatalf("read statuses = %q, %q", bf.Tasks[0].Status, bf.Tasks[1].Status)
	}

	importPath := filepath.Join(dir, "import.json")
	bundleJSON := []byte(`{"version":1,"tasks":[{"id":"T-10","title":"imported done","status":"completed"},{"id":"T-11","title":"imported wip","status":"in_progress"}]}`)
	if err := os.WriteFile(importPath, bundleJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	bundle, err := parseBoardImportFile(importPath)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Tasks[0].Status != BoardDone || bundle.Tasks[1].Status != BoardDoing {
		t.Fatalf("import statuses = %q, %q", bundle.Tasks[0].Status, bundle.Tasks[1].Status)
	}
}

func statusPtr(s BoardStatus) *BoardStatus { return &s }

func TestBoardToggleNoteTaskAtomic(t *testing.T) {
	setupTestBoardPath(t)

	_, task, err := BoardAddTaskWithOptions(BoardAddTaskOptions{Title: "checklist"})
	if err != nil {
		t.Fatal(err)
	}
	noteText := "- [ ] alpha\n- [ ] beta"
	_, task, err = BoardAddNote(task.ID, noteText, "human", "")
	if err != nil {
		t.Fatal(err)
	}
	noteID := task.Notes[0].ID

	// Toggle two different items using the original line positions & texts.
	if _, _, err := BoardToggleNoteTask(task.ID, noteID, 1, "alpha", true); err != nil {
		t.Fatal(err)
	}
	if _, task, err = BoardToggleNoteTask(task.ID, noteID, 2, "beta", true); err != nil {
		t.Fatal(err)
	}
	want := "- [x] alpha\n- [x] beta"
	if task.Notes[0].Text != want {
		t.Fatalf("after double toggle = %q, want %q", task.Notes[0].Text, want)
	}

	// External line inserted above shifts line numbers; unique text match still succeeds.
	shifted := "header line\n- [x] alpha\n- [x] beta"
	if _, _, err := BoardUpdateNote(task.ID, noteID, shifted); err != nil {
		t.Fatal(err)
	}
	if _, task, err = BoardToggleNoteTask(task.ID, noteID, 2, "beta", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(task.Notes[0].Text, "- [ ] beta") {
		t.Fatalf("shifted toggle lost update: %q", task.Notes[0].Text)
	}

	// Duplicate items after shift become ambiguous and must fail without overwriting.
	dup := "header\n- [ ] same\n- [ ] same"
	if _, _, err := BoardUpdateNote(task.ID, noteID, dup); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BoardToggleNoteTask(task.ID, noteID, 1, "same", true); err == nil {
		t.Fatal("ambiguous shifted toggle succeeded")
	}

	// Deleted note returns an error.
	if _, _, err := BoardDeleteNote(task.ID, noteID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := BoardToggleNoteTask(task.ID, noteID, 1, "same", true); err == nil {
		t.Fatal("toggle on deleted note succeeded")
	}
}
