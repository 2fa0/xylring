package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// waitOneUpdate 等一份后台结果：生产和测试里它都是逐个投递的，这里只取一份，
// 留着后面的再单独取。
func waitOneUpdate(t *testing.T, updates <-chan func()) {
	t.Helper()
	select {
	case fn := <-updates:
		fn()
	case <-time.After(10 * time.Second):
		t.Fatal("等后台结果超时")
	}
}

// 改动读完之后视图要自己换上来：真实窗口里文件列表比“开始读取”那一帧晚到，
// 中间只差一帧也会一直卡在“正在读取改动…”。
func TestWorktreeFilesReplaceLoadingWhenTheyArrive(t *testing.T) {
	dir, git := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-m", "base")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading && tab.worktreeCount > 0 })
	tt := ui.NewTester(a.view, 1100, 720)
	defer retireTester(tt)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if err := tt.Click("未提交改动"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("正在读取改动…") {
		t.Fatalf("点击后应先显示正在读取改动：%q", tt.Texts())
	}
	// 第一个结果：工作区状态，接着排上文件列表的读取，并且先出一帧（真实窗口就是这样）。
	waitOneUpdate(t, updates)
	tt.Frame()
	// 后面的结果：文件列表。
	waitUpdates(t, updates, func() bool { return !tab.compareLoading && !tab.diffLoading })
	tt.Frame()
	if !tt.HasText("a.txt") {
		t.Fatalf("改动读完了列表却没画出来：%q", tt.Texts())
	}
	if tt.HasText("正在读取改动…") {
		t.Fatalf("改动读完了还停在正在读取改动：%q", tt.Texts())
	}
}
