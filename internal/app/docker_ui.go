package app

// 打开容器仓库的入口、路径推荐与弹窗。
// 不提供 Docker 管理功能：不启动、不重建、不删除容器，也不配置凭据。
import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type dockerDialogState struct {
	suggestions []string
	pathEdited  bool
	probeGen    int
	open        bool
	busy        bool
	gen         int
	err         string
	context     dockerContext
	containers  []dockerContainer
	selected    int
	path        string
	carryDraft  bool
}

func dockerReposSupported() bool {
	return runtime.GOOS != "windows"
}

func (a *app) openDockerRepoDialog() {
	defer a.updateWindowPage()
	if !dockerReposSupported() {
		a.setBanner(tr("Windows 暂不支持容器仓库"), "")
		return
	}
	if a.docker.open {
		return
	}
	a.docker = dockerDialogState{open: true, busy: true, selected: -1, gen: a.docker.gen + 1}
	gen := a.docker.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		dc, err := currentDockerContext(ctx)
		var containers []dockerContainer
		if err == nil {
			containers, err = dockerListContainers(ctx, dc)
		}
		a.post(func() {
			if a.closed || !a.docker.open || a.docker.gen != gen {
				return
			}
			a.docker.busy = false
			if err != nil {
				a.docker.err = "读取容器列表失败：" + err.Error()
				return
			}
			a.docker.context = dc
			a.docker.containers = containers
			a.docker.selected = -1
			if len(containers) > 0 {
				a.selectDockerContainer(0)
			}
		})
	}()
}

func (a *app) submitDockerRepo() {
	d := &a.docker
	if d.busy || d.selected < 0 || d.selected >= len(d.containers) {
		return
	}
	path, err := normalizeContainerRepoPath(d.path)
	if err != nil {
		d.err = err.Error()
		return
	}
	candidate := a.dockerDraftCandidate(d.containers[d.selected])
	carry := d.carryDraft && candidate != nil
	d.busy = true
	d.err = ""
	gen := d.gen
	container := d.containers[d.selected]
	dc := d.context
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := verifyDockerEndpoint(ctx, repoTarget{kind: targetDocker, context: dc.Name, endpoint: dc.Endpoint}); err != nil {
			a.post(func() {
				if a.closed || a.docker.gen != gen {
					return
				}
				a.docker.busy = false
				a.docker.err = err.Error()
			})
			return
		}
		info, err := dockerInspectContainer(ctx, dc, container.ID)
		if err == nil {
			var target repoTarget
			target, err = dockerBuildTarget(dc, info, path)
			if err == nil {
				var root repoTarget
				root, err = dockerRepoRoot(ctx, target)
				if err == nil {
					key := dockerRepoKey(root)
					a.post(func() {
						if a.closed || a.docker.gen != gen {
							return
						}
						a.docker.busy = false
						a.docker.open = false
						before := len(a.tabs)
						a.openRoot(key)
						// 同名新容器不会自动接手旧仓库；草稿只在用户勾选后带过来，
						// 而且只给新建的标签，不覆盖已经打开的仓库。
						if carry && candidate != nil && len(a.tabs) > before {
							if tab := a.tabByPath(key); tab != nil {
								tab.commitMsg = candidate.Message
							}
						}
						a.remember(key)
					})
					return
				}
			}
		}
		a.post(func() {
			if a.closed || a.docker.gen != gen {
				return
			}
			a.docker.busy = false
			a.docker.err = "打开容器仓库失败：" + trimMsg(err.Error())
		})
	}()
}

func (a *app) dockerRepoModal() {
	c := ui.Current()
	d := &a.docker
	if !d.open {
		return
	}
	theme := c.Theme()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("docker-repo-modal", &d.open, tr("打开容器仓库"), 560, d.busy, func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !dockerReposSupported() {
			ui.Text(tr("Windows 暂不支持容器仓库")).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			return
		}
		if d.busy && len(d.containers) == 0 && d.err == "" {
			busyRow("docker-loading", tr("正在读取容器列表…"), "")
			return
		}
		if d.err != "" {
			settingsNotice("docker-error", d.err, s.Palette.Danger)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.context.Name != "" {
			ui.Row().Key("docker-context").Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconContainer).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(dockerContextLabel(d.context)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0))
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(d.containers) == 0 && !d.busy {
			emptyHint("docker-no-containers", emptyHintProps{
				Icon:  iconContainer,
				Title: tr("没有运行中的容器"),
				Action: func() {
					ui.Button(tr("刷新")).Key("docker-refresh-empty").OnClick(func() {
						a.docker.open = false
						a.openDockerRepoDialog()
					})
				},
			})
		} else {
			ui.Text(tr("运行中的容器")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Column().Key("docker-container-list").Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for i, container := range d.containers {
					selected := i == d.selected
					// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
					row := ui.ButtonBase().Key(fmt.Sprintf("docker-container-%d", i)).
						Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Radius(theme.Radius), s.Align(s.Center), s.Cursor(s.CursorPointer)).Style(colorMotion()).
						Tooltip(container.ID).Disabled(d.busy)
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					row.Style(s.When(func() bool { return selected }, s.Background(s.Palette.Accent.Alpha(0.14)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.5))), s.When(func() bool { return !(selected) }, s.Hover(s.Background(s.Palette.SurfaceHover))))
					row.Children(func() {
						ui.Icon(iconContainer).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						// 一行只放主文案和一个类型标记：镜像说明这是哪类容器。
						ui.Text(container.Name).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true), s.MinWidth(0), s.Grow(1))
						ui.Text(container.Image).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MaxWidth(s.Percent(45)), s.NoShrink(true))
						if selected {
							ui.Icon(iconCheck).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						}
					})
					row.OnClick(func() {
						a.selectDockerContainer(i)
					})
				}
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.selected >= 0 && d.selected < len(d.containers) {
			if candidate := a.dockerDraftCandidate(d.containers[d.selected]); candidate != nil {
				// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.carryDraft in a *ui.Signal and pass it
				ui.Checkbox(draftSignal(&d.carryDraft), tr("带入旧容器的提交草稿")).Key("docker-carry-draft").Tooltip(candidate.Repo)
			} else {
				d.carryDraft = false
			}
		}
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.path in a *ui.Signal and pass it
		input := ui.TextInput(draftSignal(&d.path)).
			Placeholder("/workspace/api").Key("docker-repo-path").
			Label(tr("容器内仓库路径")).
			Style(s.Width(s.Fill)).Disabled(d.busy)
		ui.Row().Key("docker-path-suggestions").Style(s.Wrap(true), s.Gap(6)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, suggestion := range d.suggestions {
				p := suggestion
				if p == d.path {
					continue
				}
				// TODO(mygo 1.0): this handler changes d.path, d.pathEdited, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(p).Key("docker-path-" + p).Style(s.MaxWidth(s.Percent(100))).Tooltip(p).Disabled(d.busy).OnClick(func() {
					d.path = p
					d.pathEdited = true
				})
			}
		})
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		input.OnChange(func() {
			d.pathEdited = true
		})
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		input.OnShortcut(0, ui.KeyEnter, func() {
			if !d.busy {
				a.submitDockerRepo()
			}
		})
	}, func() {
		// TODO(mygo 1.0): this handler changes d.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("docker-cancel").Disabled(d.busy).OnClick(func() {
			d.open = false
		})
		ui.PrimaryButton(tr("打开")).Key("docker-open").Disabled(d.busy || d.selected < 0 || strings.TrimSpace(d.path) == "").OnClick(func() {
			a.submitDockerRepo()
		})
	})
}

func dockerContextLabel(dc dockerContext) string {
	if dc.Name == "" {
		return ""
	}
	return tr("Docker 连接：") + dc.Name
}

// dockerDraftCandidate 找同一容器名但已不在运行的旧标签，且它还留着提交草稿。
// 只提供「是否带过来」的选择，不迁移任何缓存或待执行动作。
type dockerDraftCandidate struct {
	Repo    string
	Message string
}

func (a *app) dockerDraftCandidate(container dockerContainer) *dockerDraftCandidate {
	for _, t := range a.tabs {
		if !isDockerRepoPath(t.path) || strings.TrimSpace(t.commitMsg) == "" {
			continue
		}
		target, ok := parseDockerRepoKey(t.path)
		if !ok || target.container == container.ID {
			continue
		}
		if a.docker.context.Name != "" && (target.context != a.docker.context.Name || target.endpoint != a.docker.context.Endpoint || target.path != a.docker.path) {
			continue
		}
		if repoTitle(t.path) != container.Name {
			continue
		}
		return &dockerDraftCandidate{Repo: t.path, Message: t.commitMsg}
	}
	return nil
}
