package app

import (
	"testing"
	"time"
)

func TestSquashPreflightCannotAuthorizeLaterPublication(t *testing.T) {
	dir, git := initTestGitRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	git("commit", "--allow-empty", "-m", "first")
	git("commit", "--allow-empty", "-m", "second")
	head := git("rev-parse", "HEAD")
	queue := make(chan func(), 4)
	a := &app{dispatch: func(fn func()) { queue <- fn }}
	wait := func() {
		t.Helper()
		select {
		case fn := <-queue:
			fn()
		case <-time.After(15 * time.Second):
			t.Fatal("squash callback timed out")
		}
	}
	p := a.ensureSquash()
	p.repo.Set(dir)
	p.baseRef.Set("HEAD~2")
	p.message.Set("combined")
	a.checkSquashPublished()
	wait()
	if p.checkState.Peek() != "ready" || p.published.Peek() {
		t.Fatal("expected an unpublished range")
	}
	git("update-ref", "refs/remotes/origin/main", "HEAD~1")
	a.runSquash()
	wait()
	if p.errText.Peek() == "" || git("rev-parse", "HEAD") != head || git("for-each-ref", "refs/xylring-backup") != "" {
		t.Fatal("must refuse before starting the rewrite")
	}
	if a.write.busy || len(a.writes) != 0 {
		t.Fatal("write guard leaked")
	}
}

func TestSquashRecoveryRejectsBranchChange(t *testing.T) {
	dir, git := initTestGitRepo(t)
	git("commit", "--allow-empty", "-m", "base")
	base := git("rev-parse", "HEAD")
	git("commit", "--allow-empty", "-m", "original")
	head := git("rev-parse", "HEAD")
	git("checkout", "-b", "other", base)
	if ok, err := recoverSquashHead(dir, "refs/heads/main", head, base); ok || err == nil {
		t.Fatal("recovery should refuse after checkout")
	}
	if git("rev-parse", "other") != base {
		t.Fatal("recovery moved another branch")
	}
}
