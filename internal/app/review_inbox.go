package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

var reviewCursorMu sync.Mutex

// reviewCursor persists the last confirmed review boundary for a repository/branch.
type reviewCursor struct {
	Repo       string    `json:"repo"`
	Branch     string    `json:"branch"`
	BaseCommit string    `json:"baseCommit"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type reviewInboxSnapshot struct {
	Repo      string
	Branch    string
	Base      string
	RoundEnd  string // pinned when opening review; commits arriving later stay for next round
	Commits   []commit
	Rewritten bool // true when Base is no longer an ancestor of HEAD (rebase/force-push)
}

func reviewCursorKey(repo, branch string) string {
	return canonicalRepoDir(repo) + "\x00" + strings.TrimSpace(branch)
}

func loadReviewCursorsUnlocked(path string) (map[string]reviewCursor, error) {
	b, err := os.ReadFile(path)
	// Read through to the old directory under reviewCursorMu. The first
	// successful update writes all cursors to the canonical directory.
	if os.IsNotExist(err) && path == defaultReviewInboxPath() {
		legacy := filepath.Join(filepath.Dir(filepath.Dir(path)), "xylring", "review_inbox.json")
		b, err = os.ReadFile(legacy)
	}
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]reviewCursor{}, nil
		}
		return nil, err
	}
	var list []reviewCursor
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	out := make(map[string]reviewCursor, len(list))
	for _, c := range list {
		out[reviewCursorKey(c.Repo, c.Branch)] = c
	}
	return out, nil
}

func loadReviewCursors(path string) (map[string]reviewCursor, error) {
	reviewCursorMu.Lock()
	defer reviewCursorMu.Unlock()
	return loadReviewCursorsUnlocked(path)
}

func saveReviewCursorsUnlocked(path string, cursors map[string]reviewCursor) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	list := make([]reviewCursor, 0, len(cursors))
	for _, c := range cursors {
		list = append(list, c)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".review_inbox-*.tmp")
	if err != nil {
		return err
	}
	tmp := tmpFile.Name()
	defer os.Remove(tmp)
	if _, err := tmpFile.Write(b); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func saveReviewCursors(path string, cursors map[string]reviewCursor) error {
	reviewCursorMu.Lock()
	defer reviewCursorMu.Unlock()
	return saveReviewCursorsUnlocked(path, cursors)
}

// updateReviewCursorFile serializes the read-modify-write cycle and refuses to
// overwrite the cursor file if reading the existing file fails.
func updateReviewCursorFile(path, repo, branch, roundEnd string) error {
	reviewCursorMu.Lock()
	defer reviewCursorMu.Unlock()
	cursors, err := loadReviewCursorsUnlocked(path)
	if err != nil {
		return fmt.Errorf("读取审阅游标失败，未覆盖原文件：%w", err)
	}
	if err := advanceReviewCursor(cursors, repo, branch, roundEnd); err != nil {
		return err
	}
	return saveReviewCursorsUnlocked(path, cursors)
}

func defaultReviewInboxPath() string {
	cfg, err := userConfigDir()
	if err != nil || cfg == "" {
		cfg = os.TempDir()
	}
	return filepath.Join(cfg, appConfigName, "review_inbox.json")
}

// inspectReviewInbox loads new commits between saved base and current HEAD (pinned as RoundEnd).
// If no cursor exists yet, it returns an empty list with Base==RoundEnd so history is not flooded.
// If the base commit was rewritten (not an ancestor of HEAD), Rewritten=true and Base is preserved.
func inspectReviewInbox(ctx context.Context, repo, branch string, cursors map[string]reviewCursor) (reviewInboxSnapshot, error) {
	headBytes, err := runGit(ctx, repo, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return reviewInboxSnapshot{}, err
	}
	head := strings.TrimSpace(string(headBytes))
	ref, err := runGit(ctx, repo, "symbolic-ref", "-q", "--short", "HEAD")
	if err != nil && gitCallExitCode(err) != 1 {
		return reviewInboxSnapshot{}, err
	}
	if err != nil {
		short, err := runGit(ctx, repo, "rev-parse", "--short", head)
		if err != nil {
			return reviewInboxSnapshot{}, err
		}
		ref = []byte("分离头指针 " + strings.TrimSpace(string(short)))
	}
	if strings.TrimSpace(string(ref)) != branch {
		return reviewInboxSnapshot{}, errors.New("HEAD 或当前分支已变化，请关闭后重新确认")
	}
	snap := reviewInboxSnapshot{
		Repo:     repo,
		Branch:   branch,
		RoundEnd: head,
	}
	key := reviewCursorKey(repo, branch)
	cur, exists := cursors[key]
	if !exists || cur.BaseCommit == "" {
		snap.Base = head
		return snap, nil
	}
	snap.Base = cur.BaseCommit
	if cur.BaseCommit == head {
		return snap, nil
	}
	// Check whether saved base is still an ancestor of HEAD.
	if _, err := runGit(ctx, repo, "merge-base", "--is-ancestor", cur.BaseCommit, head); err != nil {
		if gitCallExitCode(err) != 1 {
			return reviewInboxSnapshot{}, err
		}
		snap.Rewritten = true
		return snap, nil
	}
	logOut, err := runGitLimit(ctx, repo, 4<<20, "log", "--format=%H%x1f%an%x1f%at%x1f%s", cur.BaseCommit+".."+head)
	if err != nil {
		return snap, err
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(logOut), "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 4)
		if len(parts) < 4 {
			continue
		}
		var h [20]byte
		if parsed, err := parseHash(parts[0]); err == nil {
			h = parsed
		}
		var when int64
		if sec, err := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64); err == nil && sec > 0 {
			when = sec
		}
		snap.Commits = append(snap.Commits, commit{
			hash:    h,
			author:  parts[1],
			when:    when,
			subject: parts[3],
		})
	}
	return snap, nil
}

// advanceReviewCursor moves the saved base strictly to the pinned roundEnd,
// never skipping commits that arrived while the reviewer was inspecting.
func advanceReviewCursor(cursors map[string]reviewCursor, repo, branch, roundEnd string) error {
	if strings.TrimSpace(roundEnd) == "" {
		return errors.New("缺少本轮审阅终点")
	}
	cursors[reviewCursorKey(repo, branch)] = reviewCursor{
		Repo:       canonicalRepoDir(repo),
		Branch:     strings.TrimSpace(branch),
		BaseCommit: strings.TrimSpace(roundEnd),
		UpdatedAt:  time.Now(),
	}
	return nil
}
