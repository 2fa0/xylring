package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// 视图在数据变化时整块重做，一直在的东西不该因此再淡入一遍：那会让每次点击都白屏一闪。
// 侧栏不随选中提交变化，它的文字黑度在点击后的第一帧就该到底，而不是从浅灰慢慢变深。
func TestDataChangeDoesNotReplayEnterAnimation(t *testing.T) {
	dir, git := initTestRepo(t)
	for i := 1; i <= 4; i++ {
		name := fmt.Sprintf("file%d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(fmt.Sprintf("line %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", name)
		git("commit", "-m", fmt.Sprintf("commit %d", i))
	}
	tab := newTab(1, dir)
	updates := make(chan func(), 64)
	a := &app{tabs: []*repoTab{tab}, dispatch: func(fn func()) { updates <- fn }}
	defer tab.cancel()
	a.reload(tab)
	waitUpdates(t, updates, func() bool { return !tab.loading })
	tt := ui.NewTester(a.view, 1200, 800)
	defer retireTester(tt)
	for i := 0; i < 4; i++ {
		tt.Frame()
	}

	// 侧栏那一列（repo 列表）在选中提交时不改内容。
	darkest := func() int {
		img := tt.Image()
		b := img.Bounds()
		left, right := b.Min.X, b.Min.X+280
		worst := 255
		for y := b.Min.Y + 60; y < b.Max.Y-120; y++ {
			row := img.Pix[y*img.Stride:]
			for x := left; x < right; x++ {
				p := row[x*4:]
				if v := int(p[0]); v < worst {
					worst = v
				}
			}
		}
		return worst
	}

	settled := darkest()
	if err := tt.Click("commit 4"); err != nil {
		t.Fatal(err)
	}
	afterClick := darkest()
	if afterClick > settled+24 {
		t.Fatalf("选中提交后第一帧的侧栏比静止时浅（%d → %d）：进入动画又被播了一遍", settled, afterClick)
	}
	// 后面几帧也不该忽明忽暗。
	for i := 0; i < 4; i++ {
		tt.Frame()
		if v := darkest(); v > settled+24 {
			t.Fatalf("点击后第 %d 帧侧栏又变浅了（%d → %d）", i+1, settled, v)
		}
	}

}
