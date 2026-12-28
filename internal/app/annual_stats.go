package app

import (
	"bufio"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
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

// Re-read refs and identities, reusing only deltas for still-reachable commits.
func scanAnnual(ctx context.Context, paths []string, year int, old map[[20]byte]lineDelta) annualData {
	d := annualData{emails: map[string]bool{}, cache: map[[20]byte]lineDelta{}}
	for _, path := range paths {
		if ctx.Err() != nil {
			break
		}
		if b, err := runGit(ctx, path, "config", "--get", "user.email"); err == nil {
			if email := strings.ToLower(strings.TrimSpace(string(b))); email != "" {
				d.emails[email] = true
			}
		}
		rows, err := annualLog(ctx, path, year, old, d.cache)
		if err != nil {
			d.errors = append(d.errors, path+" · "+err.Error())
			continue
		}
		d.commits = append(d.commits, rows...)
	}
	slices.SortStableFunc(d.commits, func(a, b annualCommit) int { return b.at.Compare(a.at) })
	return d
}

func annualLog(ctx context.Context, path string, year int, old, cache map[[20]byte]lineDelta) ([]annualCommit, error) {
	format := "%H%x1f%ct%x1f%ae%x1f%aE%x1f" + provenanceFormat + "%x1f%s%x00"
	args := []string{"log", "--no-show-signature", "--no-notes", "--format=" + format, "--branches"}
	if _, err := runGit(ctx, path, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		args = append(args, "HEAD")
	}
	args = append(args, "--")
	var rows []annualCommit
	var missing strings.Builder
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
			c := annualCommit{hash: h, path: path, at: at, email: strings.ToLower(fields[2]), alias: strings.ToLower(fields[3]), origin: parseProvenance(fields[4]), subject: fields[5]}
			rows = append(rows, c)
			if delta, ok := old[h]; ok {
				cache[h] = delta
			} else if _, ok := cache[h]; !ok {
				missing.WriteString(fields[0] + "\n")
			}
		}
		return sc.Err()
	}, "GIT_NO_LAZY_FETCH=1")
	if err != nil {
		return nil, err
	}
	if missing.Len() > 0 {
		changes, err := annualDeltas(ctx, path, missing.String())
		if err != nil {
			return nil, err
		}
		for _, c := range rows {
			if _, ok := cache[c.hash]; !ok {
				cache[c.hash] = changes[c.hash]
			}
		}
	}
	for i := range rows {
		rows[i].lineDelta = cache[rows[i].hash]
	}
	return rows, nil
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
