package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type squashState struct {
	open           *ui.Signal[bool]
	repo           *ui.Signal[string]
	baseRef        *ui.Signal[string]
	message        *ui.Signal[string]
	busy           *ui.Signal[bool]
	errText        *ui.Signal[string]
	backup         *ui.Signal[string]
	published      *ui.Signal[bool]
	confirmForce   *ui.Signal[bool]
	checkState     *ui.Signal[string]
	checkErr       *ui.Signal[string]
	verifiedHead   *ui.Signal[string]
	verifiedBranch *ui.Signal[string]
	verifiedBase   *ui.Signal[string]
	checkGen       int
}

func (a *app) checkSquashPublished() {
	p := a.ensureSquash()
	p.checkGen++
	gen := p.checkGen
	repo := p.repo.Peek()
	base := strings.TrimSpace(p.baseRef.Peek())
	p.published.Set(false)
	p.confirmForce.Set(false)
	p.verifiedHead.Set("")
	p.verifiedBranch.Set("")
	p.verifiedBase.Set("")
	if repo == "" || base == "" {
		p.checkState.Set("error")
		p.checkErr.Set("请指定合并起点提交")
		return
	}
	p.checkState.Set("checking")
	p.checkErr.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		headBytes, err := runGit(ctx, repo, "rev-parse", "--verify", "HEAD")
		var branchRef, baseHash string
		var pub bool
		headHash := strings.TrimSpace(string(headBytes))
		if err == nil {
			branchRef, err = readHeadBranchRef(ctx, repo)
		}
		if err == nil {
			var baseBytes []byte
			baseBytes, err = runGit(ctx, repo, "rev-parse", "--verify", "--end-of-options", base+"^{commit}")
			if err == nil {
				baseHash = strings.TrimSpace(string(baseBytes))
			}
		}
		if err == nil && baseHash == headHash {
			err = errors.New("起点与当前提交相同，没有可合并的提交")
		}
		if err == nil {
			if _, ancErr := runGit(ctx, repo, "merge-base", "--is-ancestor", baseHash, headHash); ancErr != nil {
				err = errors.New("起点不是当前提交的祖先")
			}
		}
		if err == nil {
			pub, err = isRangePublished(ctx, repo, baseHash, headHash)
		}
		a.post(func() {
			if p.checkGen != gen || p.repo.Peek() != repo || strings.TrimSpace(p.baseRef.Peek()) != base {
				return
			}
			if err != nil {
				p.checkState.Set("error")
				p.checkErr.Set(err.Error())
				p.published.Set(false)
				return
			}
			p.verifiedHead.Set(headHash)
			p.verifiedBranch.Set(branchRef)
			p.verifiedBase.Set(baseHash)
			p.published.Set(pub)
			p.checkState.Set("ready")
			p.checkErr.Set("")
		})
	}()
}

func (a *app) openSquashModal(tab *repoTab) {
	if tab == nil || tab.unavailable || a.dockerActionBlocked(tab) {
		return
	}
	p := a.ensureSquash()
	if p.busy.Peek() {
		p.open.Set(true)
		return
	}
	if a.write.busy || tab.commitBusy || tab.anySyncBusy() {
		a.setBanner("请等待正在执行的操作", tab.path)
		return
	}
	p.repo.Set(tab.path)
	p.baseRef.Set("HEAD~2")
	p.message.Set("")
	p.errText.Set("")
	p.backup.Set("")
	p.published.Set(false)
	p.confirmForce.Set(false)
	p.busy.Set(false)
	p.open.Set(true)
	a.checkSquashPublished()
}

func (a *app) squashModal() {
	p := a.ensureSquash()
	size := ui.Current().Size()
	ui.Watch(p.open.Get, func(on, _ bool) {
		if !on && p.busy.Peek() {
			p.open.Set(true)
		}
	})
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("squash-modal").Style(
			s.Width(func() float32 { return min(540, max(0, size.Get().Width-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("合并连续提交"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("合并连续提交")).Style(s.FontSize(14), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0))
				closeIconButton("squash-close", tr("关闭对话框")).Disabled(p.busy).OnClick(func() {
					if !p.busy.Peek() {
						p.open.Set(false)
					}
				})
			})
			ui.Column().Style(s.Padding(12, 16), s.Gap(8)).Children(func() {
				ui.TextInput(p.baseRef).Placeholder(tr("起点引用，例如 HEAD~2")).Key("squash-base").Disabled(p.busy).OnChange(func() {
					p.confirmForce.Set(false)
					a.checkSquashPublished()
				})
				ui.Show(func() bool { return p.checkState.Get() == "checking" }, func() {
					ui.Text(tr("正在检查远端发布状态…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				ui.Show(func() bool { return p.checkState.Get() == "error" && p.checkErr.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(p.checkErr.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
				ui.Show(func() bool { return p.checkState.Get() == "ready" && p.verifiedHead.Get() != "" }, func() {
					ui.Text(func() string {
						branch := strings.TrimPrefix(p.verifiedBranch.Get(), "refs/heads/")
						head := p.verifiedHead.Get()
						if len(head) > 8 {
							head = head[:8]
						}
						base := p.verifiedBase.Get()
						if len(base) > 8 {
							base = base[:8]
						}
						return fmt.Sprintf("%s (%s..%s)", branch, base, head)
					}).Style(s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Show(func() bool { return p.checkState.Get() == "ready" && p.published.Get() }, func() {
					ui.Text(tr("所选范围包含已推送到远端的提交，合并后需要强制推送。")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
					ui.Checkbox(p.confirmForce, tr("确认改写已推送历史")).Key("squash-confirm-published").Disabled(p.busy)
				})
				ui.TextArea(p.message).Placeholder(tr("合并后的提交说明")).Key("squash-message").Style(s.Height(110)).Disabled(p.busy)
				ui.Show(func() bool { return p.backup.Get() != "" }, func() {
					ui.Text(func() string { return tr("备份引用: ") + p.backup.Get() }).Style(s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Show(func() bool { return p.errText.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(p.errText.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
			})
			ui.Row().Style(s.Padding(10, 16), s.Gap(8), s.Justify(s.End),
				s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				ui.Button(tr("取消")).Disabled(p.busy).OnClick(func() {
					if !p.busy.Peek() {
						p.open.Set(false)
					}
				})
				ui.PrimaryButton(tr("执行合并")).Key("squash-run").Disabled(func() bool {
					return p.busy.Get() || p.checkState.Get() != "ready" || p.verifiedHead.Get() == "" || p.verifiedBase.Get() == "" || (p.published.Get() && !p.confirmForce.Get())
				}).OnClick(func() {
					a.runSquash()
				})
			})
		})
	})
}

func (a *app) runSquash() {
	p := a.ensureSquash()
	if p.busy.Peek() || a.write.busy {
		return
	}
	if p.checkState.Peek() != "ready" || p.verifiedHead.Peek() == "" || p.verifiedBase.Peek() == "" {
		return
	}
	if p.published.Peek() && !p.confirmForce.Peek() {
		return
	}
	repo, base, msg := p.repo.Peek(), p.baseRef.Peek(), p.message.Peek()
	if t := a.tabByPath(repo); t != nil && (t.commitBusy || t.anySyncBusy()) {
		p.errText.Set("请等待当前仓库操作完成")
		return
	}
	opts := squashOptions{
		ExpectedHead:     p.verifiedHead.Peek(),
		ExpectedBranch:   p.verifiedBranch.Peek(),
		CheckBranch:      true,
		ExpectedBaseHash: p.verifiedBase.Peek(),
		AllowPublished:   p.published.Peek() && p.confirmForce.Peek(),
	}
	p.busy.Set(true)
	p.errText.Set("")
	a.write.busy = true
	w := a.startGitWrite("正在合并提交")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := squashCommitsWithOptions(ctx, repo, base, msg, opts)
		a.post(func() {
			a.finishGitWrite(w)
			a.write.busy = false
			p.busy.Set(false)
			if res.BackupRef != "" {
				p.backup.Set(res.BackupRef)
			}
			if err != nil {
				p.errText.Set(err.Error())
				return
			}
			p.open.Set(false)
			a.pendingToast = fmt.Sprintf(tr("已合并提交（备份：%s）"), res.BackupRef)
			if t := a.tabByPath(repo); t != nil {
				a.refresh(t)
			}
		})
	}()
}
