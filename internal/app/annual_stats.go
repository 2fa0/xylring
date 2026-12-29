package app

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	prov "github.com/2fa0/xylring/internal/provenance"
)

type lineDelta struct{ added, deleted int }
type annualCommit struct {
	hash                        [20]byte
	path, email, alias, subject string
	at                          time.Time
	origin                      provenance
	lineDelta
}
type annualData struct {
	commits []annualCommit
	emails  map[string]bool
	errors  []string
	cache   map[[20]byte]lineDelta
}

const (
	annualCacheMagic          = "XAD1"
	annualCacheRecordBytes    = 28 // 20-byte hash + uint32 added + uint32 deleted
	maxAnnualDeltaCacheCounts = 200_000
	annualScanWorkers         = 4
)

var annualCacheMu sync.Mutex

func annualDeltaCachePath() (string, error) {
	return configFile("annual-deltas.bin")
}

func legacyAnnualDeltaCachePath() string {
	dir, err := userConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "xylring", "annual-deltas.bin")
}

func loadAnnualDeltaCacheFrom(path string) map[[20]byte]lineDelta {
	out := map[[20]byte]lineDelta{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer func() { _ = f.Close() }()
	var header [8]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return out
	}
	if string(header[:4]) != annualCacheMagic {
		return out
	}
	count := int(binary.LittleEndian.Uint32(header[4:8]))
	if count <= 0 || count > maxAnnualDeltaCacheCounts {
		return out
	}
	buf := make([]byte, count*annualCacheRecordBytes)
	if _, err := io.ReadFull(f, buf); err != nil {
		return out
	}
	out = make(map[[20]byte]lineDelta, count)
	for i := 0; i < count; i++ {
		off := i * annualCacheRecordBytes
		var h [20]byte
		copy(h[:], buf[off:off+20])
		added := int(binary.LittleEndian.Uint32(buf[off+20 : off+24]))
		deleted := int(binary.LittleEndian.Uint32(buf[off+24 : off+28]))
		out[h] = lineDelta{added: added, deleted: deleted}
	}
	return out
}

func loadAnnualDeltaCacheUnlocked() map[[20]byte]lineDelta {
	path, err := annualDeltaCachePath()
	if err != nil {
		return map[[20]byte]lineDelta{}
	}
	if _, statErr := os.Stat(path); statErr == nil {
		return loadAnnualDeltaCacheFrom(path)
	} else if os.IsNotExist(statErr) {
		if legacy := legacyAnnualDeltaCachePath(); legacy != "" && legacy != path {
			if got := loadAnnualDeltaCacheFrom(legacy); len(got) > 0 {
				return got
			}
		}
	}
	return map[[20]byte]lineDelta{}
}

// loadAnnualDeltaCache reads immutable commit hash -> line delta pairs.
// It contains no paths, authors, or commit messages.
func loadAnnualDeltaCache() map[[20]byte]lineDelta {
	annualCacheMu.Lock()
	defer annualCacheMu.Unlock()
	return loadAnnualDeltaCacheUnlocked()
}

func saveAnnualDeltaCacheUnlocked(entries map[[20]byte]lineDelta) {
	if len(entries) == 0 {
		return
	}
	path, err := annualDeltaCachePath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	count := min(len(entries), maxAnnualDeltaCacheCounts)
	buf := make([]byte, 8+count*annualCacheRecordBytes)
	copy(buf[:4], annualCacheMagic)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(count))
	i := 0
	for h, d := range entries {
		if i >= count {
			break
		}
		off := 8 + i*annualCacheRecordBytes
		copy(buf[off:off+20], h[:])
		binary.LittleEndian.PutUint32(buf[off+20:off+24], uint32(max(0, d.added)))
		binary.LittleEndian.PutUint32(buf[off+24:off+28], uint32(max(0, d.deleted)))
		i++
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "annual-deltas-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(buf); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
	}
}

func saveAnnualDeltaCache(entries map[[20]byte]lineDelta) {
	annualCacheMu.Lock()
	defer annualCacheMu.Unlock()
	saveAnnualDeltaCacheUnlocked(entries)
}

// mergeSaveAnnualDeltaCache merges newly computed deltas into the latest on-disk
// cache under a mutex and skips rewriting when no entry actually changed.
func mergeSaveAnnualDeltaCache(newDeltas map[[20]byte]lineDelta) {
	if len(newDeltas) == 0 {
		return
	}
	annualCacheMu.Lock()
	defer annualCacheMu.Unlock()
	merged := loadAnnualDeltaCacheUnlocked()
	changed := false
	for h, d := range newDeltas {
		if cur, ok := merged[h]; !ok || cur != d {
			merged[h] = d
			changed = true
		}
	}
	if !changed {
		return
	}
	saveAnnualDeltaCacheUnlocked(merged)
}

type annualStats struct {
	rows                                      []annualCommit
	months                                    [12]int
	days                                      [367]int
	calendar                                  [12][31][4]int
	hours                                     [24]int
	active, longest, human, unknown, detected int
	agents, models                            map[string]int
	lineDelta
}

func foldCaseCounts(raw map[string]map[string]int) map[string]int {
	out := make(map[string]int, len(raw))
	for _, variants := range raw {
		total := 0
		best, bestCount := "", -1
		for name, n := range variants {
			total += n
			if n > bestCount || (n == bestCount && (name < best)) {
				best, bestCount = name, n
			}
		}
		if total > 0 {
			out[best] = total
		}
	}
	return out
}

func (d annualData) summarize(path string, all bool, month int) annualStats {
	s := annualStats{agents: map[string]int{}, models: map[string]int{}}
	agentCases := map[string]map[string]int{}
	modelCases := map[string]map[string]int{}
	addCase := func(dst map[string]map[string]int, label string) {
		key := strings.ToLower(strings.TrimSpace(label))
		if key == "" {
			return
		}
		m := dst[key]
		if m == nil {
			m = map[string]int{}
			dst[key] = m
		}
		m[label]++
	}
	seen := map[[20]byte]bool{}
	for _, c := range d.commits {
		if path != "" && c.path != path || (!all && !d.emails[c.email] && !d.emails[c.alias]) || seen[c.hash] {
			continue
		}
		seen[c.hash] = true
		s.months[c.at.Month()-1]++
		source := c.origin.Source()
		s.calendar[c.at.Month()-1][c.at.Day()-1][source]++
		if month != 0 && int(c.at.Month()) != month {
			continue
		}
		s.rows = append(s.rows, c)
		s.days[c.at.YearDay()]++
		s.hours[c.at.Hour()]++
		s.added += c.added
		s.deleted += c.deleted
		switch source {
		case prov.Unknown:
			s.unknown++
		case prov.Human:
			s.human++
		default:
			if source == prov.Detected {
				s.detected++
			}
			addCase(agentCases, prov.NormalizeAgent(c.origin.Agent))
			if c.origin.Model != "" {
				addCase(modelCases, normalizeModel(c.origin.Model))
			}
		}
	}
	s.agents = foldCaseCounts(agentCases)
	s.models = foldCaseCounts(modelCases)
	streak := 0
	for _, n := range s.days {
		if n == 0 {
			streak = 0
			continue
		}
		streak++
		s.active++
		s.longest = max(streak, s.longest)
	}
	return s
}

type annualRepoResult struct {
	path    string
	email   string
	rows    []annualCommit
	missing [][20]byte
	err     error
}

func uniqueAnnualPaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func scanAnnualReposMeta(ctx context.Context, paths []string, year int, old map[[20]byte]lineDelta) (annualData, []annualRepoResult) {
	unique := uniqueAnnualPaths(paths)
	results := make([]annualRepoResult, len(unique))
	if len(unique) > 0 {
		workers := min(annualScanWorkers, len(unique))
		jobs := make(chan int, len(unique))
		for i := range unique {
			jobs <- i
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for i := range jobs {
					if ctx.Err() != nil {
						return
					}
					path := unique[i]
					res := annualRepoResult{path: path}
					if b, err := runGit(ctx, path, "config", "--get", "user.email"); err == nil {
						if email := strings.ToLower(strings.TrimSpace(string(b))); email != "" {
							res.email = email
						}
					}
					rows, missing, err := annualLogMeta(ctx, path, year, old)
					res.rows = rows
					res.missing = missing
					res.err = err
					results[i] = res
				}
			}()
		}
		wg.Wait()
	}

	d := annualData{emails: map[string]bool{}, cache: map[[20]byte]lineDelta{}}
	for _, res := range results {
		if res.path == "" {
			continue
		}
		if res.email != "" {
			d.emails[res.email] = true
		}
		if res.err != nil {
			d.errors = append(d.errors, res.path+" · "+res.err.Error())
			continue
		}
		for _, c := range res.rows {
			if delta, ok := old[c.hash]; ok {
				d.cache[c.hash] = delta
			}
		}
		d.commits = append(d.commits, res.rows...)
	}
	slices.SortStableFunc(d.commits, func(a, b annualCommit) int { return b.at.Compare(a.at) })
	return d, results
}

func scanAnnualMissingDeltas(ctx context.Context, results []annualRepoResult, onRepo func(changes map[[20]byte]lineDelta, errMsg string)) {
	type deltaJob struct {
		path   string
		input  string
		hashes [][20]byte
	}
	var jobs []deltaJob
	for _, res := range results {
		if res.err != nil || len(res.missing) == 0 {
			continue
		}
		var b strings.Builder
		b.Grow(len(res.missing) * 41)
		seen := make(map[[20]byte]bool, len(res.missing))
		hashes := make([][20]byte, 0, len(res.missing))
		for _, h := range res.missing {
			if seen[h] {
				continue
			}
			seen[h] = true
			hashes = append(hashes, h)
			b.WriteString(hashHex(h))
			b.WriteByte('\n')
		}
		jobs = append(jobs, deltaJob{path: res.path, input: b.String(), hashes: hashes})
	}
	if len(jobs) == 0 {
		return
	}
	workers := min(annualScanWorkers, len(jobs))
	ch := make(chan deltaJob, len(jobs))
	for _, j := range jobs {
		ch <- j
	}
	close(ch)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for j := range ch {
				if ctx.Err() != nil {
					return
				}
				changes, err := annualDeltas(ctx, j.path, j.input)
				if err != nil {
					if ctx.Err() == nil && onRepo != nil {
						onRepo(nil, j.path+" · "+err.Error())
					}
					continue
				}
				// Ensure empty/binary commits are cached as {0, 0} so they are not re-scanned.
				for _, h := range j.hashes {
					if _, ok := changes[h]; !ok {
						changes[h] = lineDelta{}
					}
				}
				if onRepo != nil {
					onRepo(changes, "")
				}
			}
		}()
	}
	wg.Wait()
}

// Re-read refs and identities, reusing only deltas for still-reachable commits.
func scanAnnual(ctx context.Context, paths []string, year int, old map[[20]byte]lineDelta) annualData {
	d, results := scanAnnualReposMeta(ctx, paths, year, old)
	var mu sync.Mutex
	scanAnnualMissingDeltas(ctx, results, func(changes map[[20]byte]lineDelta, errMsg string) {
		mu.Lock()
		defer mu.Unlock()
		if errMsg != "" {
			d.errors = append(d.errors, errMsg)
			return
		}
		for h, delta := range changes {
			d.cache[h] = delta
		}
	})
	for i := range d.commits {
		if delta, ok := d.cache[d.commits[i].hash]; ok {
			d.commits[i].lineDelta = delta
		}
	}
	return d
}

// scanAnnualProgressive returns commit metadata immediately via onMeta, then
// streams line-delta batches via onDeltas as each repository finishes diff-tree.
func scanAnnualProgressive(
	ctx context.Context,
	paths []string,
	year int,
	old map[[20]byte]lineDelta,
	onMeta func(data annualData, deltasPending bool),
	onDeltas func(changes map[[20]byte]lineDelta, errMsg string),
	onDone func(allDeltas map[[20]byte]lineDelta),
) {
	d, results := scanAnnualReposMeta(ctx, paths, year, old)
	pending := false
	for _, res := range results {
		if res.err == nil && len(res.missing) > 0 {
			pending = true
			break
		}
	}
	if ctx.Err() != nil {
		return
	}
	if onMeta != nil {
		onMeta(d, pending)
	}
	if !pending {
		if onDone != nil {
			onDone(nil)
		}
		return
	}
	var mu sync.Mutex
	computed := map[[20]byte]lineDelta{}
	scanAnnualMissingDeltas(ctx, results, func(changes map[[20]byte]lineDelta, errMsg string) {
		if errMsg != "" {
			if onDeltas != nil {
				onDeltas(nil, errMsg)
			}
			return
		}
		mu.Lock()
		for h, delta := range changes {
			computed[h] = delta
		}
		mu.Unlock()
		if onDeltas != nil {
			onDeltas(changes, "")
		}
	})
	if ctx.Err() != nil {
		return
	}
	if onDone != nil {
		onDone(computed)
	}
}

func annualLogMeta(ctx context.Context, path string, year int, old map[[20]byte]lineDelta) ([]annualCommit, [][20]byte, error) {
	format := "%H%x1f%ct%x1f%ae%x1f%aE%x1f" + provenanceFormat + "%x1f%s%x00"
	args := []string{"log", "--no-show-signature", "--no-notes", "--format=" + format, "--branches"}
	if _, err := runGit(ctx, path, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		args = append(args, "HEAD")
	}
	args = append(args, "--")
	var rows []annualCommit
	var missing [][20]byte
	err := streamLog(ctx, path, args, "", splitByte(0), func(sc *bufio.Scanner, _ *gitLease) error {
		for sc.Scan() {
			rec := strings.TrimLeft(sc.Text(), "\r\n")
			if rec == "" {
				continue
			}
			fields := strings.SplitN(rec, "\x1f", 6)
			if len(fields) != 6 {
				return errors.New(tr("无法解析提交记录"))
			}
			stamp, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				return err
			}
			at := time.Unix(stamp, 0)
			if at.Year() != year {
				continue
			}
			h, err := parseHash(fields[0])
			if err != nil {
				return err
			}
			if strings.HasPrefix(fields[4], "%(trailers:") {
				return errors.New(tr("当前 Git 不支持读取年轮字段"))
			}
			c := annualCommit{
				hash:    h,
				path:    path,
				at:      at,
				email:   strings.ToLower(fields[2]),
				alias:   strings.ToLower(fields[3]),
				origin:  parseProvenance(fields[4]),
				subject: fields[5],
			}
			if delta, ok := old[h]; ok {
				c.lineDelta = delta
			} else {
				missing = append(missing, h)
			}
			rows = append(rows, c)
		}
		return sc.Err()
	}, "GIT_NO_LAZY_FETCH=1")
	if err != nil {
		return nil, nil, err
	}
	return rows, missing, nil
}

// A merge contributes activity but no repeated diff of its parents.
func annualDeltas(ctx context.Context, path, input string) (map[[20]byte]lineDelta, error) {
	changes := map[[20]byte]lineDelta{}
	err := streamLog(ctx, path, []string{"diff-tree", "--stdin", "--root", "--numstat", "--find-renames=100%", "--no-ext-diff", "--no-textconv", "--no-abbrev", "--no-color"}, input, bufio.ScanLines, func(sc *bufio.Scanner, _ *gitLease) error {
		var h [20]byte
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				continue
			}
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) == 1 {
				id, e := parseHash(line)
				if e != nil {
					return e
				}
				h = id
				continue
			}
			if len(parts) != 3 || h == zeroHash {
				return errors.New(tr("无法解析改动行数"))
			}
			if parts[0] == "-" && parts[1] == "-" {
				continue
			}
			a, e := strconv.Atoi(parts[0])
			if e != nil {
				return e
			}
			b, e := strconv.Atoi(parts[1])
			if e != nil {
				return e
			}
			delta := changes[h]
			delta.added += a
			delta.deleted += b
			changes[h] = delta
		}
		return sc.Err()
	}, "GIT_NO_LAZY_FETCH=1")
	return changes, err
}
