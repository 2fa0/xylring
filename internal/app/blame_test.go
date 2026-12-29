package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestParseBlamePorcelainGroupsSummaryAndAge(t *testing.T) {
	raw := strings.Join([]string{
		"1111111111111111111111111111111111111111 1 1 2",
		"author Alice",
		"author-time 1704067200",
		"summary feat: init service",
		"filename service.go",
		"\tpackage service",
		"1111111111111111111111111111111111111111 2 2",
		"author Alice",
		"author-time 1704067200",
		"summary feat: init service",
		"filename service.go",
		"\t",
		"2222222222222222222222222222222222222222 3 3 1",
		"author Bob",
		"author-time 1706745600",
		"summary fix: handle edge case",
		"filename old_service.go",
		"\tfunc Run() {}",
		"0000000000000000000000000000000000000000 4 4 1",
		"author Not Committed Yet",
		"author-time 1706800000",
		"summary uncommitted",
		"filename service.go",
		"\t// wip",
	}, "\n")

	lines := parseBlameLinePorcelain(raw)
	if len(lines) != 4 {
		t.Fatalf("expected 4 blame lines, got %d", len(lines))
	}
	if !lines[0].groupStart || lines[0].groupEnd || lines[0].groupIndex != 0 {
		t.Fatalf("unexpected group flags on line 0: %+v", lines[0])
	}
	if lines[1].groupStart || !lines[1].groupEnd || lines[1].groupIndex != 0 {
		t.Fatalf("unexpected group flags on line 1: %+v", lines[1])
	}
	if !lines[2].groupStart || !lines[2].groupEnd || lines[2].groupIndex != 1 {
		t.Fatalf("unexpected group flags on line 2: %+v", lines[2])
	}
	if lines[2].summary != "fix: handle edge case" {
		t.Fatalf("expected summary parsed, got %q", lines[2].summary)
	}
	if !lines[3].uncommitted() {
		t.Fatalf("expected line 3 uncommitted, got hash=%q", lines[3].hash)
	}
	minT, maxT := computeBlameGroups(lines)
	if minT != 1704067200 || maxT != 1706745600 {
		t.Fatalf("unexpected age range: min=%d max=%d (should exclude uncommitted)", minT, maxT)
	}
	if got := blameAgeLevel(minT, minT, maxT); got != 0 {
		t.Fatalf("oldest age level = %v, want 0", got)
	}
	if got := blameAgeLevel(maxT, minT, maxT); got != 1 {
		t.Fatalf("newest age level = %v, want 1", got)
	}
	if got := blameAgeLevel(minT, minT, minT); got != 0.75 {
		t.Fatalf("single-commit age level = %v, want 0.75", got)
	}
}

func TestBlameHelpersTabsSyntaxAndSearch(t *testing.T) {
	if got := expandTabsForDisplay("\tfoo\tbar", 4); got != "    foo bar" {
		t.Fatalf("expandTabsForDisplay = %q, want %q", got, "    foo bar")
	}

	lines := []blameLine{
		{line: 1, hash: "aaaa1111bbbb2222", author: "Alice", summary: "add handler", text: "func main() {"},
		{line: 2, hash: "cccc3333dddd4444", author: "Bob", summary: "log error", text: "\treturn // done"},
	}
	theme := editor.DefaultTheme(ui.LightTheme())
	spans := tokenizeBlameLines("main.go", lines, theme, ui.LightTheme().Text)
	if len(spans) != 2 {
		t.Fatalf("expected 2 span slices, got %d", len(spans))
	}
	if len(spans[0]) < 2 {
		t.Fatalf("expected Go line tokenized into multiple spans, got %d", len(spans[0]))
	}

	if got := filterBlameMatches(lines, "bob"); len(got) != 1 || got[0] != 1 {
		t.Fatalf("author match = %v, want [1]", got)
	}
	if got := filterBlameMatches(lines, "handler"); len(got) != 1 || got[0] != 0 {
		t.Fatalf("summary match = %v, want [0]", got)
	}
	if got := filterBlameMatches(lines, "cccc3333"); len(got) != 1 || got[0] != 1 {
		t.Fatalf("hash match = %v, want [1]", got)
	}
	if lineNo, ok := parseBlameLineJump(":2", len(lines)); !ok || lineNo != 2 {
		t.Fatalf("parseBlameLineJump(:2) = (%d, %v), want (2, true)", lineNo, ok)
	}
	if _, ok := parseBlameLineJump(":99", len(lines)); ok {
		t.Fatalf("expected out-of-range :99 rejected")
	}
}

func TestBlameTabPaneRendersGroupedHunksAndInspector(t *testing.T) {
	a := &app{dispatch: func(func()) {}}
	repo := newTab(1, "/home/alice/projects/demo-app")
	p := newBlameTabState(repo.path, "1111111111111111111111111111111111111111", "internal/service.go", 1)
	lines := []blameLine{
		{line: 1, hash: "1111111111111111111111111111111111111111", author: "Alice", authorTime: 1704067200, date: "2024-01-01", summary: "feat: initial service", text: "package service"},
		{line: 2, hash: "1111111111111111111111111111111111111111", author: "Alice", authorTime: 1704067200, date: "2024-01-01", summary: "feat: initial service", text: ""},
		{line: 3, hash: "2222222222222222222222222222222222222222", author: "Bob", authorTime: 1706745600, date: "2024-02-01", summary: "fix: null guard", origPath: "internal/old_service.go", text: "func Run() {}"},
	}
	minT, maxT := computeBlameGroups(lines)
	p.minTime.Set(minT)
	p.maxTime.Set(maxT)
	p.maxCols.Set(maxDisplayLineCols(lines, 4))
	p.linesVer++
	p.lines.Set(lines)
	p.activeHash.Set(lines[0].hash)
	repo.nav.pushReview(
		reviewSource{kind: reviewSourceCommit, to: hashN(1)},
		reviewFileTarget{path: "internal/service.go", view: reviewViewBlame},
		reviewReadingPos{line: 1},
		nil,
	)
	repo.reader.view = reviewViewBlame
	repo.reader.blame = p

	tt := ui.NewTester(func() { a.reviewScreen(repo) }, 960, 640)
	if !tt.HasText("feat: initial service") {
		t.Fatalf("expected commit summary visible in inspector bar")
	}
	if !tt.HasText("源码") {
		t.Fatalf("expected source view switch button visible in review top bar")
	}
	if !tt.HasText("11111111") || !tt.HasText("Bob ↳") {
		t.Fatalf("expected grouped commit headers visible")
	}
	if err := tt.Click("Bob ↳"); err != nil {
		t.Fatalf("expected line 3 clickable: %v", err)
	}
	if !tt.HasText("fix: null guard") {
		t.Fatalf("expected inspector bar updated to selected commit summary")
	}
	if !tt.HasText("此行历史…") {
		t.Fatalf("expected line history button visible in inspector bar")
	}
	a.openBlameFind(p)
	tt.Frame()
	if !p.findOpen.Peek() {
		t.Fatalf("expected find bar opened")
	}
}

func TestBlameTabVerticalWheelScrollWorks(t *testing.T) {
	a := &app{dispatch: func(func()) {}}
	repo := newTab(1, "/home/alice/projects/demo-app")
	p := newBlameTabState(repo.path, "1111111111111111111111111111111111111111", "internal/large.go", 1)
	lines := make([]blameLine, 120)
	for i := range lines {
		lines[i] = blameLine{
			line:       i + 1,
			hash:       "1111111111111111111111111111111111111111",
			author:     "Alice",
			authorTime: 1704067200,
			date:       "2024-01-01",
			summary:    "feat: add large file",
			text:       "var x = 1",
		}
	}
	minT, maxT := computeBlameGroups(lines)
	p.minTime.Set(minT)
	p.maxTime.Set(maxT)
	p.maxCols.Set(maxDisplayLineCols(lines, 4))
	p.linesVer++
	p.lines.Set(lines)
	p.activeHash.Set(lines[0].hash)
	repo.nav.pushReview(
		reviewSource{kind: reviewSourceCommit, to: hashN(1)},
		reviewFileTarget{path: "internal/large.go", view: reviewViewBlame},
		reviewReadingPos{line: 1},
		nil,
	)
	repo.reader.view = reviewViewBlame
	repo.reader.blame = p

	tt := ui.NewTester(func() { a.reviewScreen(repo) }, 960, 420)
	if !tt.HasText("1") {
		t.Fatalf("expected line 1 visible before scroll")
	}
	tt.Scroll(ui.Point{X: 600, Y: 220}, 0, -500)
	first, _ := p.listView.Visible()
	if first <= 0 {
		tt.Scroll(ui.Point{X: 600, Y: 220}, 0, 500)
		first, _ = p.listView.Visible()
	}
	if first <= 0 {
		t.Fatalf("expected vertical mouse wheel scroll to advance list, got first visible row = %d", first)
	}
}

func TestBlameStepFindMatchSafeOnEmptyLines(t *testing.T) {
	p := newBlameTabState("/home/alice/projects/demo-app", "", "service.go", 1)
	p.findQuery.Set("foo")
	p.findMatches.Set([]int{0, 2})
	p.findMatchIdx.Set(0)
	// Simulate reload failure clearing lines without crashing on step.
	p.lines.Set(nil)
	p.stepFindMatch(1)
	if len(p.findMatches.Peek()) != 0 || p.findMatchIdx.Peek() != 0 {
		t.Fatalf("expected stale find matches cleared when lines are empty")
	}
}

func TestBlameUnquoteGitPathAndWideCols(t *testing.T) {
	got := unquoteGitPath(`"dir/a\"b\tc.txt"`)
	if got != "dir/a\"b\tc.txt" {
		t.Fatalf("unquoteGitPath quoted = %q", got)
	}
	if plain := unquoteGitPath("src/main.go"); plain != "src/main.go" {
		t.Fatalf("unquoteGitPath plain = %q", plain)
	}
	octal := unquoteGitPath(`"doc/\344\270\255\346\226\207.md"`)
	if octal != "doc/中文.md" {
		t.Fatalf("unquoteGitPath octal = %q, want doc/中文.md", octal)
	}
	cols := maxDisplayLineCols([]blameLine{{text: "中文测试"}}, 4)
	if cols != 8 {
		t.Fatalf("maxDisplayLineCols CJK = %d, want 8", cols)
	}
}
