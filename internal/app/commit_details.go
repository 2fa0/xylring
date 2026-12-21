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

type commitDetails struct {
	prov                          provenance
	hash, parents                 string
	author, authorEmail, authored string
	committer, commitEmail, at    string
	message                       string
	formatted                     string
	viewText                      string
	viewEnglish                   bool
}

func readCommitDetails(ctx context.Context, dir string, hash [20]byte) (*commitDetails, error) {
	out, err := runGitLimit(ctx, dir, 1<<20, "show", "--no-patch", "--format=%H%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%B", hashHex(hash), "--")
	if err != nil {
		return nil, err
	}
	f := strings.SplitN(string(out), "\x00", 9)
	if len(f) != 9 {
		return nil, errors.New("无法解析完整提交信息")
	}
	d := &commitDetails{hash: f[0], parents: f[1], author: f[2], authorEmail: f[3], authored: f[4], committer: f[5], commitEmail: f[6], at: f[7], message: strings.TrimRight(f[8], "\n")}
	d.prov, err = messageProvenance(ctx, dir, d.message)
	if err != nil {
		return nil, err
	}
	return d, nil
}

func (d *commitDetails) text() string {
	if d.formatted != "" {
		return d.formatted
	}
	parents := d.parents
	if parents == "" {
		parents = tr("无（初始提交）")
	}
	ring := tr("年轮印记：") + tr("来源未知") + "\n"
	if p := d.prov; p.Agent != "" {
		ring = tr("年轮印记：") + p.Description() + "\n"
	}
	return ring + fmt.Sprintf(tr("提交：%s\n父提交：%s\n作者：%s <%s>\n创作时间：%s\n提交者：%s <%s>\n提交时间：%s\n\n%s"), d.hash, parents, d.author, d.authorEmail, d.authored, d.committer, d.commitEmail, d.at, d.message)
}

func (d *commitDetails) updateViewLanguage() {
	english := englishUI.Load()
	if d.viewText != "" && d.viewEnglish == english {
		return
	}
	d.viewText = d.text()
	d.viewEnglish = english
}

func (d *commitDetails) body() string {
	if d == nil {
		return ""
	}
	_, rest, ok := strings.Cut(d.message, "\n")
	if !ok {
		return ""
	}
	return strings.TrimSpace(rest)
}

func (a *app) ensureDetails(t *repoTab) {
	if t == nil || t.details != nil || t.detailsLoading || t.inspecting == zeroHash {
		return
	}
	if t.detailsCancel != nil {
		t.detailsCancel()
	}
	t.detailsGen++
	gen, hash, path := t.detailsGen, t.inspecting, t.path
	t.detailsLoading, t.detailsErr = true, ""
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.detailsCancel = cancel
	go func() {
		defer cancel()
		details, err := readCommitDetails(ctx, path, hash)
		a.post(func() {
			if t.closed || t.detailsGen != gen || t.inspecting != hash {
				return
			}
			t.detailsLoading = false
			if err != nil {
				t.detailsErr = err.Error()
				return
			}
			t.details = details
		})
	}()
}

func (a *app) toggleDetails(t *repoTab) {
	defer a.updateWindowPage()
	t.detailsOpen = !t.detailsOpen
	if t.detailsSig == nil {
		t.detailsSig = ui.NewSignal(t.detailsOpen)
	} else {
		t.detailsSig.Set(t.detailsOpen)
	}
	if !t.detailsOpen {
		// The card keeps the text while it clips away, until it has.
		if c := a.viewContext; c != nil {
			c.After(250*time.Millisecond, func() {
				t.detailsShown = false
				a.updateWindowPage()
			})
		}
		return
	}
	t.detailsShown = true
	a.ensureDetails(t)
}

func (a *app) clearDetails(t *repoTab) {
	t.detailsGen++
	if t.detailsCancel != nil {
		t.detailsCancel()
		t.detailsCancel = nil
	}
	t.details, t.detailsErr = nil, ""
	t.detailsOpen, t.detailsShown, t.detailsLoading = false, false, false
}

func (a *app) commitDetailsInline(t *repoTab) {
	c := ui.Current()
	theme := c.Theme()
	// MyGo's collapsible drives the card: it clips and shrinks the text while
	// the details close, instead of taking the whole card away between frames.
	// The card stays mounted, collapsed, so reopening and closing animate.
	if t.detailsSig == nil {
		t.detailsSig = ui.NewSignal(t.detailsOpen)
	}
	acc := ui.AccordionBase()
	item := acc.Item(t.detailsSig)
	item.Panel(func(panel ui.Element) {
		panel.Style(s.Enter(s.Collapse(true)), s.Exit(s.Collapse(true)))
		panel.Children(func() {
			ui.Column().Key(fmt.Sprintf("commit-details-inline-%d", t.id)).Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(6), s.Radius(theme.Radius), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				switch {
				case t.detailsLoading:
					busyRow("details-loading", tr("正在读取提交信息…"), "")
				case t.detailsErr != "":
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(trMessage(t.detailsErr)).Style(s.TextColor(s.Palette.Danger))
						ui.Button(tr("重试")).Key("details-retry").OnClick(func() {
							t.detailsOpen = false
							t.detailsSig.Set(false)
							a.toggleDetails(t)
						})
					})
				case t.details != nil:
					t.details.updateViewLanguage()
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(tr("完整提交信息")).Style(s.FontWeight(s.Bold), s.FontSize(12), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						copyIconButton("copy-commit-info", "复制完整信息", t.details.text())
						closeBtn := ui.ButtonBase().Key(fmt.Sprintf("close-commit-details-%d", t.id)).Style(s.Padding(2), s.Radius(theme.Radius), s.Cursor(s.CursorPointer), s.NoShrink(true)).Tooltip(tr("收起信息")).Style(colorMotion())
						closeBtn.Children(func() {
							ui.Icon(iconClose).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
						})
						closeBtn.OnClick(func() {
							t.detailsSig.Set(false)
							a.toggleDetails(t)
						})
					})
					panelH := float32(220)
					if winH := c.Size().Peek().Height; winH > 0 {
						panelH = max(float32(180), min(float32(320), winH*0.34))
					}
					ui.TextArea(draftSignal(&t.details.viewText)).Key(fmt.Sprintf("commit-info-%d", t.id)).
						Label(tr("完整提交信息")).
						Style(s.Font(currentMonoFont()), s.FontSize(12), s.LineHeight(1.42), s.Width(s.Fill), s.Height(panelH), s.MinHeight(0)).ReadOnly(true)
				}
			})
		})
	})
	if t.detailsOpen {
		t.detailsShown = true
	}
}
