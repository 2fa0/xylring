package app

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type blameLine struct {
	hash       string
	origLine   int
	line       int
	author     string
	authorTime int64
	date       string
	summary    string
	origPath   string
	text       string
	groupStart bool
	groupEnd   bool
	groupIndex int
	groupRow   int
	groupSize  int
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
	out, err := runGitLimit(ctx, dir, 8<<20, args...)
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
				cur.authorTime = sec
				cur.date = time.Unix(sec, 0).Format("2006-01-02")
			}
		case "committer-time":
			if cur.date == "" {
				if sec, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64); err == nil && sec > 0 {
					cur.authorTime = sec
					cur.date = time.Unix(sec, 0).Format("2006-01-02")
				}
			}
		case "summary":
			cur.summary = val
		case "filename":
			cur.origPath = unquoteGitPath(val)
		}
	}
	computeBlameGroups(out)
	return out
}

func computeBlameGroups(lines []blameLine) (minTime, maxTime int64) {
	group := -1
	start := 0
	for i := range lines {
		if i == 0 || lines[i].hash != lines[i-1].hash {
			if i > 0 {
				sz := i - start
				for j := start; j < i; j++ {
					lines[j].groupSize = sz
				}
			}
			group++
			start = i
			lines[i].groupStart = true
			lines[i].groupRow = 0
		} else {
			lines[i].groupStart = false
			lines[i].groupRow = i - start
		}
		lines[i].groupEnd = i == len(lines)-1 || lines[i].hash != lines[i+1].hash
		lines[i].groupIndex = group

		if !lines[i].uncommitted() && lines[i].authorTime > 0 {
			if minTime == 0 || lines[i].authorTime < minTime {
				minTime = lines[i].authorTime
			}
			if lines[i].authorTime > maxTime {
				maxTime = lines[i].authorTime
			}
		}
	}
	if len(lines) > 0 {
		sz := len(lines) - start
		for j := start; j < len(lines); j++ {
			lines[j].groupSize = sz
		}
	}
	return minTime, maxTime
}

func blameAgeLevel(authorTime, minTime, maxTime int64) float32 {
	if authorTime <= 0 || maxTime <= 0 {
		return 0
	}
	if maxTime <= minTime {
		return 0.75
	}
	v := float64(authorTime-minTime) / float64(maxTime-minTime)
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return float32(v)
}

func blameAgeColor(theme *ui.Theme, line blameLine, minTime, maxTime int64) s.Color {
	if line.uncommitted() {
		return theme.Warning.Alpha(0.85)
	}
	level := blameAgeLevel(line.authorTime, minTime, maxTime)
	// Newer commits carry stronger accent intensity; older lines fade quietly.
	alpha := 0.14 + level*0.76
	return theme.Accent.Alpha(alpha)
}

func blameLineTooltip(line blameLine, currentPath string) string {
	var parts []string
	if line.uncommitted() {
		parts = append(parts, tr("未提交"))
	} else {
		head := line.shortHash()
		if line.author != "" {
			head += " · " + line.author
		}
		if line.date != "" {
			head += " · " + line.date
		}
		parts = append(parts, head)
	}
	if line.summary != "" {
		parts = append(parts, line.summary)
	}
	if line.origPath != "" && line.origPath != currentPath {
		parts = append(parts, tr("原路径：")+line.origPath)
	}
	return strings.Join(parts, "\n")
}

func expandTabsForDisplay(text string, tabWidth int) string {
	if tabWidth <= 0 || !strings.ContainsRune(text, '\t') {
		return text
	}
	var b strings.Builder
	b.Grow(len(text) + 8)
	col := 0
	for _, r := range text {
		if r == '\t' {
			pad := tabWidth - (col % tabWidth)
			for range pad {
				b.WriteByte(' ')
			}
			col += pad
			continue
		}
		b.WriteRune(r)
		col += blameDisplayRuneWidth(r)
	}
	return b.String()
}

func unquoteGitPath(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	inner := s[1 : len(s)-1]
	var out strings.Builder
	out.Grow(len(inner))
	for i := 0; i < len(inner); i++ {
		if inner[i] != '\\' || i+1 >= len(inner) {
			out.WriteByte(inner[i])
			continue
		}
		i++
		switch inner[i] {
		case 'a':
			out.WriteByte('\a')
		case 'b':
			out.WriteByte('\b')
		case 'f':
			out.WriteByte('\f')
		case 'n':
			out.WriteByte('\n')
		case 'r':
			out.WriteByte('\r')
		case 't':
			out.WriteByte('\t')
		case 'v':
			out.WriteByte('\v')
		case '\\':
			out.WriteByte('\\')
		case '"':
			out.WriteByte('"')
		case '0', '1', '2', '3', '4', '5', '6', '7':
			if i+2 < len(inner) &&
				inner[i+1] >= '0' && inner[i+1] <= '7' &&
				inner[i+2] >= '0' && inner[i+2] <= '7' {
				v := int(inner[i]-'0')*64 + int(inner[i+1]-'0')*8 + int(inner[i+2]-'0')
				out.WriteByte(byte(v))
				i += 2
			} else {
				out.WriteByte('\\')
				out.WriteByte(inner[i])
			}
		default:
			out.WriteByte('\\')
			out.WriteByte(inner[i])
		}
	}
	return out.String()
}

func blameDisplayRuneWidth(r rune) int {
	if r == 0 || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if r < 0x1100 {
		return 1
	}
	switch {
	case (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2329 && r <= 0x232A) ||
		(r >= 0x2E80 && r <= 0x303E) ||
		(r >= 0x3040 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1FAFF) ||
		(r >= 0x20000 && r <= 0x3FFFF):
		return 2
	default:
		return 1
	}
}

func displayWidthCols(text string) int {
	cols := 0
	for _, r := range text {
		cols += blameDisplayRuneWidth(r)
	}
	return cols
}

func maxDisplayLineCols(lines []blameLine, tabWidth int) int {
	maxCols := 0
	for _, l := range lines {
		n := displayWidthCols(expandTabsForDisplay(l.text, tabWidth))
		if n > maxCols {
			maxCols = n
		}
	}
	return maxCols
}

func tokenizeBlameLines(filePath string, lines []blameLine, edTheme *editor.Theme, defaultText s.Color) [][]ui.Span {
	out := make([][]ui.Span, len(lines))
	if len(lines) == 0 {
		return out
	}
	lang := editor.LanguageFor(filePath)
	var tok editor.Tokenizer
	if lang != nil {
		if _, isHF := lang.Tokenizer.(editor.HighlighterFunc); !isHF {
			tok = lang.Tokenizer
		}
	}
	var tokens []editor.Token
	var state uint64
	for i, l := range lines {
		display := expandTabsForDisplay(l.text, 4)
		if display == "" {
			out[i] = []ui.Span{{Text: " ", Style: s.TextColor(defaultText)}}
			continue
		}
		if tok == nil || edTheme == nil {
			out[i] = []ui.Span{{Text: display, Style: s.TextColor(defaultText)}}
			continue
		}
		tokens, state = tok.Tokenize(display, state, tokens[:0])
		if len(tokens) == 0 {
			out[i] = []ui.Span{{Text: display, Style: s.TextColor(defaultText)}}
			continue
		}
		spans := make([]ui.Span, 0, len(tokens))
		pos := 0
		for _, tk := range tokens {
			end := tk.End
			if end > len(display) {
				end = len(display)
			}
			if end <= pos {
				continue
			}
			ts := edTheme.Tokens[tk.Kind]
			col := ts.Color
			if col.A == 0 {
				col = defaultText
			}
			st := s.TextColor(col)
			if ts.Bold && ts.Italic {
				st = s.Of(st, s.FontWeight(600), s.Italic(true))
			} else if ts.Bold {
				st = s.Of(st, s.FontWeight(600))
			} else if ts.Italic {
				st = s.Of(st, s.Italic(true))
			}
			spans = append(spans, ui.Span{Text: display[pos:end], Style: st})
			pos = end
		}
		if pos < len(display) {
			spans = append(spans, ui.Span{Text: display[pos:], Style: s.TextColor(defaultText)})
		}
		out[i] = spans
	}
	return out
}

func filterBlameMatches(lines []blameLine, query string) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []int
	for i, l := range lines {
		if strings.Contains(strings.ToLower(l.text), q) ||
			strings.Contains(strings.ToLower(l.author), q) ||
			strings.Contains(strings.ToLower(l.hash), q) ||
			strings.Contains(strings.ToLower(l.summary), q) {
			out = append(out, i)
		}
	}
	return out
}

func parseBlameLineJump(query string, totalLines int) (int, bool) {
	q := strings.TrimSpace(query)
	if !strings.HasPrefix(q, ":") || totalLines <= 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(q[1:]))
	if err != nil || n < 1 || n > totalLines {
		return 0, false
	}
	return n, true
}
