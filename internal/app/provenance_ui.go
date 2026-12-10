package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type ringUI struct {
	ruleStatuses []ruleFileStatus
	rulesBusy    bool
	preview      *rulePreview
	status       string
	stamp        ringStamp
	checked      time.Time
	busy, open   bool
	err          string
}

func (a *app) refreshRing(t *repoTab) {
	if t.ring.busy || time.Since(t.ring.checked) < 10*time.Second {
		return
	}
	t.ring.busy = true
	path := t.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		status := ringHookStatus(ctx, path)
		stamp, err := readStamp(ctx, path)
		var statuses []ruleFileStatus
		if !isDockerRepoPath(path) {
			statuses = inspectRuleFiles(path)
		}
		// Expired stamps are ignored by both readers; do not remove a file that
		// another process may have replaced between reading and cleanup.
		a.post(func() {
			if t.closed {
				return
			}
			t.ring.busy = false
			t.ring.checked = time.Now()
			t.ring.status = status
			t.ring.stamp = stamp
			t.ring.ruleStatuses = statuses
			if err != nil {
				t.ring.err = "读取年轮状态失败：" + err.Error()
			}
		})
	}()
}

func (a *app) refreshRingRules(t *repoTab) {
	if t.ring.rulesBusy {
		return
	}
	// 容器仓库不读取本机规则文件：路径不是主机路径，也不开放规则写入。
	if isDockerRepoPath(t.path) {
		return
	}
	t.ring.rulesBusy = true
	path := t.path
	go func() {
		statuses := inspectRuleFiles(path)
		a.post(func() {
			if t.closed {
				return
			}
			t.ring.rulesBusy = false
			t.ring.ruleStatuses = statuses
		})
	}()
}

// ringActionErrorPrefix 让失败的那一步自己说出来：开关 Hook、清除印章共用一处错误显示。
func ringActionErrorPrefix(action string) string {
	switch action {
	case "install":
		return "开启年轮 Hook 失败："
	case "uninstall":
		return "停用年轮 Hook 失败："
	case "clear":
		return "清除印章失败："
	}
	return "更新年轮设置失败："
}

func (a *app) ringAction(t *repoTab, action string) {
	if t.ring.busy {
		return
	}
	if a.dockerActionBlocked(t) {
		return
	}
	if isDockerRepoPath(t.path) {
		t.ring.err = tr("容器仓库暂不支持修改年轮设置")
		return
	}
	t.ring.busy = true
	path := t.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var err error
		switch action {
		case "install":
			err = installRingHook(ctx, path)
		case "uninstall":
			err = uninstallRingHook(ctx, path)
		case "clear":
			err = clearStamp(ctx, path)
		}
		a.post(func() {
			if t.closed {
				return
			}
			t.ring.busy = false
			t.ring.checked = time.Time{}
			t.ring.err = ""
			if err != nil {
				t.ring.err = ringActionErrorPrefix(action) + err.Error()
			}
			a.refreshRing(t)
		})
	}()
}

// woodColor 是年轮标记的木色：亮色模式深一点，暗色模式浅一点，两种背景上都读得出来。
func woodColor(t *ui.Theme) style.Color {
	if t.Dark {
		return style.Hex("#cba47c")
	}
	return style.Hex("#986b46")
}

func ringStatusShort(status string) (short, full string) {
	if status == "" {
		return "未开启", ""
	}
	if strings.HasPrefix(status, "需手动集成") {
		return "需手动集成", status
	}
	return status, ""
}

func ringStatusColor(status string, th *ui.Theme) style.Color {
	switch {
	case strings.HasPrefix(status, "已开启"):
		return th.Success
	case status == "版本过旧" || strings.HasPrefix(status, "需手动集成"):
		return th.Warning
	default:
		return th.TextMuted
	}
}

func (a *app) ringStatusControl(t *repoTab, key string) {
	c := ui.Current()
	th := c.Theme()
	wood := woodColor(th)
	short, full := ringStatusShort(t.ring.status)
	dot := ringStatusColor(t.ring.status, th)
	enabled := strings.HasPrefix(t.ring.status, "已开启")
	hasStamp := t.ring.stamp.p.Agent != "" && t.ring.stamp.expires > time.Now().Unix()
	if !enabled && t.ring.status != "版本过旧" && !strings.HasPrefix(t.ring.status, "需手动集成") {
		dot = style.Palette.TextMuted.Alpha(0.5)
	}
	tip := tr("管理本仓库终端提交的年轮记录")
	if full != "" {
		tip += "\n" + trMessage(full)
	}
	if hasStamp {
		s := t.ring.stamp
		mins := max(1, int(time.Until(time.Unix(s.expires, 0)).Minutes()))
		tip += "\n" + fmt.Sprintf(tr("生效印章：%s · 剩余 %d 分钟"), s.p.Description(), mins)
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	row := ui.ButtonBase().Key(key).
		Tooltip(tip).
		Style(style.Width(style.Fill), style.MinWidth(0), style.NoShrink(true), style.Padding(7, 10), style.Gap(8), style.Radius(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).Style(colorMotion())
	warmGlow := enabled || hasStamp
	borderCol := style.Palette.Border
	if warmGlow {
		borderCol = wood.Alpha(0.35)
		// TODO(mygo 1.0): .LinearGradient is an attribute now: put ui.GradientFill(…) in the element's Style, given a signal or a function of the state
		row.Style(ui.GradientFill(ui.LinearGradient{From: wood.Alpha(0.10), To: style.Transparent, Angle: 110, Oklab: true}))
	}
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hoverBorder := borderCol
	if warmGlow {
		hoverBorder = wood.Alpha(0.55)
	}
	row.Style(style.BorderWidth(1), style.BorderColor(borderCol),
		style.Hover(style.Background(style.Palette.SurfaceHover), style.BorderColor(hoverBorder)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))
	if !warmGlow {
		row.Style(style.Background(style.LightDark(style.RGBA(255, 255, 255, 0.85), style.RGBA(255, 255, 255, 0.045))))
	}

	row.Children(func() {
		// TODO(mygo 1.0): .TextColor(wood) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconTreeRings).Style(style.Width(16), style.Height(16), style.TextColor(wood), style.NoShrink(true))
		ui.Text(tr("年轮")).Style(style.FontSize(12.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.NoShrink(true))
		// TODO(mygo 1.0): .Background(dot) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		dotBox := ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
		if warmGlow {
			// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
			dotBox.Style(style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 4, Spread: 1, Color: dot.Alpha(0.35)}))
		}
		ui.Text(trMessage(short)).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
		ui.Icon(iconRingSettings).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
	})
	// TODO(mygo 1.0): this handler changes t.ring.open, t.ring.err, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	row.OnClick(func() {
		t.ring.open = true
		t.ring.err = ""
		a.refreshRing(t)
		a.refreshRingRules(t)
	})
}
func provenanceInputs(key string, p *provenance, disabled bool, edited func()) {
	mark := func() {
		if edited != nil {
			edited()
		}
	}
	ui.Row().Style(style.Gap(6), style.Width(style.Fill)).Children(func() {
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep p.Agent in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.TextInput(draftSignal(&p.Agent)).Placeholder(tr("Agent（严格模式人工填 human）")).Key(key+"-agent").Label("AI Agent").Style(style.Grow(1), style.MinWidth(0)).Disabled(disabled).OnChange(mark)
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep p.Model in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.TextInput(draftSignal(&p.Model)).Placeholder(tr("AI 提交必填，人工留空")).Key(key+"-model").Label(tr("AI 模型（AI 提交必填）")).Style(style.Grow(1), style.MinWidth(0)).Disabled(disabled).OnChange(mark)
	})
}
func (a *app) commitRingControl(t *repoTab) {
	label := tr("◎ 记录 AI 协同…")
	if t.commitProv.Agent != "" {
		label = t.commitProv.Description()
	}
	// TODO(mygo 1.0): this handler changes t.commitRingOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	ui.Button(label).Key("commit-ring-toggle").Disabled(t.commitBusy).OnClick(func() {
		t.commitRingOpen = !t.commitRingOpen
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if t.commitRingOpen {
		provenanceInputs("commit-ring", &t.commitProv, t.commitBusy, func() {
			t.commitProvEdited = true
		})
		hasStamp := t.ring.stamp.p.Agent != "" && t.ring.stamp.expires > time.Now().Unix()
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			for i, p := range a.recentProvenance {
				p := p
				ui.Button(p.Description()).Key(fmt.Sprintf("recent-prov-%d", i)).Disabled(t.commitBusy).OnClick(func() {
					t.commitProv = p
					t.commitProvEdited = true
				})
			}
			if hasStamp {
				s := t.ring.stamp
				// TODO(mygo 1.0): this handler changes t.commitProv.Attribution, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button(tr("应用建议印章：") + s.p.Description()).Key("apply-stamp").Disabled(t.commitBusy).OnClick(func() {
					t.commitProv = s.p
					t.commitProv.Attribution = ""
					t.commitProvEdited = true
				})
			}
			// TODO(mygo 1.0): this handler changes t.commitProv, t.commitProvEdited, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			ui.Button(tr("清空年轮")).Key("commit-ring-clear").Disabled(t.commitBusy).OnClick(func() {
				t.commitProv = provenance{}
				t.commitProvEdited = true
			})
		})
		a.ringStatusControl(t, "commit-ring-settings")
	}
}
func (a *app) rememberProvenance(p provenance) {
	if p.Agent == "" {
		return
	}
	p.Attribution = ""
	p.Badge = ""
	next := []provenance{p}
	for _, old := range a.recentProvenance {
		if old.Agent != p.Agent || old.Model != p.Model {
			next = append(next, old)
		}
		if len(next) == 8 {
			break
		}
	}
	a.recentProvenance = next
}

func ringCopyButton(key, label, tooltip, content string) {
	b := copyTextButton(key, label, content)
	if tooltip != "" {
		b.Tooltip(tooltip)
	}
}

func renderRuleDiff(diff string, th *ui.Theme) {
	lines := strings.Split(strings.TrimSuffix(diff, "\n"), "\n")
	spans := make([]ui.Span, 0, len(lines)*2)
	for i, line := range lines {
		if i > 0 {
			spans = append(spans, ui.Span{Text: "\n"})
		}
		color := th.Text
		switch {
		case strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
			color = th.TextMuted
		case strings.HasPrefix(line, "+"):
			color = th.Success
		case strings.HasPrefix(line, "-"):
			color = th.Danger
		}
		spans = append(spans, ui.Span{Text: line, Style: style.TextColor(color)})
	}
	ui.Spans(spans).Style(style.Font(currentMonoFont()), style.FontSize(11), style.LineHeight(1.45))
}

func findRuleStatus(statuses []ruleFileStatus, target string) ruleFileStatus {
	for _, s := range statuses {
		if s.Target == target {
			return s
		}
	}
	return ruleFileStatus{Target: target}
}

func (a *app) ringModal() {
	c := ui.Current()
	t := a.activeTab()
	if t == nil || !t.ring.open {
		return
	}
	th := c.Theme()
	shortStatus, _ := ringStatusShort(t.ring.status)
	statusColor := ringStatusColor(t.ring.status, th)
	isEnabled := strings.HasPrefix(t.ring.status, "已开启")
	isOutdated := t.ring.status == "版本过旧"
	isManual := strings.HasPrefix(t.ring.status, "需手动集成")
	hasStamp := t.ring.stamp.p.Agent != "" && t.ring.stamp.expires > time.Now().Unix()
	container := isDockerRepoPath(t.path)

	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("ring-settings-modal", &t.ring.open, tr("本仓库年轮记录"), 560, t.ring.busy, func() {
		if reason := provenanceReadStatus(); reason != "" {
			settingsNotice("ring-read-status", reason, style.Palette.Warning)
		}
		if container {
			settingsNotice("ring-docker-readonly", tr("容器仓库只读取年轮状态，暂不支持开启 Hook、设置印章或写入规则文件。"), style.Palette.TextMuted)
		}
		if t.ring.err != "" {
			settingsNotice("ring-error", trMessage(t.ring.err), style.Palette.Danger)
		}

		// Card 1: Terminal commit Hook & active stamp
		ui.Column().Key("ring-hook-card").Style(style.Width(style.Fill), style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
			ui.Row().Key("ring-hook-row").Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
						ui.Text(tr("终端提交 Hook")).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text))
						chipSoft("ring-hook-badge", trMessage(shortStatus), statusColor, false)
					})
					// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					switch {
					case isManual:
						ui.Text(tr("已设置 core.hooksPath，请在现有 prepare-commit-msg 中调用年轮脚本。")).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(style.Palette.TextMuted))
					case isOutdated:
						ui.Text(tr("Hook 版本过旧，建议更新到最新脚本。")).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(style.Palette.TextMuted))
					case !isEnabled && !a.ringSkipNotice:
						ui.Text(tr("开启后会写入 .git/hooks/prepare-commit-msg，Agent 与模型信息会随提交公开。")).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(style.Palette.TextMuted))
						// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep a.ringSkipNotice in a *ui.Signal and pass it
						ui.Checkbox(draftSignal(&a.ringSkipNotice), tr("以后开启其他仓库时不再提示")).Key("ring-skip-notice")
					}
				})
				if container {
					return
				}
				ui.Row().Style(style.NoShrink(true), style.Gap(8), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					switch {
					case isManual:
						ringCopyButton("ring-copy-script", tr("复制脚本"), tr("将年轮脚本保存到现有 Hook 可调用的位置，再在 prepare-commit-msg 中执行该脚本并传入原参数；脚本仅依赖 Git 和 POSIX sh。"), ringHookScript())
					case isEnabled:
						ui.Button(tr("停用")).Key("ring-uninstall").Disabled(t.ring.busy).Tooltip(tr("移除年轮 Hook 并还原原 Hook")).OnClick(func() {
							a.ringAction(t, "uninstall")
						})
					case isOutdated:
						ui.Button(tr("停用")).Key("ring-uninstall").Disabled(t.ring.busy).Tooltip(tr("移除年轮 Hook 并还原原 Hook")).OnClick(func() {
							a.ringAction(t, "uninstall")
						})
						ui.PrimaryButton(tr("更新 Hook")).Key("ring-install").Disabled(t.ring.busy).OnClick(func() {
							a.ringAction(t, "install")
						})
					default:
						ui.PrimaryButton(tr("开启 Hook")).Key("ring-install").Disabled(t.ring.busy).OnClick(func() {
							a.ringAction(t, "install")
						})
					}
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if hasStamp {
				settingsCardDivider()
				mins := max(1, int(time.Until(time.Unix(t.ring.stamp.expires, 0)).Minutes()))
				ttlText := fmt.Sprintf(tr("剩余 %d 分钟"), mins)
				if t.ring.stamp.once {
					ttlText += tr(" · 单次有效")
				}
				ui.Row().Key("ring-stamp-row").Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(12), style.Align(style.Center)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
							ui.Text(tr("生效印章")).Style(style.FontSize(12.5), style.FontWeight(500), style.TextColor(style.Palette.Text))
							chipSoft("ring-stamp-desc", t.ring.stamp.p.Description(), woodColor(th), false)
						})
						ui.Text(ttlText).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted))
					})
					if !container {
						ui.Button(tr("清除印章")).Key("ring-clear-stamp").Disabled(t.ring.busy).Style(style.NoShrink(true)).OnClick(func() {
							a.ringAction(t, "clear")
						})
					}
				})
			}
		})

		// Card 2: Project rules
		if container {
			return
		}
		ui.Column().Key("ring-rules-card").Style(style.Width(style.Fill), style.Radius(10), style.Overflow(style.Clip), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
			ui.Row().Key("ring-rules-header").Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(tr("项目规则")).Style(style.FontSize(13.5), style.FontWeight(600), style.TextColor(style.Palette.Text), style.Grow(1), style.MinWidth(0))
				ringCopyButton("ring-copy-rules", tr("复制规则片段"), tr("复制到剪贴板，可粘贴到全局或其他规则文件"), provenanceRuleSnippet())
			})
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, target := range provenanceRuleTargets {
				st := findRuleStatus(t.ring.ruleStatuses, target)
				settingsCardDivider()
				row := ui.Row().Key("rule-row-"+target).Style(style.Width(style.Fill), style.Padding(9, 14), style.Gap(8), style.Align(style.Center))
				if t.ring.preview != nil && t.ring.preview.Target == target {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					row.Style(style.Background(style.Palette.Accent.Alpha(0.06)))
				}
				row.Children(func() {
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(target).Style(style.Font(currentMonoFont()), style.FontSize(12), style.FontWeight(500), style.TextColor(style.Palette.Text), style.SingleLine(true), style.MinWidth(0)).Tooltip(target)
						switch {
						case st.HasRule && !st.Outdated:
							chipSoft("rule-status-"+target, tr("已写入"), style.Palette.Success, false)
						case st.HasRule && st.Outdated:
							chipSoft("rule-status-"+target, tr("可更新"), style.Palette.Warning, false)
						case st.Exists:
							chipSoft("rule-status-"+target, tr("已有文件"), style.Palette.TextMuted, false)
						}
					})
					ui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
						switch {
						case !st.HasRule:
							ui.Button(tr("写入…")).Key("rule-add-" + target).Disabled(t.ring.busy).OnClick(func() {
								a.previewRingRulesFor(t, target, false)
							})
						case st.Outdated:
							ui.Button(tr("更新…")).Key("rule-update-" + target).Disabled(t.ring.busy).OnClick(func() {
								a.previewRingRulesFor(t, target, false)
							})
							ui.Button(tr("移除…")).Key("rule-remove-" + target).Disabled(t.ring.busy).OnClick(func() {
								a.previewRingRulesFor(t, target, true)
							})
						default:
							ui.Button(tr("移除…")).Key("rule-remove-" + target).Disabled(t.ring.busy).OnClick(func() {
								a.previewRingRulesFor(t, target, true)
							})
						}
					})
				})
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if preview := t.ring.preview; preview != nil {
				settingsCardDivider()
				previewTitle := fmt.Sprintf(tr("预览写入：%s"), preview.Target)
				confirmLabel := tr("确认写入")
				if preview.Remove {
					previewTitle = fmt.Sprintf(tr("预览移除：%s"), preview.Target)
					confirmLabel = tr("确认移除")
				}
				ui.Column().Key("ring-rule-preview").Style(style.Width(style.Fill), style.Padding(12, 14), style.Gap(8), style.Background(style.Palette.Background)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(previewTitle).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(style.Palette.Text), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						// TODO(mygo 1.0): this handler changes t.ring.preview, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						ui.Button(tr("取消")).Key("rule-preview-cancel").Disabled(t.ring.busy).Style(style.NoShrink(true)).OnClick(func() {
							t.ring.preview = nil
						})
						var saveBtn ui.Element
						if preview.Remove {
							saveBtn = dangerButton("rule-save", confirmLabel)
						} else {
							saveBtn = ui.PrimaryButton(confirmLabel).Key("rule-save")
						}
						// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
						saveBtn.Disabled(t.ring.busy).Style(style.NoShrink(true)).OnClick(func() {
							a.saveRingRules(t)
						})
					})
					ui.ScrollView().Key("rule-diff-scroll").Style(style.Height(160), style.Width(style.Fill), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
						ui.Column().Style(style.Padding(8, 10)).Children(func() {
							renderRuleDiff(preview.Diff, th)
						})
					})
				})
			}
		})
	}, func() {
		if t.ring.busy || t.ring.rulesBusy {
			busyRow("ring-busy", tr("正在处理…"), "")
		}
		ui.Box().Style(style.Grow(1))
		// TODO(mygo 1.0): this handler changes t.ring.open, t.ring.err, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("关闭")).Key("ring-close").Disabled(t.ring.busy).OnClick(func() {
			t.ring.open = false
			t.ring.preview = nil
			t.ring.err = ""
		})
	})
}

func (a *app) previewRingRulesFor(t *repoTab, target string, remove bool) {
	if t.ring.busy {
		return
	}
	t.ring.busy = true
	dir := t.path
	go func() {
		p, err := previewRuleSnippet(dir, target, remove)
		a.post(func() {
			if t.closed {
				return
			}
			t.ring.busy = false
			t.ring.preview = nil
			t.ring.err = ""
			if err != nil {
				t.ring.err = "预览规则修改失败：" + err.Error()
			} else if p.Diff == "" {
				a.refreshRingRules(t)
			} else {
				t.ring.preview = &p
			}
		})
	}()
}
func (a *app) saveRingRules(t *repoTab) {
	p := t.ring.preview
	if p == nil {
		return
	}
	t.ring.busy = true
	go func() {
		err := saveRulePreview(*p)
		a.post(func() {
			if t.closed {
				return
			}
			t.ring.busy = false
			t.ring.err = ""
			if err != nil {
				t.ring.err = "保存规则失败：" + err.Error()
			} else {
				t.ring.preview = nil
				a.refreshRingRules(t)
				a.refreshWorktree(t)
			}
		})
	}()
}
