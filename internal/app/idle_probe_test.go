//go:build !windows

package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/2fa0/xylring/internal/gitx"
)

type cpuSnapshot struct {
	selfUser  time.Duration
	selfSys   time.Duration
	childUser time.Duration
	childSys  time.Duration
}

func readCPU() cpuSnapshot {
	var self, child syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &self)
	_ = syscall.Getrusage(syscall.RUSAGE_CHILDREN, &child)
	tv := func(t syscall.Timeval) time.Duration {
		return time.Duration(t.Sec)*time.Second + time.Duration(t.Usec)*time.Microsecond
	}
	return cpuSnapshot{
		selfUser:  tv(self.Utime),
		selfSys:   tv(self.Stime),
		childUser: tv(child.Utime),
		childSys:  tv(child.Stime),
	}
}

func (a cpuSnapshot) sub(b cpuSnapshot) cpuSnapshot {
	return cpuSnapshot{
		selfUser:  a.selfUser - b.selfUser,
		selfSys:   a.selfSys - b.selfSys,
		childUser: a.childUser - b.childUser,
		childSys:  a.childSys - b.childSys,
	}
}

func (c cpuSnapshot) selfTotal() time.Duration  { return c.selfUser + c.selfSys }
func (c cpuSnapshot) childTotal() time.Duration { return c.childUser + c.childSys }

func gitSubcmdFromLog(cmd string) string {
	fields := strings.Fields(cmd)
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if strings.HasPrefix(f, "-") {
			if f == "-c" || f == "-C" {
				i++
			}
			continue
		}
		return f
	}
	return cmd
}

type gitDelta struct {
	total    int
	byCmd    map[string]int
	wallSum  time.Duration
	maxCalls int
}

func snapshotGitLogID() uint64 {
	gitx.GitLog.Mu.Lock()
	defer gitx.GitLog.Mu.Unlock()
	return gitx.GitLog.Next
}

func collectGitDelta(afterID uint64) gitDelta {
	gitx.GitLog.Mu.Lock()
	defer gitx.GitLog.Mu.Unlock()
	d := gitDelta{byCmd: map[string]int{}}
	for _, c := range gitx.GitLog.Calls {
		if c.ID <= afterID {
			continue
		}
		d.total++
		d.byCmd[gitSubcmdFromLog(c.Command)]++
		d.wallSum += time.Duration(c.MS) * time.Millisecond
	}
	return d
}

func formatCmdCounts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

func makeIdleProbeRepo(t *testing.T, dirtyFiles, fileBytes int) (string, string) {
	t.Helper()
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	repo := filepath.Join(root, "repo")
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	run(root, "init", "--bare", remote)
	run(repo, "init", "-b", "main")
	run(repo, "config", "user.name", "Alice")
	run(repo, "config", "user.email", "alice@example.com")
	payload := bytes.Repeat([]byte("line payload abcdefghijklmnopqrstuvwxyz\n"), max(1, fileBytes/40))
	for i := range max(1, dirtyFiles) {
		p := filepath.Join(repo, fmt.Sprintf("f%02d.txt", i))
		if err := os.WriteFile(p, payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run(repo, "add", ".")
	run(repo, "commit", "-m", "initial")
	run(repo, "remote", "add", "origin", remote)
	run(repo, "push", "-u", "origin", "main")
	for i := range dirtyFiles {
		p := filepath.Join(repo, fmt.Sprintf("f%02d.txt", i))
		if err := os.WriteFile(p, append(bytes.Clone(payload), []byte("edited\n")...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return repo, remote
}

// Run with: XYLRING_IDLE_PROBE=1 go test ./internal/app -run '^TestIdleBaselineProbe$' -v
func TestIdleBaselineProbe(t *testing.T) {
	if os.Getenv("XYLRING_IDLE_PROBE") != "1" {
		t.Skip("set XYLRING_IDLE_PROBE=1 to run idle baseline probe")
	}
	ctx := context.Background()

	runCycle := func(name, repo string, dirtyCount, fileBytes int) {
		t.Run(name, func(t *testing.T) {
			watch := newRefWatch(ctx, repo)
			meta, err := loadMeta(ctx, repo)
			if err != nil {
				t.Fatal(err)
			}
			_ = meta
			dirty, wtCache, err := pollWorktreeStatus(ctx, repo, nil)
			if err != nil {
				t.Fatal(err)
			}
			_ = dirty

			// 1. Steady-state cached status poll (what runs every 16s between 30s full checks).
			id0 := snapshotGitLogID()
			cpu0 := readCPU()
			t0 := time.Now()
			if watch.changed(ctx) {
				t.Fatal("refWatch unexpectedly reported change while idle")
			}
			_, wtCache, err = pollWorktreeStatus(ctx, repo, wtCache)
			if err != nil {
				t.Fatal(err)
			}
			wallCached := time.Since(t0)
			cpuCached := readCPU().sub(cpu0)
			gitCached := collectGitDelta(id0)

			// 2. Forced full check (when fullCheckInterval + worktreeFullCheckInterval expire even if refWatch unchanged).
			wtCacheExpired := *wtCache
			wtCacheExpired.checked = time.Now().Add(-(worktreeFullCheckInterval + time.Second))
			id1 := snapshotGitLogID()
			cpu1 := readCPU()
			t1 := time.Now()
			nextWatch := newRefWatch(ctx, repo)
			_ = watch.replaced(repo, nextWatch)
			if _, err := loadMeta(ctx, repo); err != nil {
				t.Fatal(err)
			}
			if _, _, err := pollWorktreeStatus(ctx, repo, &wtCacheExpired); err != nil {
				t.Fatal(err)
			}
			wallFull := time.Since(t1)
			cpuFull := readCPU().sub(cpu1)
			gitFull := collectGitDelta(id1)

			// 3. Inactive sidebar summary check (every 10s; worktrees every 30s).
			id2 := snapshotGitLogID()
			cpu2 := readCPU()
			t2 := time.Now()
			_ = queryRepoSummaryWithWorktrees(ctx, repo, false)
			wallSum := time.Since(t2)
			cpuSum := readCPU().sub(cpu2)
			gitSum := collectGitDelta(id2)

			id3 := snapshotGitLogID()
			cpu3 := readCPU()
			t3 := time.Now()
			_ = queryRepoSummaryWithWorktrees(ctx, repo, true)
			wallSumWt := time.Since(t3)
			cpuSumWt := readCPU().sub(cpu3)
			gitSumWt := collectGitDelta(id3)

			// In 10 minutes (600 s) in steady state (16 s backoff):
			// - 30 s boundary triggers full refresh: 20 times (600 / 30)
			// - Remaining 16 s ticks trigger cached poll: ~17 times (37 total ticks - 20 full)
			// - Sidebar summary runs every 10 s: 60 times (20 with worktree list, 40 without)
			const fullPer10m = 20
			const cachedPer10m = 17
			activeCalls10m := fullPer10m*gitFull.total + cachedPer10m*gitCached.total
			activeSelf10m := time.Duration(fullPer10m)*cpuFull.selfTotal() + time.Duration(cachedPer10m)*cpuCached.selfTotal()
			activeChild10m := time.Duration(fullPer10m)*cpuFull.childTotal() + time.Duration(cachedPer10m)*cpuCached.childTotal()

			sidebarCalls10m := 40*gitSum.total + 20*gitSumWt.total
			sidebarSelf10m := 40*cpuSum.selfTotal() + 20*cpuSumWt.selfTotal()
			sidebarChild10m := 40*cpuSum.childTotal() + 20*cpuSumWt.childTotal()

			t.Logf("repo dirty=%d fileBytes=%d", dirtyCount, fileBytes)
			t.Logf("cached tick (16s): git=%d (%s) wall=%s selfCPU=%s childCPU=%s",
				gitCached.total, formatCmdCounts(gitCached.byCmd), wallCached, cpuCached.selfTotal(), cpuCached.childTotal())
			t.Logf("full tick   (30s): git=%d (%s) wall=%s selfCPU=%s childCPU=%s",
				gitFull.total, formatCmdCounts(gitFull.byCmd), wallFull, cpuFull.selfTotal(), cpuFull.childTotal())
			t.Logf("sidebar summary  : git=%d (%s) wall=%s selfCPU=%s childCPU=%s",
				gitSum.total, formatCmdCounts(gitSum.byCmd), wallSum, cpuSum.selfTotal(), cpuSum.childTotal())
			t.Logf("sidebar +worktree: git=%d (%s) wall=%s selfCPU=%s childCPU=%s",
				gitSumWt.total, formatCmdCounts(gitSumWt.byCmd), wallSumWt, cpuSumWt.selfTotal(), cpuSumWt.childTotal())
			t.Logf("10m projection (active 1 repo, 20 full + 17 cached): git=%d selfCPU=%s childCPU=%s totalCPU=%s (%.3f%% of 1 core)",
				activeCalls10m, activeSelf10m, activeChild10m, activeSelf10m+activeChild10m,
				float64(activeSelf10m+activeChild10m)/float64(10*time.Minute)*100)
			// Phase 2.1 (5m full check interval, no fsWatcher): 2 full + 35 cached ticks in 10m.
			p21Calls := 2*gitFull.total + 35*gitCached.total
			p21Self := 2*cpuFull.selfTotal() + 35*cpuCached.selfTotal()
			p21Child := 2*cpuFull.childTotal() + 35*cpuCached.childTotal()
			t.Logf("10m projection Phase 2.1 (polling only, 2 full + 35 cached): git=%d selfCPU=%s childCPU=%s totalCPU=%s (%.3f%% of 1 core)",
				p21Calls, p21Self, p21Child, p21Self+p21Child,
				float64(p21Self+p21Child)/float64(10*time.Minute)*100)
			// Phase 2.2a (healthy fsWatcher + 5m safety-net): 2 full + 0 idle cached ticks in 10m.
			p22Calls := 2 * gitFull.total
			p22Self := 2 * cpuFull.selfTotal()
			p22Child := 2 * cpuFull.childTotal()
			t.Logf("10m projection Phase 2.2a (fsWatcher idle, 2 safety-net full): git=%d selfCPU=%s childCPU=%s totalCPU=%s (%.3f%% of 1 core)",
				p22Calls, p22Self, p22Child, p22Self+p22Child,
				float64(p22Self+p22Child)/float64(10*time.Minute)*100)
			// Sidebar summary with repoSummaryInterval=30s and repoSummaryWorktreesInterval=2m: 15 without + 5 with worktrees.
			s21Calls := 15*gitSum.total + 5*gitSumWt.total
			s21Self := 15*cpuSum.selfTotal() + 5*cpuSumWt.selfTotal()
			s21Child := 15*cpuSum.childTotal() + 5*cpuSumWt.childTotal()
			t.Logf("10m projection (per visible sidebar repo, legacy 10s, 40+20): git=%d selfCPU=%s childCPU=%s totalCPU=%s (%.3f%% of 1 core)",
				sidebarCalls10m, sidebarSelf10m, sidebarChild10m, sidebarSelf10m+sidebarChild10m,
				float64(sidebarSelf10m+sidebarChild10m)/float64(10*time.Minute)*100)
			t.Logf("10m projection (per visible sidebar repo, Phase 2.1 30s/2m, 15+5): git=%d selfCPU=%s childCPU=%s totalCPU=%s (%.3f%% of 1 core)",
				s21Calls, s21Self, s21Child, s21Self+s21Child,
				float64(s21Self+s21Child)/float64(10*time.Minute)*100)
		})
	}

	cleanRepo, _ := makeIdleProbeRepo(t, 0, 1024)
	runCycle("clean_repo", cleanRepo, 0, 1024)

	dirtyRepo, _ := makeIdleProbeRepo(t, 20, 1<<20)
	runCycle("dirty_20x1MiB", dirtyRepo, 20, 1<<20)

	// Measure concurrency peak when 5 sidebar summaries + active repo full check run together.
	t.Run("concurrency_peak", func(t *testing.T) {
		repos := make([]string, 6)
		for i := range repos {
			r, _ := makeIdleProbeRepo(t, 5, 64<<10)
			repos[i] = r
		}
		var stop atomic.Bool
		var maxGitInFlight, maxRemoteInFlight atomic.Int64
		doneMon := make(chan struct{})
		go func() {
			defer close(doneMon)
			for !stop.Load() {
				g := int64(len(gitSlots))
				r := int64(len(remoteSlots))
				for {
					cur := maxGitInFlight.Load()
					if g <= cur || maxGitInFlight.CompareAndSwap(cur, g) {
						break
					}
				}
				for {
					cur := maxRemoteInFlight.Load()
					if r <= cur || maxRemoteInFlight.CompareAndSwap(cur, r) {
						break
					}
				}
				time.Sleep(200 * time.Microsecond)
			}
		}()

		id0 := snapshotGitLogID()
		t0 := time.Now()
		var wg sync.WaitGroup
		// Active repo full check
		wg.Go(func() {
			_, _ = loadMeta(ctx, repos[0])
			_, _, _ = pollWorktreeStatus(ctx, repos[0], nil)
		})
		// 5 sidebar summary repos capped at 3 workers (matches refreshSummaryBatch)
		jobs := make(chan string, 5)
		for _, r := range repos[1:] {
			jobs <- r
		}
		close(jobs)
		for range maxSummaryWorkers {
			wg.Go(func() {
				for r := range jobs {
					_ = queryRepoSummaryWithWorktrees(ctx, r, true)
				}
			})
		}
		// Foreground interactive read competing for gitSlots
		var fgWait time.Duration
		wg.Go(func() {
			ft := time.Now()
			_, _ = runGit(ctx, repos[0], "log", "-n", "50", "--oneline")
			fgWait = time.Since(ft)
		})
		wg.Wait()
		stop.Store(true)
		<-doneMon
		delta := collectGitDelta(id0)
		t.Logf("overlap batch wall=%s fgLogWall=%s peakGitSlots=%d/%d peakRemoteSlots=%d/%d totalGitCalls=%d (%s)",
			time.Since(t0), fgWait, maxGitInFlight.Load(), cap(gitSlots), maxRemoteInFlight.Load(), cap(remoteSlots),
			delta.total, formatCmdCounts(delta.byCmd))
	})

	// Real-repo check on Xylring itself (read-only).
	if cwd, err := os.Getwd(); err == nil {
		repoRoot := filepath.Clean(filepath.Join(cwd, "..", ".."))
		if isGitWorkTree(repoRoot) {
			t.Run("xylring_self_readonly", func(t *testing.T) {
				watch := newRefWatch(ctx, repoRoot)
				_, wtCache, err := pollWorktreeStatus(ctx, repoRoot, nil)
				if err != nil {
					t.Fatal(err)
				}
				id0 := snapshotGitLogID()
				cpu0 := readCPU()
				t0 := time.Now()
				_ = watch.changed(ctx)
				_, _, err = pollWorktreeStatus(ctx, repoRoot, wtCache)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("xylring cached tick: git=%d (%s) wall=%s selfCPU=%s childCPU=%s",
					collectGitDelta(id0).total, formatCmdCounts(collectGitDelta(id0).byCmd),
					time.Since(t0), readCPU().sub(cpu0).selfTotal(), readCPU().sub(cpu0).childTotal())

				wtExpired := *wtCache
				wtExpired.checked = time.Now().Add(-(worktreeFullCheckInterval + time.Second))
				id1 := snapshotGitLogID()
				cpu1 := readCPU()
				t1 := time.Now()
				_, _ = loadMeta(ctx, repoRoot)
				_, _, _ = pollWorktreeStatus(ctx, repoRoot, &wtExpired)
				d1 := collectGitDelta(id1)
				t.Logf("xylring full tick  : git=%d (%s) wall=%s selfCPU=%s childCPU=%s",
					d1.total, formatCmdCounts(d1.byCmd),
					time.Since(t1), readCPU().sub(cpu1).selfTotal(), readCPU().sub(cpu1).childTotal())
			})
		}
	}
}
