package app

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestAnnualHistory(t *testing.T) {
	dir, git := initTestRepo(t)
	year := time.Now().Year()
	ctx := context.Background()
	if d := scanAnnual(ctx, []string{dir}, year, nil); len(d.errors) != 0 || len(d.commits) != 0 {
		t.Fatalf("empty: %+v", d)
	}
	commit := func(body, msg string) {
		if err := os.WriteFile(filepath.Join(dir, "demo.txt"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", "demo.txt")
		git("commit", "-m", msg)
	}
	commit("a\nb\n", "start\n\nAI-Agent: Codex CLI\nAI-Model: gpt-5")
	git("branch", "other")
	commit("b\nc\n", "change\n\nAI-Generated-By: Claude Code")
	git("commit", "--allow-empty", "-m", "manual\n\nAI-Agent: human")
	git("commit", "--allow-empty", "--author=Demo <demo@example.com>", "-m", "unmarked")
	d := scanAnnual(ctx, []string{dir, dir}, year, nil)
	s := d.summarize("", false, 0)
	if len(d.errors) > 0 || len(s.rows) != 3 || s.human != 1 || s.agents["Codex"] != 1 || s.models["GPT-5"] != 1 || s.detected != 1 || s.added != 3 || s.deleted != 1 {
		t.Fatalf("%v %+v", d.errors, s)
	}
	if all := d.summarize("", true, 0); all.unknown != 1 || len(all.rows) != 4 {
		t.Fatal("unknown must not be counted as human")
	}
	git("switch", "other")
	commit("new\n", "branch")
	next := scanAnnual(ctx, []string{dir}, year, d.cache)
	if got := next.summarize("", true, 0); len(got.rows) != 5 || got.added != 4 || got.deleted != 3 {
		t.Fatalf("delta: %v %+v", next.errors, got)
	}
	if got := scanAnnual(ctx, []string{dir}, year-1, next.cache); len(got.commits) != 0 {
		t.Fatal("year filter")
	}
}
func TestAnnualScope(t *testing.T) {
	var d annualData
	for i, day := range []int{28, 29, 30, 34} {
		d.commits = append(d.commits, annualCommit{hash: hashN(byte(i + 1)), path: "demo", at: time.Date(2024, 2, day, 13, 0, 0, 0, time.Local)})
	}
	c := d.commits[0]
	c.path = "other"
	d.commits = append(d.commits, c)
	if s := d.summarize("", true, 0); s.active != 4 || s.longest != 3 || s.months[1] != 2 || s.hours[13] != 4 {
		t.Fatal("activity")
	}
	if s := d.summarize("other", true, 2); len(s.rows) != 1 {
		t.Fatal("scope before deduplication")
	}
	if s := d.summarize("", true, 3); s.longest != 1 || s.active != 2 {
		t.Fatal("month")
	}
	if got := formatGroupedInt(2193724); got != "2,193,724" {
		t.Fatalf("formatGroupedInt: %q", got)
	}
	if labels := annualRepoLabels([]string{"/a/demo-app", "/b/demo-app", "/c/web-app"}); labels[1] != "a/demo-app" || labels[2] != "b/demo-app" || labels[3] != "web-app" {
		t.Fatalf("annualRepoLabels: %v", labels)
	}
	// Case-only duplicates fold to the dominant spelling.
	var folded annualData
	for i, agent := range []string{"Pi", "Pi", "pi"} {
		folded.commits = append(folded.commits, annualCommit{
			hash: hashN(byte(i + 20)), path: "demo",
			at:     time.Date(2024, 5, i+1, 10, 0, 0, 0, time.Local),
			origin: provenance{Agent: agent},
		})
	}
	if fs := folded.summarize("", true, 0); fs.agents["Pi"] != 3 || fs.agents["pi"] != 0 {
		t.Fatalf("case fold: %+v", fs.agents)
	}
}
func TestAnnualDeltaDiskCache(t *testing.T) {
	withTempBoardConfig(t)
	if got := loadAnnualDeltaCache(); len(got) != 0 {
		t.Fatalf("expected empty cache, got %v", got)
	}
	h1, h2 := hashN(1), hashN(2)
	want := map[[20]byte]lineDelta{
		h1: {added: 12, deleted: 4},
		h2: {added: 0, deleted: 0},
	}
	saveAnnualDeltaCache(want)
	got := loadAnnualDeltaCache()
	if len(got) != 2 || got[h1] != want[h1] || got[h2] != want[h2] {
		t.Fatalf("cache round-trip mismatch: got=%+v want=%+v", got, want)
	}
	// Corrupted cache must be ignored gracefully.
	p, err := annualDeltaCachePath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadAnnualDeltaCache(); len(got) != 0 {
		t.Fatalf("corrupted cache should return empty, got %+v", got)
	}
}

func TestAnnualProgressiveCacheHit(t *testing.T) {
	withTempBoardConfig(t)
	dir, git := initTestRepo(t)
	year := time.Now().Year()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	git("commit", "-m", "first")
	git("commit", "--allow-empty", "-m", "empty")

	ctx := context.Background()
	var firstPending bool
	var firstDeltas map[[20]byte]lineDelta
	scanAnnualProgressive(ctx, []string{dir}, year, nil,
		func(_ annualData, pending bool) { firstPending = pending },
		nil,
		func(all map[[20]byte]lineDelta) { firstDeltas = all },
	)
	if !firstPending || len(firstDeltas) != 2 {
		t.Fatalf("expected pending=true and 2 cached deltas (including empty commit), got pending=%v deltas=%+v", firstPending, firstDeltas)
	}
	// Second run with the cached deltas must skip diff-tree completely.
	var secondPending bool
	var secondData annualData
	scanAnnualProgressive(ctx, []string{dir}, year, firstDeltas,
		func(d annualData, pending bool) {
			secondData = d
			secondPending = pending
		},
		nil,
		nil,
	)
	if secondPending {
		t.Fatal("expected second scan to hit cache and skip diff-tree")
	}
	if s := secondData.summarize("", true, 0); s.added != 2 || s.deleted != 0 || len(s.rows) != 2 {
		t.Fatalf("cached summary mismatch: %+v", s)
	}
}

func TestAnnualUI(t *testing.T) {
	withTempBoardConfig(t)
	dir, git := initTestRepo(t)
	git("commit", "--allow-empty", "-m", "demo")
	tab := newTab(1, dir)
	defer tab.cancel()
	tab.loaded = true
	updates := make(chan func(), 128)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	tt := ui.NewTester(a.view, 1100, 740)
	defer retireTester(tt)
	defer a.annual.close()
	tt.Frame()
	if err := tt.Click("我的编程年轮"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(8 * time.Second); (a.annual.busy || a.annual.deltasPending) && time.Now().Before(deadline); {
		drainUpdates(updates)
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if !a.annual.open || a.showBoard {
		t.Fatalf("expected embedded annual page open, annual=%v board=%v", a.annual.open, a.showBoard)
	}
	if !tt.HasText("活跃天数") || !tt.HasText("来源未知") {
		t.Fatalf("summary missing: %+v", a.annual)
	}
	if err := tt.Click("仅本人"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("全部作者") {
		t.Fatal("author filter")
	}
	m := int(time.Now().Month())
	if err := tt.Click(strconv.Itoa(m)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.annual.month != m || !tt.HasText("全年") {
		t.Fatal("month filter")
	}
	if err := tt.Click("全年"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.annual.month != 0 {
		t.Fatal("reset month")
	}
	if err := tt.Click("导出脱敏卡片"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	p := a.ensureAnnualShare()
	if !p.open.Peek() || !tt.HasText("保存 PNG…") {
		t.Fatal("export did not open the share preview")
	}
	for deadline := time.Now().Add(8 * time.Second); p.busy.Peek() && time.Now().Before(deadline); {
		drainUpdates(updates)
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if p.preview.Peek() == nil || len(p.pngBytes) == 0 {
		t.Fatalf("missing share preview: %s", p.errText.Peek())
	}
	if err := tt.Click("关闭对话框"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Switching to board leaves annual page (mutually exclusive) without clearing cached data.
	if err := tt.Click("看板"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.annual.open || !a.showBoard {
		t.Fatalf("expected board open and annual closed, annual=%v board=%v", a.annual.open, a.showBoard)
	}
	// Returning to annual reuses loaded data immediately without entering busy state.
	if err := tt.Click("我的编程年轮"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.annual.open || a.showBoard || a.annual.busy {
		t.Fatalf("expected instant return to annual, annual=%v board=%v busy=%v", a.annual.open, a.showBoard, a.annual.busy)
	}
	if !tt.HasText("活跃天数") {
		t.Fatal("cached annual summary missing on return")
	}
	// Returning to the repo leaves annual page.
	a.openRoot(dir)
	tt.Frame()
	if a.annual.open {
		t.Fatal("expected annual page closed after opening repo")
	}
}
