package app

import (
	s "github.com/egoist/mygo/style"

	"github.com/2fa0/xylring/internal/uikit"
)

// mygo 1.0 的视图只在窗口打开时构建一次，之后由信号驱动；这里的数据仍然是在
// 构建时从普通字段读出来的，所以数据一变就要整块重做（见各处 TODO(mygo 1.0)）。
// 重做出来的元素对 mygo 来说都是新的，带进入动画的元素就会再播一遍：数据每变一次，
// 屏幕上就淡一下，看起来像白屏一闪。
//
// 下面这一组方法按“这块东西上一次构建这个区域时在不在”决定要不要播进入动画：
// 一直在的东西重建时保持不动，只有真正新出现的才淡入。
//
// 用法：区域用 enterRegion 构建，元素上的 fadeEnter() 换成 enterIn(key)。

// enterFrame 是一个正在构建的区域：它的名字，和这一次构建显示的东西。
type enterFrame struct {
	region string
	shown  map[string]bool
}

// enterRegion 构建一个区域，并记下它这次显示了哪些 key，供下一次构建对照。
// 区域可以嵌套，最里面那个决定 enterIn 的结果。
func (a *app) enterRegion(region string, build func()) {
	if a.enterSeen == nil {
		a.enterSeen = map[string]map[string]bool{}
	}
	a.enterStack = append(a.enterStack, enterFrame{region: region, shown: map[string]bool{}})
	defer func() {
		top := a.enterStack[len(a.enterStack)-1]
		a.enterSeen[top.region] = top.shown
		a.enterStack = a.enterStack[:len(a.enterStack)-1]
	}()
	build()
}

// enterIn 给 key 这个东西返回它的进入样式：上一次构建这个区域时它就在，说明是
// 同一样东西被数据变化重做了，保持不动；否则是新的，淡入。
func (a *app) enterIn(key string) s.Attr {
	if a.enterIsNew(key) {
		return uikit.FadeEnter()
	}
	return uikit.PaneMotion()
}

// enterChoice 按 key 是不是新出现的在两个进入样式里选一个：新出现的用 first，
// 一直在的用 again（同样的过渡，不带进入动画）。
func (a *app) enterChoice(key string, first, again s.Attr) s.Attr {
	if a.enterIsNew(key) {
		return first
	}
	return again
}

// enterIsNew 记下 key 这次出现在区域里，并报告它是不是新出现的。
func (a *app) enterIsNew(key string) bool {
	if len(a.enterStack) == 0 {
		// 区域外的静态构建：只构建一次，照旧淡入。
		return true
	}
	top := &a.enterStack[len(a.enterStack)-1]
	top.shown[key] = true
	return !a.enterSeen[top.region][key]
}
