package app

import (
	"bufio"
	"context"
	"strings"
	"time"
)

const historyStatsPending = -2

type historyStatsCapability struct {
	checked time.Time
	allowed bool
}

func queryHistoryStatsCapability(ctx context.Context, dir string) historyStatsCapability {
	_, err := configCommand(ctx, dir, "--get-regexp", `^(extensions\.partialclone|remote\..*\.promisor)$`)
	if err == nil || configExit(err, 1) || isDockerRepoPath(dir) {
		return historyStatsCapability{checked: time.Now(), allowed: configExit(err, 1)}
	}
	return historyStatsCapability{}
}

func canReadHistoryStats(ctx context.Context, dir string) bool {
	return queryHistoryStatsCapability(ctx, dir).allowed
}

func (a *app) loadVisibleHistoryStats(t *repoTab) {
	if t.loading || t.historyStatsCancel != nil {
		return
	}
	first, last := t.list.Visible()
	if last < first {
		first, last = 0, 39
	} else {
		first, last = max(0, first-12), last+12
	}
	offset := t.worktreeOffset()
	from, to := max(0, first-offset), min(len(t.commits), last-offset+1)
	if from >= to {
		return
	}
	var hashes [][20]byte
	for i := from; i < to; i++ {
		c := &t.commits[i]
		if c.lines != historyStatsPending {
			continue
		}
		if n, ok := t.historyStats[c.hash]; ok {
			c.lines = n
		} else {
			hashes = append(hashes, c.hash)
		}
	}
	if len(hashes) == 0 {
		return
	}
	dir, gen, capability := t.path, t.generation, t.historyStatsCapability
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.historyStatsCancel = cancel
	go func() {
		defer cancel()
		if time.Since(capability.checked) >= time.Minute {
			capability = queryHistoryStatsCapability(ctx, dir)
		}
		var stats map[[20]byte]int32
		if capability.allowed {
			stats = scanHistoryStats(ctx, dir, hashes)
		}
		a.post(func() {
			if t.closed || t.generation != gen {
				return
			}
			t.historyStatsCancel = nil
			t.historyStatsCapability = capability
			if len(stats) != 0 {
				if t.historyStats == nil {
					t.historyStats = make(map[[20]byte]int32)
				}
				if len(t.historyStats)+len(stats) > 16384 {
					clear(t.historyStats)
				}
				for hash, n := range stats {
					t.historyStats[hash] = n
				}
			}
			for _, hash := range hashes {
				i := t.indexOf(hash)
				if i < 0 {
					continue
				}
				if n, ok := stats[hash]; ok {
					t.commits[i].lines = n
				} else {
					t.commits[i].lines = -1
				}
			}
		})
	}()
}

func readHistoryStats(ctx context.Context, dir string, hashes [][20]byte) map[[20]byte]int32 {
	// Partial clones can require a network fetch just to calculate a diff.
	if !canReadHistoryStats(ctx, dir) {
		return nil
	}
	return scanHistoryStats(ctx, dir, hashes)
}

func scanHistoryStats(ctx context.Context, dir string, hashes [][20]byte) map[[20]byte]int32 {
	var input strings.Builder
	for _, hash := range hashes {
		input.WriteString(hashHex(hash))
		input.WriteByte('\n')
	}
	stats := make(map[[20]byte]int32, len(hashes))
	args := []string{"log", "--no-walk=unsorted", "--no-color", "--format=%x1e%H", "--shortstat", "--stdin", "--"}
	_ = streamLog(ctx, dir, args, input.String(), splitByte(0x1e), func(sc *bufio.Scanner, _ *gitLease) error {
		for sc.Scan() {
			hash, lines := splitShortstat(strings.TrimSpace(sc.Text()))
			if h, err := parseHash(hash); err == nil {
				stats[h] = lines
			}
		}
		return sc.Err()
	}, "GIT_NO_LAZY_FETCH=1")
	return stats
}
