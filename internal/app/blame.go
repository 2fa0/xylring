package app

import (
	"context"
	"strconv"
	"strings"
	"time"
)

type blameLine struct {
	hash     string
	origLine int
	line     int
	author   string
	date     string
	origPath string
	text     string
}

func (b blameLine) shortHash() string {
	if len(b.hash) > 8 {
		return b.hash[:8]
	}
	return b.hash
}

func (b blameLine) uncommitted() bool {
	return len(b.hash) > 0 && strings.Trim(b.hash, "0") == ""
}

func queryInlineBlame(ctx context.Context, dir, target, filePath string, ignoreWhitespace, followRenames bool) ([]blameLine, error) {
	args := []string{"--literal-pathspecs", "blame", "--line-porcelain", "--date=short"}
	if ignoreWhitespace {
		args = append(args, "-w")
	}
	if followRenames {
		args = append(args, "-M", "-C")
	}
	if strings.TrimSpace(target) != "" {
		args = append(args, strings.TrimSpace(target))
	}
	args = append(args, "--", filePath)
	out, err := runGitLimit(ctx, dir, 4<<20, args...)
	if err != nil {
		return nil, err
	}
	return parseBlameLinePorcelain(string(out)), nil
}

func parseBlameLinePorcelain(raw string) []blameLine {
	lines := strings.Split(raw, "\n")
	var out []blameLine
	var cur blameLine
	inHeader := false
	for _, l := range lines {
		if !inHeader {
			if l == "" {
				continue
			}
			fields := strings.Fields(l)
			if len(fields) >= 3 && len(fields[0]) >= 7 {
				origLine, _ := strconv.Atoi(fields[1])
				finalLine, _ := strconv.Atoi(fields[2])
				cur = blameLine{
					hash:     fields[0],
					origLine: origLine,
					line:     finalLine,
				}
				inHeader = true
			}
			continue
		}
		if strings.HasPrefix(l, "\t") {
			cur.text = l[1:]
			out = append(out, cur)
			inHeader = false
			continue
		}
		key, val, ok := strings.Cut(l, " ")
		if !ok {
			continue
		}
		switch key {
		case "author":
			cur.author = val
		case "author-time":
			if sec, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil && sec > 0 {
				cur.date = time.Unix(sec, 0).Format("2006-01-02")
			}
		case "committer-time":
			if cur.date == "" {
				if sec, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil && sec > 0 {
					cur.date = time.Unix(sec, 0).Format("2006-01-02")
				}
			}
		case "filename":
			cur.origPath = val
		}
	}
	return out
}
