package app

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type checkoutGuardKind int

const (
	checkoutGuardNone checkoutGuardKind = iota
	checkoutGuardBranch
	checkoutGuardDetached
)

type checkoutGuardDialog struct {
	repo       string
	kind       checkoutGuardKind
	branch     string
	commitHash [20]byte
	dirtyCount int
	operation  string
}

// requestCheckoutBranch follows our 3-tier reversibility policy:
//   - Clean working tree with no active Git operation: switch immediately (Tier 1).
//   - Dirty working tree or active merge/rebase/cherry-pick/revert: confirm first (Tier 3).
func (a *app) requestCheckoutBranch(tab *repoTab, name string) {
	if tab == nil || tab.unavailable {
		return
	}
	if tab.branch == name {
		a.runCheckoutBranch(tab, name)
		return
	}
	dirty := len(tab.worktreeFiles)
	if dirty == 0 && tab.operation == "" {
		a.runCheckoutBranch(tab, name)
		return
	}
	a.checkoutGuard = checkoutGuardDialog{
		repo:       tab.path,
		kind:       checkoutGuardBranch,
		branch:     name,
		dirtyCount: dirty,
		operation:  tab.operation,
	}
	a.showCheckoutGuard = true
	a.updateWindowPage()
}

// requestCheckoutCommit always confirms before entering detached HEAD (Tier 3).
func (a *app) requestCheckoutCommit(tab *repoTab, hash [20]byte) {
	if tab == nil || tab.unavailable {
		return
	}
	if a.dockerActionBlocked(tab) {
		return
	}
	a.checkoutGuard = checkoutGuardDialog{
		repo:       tab.path,
		kind:       checkoutGuardDetached,
		commitHash: hash,
		dirtyCount: len(tab.worktreeFiles),
		operation:  tab.operation,
	}
	a.showCheckoutGuard = true
	a.updateWindowPage()
}

func (a *app) closeCheckoutGuard() {
	a.showCheckoutGuard = false
	a.checkoutGuard = checkoutGuardDialog{}
	a.updateWindowPage()
}

func (a *app) checkoutGuardModal() {
	if !a.showCheckoutGuard {
		return
	}
	tab := a.tabByPath(a.checkoutGuard.repo)
	if tab == nil || a.checkoutGuard.kind == checkoutGuardNone {
		a.closeCheckoutGuard()
		return
	}
	d := a.checkoutGuard
	title := tr("确认切换分支？")
	confirmLabel := tr("切换分支")
	if d.kind == checkoutGuardDetached {
		title = tr("检出为游离 HEAD？")
		confirmLabel = tr("检出为游离 HEAD")
	}
	a.keyedModal("checkout-guard-modal", &a.showCheckoutGuard, title, 430, false, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			if d.kind == checkoutGuardDetached {
				ui.Text(shortHash(d.commitHash)).Style(style.Font(currentMonoFont()), style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text))
				ui.Text(tr("后续提交不会归属任何分支。")).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			} else {
				ui.Text(d.branch).Style(style.Font(currentMonoFont()), style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.Text))
			}
			if d.operation != "" {
				ui.Text(fmt.Sprintf(tr("当前正在进行 %s 操作，切换前建议先完成或中止。"), operationDisplayName(d.operation))).
					Style(style.FontSize(13), style.TextColor(style.Palette.Warning))
			}
			if d.dirtyCount > 0 {
				ui.Text(fmt.Sprintf(tr("工作区有 %d 个未提交改动；若与目标提交冲突，Git 会拒绝切换。"), d.dirtyCount)).
					Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
			}
		})
	}, func() {
		ui.Button(tr("取消")).Key("checkout-guard-cancel").OnClick(func() {
			a.closeCheckoutGuard()
		})
		ui.PrimaryButton(confirmLabel).Key("checkout-guard-confirm").OnClick(func() {
			a.closeCheckoutGuard()
			if d.kind == checkoutGuardDetached {
				a.runCheckoutCommit(tab, d.commitHash)
			} else {
				a.runCheckoutBranch(tab, d.branch)
			}
		})
	}, func() {
		a.checkoutGuard = checkoutGuardDialog{}
	})
}
