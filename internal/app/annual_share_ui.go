package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var copyAnnualShareImage = func(pngData []byte) error {
	return mygo.Clipboard.WriteImage(pngData)
}

type annualShareState struct {
	open      *ui.Signal[bool]
	busy      *ui.Signal[bool]
	saving    *ui.Signal[bool]
	copying   *ui.Signal[bool]
	errText   *ui.Signal[string]
	notice    *ui.Signal[string]
	card      *ui.Signal[annualShareCard]
	preview   *ui.Signal[ui.ImageSource]
	pngBytes  []byte
	renderGen int
}

func (a *app) openAnnualSharePreview() {
	v := &a.annual
	card := buildAnnualShareCard(v.data, v.path, v.all, v.year, v.month)
	if a.viewContext != nil && a.viewContext.Theme() != nil {
		card.Dark = a.viewContext.Theme().Dark
	}
	p := a.ensureAnnualShare()
	p.renderGen++
	gen := p.renderGen
	p.card.Set(card)
	p.preview.Set(nil)
	p.pngBytes = nil
	p.errText.Set("")
	p.notice.Set("")
	p.busy.Set(true)
	p.saving.Set(false)
	p.copying.Set(false)
	p.open.Set(true)

	go func() {
		pngData, err := renderAnnualSharePNG(card)
		var src ui.ImageSource
		if err == nil {
			src, err = ui.DecodeImage(pngData)
		}
		a.post(func() {
			if p.renderGen != gen {
				return
			}
			p.busy.Set(false)
			if err != nil {
				p.errText.Set(tr("导出年轮卡片失败: ") + err.Error())
				return
			}
			p.pngBytes = pngData
			p.preview.Set(src)
		})
	}()
}

func (a *app) copyAnnualShareCard() {
	p := a.ensureAnnualShare()
	if p.busy.Peek() || p.copying.Peek() || len(p.pngBytes) == 0 {
		return
	}
	data := p.pngBytes
	gen := p.renderGen
	p.copying.Set(true)
	p.errText.Set("")
	p.notice.Set("")
	go func() {
		err := copyAnnualShareImage(data)
		a.post(func() {
			if p.renderGen != gen {
				return
			}
			p.copying.Set(false)
			if err != nil {
				p.errText.Set(tr("复制图片失败: ") + err.Error())
				return
			}
			p.notice.Set(tr("已复制到剪贴板"))
		})
	}()
}

func (a *app) saveAnnualShareCard() {
	p := a.ensureAnnualShare()
	if p.busy.Peek() || p.saving.Peek() || len(p.pngBytes) == 0 || a.picking {
		return
	}
	card := p.card.Peek()
	data := p.pngBytes
	gen := p.renderGen
	defaultName := annualShareFileName(card)
	a.picking = true
	p.saving.Set(true)
	p.errText.Set("")
	p.notice.Set("")
	win := a.win
	go func() {
		outPath, err := saveAnnualShareDialog(win, defaultName)
		if err != nil || strings.TrimSpace(outPath) == "" {
			a.post(func() {
				a.picking = false
				p.saving.Set(false)
				if err != nil && p.renderGen == gen {
					p.errText.Set(tr("导出年轮卡片失败: ") + err.Error())
				}
			})
			return
		}
		if filepath.Ext(outPath) == "" {
			outPath += ".png"
		}
		writeErr := writeAnnualSharePNGFile(outPath, data)
		a.post(func() {
			a.picking = false
			p.saving.Set(false)
			if writeErr != nil {
				if p.renderGen == gen {
					p.errText.Set(tr("导出年轮卡片失败: ") + writeErr.Error())
				}
				return
			}
			a.pendingToast = fmt.Sprintf(tr("已导出脱敏卡片 %s（%s）"), filepath.Base(outPath), card.scopeLabel())
			p.open.Set(false)
		})
	}()
}

func (a *app) annualShareModal() {
	p := a.ensureAnnualShare()
	size := ui.Current().Size()
	ui.DialogBase(p.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.48)))
		panel.Key("annual-share-modal").Style(
			s.Width(func() float32 { return min(820, max(0, size.Get().Width-32)) }),
			s.Padding(0), s.Gap(0), s.Radius(12), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 12, Blur: 36, Color: s.RGBA(0, 0, 0, 0.35)}),
		).Label(tr("导出脱敏卡片"))
		panel.Children(func() {
			// Header
			ui.Row().Style(
				s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
				s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0),
			).Children(func() {
				ui.Text(tr("导出脱敏卡片")).Style(s.FontSize(14), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
				closeIconButton("annual-share-close", tr("关闭对话框")).OnClick(func() {
					p.open.Set(false)
				})
			})

			// Preview area (shares the exact PNG rendered for copy & save).
			ui.Column().Style(
				s.Width(s.Fill), s.Padding(16, 16, 12, 16), s.Gap(10),
				s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Box().Key("annual-share-preview-frame").Style(
					s.Width(s.Fill),
					s.AspectRatio(float32(annualShareWidth)/float32(annualShareHeight)),
					s.Radius(10),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.7)),
					s.Overflow(s.Clip),
					s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Show(func() bool { return p.busy.Get() }, func() {
						busyRow("annual-share-loading", tr("正在生成预览…"), "")
					})
					ui.Show(func() bool { return !p.busy.Get() && p.preview.Get() != nil }, func() {
						ui.Image(func() ui.ImageSource { return p.preview.Get() }).
							Key("annual-share-preview-image").
							Style(s.Width(s.Fill), s.Height(s.Fill))
					})
				})

				ui.Show(func() bool { return p.errText.Get() != "" }, func() {
					ui.Text(func() string { return p.errText.Get() }).
						Key("annual-share-error").
						Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
			})

			// Footer actions
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(10, 16, 14, 16), s.Gap(8), s.Align(s.Center),
				s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				ui.Text(func() string {
					if msg := p.notice.Get(); msg != "" {
						return msg
					}
					c := p.card.Get()
					return c.resolutionLabel() + " · " + c.scopeLabel()
				}).Key("annual-share-meta").Style(
					s.FontSize(12), s.FontFeatures("tnum"),
					s.TextColor(func() s.Color {
						if p.notice.Get() != "" {
							return s.Palette.Success
						}
						return s.Palette.TextMuted
					}),
					s.Grow(1), s.MinWidth(0), s.SingleLine(true),
				)
				ui.Button(tr("复制图片")).Key("annual-share-copy").
					Disabled(func() bool { return p.busy.Get() || p.copying.Get() || p.preview.Get() == nil }).
					Style(s.Height(30), s.Padding(0, 12), s.NoShrink(true)).
					OnClick(a.copyAnnualShareCard)
				ui.Button(tr("保存 PNG…")).Key("annual-share-save").
					Disabled(func() bool { return p.busy.Get() || p.saving.Get() || p.preview.Get() == nil }).
					Style(s.Height(30), s.Padding(0, 12), s.NoShrink(true),
						s.Background(s.Palette.Accent), s.BorderColor(s.Palette.Accent),
						s.TextColor(s.Hex("#ffffff")), s.FontWeight(600),
						s.Hover(s.Background(s.Palette.AccentHover), s.BorderColor(s.Palette.AccentHover)),
					).
					OnClick(a.saveAnnualShareCard)
			})
		})
	})
}
