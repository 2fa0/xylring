package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadSearchStreamFormatsAndLimits(t *testing.T) {
	t.Run("modern and older formats with newline path and rev prefix", func(t *testing.T) {
		raw := strings.Join([]string{
			"v1:dir/line\nname.txt\x0012\x00hello:world",
			"v1:old.txt\x007:alpha:beta",
			"v1:empty.txt\x003\x00",
			"v1:last.txt\x009\x00no-trailing-nl",
		}, "\n")
		got, stopped, overflow, err := readSearchStream(strings.NewReader(raw), "v1", 20, 4<<20)
		if err != nil || stopped || overflow {
			t.Fatalf("unexpected status: stopped=%v overflow=%v err=%v", stopped, overflow, err)
		}
		want := []repoSearchMatch{
			{Path: "dir/line\nname.txt", Line: 12, Text: "hello:world"},
			{Path: "old.txt", Line: 7, Text: "alpha:beta"},
			{Path: "empty.txt", Line: 3, Text: ""},
			{Path: "last.txt", Line: 9, Text: "no-trailing-nl"},
		}
		if len(got) != len(want) {
			t.Fatalf("len=%d want=%d: %+v", len(got), len(want), got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("[%d] got=%+v want=%+v", i, got[i], want[i])
			}
		}
	})

	t.Run("long line under byte limit succeeds", func(t *testing.T) {
		longText := "needle-" + strings.Repeat("a", 200*1024)
		raw := "big.txt\x001\x00" + longText + "\n"
		got, stopped, overflow, err := readSearchStream(strings.NewReader(raw), "", 10, 1<<20)
		if err != nil || stopped || overflow || len(got) != 1 || got[0].Text != longText {
			t.Fatalf("unexpected result: len=%d stopped=%v overflow=%v err=%v", len(got), stopped, overflow, err)
		}
	})

	t.Run("overflow before limit", func(t *testing.T) {
		raw := "big.txt\x001\x00" + strings.Repeat("x", 1024) + "\n"
		_, stopped, overflow, err := readSearchStream(strings.NewReader(raw), "", 10, 256)
		if err != nil || stopped || !overflow {
			t.Fatalf("expected overflow=true: stopped=%v overflow=%v err=%v", stopped, overflow, err)
		}
	})

	t.Run("stops early at limit without draining reader", func(t *testing.T) {
		var buf bytes.Buffer
		for i := 1; i <= 500; i++ {
			fmt.Fprintf(&buf, "f.txt\x00%d\x00needle-%d\n", i, i)
		}
		tr := &countingReader{r: bytes.NewReader(buf.Bytes())}
		got, stopped, overflow, err := readSearchStream(tr, "", 5, 4<<20)
		if err != nil || !stopped || overflow {
			t.Fatalf("expected stopped=true: stopped=%v overflow=%v err=%v", stopped, overflow, err)
		}
		if len(got) != 5 || got[0].Line != 1 || got[4].Line != 5 {
			t.Fatalf("unexpected matches: %+v", got)
		}
		// bufio reads in 16 KiB chunks, so total bytes consumed stays well below full buffer if larger.
		if len(buf.Bytes()) > 16*1024 && tr.n >= len(buf.Bytes()) {
			t.Fatalf("stream drained entire input: read=%d total=%d", tr.n, len(buf.Bytes()))
		}
	})
}

type countingReader struct {
	r *bytes.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func TestSearchRepoContentStreamingWorktreeAndRev(t *testing.T) {
	ctx := context.Background()
	dir, run := initTestGitRepo(t)
	var b strings.Builder
	for i := 1; i <= 2500; i++ {
		fmt.Fprintf(&b, "match-needle line %04d\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-m", "add matches")
	rev := run("rev-parse", "HEAD")

	// Overwrite worktree so we prove rev search reads committed snapshot.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("match-needle worktree 1\nmatch-needle worktree 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	wt, err := searchRepoContent(ctx, dir, "match-needle", "", 200)
	if err != nil || len(wt) != 2 || wt[0].Text != "match-needle worktree 1" {
		t.Fatalf("worktree search mismatch: len=%d err=%v", len(wt), err)
	}

	got, err := searchRepoContent(ctx, dir, "match-needle", rev, 200)
	if err != nil {
		t.Fatalf("rev search failed: %v", err)
	}
	if len(got) != 200 {
		t.Fatalf("got %d matches, want 200", len(got))
	}
	if got[0].Path != "a.txt" || got[0].Line != 1 || got[0].Text != "match-needle line 0001" {
		t.Fatalf("unexpected first match: %+v", got[0])
	}
	if got[199].Line != 200 || got[199].Text != "match-needle line 0200" {
		t.Fatalf("unexpected last match: %+v", got[199])
	}

	// Zero matches vs real error vs cancelled context are distinct.
	empty, err := searchRepoContent(ctx, dir, "no-such-token-xyz", rev, 200)
	if err != nil || len(empty) != 0 {
		t.Fatalf("zero matches = (%v, %v), want (nil, nil)", empty, err)
	}
	if _, err := searchRepoContent(ctx, dir, "match-needle", "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", 200); err == nil {
		t.Fatal("invalid rev must return error")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := searchRepoContent(cancelCtx, dir, "match-needle", rev, 200); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled search error = %v, want context.Canceled", err)
	}
	// Ensure subsequent search runs cleanly (no stuck slot or leaked state).
	done := make(chan error, 1)
	go func() {
		_, e := searchRepoContent(ctx, dir, "match-needle", rev, 20)
		done <- e
	}()
	select {
	case e := <-done:
		if e != nil {
			t.Fatalf("post-cancel search failed: %v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("post-cancel search timed out")
	}
}

func initBenchGitRepo(b *testing.B) (string, func(args ...string) string) {
	b.Helper()
	dir := b.TempDir()
	run := func(args ...string) string {
		b.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			b.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	run("config", "user.name", "Alice")
	run("config", "user.email", "alice@example.com")
	return dir, run
}

func BenchmarkSearchRepoContentTailSize(b *testing.B) {
	ctx := context.Background()
	for _, extra := range []int{0, 2000, 20000} {
		b.Run(fmt.Sprintf("extra=%d", extra), func(b *testing.B) {
			dir, run := initBenchGitRepo(b)
			var content strings.Builder
			total := 200 + extra
			for i := 1; i <= total; i++ {
				fmt.Fprintf(&content, "needle-token row-%05d payload-abcdefghijklmnopqrstuvwxyz\n", i)
			}
			if err := os.WriteFile(filepath.Join(dir, "data.txt"), []byte(content.String()), 0o600); err != nil {
				b.Fatal(err)
			}
			run("add", "data.txt")
			run("commit", "-m", "bench")
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				matches, err := searchRepoContent(ctx, dir, "needle-token", "", 200)
				if err != nil {
					b.Fatal(err)
				}
				if len(matches) != 200 {
					b.Fatalf("len=%d", len(matches))
				}
			}
		})
	}
}
