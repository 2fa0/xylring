package app

// 界面侧的 Git 状态：启动时探一次，缺 Git 时给出原因、安装指引和重试入口。
import (
	"errors"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// gitState 是解析结果在界面上的镜像。只在界面线程读写。
type gitState struct {
	checked   bool
	checking  bool
	checkedAt time.Time
	path      string
	version   string
	err       string
}

// gitReady reports whether Git may be used. Before the first probe it stays
// permissive, so a slow probe never blocks a working install.
func (a *app) gitReady() bool {
	return a.git.err == ""
}

// checkGit probes off the interface thread and reports the answer back.
func (a *app) checkGit(force bool) {
	if a.git.checking {
		return
	}
	a.git.checking = true
	a.gitCheckGen++
	gen := a.gitCheckGen
	go func() {
		if force {
			resetGitResolution()
		}
		probe, err := resolveGit()
		state := gitState{checked: true, checkedAt: time.Now()}
		if err != nil {
			state.err = err.Error()
		} else {
			state.path, state.version = probe.Path, probe.Version
		}
		a.post(func() {
			if a.closed || a.gitCheckGen != gen {
				return
			}
			wasUnusable := a.git.err != ""
			changedBinary := a.git.path != "" && (a.git.path != state.path || a.git.version != state.version)
			a.git = state
			if state.err == "" && changedBinary {
				for _, tab := range a.tabs {
					a.reload(tab)
				}
			} else if state.err == "" && wasUnusable {
				a.resumeAfterGit()
			}
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}()
}

// recheckGit probes again while Git is unusable, so installing it or fixing a
// path takes effect without restarting the application.
func (a *app) recheckGit() {
	if a.git.checking {
		return
	}
	if a.git.checked && a.git.err == "" {
		return
	}
	if a.git.checked && time.Since(a.git.checkedAt) < gitRetryFailedAfter {
		return
	}
	a.checkGit(false)
}

// resumeAfterGit picks the work back up once Git becomes usable.
func (a *app) resumeAfterGit() {
	// 只清掉 Git 自己造成的那条提示，别的错误还得留着。
	if strings.Contains(a.banner, "Git") {
		a.setBanner("", "")
	}
	// 缺 Git 期间失败的每个仓库都重新读；只补活动标签会留下别的标签的旧错误。
	retried := false
	for _, t := range a.tabs {
		if t.err == "" || isDockerRepoPath(t.path) {
			continue
		}
		t.err = ""
		t.loaded = false
		a.reload(t)
		retried = true
	}
	if retried {
		return
	}
	if a.foundFrom != "" {
		a.rescanFound()
	}
}

// noteGitUnavailable records a Git failure that a repository operation
// discovered, so the interface states the cause once and the retry loop stops
// until the next probe.
func (a *app) noteGitUnavailable(err error) {
	if err == nil || !a.gitReady() {
		return
	}
	var unavailable *gitUnavailableError
	if !errors.As(err, &unavailable) {
		return
	}
	a.gitCheckGen++
	a.git = gitState{checked: true, checkedAt: time.Now(), err: unavailable.Error()}
}

// applyGitExecutablePath stores the path chosen in settings and re-resolves.
func (a *app) applyGitExecutablePath(path string) {
	if a.git.checking {
		return
	}
	path = setGitExecutablePath(path)
	a.gitExecutable = path
	a.gitPathDraft = path
	if !a.settingsHasUnsavedEdits() {
		a.settings.confirmClose = false
	}
	a.checkGit(true)
}

func gitVersionDetail(a *app) string {
	if a.git.checking {
		return tr("正在检测 Git…")
	}
	if !a.git.checked {
		return tr("尚未检测")
	}
	if a.git.path == "" {
		return ""
	}
	if a.git.version == "" {
		return a.git.path
	}
	return a.git.version + " · " + a.git.path
}

// gitNoticeCard states the problem in the workspace instead of leaving the user
// with a repository that silently refuses to load.
func (a *app) gitNoticeCard() {
	c := ui.Current()
	if a.gitReady() {
		return
	}
	t := c.Theme()
	// TODO(mygo 1.0): .Background(s.Palette.Warning.Alpha(0.1)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.Palette.Warning.Alpha(0.28)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	ui.Column().Key("git-notice").Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(10), s.Radius(t.Radius), s.Background(s.Palette.
		Warning.Alpha(0.1)), s.BorderWidth(1), s.BorderColor(s.Palette.
		Warning.Alpha(0.28))).Style(a.enterIn("git-notice")).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconAlertCircle).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Warning), s.NoShrink(true))
			ui.Text(tr("Git 未就绪")).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Warning), s.Grow(1), s.MinWidth(0))
		})
		ui.Text(trMessage(a.git.err)).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
		ui.Text(tr("安装完成后点「重新检测」即可，不需要重启应用。")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton(tr("重新检测")).Key("git-notice-retry").Disabled(a.git.checking).OnClick(func() {
				a.checkGit(true)
			})
			ui.Button(tr("指定 Git 路径…")).Key("git-notice-settings").OnClick(func() {
				a.openSettingsPage(settingsPageGit)
			})
		})
	})
}

// gitBinarySettings names the Git the app runs and lets the user point at one
// it could not find on its own.
func (a *app) gitBinarySettings() {
	settingsSection("settings-git-binary", "Git 程序",
		func() {
			settingsRow("settings-git-status", func() {
				settingsName("Git 状态")
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if !a.gitReady() {
					ui.Text(trMessage(a.git.err)).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					return
				}
				detail := gitVersionDetail(a)
				if detail == "" {
					detail = tr("可用")
				}
				settingsDetail(detail)
			}, func() {
				ui.Button(tr("重新检测")).Key("settings-git-recheck").Disabled(a.git.checking).OnClick(func() {
					a.checkGit(true)
				})
			})
		},
		func() {
			ui.Column().Key("settings-git-path").Style(s.Width(s.Fill)).Children(func() {
				settingsRow("settings-git-path-row", func() {
					settingsName("Git 可执行文件路径")
				}, func() {
					ui.Button(tr("保存")).Key("settings-git-path-apply").
						Disabled(a.git.checking || strings.TrimSpace(a.gitPathDraft) == a.gitExecutable).OnClick(func() {
						a.applyGitExecutablePath(a.gitPathDraft)
					})
				})
				ui.Row().Key("settings-git-path-editor").Style(s.Width(s.Fill), s.Padding(0, 16, 11, 16)).Children(func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.gitPathDraft in a *ui.Signal and pass it
					input := ui.TextInput(draftSignal(&a.gitPathDraft)).
						Placeholder(tr("留空则自动查找")).Key("value").
						Label(tr("Git 可执行文件路径")).
						Style(s.Width(s.Fill)).Disabled(a.git.checking)
					// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
					input.OnShortcut(0, ui.KeyEnter, func() {
						if !a.git.checking {
							a.applyGitExecutablePath(a.gitPathDraft)
						}
					})
				})
			})
		},
	)
}
