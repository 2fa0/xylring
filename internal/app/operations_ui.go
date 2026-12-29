package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func isRemoteOperationAction(action string) bool {
	switch action {
	case "远程", "推送分支", "推送标签", "新增远程", "删除远程", "修改远程地址":
		return true
	default:
		return false
	}
}

func (a *app) openLineHistory(target, path string, line int) {
	a.openOperation("行历史", target, path)
	if a.showOperation && a.op.action == "行历史" && line > 0 {
		a.op.value = fmt.Sprintf("%d", line)
	}
}

func (a *app) openOperation(action, target, path string) {
	if a.write.busy || a.op.busy {
		return
	}
	// 容器仓库只开放第一版范围：历史类只读操作。克隆/初始化针对本机目录，照常可用。
	containerOp := false
	if t := a.activeTab(); t != nil && isDockerRepoPath(t.path) {
		if action != "克隆仓库" && action != "初始化仓库" {
			if !dockerOperationAllowedInContainer(action) {
				a.setBanner(tr("容器仓库暂不支持这个操作"), t.path)
				return
			}
			containerOp = true
		}
	}
	// 没有可用的 Git 时先说明原因，不必让每个操作各自报错。
	// 容器仓库里的只读历史操作用的是容器 Git，不受本机 Git 状态影响。
	if !containerOp && !a.gitReady() {
		a.setBanner(a.git.err, "")
		return
	}
	d := repoOperation{action: action, target: target, path: path, stash: -1, gen: a.op.gen + 1}
	if action == "Stash" || action == "远程" {
		d.hub = action
	}
	if t := a.activeTab(); t != nil {
		if t.anySyncBusy() || t.commitBusy || a.repoStageQueueBusy(t) || (t.unavailable && action != "克隆仓库" && action != "初始化仓库") {
			return
		}
		if isRemoteOperationAction(action) && t.remoteBusy() {
			a.setBanner("请等待正在执行的操作", "")
			return
		}
		t.stopAutoFetch()
		d.repo = t.path
		d.name = t.branch
	}
	if action == "克隆仓库" || action == "初始化仓库" {
		d.repo = ""
	}
	if d.repo == "" && action != "克隆仓库" && action != "初始化仓库" {
		return
	}
	d.busy = true
	a.op = d
	a.showOperation = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var err error
		if d.repo != "" {
			b, _ := runGit(ctx, d.repo, "symbolic-ref", "-q", "HEAD")
			d.expectedBranch = strings.TrimSpace(string(b))
			b, _ = runGit(ctx, d.repo, "rev-parse", "--verify", "HEAD")
			d.expectedHead = strings.TrimSpace(string(b))
			d.state, err = operationState(ctx, d.repo)
			if err == nil {
				d.remotes, err = listRemotes(ctx, d.repo)
			}
			if action == "推送分支" {
				for _, key := range []string{"branch." + d.name + ".pushRemote", "remote.pushDefault", "branch." + d.name + ".remote"} {
					b, e := runGit(ctx, d.repo, "config", "--get", key)
					if e == nil {
						candidate := strings.TrimSpace(string(b))
						for _, r := range d.remotes {
							if r == candidate {
								d.remote = r
							}
						}
						if d.remote != "" {
							break
						}
					}
				}
			}
			if d.remote == "" && len(d.remotes) == 1 {
				d.remote = d.remotes[0]
			}
			d.remoteURLs = map[string]string{}
			for _, r := range d.remotes {
				b, e := runGit(ctx, d.repo, "remote", "get-url", "--", r)
				if e == nil {
					d.remoteURLs[r] = strings.TrimSpace(string(b))
				}
			}
			if action == "修改远程地址" {
				d.value = d.remoteURLs[d.remote]
			}
			if err == nil {
				d.stashes, err = listStashes(ctx, d.repo)
			}
			if len(d.stashes) > 0 {
				d.stashChoice = d.stashes[0].label
				d.stash = 0
			}
			if operationNeedsTarget(action) && err == nil {
				d.target, err = resolveOperationTarget(ctx, d.repo, target)
			}
			switch action {
			case "审阅并暂存", "审阅并取消暂存", "审阅并丢弃块":
				d.patch, err = readIndexPatch(ctx, d.repo, path, action == "审阅并取消暂存")
				if err == nil {
					d.hunks, err = splitPatch(d.patch)
				}
				d.hunk = 0
				d.selectedLines = nil
				if len(d.hunks) > 0 {
					d.hunkChoice = d.hunks[0].label
					d.output = d.hunks[0].fullPatch()
					d.selectAllHunkLines()
				} else {
					d.output = d.patch
				}
			case "设置身份":
				b, _ := runGit(ctx, d.repo, "config", "--get", "user.name")
				d.name = strings.TrimSpace(string(b))
				b, _ = runGit(ctx, d.repo, "config", "--get", "user.email")
				d.value = strings.TrimSpace(string(b))
				b, _ = runGit(ctx, d.repo, "config", "--show-origin", "--get-regexp", "^user\\.(name|email)$")
				d.output = string(b)
			case "新增远程":
				d.name = ""
			case "远程":
				d.value = d.remoteURLs[d.remote]
			}
		}
		a.post(func() {
			if a.op.gen != d.gen {
				return
			}
			d.busy = false
			d.ready = err == nil
			if err != nil {
				d.err = err.Error()
			}
			a.op = d
		})
	}()
}
func operationNeedsTarget(action string) bool {
	switch action {
	case "合并", "变基", "拣选", "撤销提交", "软重置", "混合重置", "硬重置", "恢复历史文件", "行历史":
		return true
	}
	return false
}
func operationReadOnly(action string) bool {
	return action == "行历史" || action == "查看 Stash"
}
func operationRequiresConfirm(action string) bool {
	switch action {
	case "硬重置", "混合重置", "软重置", "恢复历史文件", "中止操作", "跳过操作", "删除 Stash", "弹出 Stash", "应用 Stash", "删除远程", "审阅并丢弃块":
		return true
	}
	return false
}

func (d *repoOperation) selectAllHunkLines() {
	if d.hunk < 0 || d.hunk >= len(d.hunks) {
		d.selectedLines = nil
		return
	}
	m := make(map[int]bool)
	for _, idx := range hunkChangedLineIndices(d.hunks[d.hunk]) {
		m[idx] = true
	}
	d.selectedLines = m
}

func (d *repoOperation) refreshHunkPreview() {
	if d.hunk < 0 || d.hunk >= len(d.hunks) {
		d.output = d.patch
		return
	}
	reverse := d.action == "审阅并取消暂存" || d.action == "审阅并丢弃块"
	patch, err := buildLinePatch(d.hunks[d.hunk], d.selectedLines, reverse)
	if err != nil {
		d.err = err.Error()
		d.output = ""
		return
	}
	d.err = ""
	d.output = patch
}

func (d *repoOperation) releasePatch() {
	d.patch = ""
	d.hunks = nil
	d.selectedLines = nil
	d.hunkChoice = ""
	if d.action == "审阅并暂存" || d.action == "审阅并取消暂存" || d.action == "审阅并丢弃块" {
		d.output = ""
	}
}
func (a *app) pickOperationDirectory() {
	if a.picking || a.win == nil {
		return
	}
	a.picking = true
	win := a.win
	gen := a.op.gen
	go func() {
		paths, err := openRepoDialog(win)
		a.post(func() {
			a.picking = false
			if a.op.gen != gen || !a.showOperation {
				return
			}
			if err != nil {
				a.op.err = trimMsg(err.Error())
				return
			}
			if len(paths) == 0 {
				return
			}
			chosen := paths[0]
			if a.op.action == "克隆仓库" {
				chosen = deriveClonePath(chosen, a.op.value)
			}
			a.op.path = chosen
		})
	}()
}
func operationHint(action string) string {
	switch action {
	case "硬重置":
		return tr("将移动当前分支并覆盖已暂存和未暂存的受跟踪文件；可能删除阻挡写入的未跟踪文件。请先保存需要的改动。")
	case "混合重置":
		return tr("移动当前分支并重置暂存区，工作区文件保留。")
	case "恢复历史文件":
		return tr("仅覆盖这个文件的工作区内容，保留暂存区；目标版本不存在该文件时会删除它。")
	case "删除 Stash":
		return tr("删除所选 Stash；请先确认其中的改动已经保存。")
	case "中止操作":
		return tr("中止当前 Git 操作。冲突解决期间的修改可能被撤销。")
	case "跳过操作":
		return tr("跳过当前冲突提交并继续操作。冲突解决期间的修改将被丢弃。")
	case "继续操作":
		return tr("所有冲突解决并暂存后，继续完成当前 Git 操作。")
	case "审阅并丢弃块":
		return tr("仅撤销工作区中选中的改动行或改动块，不会修改暂存区。")
	}
	return ""
}
func (a *app) operationModal() {
	d := &a.op
	title := d.action
	if d.hub != "" {
		title = d.hub
	}
	hub := d.hub == "Stash" || d.hub == "远程" || d.action == "Stash" || d.action == "远程"
	needConfirm := operationRequiresConfirm(d.action)
	// The confirmation is a signal: the dialog is built once, so a plain bool
	// would leave the run button disabled whatever the checkbox says.
	confirmed := draftSignal(&d.confirmed)
	var hunkErrSig *ui.Signal[string]
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("repo-operation", &a.showOperation, title, 660, d.busy, func() {
		ui.Text(d.repo).Style(style.FontSize(12), style.SingleLine(true)).Tooltip(d.repo)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if hint := operationHint(title); hint != "" {
			ui.Text(tr(hint)).Style(style.FontSize(12))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.state != "" {
			ui.Text(tr(operationDisplayName(d.state)) + tr(" 进行中")).Style(style.TextColor(style.Palette.Warning))
		}
		if (d.action == "中止操作" || d.action == "跳过操作") && d.repo != "" {
			if t := a.tabByPath(d.repo); t != nil && t.hasUnsavedConflictDrafts() {
				ui.Text(tr("当前存在未保存的冲突解决草稿，继续执行将丢弃这些草稿。")).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.target != "" {
			ui.Text(d.target).Style(style.Font(currentMonoFont()), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.path != "" && d.action != "克隆仓库" && d.action != "初始化仓库" {
			ui.Text(d.path).Style(style.Font(currentMonoFont()), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true)).Tooltip(d.path)
		}
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		isLineReview := d.action == "审阅并暂存" || d.action == "审阅并取消暂存" || d.action == "审阅并丢弃块"
		var hunkOutSig *ui.Signal[string]
		switch {
		case d.hub == "Stash" || d.action == "Stash":
			a.stashHub(d)
		case d.hub == "远程" || d.action == "远程":
			a.remoteHub(d)
		case isLineReview:
			hunkIdxSig := ui.NewSignal(d.hunk)
			hunkChoiceSig := ui.NewSignal(d.hunkChoice)
			hunkVerSig := ui.NewSignal(0)
			hunkOutSig = ui.NewSignal(d.output)
			hunkErrSig = ui.NewSignal(d.err)
			syncPreview := func() {
				d.refreshHunkPreview()
				hunkOutSig.Set(d.output)
				hunkErrSig.Set(d.err)
			}
			labels := []string{}
			for _, h := range d.hunks {
				labels = append(labels, h.label)
			}
			if len(labels) > 0 {
				ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Select(hunkChoiceSig, labels).Key("op-hunk").Style(style.Grow(1)).Disabled(d.busy).OnChange(func() {
						chosen := hunkChoiceSig.Peek()
						for i, h := range d.hunks {
							if h.label == chosen {
								d.hunk = i
								break
							}
						}
						d.hunkChoice = chosen
						d.selectAllHunkLines()
						syncPreview()
						hunkIdxSig.Set(d.hunk)
						hunkVerSig.Set(hunkVerSig.Peek() + 1)
					})
					if len(labels) > 1 {
						ui.Button(tr("上一块")).Key("op-hunk-prev").Disabled(func() bool { return d.busy || hunkIdxSig.Get() <= 0 }).OnClick(func() {
							if d.hunk <= 0 {
								return
							}
							d.hunk--
							d.hunkChoice = d.hunks[d.hunk].label
							hunkChoiceSig.Set(d.hunkChoice)
							d.selectAllHunkLines()
							syncPreview()
							hunkIdxSig.Set(d.hunk)
							hunkVerSig.Set(hunkVerSig.Peek() + 1)
						})
						ui.Button(tr("下一块")).Key("op-hunk-next").Disabled(func() bool { return d.busy || hunkIdxSig.Get() >= len(d.hunks)-1 }).OnClick(func() {
							if d.hunk >= len(d.hunks)-1 {
								return
							}
							d.hunk++
							d.hunkChoice = d.hunks[d.hunk].label
							hunkChoiceSig.Set(d.hunkChoice)
							d.selectAllHunkLines()
							syncPreview()
							hunkIdxSig.Set(d.hunk)
							hunkVerSig.Set(hunkVerSig.Peek() + 1)
						})
					}
				})
				ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Button(tr("全选行")).Key("op-lines-all").Disabled(d.busy).OnClick(func() {
						d.selectAllHunkLines()
						syncPreview()
						hunkVerSig.Set(hunkVerSig.Peek() + 1)
					})
					ui.Button(tr("清空行")).Key("op-lines-none").Disabled(d.busy).OnClick(func() {
						d.selectedLines = map[int]bool{}
						syncPreview()
						hunkVerSig.Set(hunkVerSig.Peek() + 1)
					})
				})
				ui.ScrollView().Key("op-line-list").Style(style.MaxHeight(150), style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Padding(4)).Children(func() {
					ui.Dynamic(func() {
						idx := hunkIdxSig.Get()
						_ = hunkVerSig.Get()
						if idx < 0 || idx >= len(d.hunks) {
							return
						}
						lines := parseHunkLines(d.hunks[idx])
						for _, l := range lines {
							if !l.isChange() {
								ui.Text("  "+l.text).Style(style.Font(currentMonoFont()), style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
								continue
							}
							line := l
							checked := ui.NewSignal(d.selectedLines[line.index])
							ui.Watch(checked.Get, func(on, prev bool) {
								if on == prev {
									return
								}
								if d.selectedLines == nil {
									d.selectedLines = map[int]bool{}
								}
								if on {
									d.selectedLines[line.index] = true
								} else {
									delete(d.selectedLines, line.index)
								}
								syncPreview()
							})
							prefix := "+ "
							col := style.Palette.Success
							if line.kind == '-' {
								prefix = "- "
								col = style.Palette.Danger
							}
							ui.Checkbox(checked, prefix+line.text).Key(fmt.Sprintf("op-line-%d-%d", idx, line.index)).Style(style.Font(currentMonoFont()), style.FontSize(12), style.TextColor(col)).Disabled(d.busy)
						}
					})
				})
				ui.TextArea(hunkOutSig).Key("op-output").Style(style.Font(currentMonoFont()), style.FontSize(12), style.Height(220), style.Width(style.Fill)).ReadOnly(true)
				ui.Show(func() bool { return hunkErrSig.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(hunkErrSig.Get()) }).Style(style.TextColor(style.Palette.Danger))
				})
			} else {
				ui.Text(tr("没有可操作的文本改动块"))
			}
		case d.action == "保存 Stash":
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.value in a *ui.Signal and pass it
			ui.TextInput(draftSignal(&d.value)).Placeholder(tr("保存说明")).Key("op-value").Disabled(d.busy)
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.includeUntracked in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.includeUntracked), tr("包含未跟踪文件")).Key("op-untracked").Disabled(d.busy)
		case d.action == "应用 Stash" || d.action == "弹出 Stash" || d.action == "删除 Stash" || d.action == "查看 Stash":
			labels := []string{}
			for _, s := range d.stashes {
				labels = append(labels, s.label)
			}
			if len(labels) == 0 {
				ui.Text(tr("没有 Stash"))
			} else {
				// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep d.stashChoice in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				ui.Select(draftSignal(&d.stashChoice), labels).Key("op-stash").Disabled(d.busy).OnChange(func() {
					for i, s := range d.stashes {
						if s.label == d.stashChoice {
							d.stash = i
							break
						}
					}
				})
			}
		case d.action == "新增远程" || d.action == "修改远程地址" || d.action == "删除远程" || d.action == "推送分支" || d.action == "推送标签":
			if d.action != "新增远程" {
				// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep d.remote in a *ui.Signal and pass it
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				ui.Select(draftSignal(&d.remote), d.remotes).Key("op-remote").Disabled(d.busy).OnChange(func() {
					if !(d.action == "修改远程地址") {
						return
					}
					d.value = d.remoteURLs[d.remote]
				})
				if address := d.remoteURLs[d.remote]; address != "" {
					ui.Text(address).Style(style.FontSize(12), style.SingleLine(true)).Tooltip(address)
				}
			}
			if d.action == "新增远程" || strings.HasPrefix(d.action, "推送") {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.name in a *ui.Signal and pass it
				ui.TextInput(draftSignal(&d.name)).Placeholder(tr("名称 / 目标分支或标签")).Key("op-name").Disabled(d.busy)
			}
			if d.action == "新增远程" || d.action == "修改远程地址" {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.value in a *ui.Signal and pass it
				ui.TextInput(draftSignal(&d.value)).Placeholder(tr("远程地址")).Key("op-value").Disabled(d.busy)
			}
		case d.action == "设置身份":
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.name in a *ui.Signal and pass it
			ui.TextInput(draftSignal(&d.name)).Placeholder(tr("姓名")).Key("op-name").Disabled(d.busy)
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.value in a *ui.Signal and pass it
			ui.TextInput(draftSignal(&d.value)).Placeholder(tr("邮箱")).Key("op-value").Disabled(d.busy)
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.global in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.global), tr("写入全局配置")).Key("op-global").Disabled(d.busy)
		case d.action == "行历史":
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.value in a *ui.Signal and pass it
			ui.TextInput(draftSignal(&d.value)).Placeholder(tr("起始行,结束行，例如 10,20 或 10-20")).Key("op-value").Disabled(d.busy)
		case d.action == "克隆仓库" || d.action == "初始化仓库":
			if d.action == "克隆仓库" {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.value in a *ui.Signal and pass it
				ui.TextInput(draftSignal(&d.value)).Placeholder(tr("仓库 URL")).Key("op-url").Disabled(d.busy)
			}
			ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.path in a *ui.Signal and pass it
				ui.TextInput(draftSignal(&d.path)).Placeholder(tr("本地目录（绝对路径）")).Key("op-path").Style(style.Grow(1)).Disabled(d.busy)
				if a.win != nil {
					ui.Button(tr("选择目录…")).Key("op-pick-dir").Disabled(d.busy || a.picking).OnClick(func() {
						a.pickOperationDirectory()
					})
				}
			})
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !isLineReview && d.output != "" {
			height := float32(260)
			if d.action == "设置身份" {
				height = 120
			}
			// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep d.output in a *ui.Signal and pass it
			ui.TextArea(draftSignal(&d.output)).Key("op-output").Style(style.Font(currentMonoFont()), style.FontSize(12), style.Height(height), style.Width(style.Fill)).ReadOnly(true)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !isLineReview && d.err != "" {
			ui.Text(trMessage(d.err)).Style(style.TextColor(style.Palette.Danger))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if hub {
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.confirmed in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.confirmed), tr("确认删除、弹出或覆盖类操作")).Key("op-confirm").Disabled(d.busy)
		} else if needConfirm {
			ui.Checkbox(confirmed, tr("确认对上述仓库和目标执行操作")).Key("op-confirm").Disabled(d.busy)
		}
	}, func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.busy && a.opCancel != nil {
			ui.Button(tr("取消执行")).Key("op-cancel").OnClick(func() {
				a.opCancel()
			})
		}
		// TODO(mygo 1.0): this handler changes a.showOperation, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("关闭")).Key("op-close").Disabled(d.busy).OnClick(func() {
			a.showOperation = false
			a.op.releasePatch()
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !hub {
			label := "执行"
			if d.busy {
				label = "正在处理…"
			}
			var runBtn ui.Element
			if needConfirm {
				runBtn = dangerButton("op-run", tr(label))
			} else {
				runBtn = ui.PrimaryButton(tr(label)).Key("op-run")
			}
			runBtn.Disabled(func() bool {
				return d.busy || !d.ready || (needConfirm && !confirmed.Get()) || (hunkErrSig != nil && hunkErrSig.Get() != "")
			}).OnClick(func() {
				a.runOperation()
			})
		}
	}, func() {
		a.op.releasePatch()
	})
}
func (a *app) runOperation() {
	if a.op.busy || !a.op.ready || a.write.busy {
		return
	}
	d := a.op
	if t := a.tabByPath(d.repo); t != nil && (t.commitBusy || a.repoStageQueueBusy(t) || t.anySyncBusy() || (isRemoteOperationAction(d.action) && t.remoteBusy())) {
		a.op.err = "请等待当前仓库操作完成"
		return
	}
	if d.repo != "" && isDockerRepoPath(d.repo) && !dockerOperationAllowedInContainer(d.action) {
		a.op.err = "容器仓库暂不支持这个操作"
		return
	}
	d.busy = true
	d.err = ""
	a.op = d
	a.write.busy = true
	// 行历史、查看 Stash 只读仓库：它们也让 a.op.busy 为真，但没有写操作，
	// 退出确认不该提到它们。
	w := 0
	if !operationReadOnly(d.action) {
		w = a.startGitWrite("正在执行批量操作")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.opCancel = cancel
	go func() {
		defer cancel()
		var out string
		var err error
		state, e := operationState(ctx, d.repo)
		if d.repo != "" && !operationReadOnly(d.action) {
			b, _ := runGit(ctx, d.repo, "symbolic-ref", "-q", "HEAD")
			branch := strings.TrimSpace(string(b))
			b, _ = runGit(ctx, d.repo, "rev-parse", "--verify", "HEAD")
			head := strings.TrimSpace(string(b))
			if branch != d.expectedBranch || head != d.expectedHead {
				e = fmt.Errorf("HEAD 或当前分支已变化，请关闭后重新确认")
			}
		}
		var discardedPatch string
		var discardedIndex string
		if d.repo != "" && e != nil {
			err = e
		} else if state != "" && d.action != "继续操作" && d.action != "中止操作" && d.action != "跳过操作" && d.action != "外部合并工具" && !operationReadOnly(d.action) {
			err = fmt.Errorf("请先完成或中止 %s", state)
		} else if d.action == "审阅并丢弃块" {
			discardedPatch, err = applyWorktreeHunkDiscardWithPatch(ctx, d.repo, d.path, d.patch, d.hunk, d.selectedLines)
			if err == nil && d.path != "" {
				discardedIndex = worktreeIndexVersions(ctx, d.repo, []string{d.path})[d.path]
			}
		} else {
			out, err = executeOperation(ctx, d)
		}
		a.post(func() {
			if w != 0 {
				a.finishGitWrite(w)
			}
			a.write.busy = false
			a.opCancel = nil
			if a.op.gen != d.gen {
				return
			}
			a.op.busy = false
			a.op.confirmed = false
			a.op.output = out
			if err != nil {
				a.op.err = err.Error()
			} else {
				if d.action == "审阅并丢弃块" && len(discardedPatch) > 0 && len(discardedPatch) <= maxDiscardUndoBytes {
					patchCopy := discardedPatch
					repoPath := d.repo
					filePath := d.path
					expBranch := d.expectedBranch
					expHead := d.expectedHead
					expIndex := discardedIndex
					a.showUndoAsync(tr("已丢弃选中的改动"), "撤销", "git:"+repoPath, int64(len(patchCopy)), func(done func(bool)) {
						a.runRestorePatchUndo(repoPath, filePath, patchCopy, expBranch, expHead, expIndex, done)
					})
				} else {
					a.pendingToast = fmt.Sprintf("%s完成", d.action)
				}
				if d.action == "审阅并暂存" || d.action == "审阅并取消暂存" || d.action == "审阅并丢弃块" || d.action == "继续操作" || d.action == "中止操作" || d.action == "跳过操作" {
					a.showOperation = false
					a.op.releasePatch()
				}
				if t := a.tabByPath(d.repo); t != nil && (d.action == "继续操作" || d.action == "中止操作" || d.action == "跳过操作") {
					t.clearAllConflictSessions()
				}
			}
			if t := a.tabByPath(d.repo); t != nil && !operationReadOnly(d.action) {
				a.refresh(t)
			}
			if err == nil && (d.action == "克隆仓库" || d.action == "初始化仓库") {
				a.openPath(d.path)
				a.showOperation = false
			}
			if d.hub != "" {
				a.op.hub = d.hub
				a.op.action = d.hub
				if err == nil && d.action != "查看 Stash" {
					a.openOperation(d.hub, "", "")
				}
			}
		})
	}()
}

func (a *app) runHubAction(action string, requireConfirm bool) {
	if a.op.busy || !a.op.ready {
		return
	}
	if requireConfirm && !a.op.confirmed {
		a.op.err = "请先确认再执行"
		return
	}
	if a.op.hub == "" && (a.op.action == "Stash" || a.op.action == "远程") {
		a.op.hub = a.op.action
	}
	switch action {
	case "新增远程":
		a.op.name = a.op.newRemote
		a.op.value = a.op.newURL
	case "推送标签":
		if strings.TrimSpace(a.op.refName) == "" {
			a.op.err = "请填写标签名"
			return
		}
		a.op.name = a.op.refName
	}
	a.op.action = action
	a.op.err = ""
	a.runOperation()
}

func (a *app) stashHub(d *repoOperation) {
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.value in a *ui.Signal and pass it
	ui.TextInput(draftSignal(&d.value)).Placeholder(tr("保存说明")).Key("op-value").Disabled(d.busy)
	// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.includeUntracked in a *ui.Signal and pass it
	ui.Checkbox(draftSignal(&d.includeUntracked), tr("包含未跟踪文件")).Key("op-untracked").Disabled(d.busy)
	ui.Button(tr("保存")).Key("op-stash-save").Disabled(d.busy || !d.ready).OnClick(func() {
		a.runHubAction("保存 Stash", false)
	})
	labels := []string{}
	for _, s := range d.stashes {
		labels = append(labels, s.label)
	}
	if len(labels) == 0 {
		ui.Text(tr("没有 Stash"))
		return
	}
	// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep d.stashChoice in a *ui.Signal and pass it
	// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	ui.Select(draftSignal(&d.stashChoice), labels).Key("op-stash").Disabled(d.busy).OnChange(func() {
		for i, s := range d.stashes {
			if s.label == d.stashChoice {
				d.stash = i
				break
			}
		}
	})
	ui.Row().Style(style.Gap(8)).Children(func() {
		ui.Button(tr("查看")).Key("op-stash-show").Disabled(d.busy || !d.ready).OnClick(func() {
			a.runHubAction("查看 Stash", false)
		})
		ui.Button(tr("应用")).Key("op-stash-apply").Disabled(d.busy || !d.ready).OnClick(func() {
			a.runHubAction("应用 Stash", true)
		})
		ui.Button(tr("弹出")).Key("op-stash-pop").Disabled(d.busy || !d.ready).OnClick(func() {
			a.runHubAction("弹出 Stash", true)
		})
		dangerButton("op-stash-drop", tr("删除")).Disabled(d.busy || !d.ready).OnClick(func() {
			a.runHubAction("删除 Stash", true)
		})
	})
}

func (a *app) remoteHub(d *repoOperation) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(d.remotes) == 0 {
		ui.Text(tr("还没有远程"))
	} else {
		// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep d.remote in a *ui.Signal and pass it
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		ui.Select(draftSignal(&d.remote), d.remotes).Key("op-remote").Disabled(d.busy).OnChange(func() {
			d.value = d.remoteURLs[d.remote]
		})
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.value in a *ui.Signal and pass it
		ui.TextInput(draftSignal(&d.value)).Placeholder(tr("远程地址")).Key("op-value").Disabled(d.busy)
		ui.Row().Style(style.Gap(8)).Children(func() {
			ui.Button(tr("保存地址")).Key("op-remote-save").Disabled(d.busy || !d.ready || d.remote == "").OnClick(func() {
				a.runHubAction("修改远程地址", false)
			})
			dangerButton("op-remote-delete", tr("删除远程")).Disabled(d.busy || !d.ready || d.remote == "").OnClick(func() {
				a.runHubAction("删除远程", true)
			})
		})
	}
	ui.Text(tr("新增远程")).Style(style.FontSize(12))
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.newRemote in a *ui.Signal and pass it
	ui.TextInput(draftSignal(&d.newRemote)).Placeholder(tr("名称")).Key("op-new-remote").Disabled(d.busy)
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.newURL in a *ui.Signal and pass it
	ui.TextInput(draftSignal(&d.newURL)).Placeholder(tr("远程地址")).Key("op-new-url").Disabled(d.busy)
	ui.Button(tr("添加")).Key("op-remote-add").Disabled(d.busy || !d.ready).OnClick(func() {
		a.runHubAction("新增远程", false)
	})
	ui.Text(tr("推送到所选远程")).Style(style.FontSize(12))
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.name in a *ui.Signal and pass it
	ui.TextInput(draftSignal(&d.name)).Placeholder(tr("目标分支")).Key("op-name").Disabled(d.busy)
	ui.Button(tr("推送分支")).Key("op-push-branch").Disabled(d.busy || !d.ready || d.remote == "").OnClick(func() {
		a.runHubAction("推送分支", false)
	})
	// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.refName in a *ui.Signal and pass it
	ui.TextInput(draftSignal(&d.refName)).Placeholder(tr("标签名")).Key("op-ref-name").Disabled(d.busy)
	ui.Button(tr("推送标签")).Key("op-push-tag").Disabled(d.busy || !d.ready || d.remote == "").OnClick(func() {
		a.runHubAction("推送标签", false)
	})
}
