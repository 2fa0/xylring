package app

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type conflictResolveState struct {
	open       *ui.Signal[bool]
	repo       *ui.Signal[string]
	filePath   *ui.Signal[string]
	operation  *ui.Signal[string]
	doc        *ui.Signal[conflictDocument]
	unresolved *ui.Signal[int]
	errText    *ui.Signal[string]
	saving     *ui.Signal[bool]
	origDigest [32]byte
	origMode   os.FileMode
	gen        int
}

func (a *app) openConflictResolve(tab *repoTab, filePath string) {
	if tab == nil || isDockerRepoPath(tab.path) {
		return
	}
	p := a.ensureConflictResolve()
	p.gen++
	p.repo.Set(tab.path)
	p.filePath.Set(filePath)
	op := tab.operation
	if op == "" {
		op = "merge"
	}
	p.operation.Set(op)
	p.errText.Set("")
	p.saving.Set(false)
	p.origDigest = [32]byte{}
	p.origMode = 0
	abs, err := conflictFileTarget(tab.path, filePath)
	if err != nil {
		p.errText.Set(err.Error())
		p.doc.Set(conflictDocument{})
		p.unresolved.Set(0)
		p.open.Set(true)
		return
	}
	info, err := os.Lstat(abs)
	if err != nil {
		p.errText.Set(err.Error())
		p.doc.Set(conflictDocument{})
		p.unresolved.Set(0)
		p.open.Set(true)
		return
	}
	if !info.Mode().IsRegular() {
		p.errText.Set("不是普通文件")
		p.doc.Set(conflictDocument{})
		p.unresolved.Set(0)
		p.open.Set(true)
		return
	}
	content, err := os.ReadFile(abs)
	if err != nil {
		p.errText.Set(err.Error())
		p.doc.Set(conflictDocument{})
		p.unresolved.Set(0)
		p.open.Set(true)
		return
	}
	doc, err := parseConflictDocument(content)
	if err != nil {
		p.errText.Set(err.Error())
		p.doc.Set(conflictDocument{})
		p.unresolved.Set(0)
		p.open.Set(true)
		return
	}
	p.origDigest = sha256.Sum256(content)
	p.origMode = info.Mode().Perm()
	p.doc.Set(doc)
	p.unresolved.Set(len(doc.Blocks))
	p.open.Set(true)
}

func (a *app) conflictResolveModal() {
	p := a.ensureConflictResolve()
	size := ui.Current().Size()
	updateBlock := func(idx int, fn func(*conflictBlock)) {
		doc := p.doc.Peek()
		if idx < 0 || idx >= len(doc.Blocks) {
			return
		}
		blocks := slices.Clone(doc.Blocks)
		fn(&blocks[idx])
		doc.Blocks = blocks
		p.doc.Set(doc)
		_, rem := renderResolvedConflict(doc)
		p.unresolved.Set(rem)
	}
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.4)))
		panel.Key("conflict-resolve-modal").Style(
			s.Width(func() float32 { return min(820, max(0, size.Get().Width-32)) }),
			s.Height(func() float32 { return min(620, max(0, size.Get().Height-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.3)}),
		).Label(tr("解决冲突"))
		panel.Children(func() {
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(func() string { return tr("解决冲突") + " · " + p.filePath.Get() }).
					Style(s.FontSize(14), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				closeIconButton("conflict-resolve-close", tr("关闭对话框")).Disabled(p.saving).OnClick(func() {
					if !p.saving.Peek() {
						p.open.Set(false)
					}
				})
			})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(12, 16), s.Gap(10)).Children(func() {
				ui.Show(func() bool { return p.errText.Get() != "" }, func() {
					ui.Text(func() string { return trMessage(p.errText.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
				ui.Dynamic(func() {
					doc := p.doc.Get()
					oursLbl, theirsLbl := conflictSideLabels(p.operation.Get())
					for _, b := range doc.Blocks {
						blk := b
						choiceLabel := func(ch conflictChoice, lbl string) string {
							if blk.Choice == ch {
								return "✓ " + tr(lbl)
							}
							return tr(lbl)
						}
						ui.Column().Key(fmt.Sprintf("conflict-blk-%d", blk.Index)).Style(
							s.Width(s.Fill), s.Padding(8), s.Gap(6), s.Radius(8),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(fmt.Sprintf("#%d", blk.Index+1)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1))
								ui.Button(choiceLabel(conflictOurs, oursLbl)).Key(fmt.Sprintf("cf-ours-%d", blk.Index)).Disabled(p.saving).OnClick(func() {
									updateBlock(blk.Index, func(cb *conflictBlock) { cb.Choice = conflictOurs })
								})
								ui.Button(choiceLabel(conflictTheirs, theirsLbl)).Key(fmt.Sprintf("cf-theirs-%d", blk.Index)).Disabled(p.saving).OnClick(func() {
									updateBlock(blk.Index, func(cb *conflictBlock) { cb.Choice = conflictTheirs })
								})
								ui.Button(choiceLabel(conflictBoth, "保留两侧")).Key(fmt.Sprintf("cf-both-%d", blk.Index)).Disabled(p.saving).OnClick(func() {
									updateBlock(blk.Index, func(cb *conflictBlock) { cb.Choice = conflictBoth })
								})
								ui.Button(choiceLabel(conflictManual, "手动编辑")).Key(fmt.Sprintf("cf-manual-%d", blk.Index)).Disabled(p.saving).OnClick(func() {
									updateBlock(blk.Index, func(cb *conflictBlock) {
										if cb.Choice != conflictManual && cb.ManualText == "" {
											cb.ManualText = cb.OursText + cb.TheirsText
										}
										cb.Choice = conflictManual
									})
								})
							})
							ui.Text(blk.OursText).Style(s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.Accent))
							ui.Text(blk.TheirsText).Style(s.Font(currentMonoFont()), s.FontSize(11), s.TextColor(s.Palette.Warning))
							if blk.Choice == conflictManual {
								manualSig := ui.NewSignal(blk.ManualText)
								ui.Watch(manualSig.Get, func(val, prev string) {
									if val == prev {
										return
									}
									updateBlock(blk.Index, func(cb *conflictBlock) { cb.ManualText = val })
								})
								ui.TextArea(manualSig).Key(fmt.Sprintf("cf-manual-text-%d", blk.Index)).Style(s.Font(currentMonoFont()), s.FontSize(11), s.Height(90), s.Width(s.Fill)).Disabled(p.saving)
							}
						})
					}
				})
			})
			ui.Row().Style(s.Padding(10, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				ui.Show(func() bool { return p.unresolved.Get() > 0 }, func() {
					ui.Text(func() string { return fmt.Sprintf(tr("仍有 %d 处未解决冲突"), p.unresolved.Get()) }).
						Style(s.FontSize(12), s.TextColor(s.Palette.Warning), s.Grow(1))
				})
				ui.PrimaryButton(tr("保存解决结果")).Key("conflict-save").Disabled(func() bool {
					return p.saving.Get() || p.unresolved.Get() > 0 || len(p.doc.Get().Blocks) == 0
				}).OnClick(func() {
					if p.saving.Peek() {
						return
					}
					result, rem := renderResolvedConflict(p.doc.Peek())
					if rem > 0 || hasConflictMarkers(result) {
						p.errText.Set("文件中仍存在冲突标记，请先处理完毕")
						return
					}
					repo, filePath := p.repo.Peek(), p.filePath.Peek()
					origDigest, origMode, gen := p.origDigest, p.origMode, p.gen
					p.saving.Set(true)
					p.errText.Set("")
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer cancel()
						err := saveResolvedConflict(ctx, repo, filePath, origDigest, origMode, result)
						a.post(func() {
							if p.gen != gen {
								return
							}
							p.saving.Set(false)
							if err != nil {
								p.errText.Set(err.Error())
								return
							}
							p.open.Set(false)
							a.pendingToast = tr("已保存冲突解决结果")
							if t := a.tabByPath(repo); t != nil {
								a.refreshWorktree(t)
							}
						})
					}()
				})
			})
		})
	})
}
