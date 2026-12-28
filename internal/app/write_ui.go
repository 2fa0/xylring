package app

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	writeBranch       = "branch"
	writeTag          = "tag"
	writeMessage      = "message"
	writeRenameBranch = "rename-branch"
	writeDeleteBranch = "delete-branch"
	writeDeleteTag    = "delete-tag"
)

type commitWrite struct {
	prov        provenance
	kind        string
	repo        string
	hash        [20]byte
	subject     string
	oldName     string
	name        string
	message     string
	checkout    bool
	overwrite   bool
	annotated   bool
	track       bool
	trackRemote string
	remotes     []string
	preparing   bool
	busy        bool
	err         string
	gen         int
}

func (a *app) commitRowMenu(m *ui.Menu, tab *repoTab, row int) {
	c := ui.Current()
	item := tab.rowData(row)
	if item == nil || item.hash == worktreeHash {
		return
	}
	commit := *item
	refs := tab.refs[commit.hash]
	if tab.query.term != "" || tab.query.filePath != "" {
		m.Item(tr("在图谱中定位")).OnClick(func() {
			a.locateCommitInGraph(tab, commit.hash)
		})
		m.Separator()
	}
	for _, ref := range refs {
		if ref.kind == refBranch {
			branchName := ref.name
			isCurrent := tab != nil && tab.branch == branchName
			m.Item(tr("检出分支 ") + branchName).Disabled(isCurrent).OnClick(func() {
				a.requestCheckoutBranch(tab, branchName)
			})
		}
	}
	m.Item(tr("检出此提交")).OnClick(func() {
		a.requestCheckoutCommit(tab, commit.hash)
	})
	m.Item(tr("新建分支…")).OnClick(func() {
		a.openCommitWrite(tab, writeBranch, commit)
	})
	m.Submenu(tr("比较"), func(sm *ui.Menu) {
		if tab.comparison != nil {
			sm.Item(tr("检视此提交")).OnClick(func() {
				a.selectCommit(tab, row)
			})
		}
		if tab.inspecting != zeroHash && tab.inspecting != commit.hash {
			sm.Item(tr("与当前选中提交比较")).OnClick(func() {
				a.compareCommitPair(tab, tab.inspecting, commit.hash)
			})
		}
		if tab.head != zeroHash && tab.head != commit.hash {
			sm.Item(tr("与 HEAD 比较")).OnClick(func() {
				a.compareCommitPair(tab, commit.hash, tab.head)
			})
		}
		sm.Item(tr("以此提交进行比较…")).OnClick(func() {
			a.openCompareModalWith(tab, hashHex(commit.hash), "")
		})
	})
	m.Item(tr("复制哈希")).OnClick(func() {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.WriteClipboard(hashHex(commit.hash))
		c.Toast(tr("已复制哈希"))
	})
	m.Item(tr("复制提交信息")).OnClick(func() {
		a.copyCommitInfo(tab, commit.hash)
	})
	m.Submenu(tr("关联到看板任务"), func(sm *ui.Menu) {
		a.ensureBoardLoaded()
		var active []boardTask
		for _, bt := range a.board.file.Tasks {
			if !bt.Archived {
				active = append(active, bt)
			}
		}
		for _, bt := range active {
			taskID := bt.ID
			sm.Item(bt.ID + " · " + bt.Title).OnClick(func() {
				a.linkCommitToBoardTask(tab, commit, taskID)
			})
		}
		if len(active) > 0 {
			sm.Separator()
		}
		sm.Item(tr("新建任务并关联…")).OnClick(func() {
			a.createBoardTaskWithCommit(tab, commit)
		})
	})
	m.Separator()
	m.Item(tr("添加标签…")).OnClick(func() {
		a.openCommitWrite(tab, writeTag, commit)
	})
	m.Item(tr("修改说明…")).OnClick(func() {
		a.openCommitWrite(tab, writeMessage, commit)
	})
	for _, ref := range refs {
		switch ref.kind {
		case refBranch:
			branchName := ref.name
			m.Item(tr("重命名分支 ") + branchName + "…").OnClick(func() {
				a.openRefWrite(tab, writeRenameBranch, commit, branchName)
			})
			m.Item(tr("删除分支 ") + branchName + "…").OnClick(func() {
				a.openRefWrite(tab, writeDeleteBranch, commit, branchName)
			})
		case refTag:
			tagName := ref.name
			m.Item(tr("删除标签 ") + tagName + "…").OnClick(func() {
				a.openRefWrite(tab, writeDeleteTag, commit, tagName)
			})
		}
	}
	m.Submenu(tr("应用到当前分支"), func(sm *ui.Menu) {
		for _, action := range []string{"合并", "变基", "拣选", "撤销提交"} {
			sm.Item(tr(action) + "…").OnClick(func() {
				a.openOperation(action, hashHex(commit.hash), "")
			})
		}
	})
	m.Separator()
	m.Submenu(tr("重置当前分支"), func(sm *ui.Menu) {
		for _, action := range []string{"软重置", "混合重置", "硬重置"} {
			sm.Item(tr(action) + "…").OnClick(func() {
				a.openOperation(action, hashHex(commit.hash), "")
			})
		}
	})
}

func (a *app) branchBadgeMenu(m *ui.Menu, tab *repoTab, item commit, branchName string) {
	c := ui.Current()
	isCurrent := tab != nil && tab.branch == branchName
	m.Item(tr("检出分支 ") + branchName).Disabled(isCurrent).OnClick(func() {
		a.requestCheckoutBranch(tab, branchName)
	})
	m.Item(tr("重命名分支…")).OnClick(func() {
		a.openRefWrite(tab, writeRenameBranch, item, branchName)
	})
	m.Item(tr("删除分支…")).OnClick(func() {
		a.openRefWrite(tab, writeDeleteBranch, item, branchName)
	})
	m.Separator()
	curBranch := tab.branch
	if curBranch == "" || strings.HasPrefix(curBranch, "分离头指针") || curBranch == "尚无提交" {
		curBranch = "HEAD"
	}
	if branchName != curBranch {
		m.Item(tr("与当前分支 (") + curBranch + tr(") 比较")).OnClick(func() {
			a.compareRefs(tab, curBranch, branchName, true)
		})
	} else {
		m.Item(tr("与 HEAD 比较")).OnClick(func() {
			a.compareRefs(tab, "HEAD", branchName, true)
		})
	}
	m.Item(tr("以此分支进行比较…")).OnClick(func() {
		a.openCompareModalWith(tab, branchName, "")
	})
	m.Separator()
	m.Item(tr("基于此提交新建分支…")).OnClick(func() {
		a.openCommitWrite(tab, writeBranch, item)
	})
	m.Item(tr("复制分支名")).OnClick(func() {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.WriteClipboard(branchName)
		c.Toast(tr("已复制分支名"))
	})
}

func (a *app) remoteBadgeMenu(m *ui.Menu, tab *repoTab, item commit, remoteName string) {
	c := ui.Current()
	// TODO(mygo 1.0): this handler changes a.write.track, a.write.trackRemote, a.write.name, a.write.checkout, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	m.Item(tr("检出并跟踪 ") + remoteName + "…").OnClick(func() {
		a.openCommitWrite(tab, writeBranch, item)
		a.write.track = true
		a.write.trackRemote = remoteName
		if local := remoteLocalName(remoteName); local != "" {
			a.write.name = local
		}
		a.write.checkout = true
	})
	m.Separator()
	curBranch := tab.branch
	if curBranch == "" || strings.HasPrefix(curBranch, "分离头指针") || curBranch == "尚无提交" {
		curBranch = "HEAD"
	}
	m.Item(tr("与当前分支 (") + curBranch + tr(") 比较")).OnClick(func() {
		a.compareRefs(tab, curBranch, remoteName, true)
	})
	m.Item(tr("以此分支进行比较…")).OnClick(func() {
		a.openCompareModalWith(tab, remoteName, "")
	})
	m.Separator()
	m.Item(tr("复制远程分支名")).OnClick(func() {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.WriteClipboard(remoteName)
		c.Toast(tr("已复制远程分支名"))
	})
}

func (a *app) tagBadgeMenu(m *ui.Menu, tab *repoTab, item commit, tagName string) {
	c := ui.Current()
	m.Item(tr("检出此标签提交")).OnClick(func() {
		a.requestCheckoutCommit(tab, item.hash)
	})
	m.Item(tr("删除标签…")).OnClick(func() {
		a.openRefWrite(tab, writeDeleteTag, item, tagName)
	})
	m.Separator()
	curBranch := tab.branch
	if curBranch == "" || strings.HasPrefix(curBranch, "分离头指针") || curBranch == "尚无提交" {
		curBranch = "HEAD"
	}
	m.Item(tr("与当前分支 (") + curBranch + tr(") 比较")).OnClick(func() {
		a.compareRefs(tab, curBranch, tagName, true)
	})
	m.Item(tr("以此标签进行比较…")).OnClick(func() {
		a.openCompareModalWith(tab, tagName, "")
	})
	m.Separator()
	m.Item(tr("复制标签名")).OnClick(func() {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.WriteClipboard(tagName)
		c.Toast(tr("已复制标签名"))
	})
}

func (a *app) runCheckoutBranch(tab *repoTab, name string) {
	if tab == nil || tab.unavailable {
		return
	}
	if a.write.busy || (tab != nil && (tab.commitBusy || tab.anySyncBusy())) {
		a.setBanner("请等待正在执行的操作", "")
		return
	}
	if tab != nil && tab.branch == name {
		a.setBanner("当前已处于分支 "+name, "")
		a.pendingToast = "当前已处于分支 " + name
		return
	}
	rec, ok := a.beginRepoWrite(tab, "切换分支")
	if !ok {
		return
	}
	w := a.startGitWrite("正在切换分支")
	a.write.busy = true
	a.write.gen++
	gen, repo := a.write.gen, tab.path
	go func() {
		ctx, cancel := writeContext(repo, 30*time.Second)
		defer cancel()
		err := checkoutBranch(ctx, repo, name)
		a.post(func() {
			a.finishDockerWrite(rec, err)
			a.finishGitWrite(w)
			if a.write.gen != gen {
				return
			}
			a.write.busy = false
			if err != nil {
				a.setBanner(err.Error(), repo)
				return
			}
			if t := a.tabByPath(repo); t != nil {
				a.notifySuccess(t, "已切换到分支 "+name)
				a.reload(t)
			}
		})
	}()
}

func (a *app) runCheckoutCommit(tab *repoTab, hash [20]byte) {
	if a.dockerActionBlocked(tab) {
		return
	}
	if a.write.busy || (tab != nil && (tab.commitBusy || tab.anySyncBusy())) {
		a.setBanner("请等待正在执行的操作", "")
		return
	}
	w := a.startGitWrite("正在检出提交")
	a.write.busy = true
	a.write.gen++
	gen, repo := a.write.gen, tab.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := checkoutDetached(ctx, repo, hash)
		a.post(func() {
			a.finishGitWrite(w)
			if a.write.gen != gen {
				return
			}
			a.write.busy = false
			if err != nil {
				a.setBanner(err.Error(), repo)
				return
			}
			if t := a.tabByPath(repo); t != nil {
				a.notifySuccess(t, "已检出提交 "+shortHash(hash))
				a.reload(t)
			}
		})
	}()
}

func (a *app) openRefWrite(tab *repoTab, kind string, item commit, refName string) {
	if a.dockerActionBlocked(tab) {
		return
	}
	if a.write.busy || (tab != nil && (tab.commitBusy || tab.anySyncBusy())) {
		a.setBanner("请等待正在执行的操作", "")
		return
	}
	if i := tab.rowIndex(item.hash); i >= 0 {
		a.selectCommit(tab, i)
	}
	a.write = commitWrite{
		kind:    kind,
		repo:    tab.path,
		hash:    item.hash,
		subject: item.subject,
		oldName: refName,
		name:    refName,
		gen:     a.write.gen + 1,
	}
	a.showWrite, a.write.err = true, ""
}

func (a *app) copyCommitInfo(tab *repoTab, hash [20]byte) {
	c := ui.Current()
	if d := tab.details; d != nil && (d.hash == hashHex(hash) || tab.inspecting == hash) {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.WriteClipboard(d.text())
		c.Toast(tr("已复制提交信息"))
		return
	}
	path := tab.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		details, err := readCommitDetails(ctx, path, hash)
		a.post(func() {
			if err != nil {
				a.setBanner(err.Error(), path)
				return
			}
			c.WriteClipboard(details.text())
			if t := a.tabByPath(path); t != nil {
				a.notifySuccess(t, "已复制提交信息")
			}
		})
	}()
}

func (a *app) openCommitWrite(tab *repoTab, kind string, item commit) {
	// 分支、标签、提交说明修改都在第一版范围之外。
	if a.dockerActionBlocked(tab) {
		return
	}
	if a.write.busy || (tab != nil && (tab.commitBusy || tab.anySyncBusy())) {
		a.setBanner("请等待正在执行的操作", "")
		return
	}
	if i := tab.rowIndex(item.hash); i >= 0 {
		a.selectCommit(tab, i)
	}
	a.write = commitWrite{
		kind:    kind,
		repo:    tab.path,
		hash:    item.hash,
		subject: item.subject,
		gen:     a.write.gen + 1,
	}
	a.showWrite, a.write.err = true, ""
	if kind == writeBranch {
		prepareBranchWrite(&a.write, tab.refs[item.hash], tab.refs)
		return
	}
	if kind != writeMessage {
		return
	}
	a.write.preparing = true
	gen, path, hash := a.write.gen, tab.path, item.hash
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		msg, err := readCommitMessage(ctx, path, hash)
		var prov provenance
		if err == nil {
			prov, err = messageProvenance(ctx, path, msg)
		}
		a.post(func() {
			if a.closed || !a.showWrite || a.write.gen != gen {
				return
			}
			a.write.preparing = false
			if err != nil {
				a.write.err = "读取提交说明失败：" + err.Error()
				return
			}
			a.write.message = msg
			a.write.prov = prov
		})
	}()
}

func prepareBranchWrite(d *commitWrite, commitRefs []refInfo, allRefs map[[20]byte][]refInfo) {
	d.remotes = trackingRemotes(commitRefs)
	if len(d.remotes) == 0 {
		return
	}
	pick, n := preferredTrackingRemote(d.remotes, localBranchNames(allRefs))
	if pick == "" {
		d.trackRemote = d.remotes[0]
		return
	}
	d.trackRemote = pick
	d.name = remoteLocalName(pick)
	if n == 1 {
		d.track = true
		d.checkout = true
	}
}

func writeTitle(kind string) string {
	switch kind {
	case writeTag:
		return tr("添加标签")
	case writeBranch:
		return tr("新建分支")
	case writeRenameBranch:
		return tr("重命名分支")
	case writeDeleteBranch:
		return tr("删除分支")
	case writeDeleteTag:
		return tr("删除标签")
	default:
		return tr("修改说明")
	}
}

func (a *app) commitWriteModal() {
	wasOpen := a.showWrite
	d := &a.write
	disabled := d.preparing || d.busy
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("commit-write-modal", &a.showWrite, writeTitle(d.kind), 500, d.busy, func() {
		summary := shortHash(d.hash)
		if d.subject != "" {
			summary += "  " + d.subject
		}
		ui.Text(summary).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted)).Tooltip(hashHex(d.hash) + "\n" + d.subject)
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch d.kind {
		case writeBranch:
			var input ui.Element
			ui.Field(tr("分支名"), func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.name in a *ui.Signal and pass it
				input = ui.TextInput(draftSignal(&d.name)).Placeholder("feature/fix").Key("write-branch-name").Disabled(disabled).AutoFocus()
			})
			if len(d.remotes) > 0 {
				label := "跟踪远程分支"
				if d.trackRemote != "" {
					label = tr("跟踪 ") + d.trackRemote
				}
				// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.track in a *ui.Signal and pass it
				ui.Checkbox(draftSignal(&d.track), tr(label)).Key("write-track").Disabled(disabled)
				if d.track && len(d.remotes) > 1 {
					// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep d.trackRemote in a *ui.Signal and pass it
					ui.Select(draftSignal(&d.trackRemote), d.remotes).Key("write-track-remote").Disabled(disabled)
				}
			}
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.checkout in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.checkout), tr("创建后检出")).Key("write-checkout").Disabled(disabled)
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.overwrite in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.overwrite), tr("覆盖已有同名分支")).Key("write-overwrite-branch").Disabled(disabled)
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			input.OnShortcut(0, ui.KeyEnter, func() {
				if !disabled {
					a.runCommitWrite()
				}
			})
		case writeRenameBranch:
			var input ui.Element
			ui.Field(tr("新分支名"), func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.name in a *ui.Signal and pass it
				input = ui.TextInput(draftSignal(&d.name)).Placeholder(d.oldName).Key("write-rename-branch").Disabled(disabled).AutoFocus()
			})
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.overwrite in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.overwrite), tr("覆盖已有同名分支")).Key("write-overwrite-rename").Disabled(disabled)
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			input.OnShortcut(0, ui.KeyEnter, func() {
				if !disabled {
					a.runCommitWrite()
				}
			})
		case writeDeleteBranch:
			ui.Text(tr("确定删除本地分支 ") + d.name + tr(" 吗？")).Style(s.FontSize(13))
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.overwrite in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.overwrite), tr("强制删除（即使尚未完全合并）")).Key("write-force-delete-branch").Disabled(disabled)
		case writeDeleteTag:
			ui.Text(tr("确定删除本地标签 ") + d.name + tr(" 吗？")).Style(s.FontSize(13))
		case writeTag:
			var input ui.Element
			ui.Field(tr("标签名"), func() {
				// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.name in a *ui.Signal and pass it
				input = ui.TextInput(draftSignal(&d.name)).Placeholder("v1.0.0").Key("write-tag-name").Disabled(disabled).AutoFocus()
			})
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.annotated in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.annotated), tr("附注标签")).Key("write-annotated").Disabled(disabled)
			if d.annotated {
				ui.Field(tr("消息"), func() {
					// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep d.message in a *ui.Signal and pass it
					ui.TextInput(draftSignal(&d.message)).Placeholder(tr("标签说明")).Key("write-tag-message").Disabled(disabled)
				})
			}
			// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep d.overwrite in a *ui.Signal and pass it
			ui.Checkbox(draftSignal(&d.overwrite), tr("覆盖已有同名标签")).Key("write-overwrite-tag").Disabled(disabled)
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			input.OnShortcut(0, ui.KeyEnter, func() {
				if !disabled {
					a.runCommitWrite()
				}
			})
		default:
			if d.preparing {
				busyRow("write-preparing", tr("正在读取说明…"), "")
			} else {
				ui.Text(tr("会生成新的提交哈希；若不是 HEAD，其后的提交也会改写。")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				provenanceInputs("reword-ring", &d.prov, disabled, nil)
				ui.Text(tr("若提交已推送，保存将改写已推送历史，需要强制推送。")).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
				// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep d.message in a *ui.Signal and pass it
				ui.TextArea(draftSignal(&d.message)).Key("write-message").Style(s.Height(160)).Disabled(disabled).AutoFocus()
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.err != "" {
			ui.Text(trMessage(d.err)).Style(s.TextColor(s.Palette.Danger))
		}
		if d.busy {
			busyRow("write-busy", tr("Git 正在执行…"), "")
		}
	}, func() {
		// TODO(mygo 1.0): this handler changes a.showWrite, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("write-cancel").Disabled(d.busy).OnClick(func() {
			a.showWrite = false
		})
		label := "创建"
		destructive := false
		switch d.kind {
		case writeMessage, writeRenameBranch:
			label = "保存"
		case writeDeleteBranch, writeDeleteTag:
			label = "删除"
			destructive = true
		}
		var applyBtn ui.Element
		if destructive {
			applyBtn = dangerButton("write-apply", tr(label)).Disabled(disabled)
		} else {
			applyBtn = ui.PrimaryButton(tr(label)).Key("write-apply").Disabled(disabled)
		}
		applyBtn.OnClick(func() {
			a.runCommitWrite()
		})
	})
	if wasOpen && !a.showWrite && a.write.busy {
		a.showWrite = true
	}
}

func (a *app) runCommitWrite() {
	d := &a.write
	if t := a.tabByPath(d.repo); t != nil && (t.commitBusy || t.anySyncBusy()) {
		d.err = "请等待当前仓库操作完成"
		return
	}
	if d.preparing || d.busy {
		return
	}
	d.err = ""
	kind, repo, hash := d.kind, d.repo, d.hash
	oldName, name, message := d.oldName, d.name, d.message
	prov := d.prov
	checkout, overwrite, annotated := d.checkout, d.overwrite, d.annotated
	trackRemote := ""
	if kind == writeBranch && d.track {
		for _, remote := range d.remotes {
			if remote == d.trackRemote {
				trackRemote = remote
				break
			}
		}
	}
	d.busy = true
	label := "正在修改分支或标签"
	if kind == writeMessage {
		label = "正在改写提交说明"
	}
	w := a.startGitWrite(label)
	gen := d.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var err error
		var newHash [20]byte
		var notice string
		switch kind {
		case writeBranch:
			err = createBranch(ctx, repo, name, hash, checkout, overwrite, trackRemote)
			if err == nil {
				notice = "已新建分支 " + name
			}
		case writeRenameBranch:
			err = renameBranch(ctx, repo, oldName, name, overwrite)
			if err == nil {
				notice = "已重命名分支为 " + name
			}
		case writeDeleteBranch:
			err = deleteBranch(ctx, repo, name, overwrite)
			if err == nil {
				notice = "已删除分支 " + name
			}
		case writeDeleteTag:
			err = deleteTag(ctx, repo, name)
			if err == nil {
				notice = "已删除标签 " + name
			}
		case writeTag:
			err = createTag(ctx, repo, name, message, hash, annotated, overwrite)
			if err == nil {
				notice = "已添加标签 " + name
			}
		default:
			message, err = applyProvenanceTrailers(ctx, repo, message, prov)
			if err == nil {
				newHash, err = rewordCommit(ctx, repo, hash, message)
			}
			if err == nil {
				notice = "已修改说明"
			}
		}
		a.post(func() {
			a.finishGitWrite(w)
			if a.write.gen != gen {
				return
			}
			a.write.busy = false
			if err != nil {
				a.showWrite = false
				a.setBanner(err.Error(), repo)
				if kind == writeBranch {
					if t := a.tabByPath(repo); t != nil {
						a.reload(t)
					}
				}
				return
			}
			a.showWrite = false
			t := a.tabByPath(repo)
			if t == nil {
				return
			}
			a.notifySuccess(t, notice)
			if kind == writeMessage && newHash != zeroHash {
				t.inspecting = newHash
				t.selected = -1
				t.selection.Clear()
				t.restore = &historyLocation{query: t.query, hash: newHash, top: newHash}
			}
			a.reload(t)
		})
	}()
}

func (a *app) tabByPath(path string) *repoTab {
	for _, t := range a.tabs {
		if t != nil && !t.closed && t.path == path {
			return t
		}
	}
	return nil
}
