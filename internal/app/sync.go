package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type syncStatus struct {
	hasUpstream bool
	upstream    string
	ahead       int
	behind      int
	incoming    [][20]byte // 远端独有：上游有、本地没有的提交。
	outgoing    [][20]byte // 本地独有：本地有、尚未推送的提交。
}

func queryTrackingStatus(ctx context.Context, dir string) (syncStatus, error) {
	var s syncStatus
	if dir == "" {
		return s, nil
	}
	out, err := runGit(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if err != nil {
		return s, nil
	}
	s.upstream = strings.TrimSpace(string(out))
	if s.upstream == "" {
		return s, nil
	}
	s.hasUpstream = true
	// One process and one pass: the commit lists give the counts as their length,
	// so the row badges need no second git call.
	list, err := runGit(ctx, dir, "rev-list", "--left-right", "HEAD...@{upstream}")
	if err != nil {
		return s, err
	}
	s.incoming, s.outgoing = parseSyncSets(string(list))
	s.ahead, s.behind = len(s.outgoing), len(s.incoming)
	return s, nil
}

// parseSyncSets splits `rev-list --left-right HEAD...@{upstream}` output into the
// two sides: with HEAD on the left, '<' marks a commit only HEAD has (还没推送的),
// '>' one only the upstream has (远端独有)。左右是命令里的先后，反了就全反。
func parseSyncSets(out string) (incoming, outgoing [][20]byte) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if len(line) < 2 {
			continue
		}
		hash, err := parseHash(line[1:])
		if err != nil {
			continue
		}
		switch line[0] {
		case '<':
			outgoing = append(outgoing, hash)
		case '>':
			incoming = append(incoming, hash)
		}
	}
	return incoming, outgoing
}

func syncBadge(ahead, behind int) string {
	if ahead > 0 && behind > 0 {
		return fmt.Sprintf("↑%d ↓%d", ahead, behind)
	}
	if ahead > 0 {
		return fmt.Sprintf("↑%d", ahead)
	}
	if behind > 0 {
		return fmt.Sprintf("↓%d", behind)
	}
	return ""
}

func gitPull(ctx context.Context, dir string) (string, error) {
	out, err := runGit(ctx, dir, "pull")
	return string(out), err
}

func gitPush(ctx context.Context, dir string) (string, error) {
	out, err := runGit(ctx, dir, "push")
	return string(out), err
}

func (a *app) quickPull(tab *repoTab) {
	if a.dockerActionBlocked(tab) {
		return
	}
	if tab == nil || tab.unavailable {
		return
	}
	if a.write.busy || tab.commitBusy || tab.remoteBusy() {
		a.setBanner("请等待正在执行的操作", "")
		return
	}
	tab.stopAutoFetch()
	tab.pullBusy = true
	tab.notice = "正在拉取更新 (git pull)…"
	w := a.startGitWrite("正在拉取")
	repoPath := tab.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		out, err := gitPull(ctx, repoPath)
		a.post(func() {
			a.finishGitWrite(w)
			tab.pullBusy = false
			tab.notice = ""
			if err != nil {
				a.setBannerErr("拉取失败: ", err, repoPath)
				if msg := strings.TrimSpace(string(out)); msg != "" {
					a.banner = "拉取失败: " + msg
				}
				a.pendingToast = "拉取失败"
				a.refresh(tab)
			} else {
				a.pendingToast = "拉取成功"
				a.refresh(tab)
			}
		})
	}()
}

func (a *app) quickPush(tab *repoTab) {
	if tab == nil || tab.unavailable {
		return
	}
	if a.write.busy || tab.commitBusy || tab.remoteBusy() {
		a.setBanner("请等待正在执行的操作", "")
		return
	}
	if tab.behind > 0 {
		a.setBanner(fmt.Sprintf("远程有新提交 (落后 %d 个提交)，请先拉取", tab.behind), "")
		a.pendingToast = "请先拉取远程更新"
		return
	}
	if !tab.hasUpstream {
		a.openOperation("推送分支", "", "")
		return
	}
	tab.stopAutoFetch()
	tab.pushBusy = true
	tab.notice = "正在推送到远程 (git push)…"
	w := a.startGitWrite("正在推送")
	repoPath := tab.path
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		out, err := gitPush(ctx, repoPath)
		a.post(func() {
			a.finishGitWrite(w)
			tab.pushBusy = false
			tab.notice = ""
			if err != nil {
				a.setBannerErr("推送失败: ", err, repoPath)
				if msg := strings.TrimSpace(string(out)); msg != "" {
					a.banner = "推送失败: " + msg
				}
				a.pendingToast = "推送失败"
			} else {
				a.pendingToast = "推送成功"
				a.refresh(tab)
			}
		})
	}()
}

// requestPush 是顶栏那颗推送按钮：推之前先问一句。没有上游分支时没有可核对的目标，
// 交给「推送分支」对话框去选远程；落后远端就先挡回去，别让人确认完才被拒。
func (a *app) requestPush(tab *repoTab) {
	if a.dockerActionBlocked(tab) {
		return
	}
	if tab == nil || tab.unavailable {
		return
	}
	if !tab.hasUpstream {
		a.openOperation("推送分支", "", "")
		return
	}
	if tab.behind > 0 {
		a.setBanner(fmt.Sprintf("远程有新提交 (落后 %d 个提交)，请先拉取", tab.behind), "")
		a.pendingToast = "请先拉取远程更新"
		return
	}
	a.push = pushDialog{path: tab.path, branch: tab.branch, upstream: tab.upstream}
	a.showPush = true
}

func (a *app) pushModal() {
	if !a.showPush {
		return
	}
	tab := a.tabByPath(a.push.path)
	if tab == nil {
		a.showPush = false
		return
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	a.keyedModal("push-confirm-modal", &a.showPush, tr("推送当前分支？"), 420, false, func() {
		ui.Text(displayBranch(a.push.branch)+" → "+a.push.upstream).
			Style(style.FontSize(12), style.Font(currentMonoFont()), style.TextColor(style.Palette.TextMuted))
	}, func() {
		// TODO(mygo 1.0): this handler changes a.showPush, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		ui.Button(tr("取消")).Key("push-cancel").OnClick(func() {
			a.showPush = false
		})
		ui.PrimaryButton(tr("推送")).Key("push-confirm").OnClick(func() {
			a.showPush = false
			a.quickPush(tab)
		})
	})
}
