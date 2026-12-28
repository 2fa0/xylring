package uikit

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	MotionColor = 120 * time.Millisecond
	MotionPane  = 180 * time.Millisecond
)

// 统一使用无回弹的 EaseOut 过渡，避免面板、抽屉与切换胶囊出现多余抖动。
var UISpring = ui.Animation{Duration: MotionPane, Ease: ui.EaseOut}

func ColorMotion() style.Attr {
	return ui.Animate(&ui.Transition{
		Colors: true, Animation: ui.Animation{Duration: MotionColor, Ease: ui.EaseOut},
	})
}

func paneTransition() *ui.Transition {
	return &ui.Transition{
		Position: true, Size: true, Colors: true, Shadow: true, Radius: true, Opacity: true,
		Animation: ui.Animation{Duration: MotionPane, Ease: ui.EaseOut},
	}
}

func PaneMotion() style.Attr {
	return ui.Animate(paneTransition())
}

func FadeEnter() style.Attr {
	return style.Of(PaneMotion(), style.Enter(style.Opacity(0)))
}

func WorkspaceMainMotion() style.Attr {
	t := paneTransition()
	t.Match = workspaceMainMatch{}
	return ui.Animate(t)
}

func CommitGraphMotion(id int) style.Attr {
	t := paneTransition()
	t.Match = commitGraphMatch{id: id}
	return ui.Animate(t)
}

type workspaceMainMatch struct{}

type commitGraphMatch struct{ id int }
