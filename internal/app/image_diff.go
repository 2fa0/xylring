package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// isImageFile 判断给定路径是否为支持预览的图片文件。
func isImageFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".jpe", ".gif", ".webp", ".bmp", ".svg":
		return true
	}
	return false
}

// isSVGFile 判断给定路径是否为矢量 SVG 文件（既可预览图像也可查看文本源码与行追溯）。
func isSVGFile(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".svg")
}

// isBinaryImageFile 判断给定路径是否为二进制位图图片文件（不含 SVG）。
func isBinaryImageFile(path string) bool {
	return isImageFile(path) && !isSVGFile(path)
}

// decodeImageSource 优先使用 MyGo 原生解码器；若不支持（如 WebP / BMP），则通过标准库与 x/image 解码并转码为 PNG。
func decodeImageSource(data []byte) (ui.ImageSource, error) {
	src, err := ui.DecodeImage(data)
	if err == nil {
		return src, nil
	}
	decoded, _, decErr := image.Decode(bytes.NewReader(data))
	if decErr != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if encErr := png.Encode(&buf, decoded); encErr != nil {
		return nil, encErr
	}
	return ui.DecodeImage(buf.Bytes())
}

// imageInfo 保存解析后的图片元数据及用于 UI 渲染的 ImageSource。
type imageInfo struct {
	img    ui.ImageSource
	width  int
	height int
	size   int64
	format string
	data   []byte
}

func (info *imageInfo) releasePixels() int64 {
	if info == nil || info.img == nil || len(info.data) == 0 {
		return 0
	}
	released := int64(info.width) * int64(info.height) * 4
	info.img = nil
	return released
}

func (info *imageInfo) ensureDecoded() {
	if info == nil || info.img != nil || len(info.data) == 0 {
		return
	}
	if src, err := decodeImageSource(info.data); err == nil {
		info.img = src
	}
}

// imageDiff 表示单张图片或新旧两张图片的对比数据。
type imageDiff struct {
	old *imageInfo
	new *imageInfo
}

// A 4K preview fits while each decoded RGBA bitmap stays within 32 MiB.
const maxPreviewPixels = 8 << 20

// decodeImageInfo 解码图片数据并提取尺寸、格式等元数据。
func decodeImageInfo(data []byte, path string) (*imageInfo, error) {
	if len(data) == 0 {
		return nil, errors.New("图片数据为空")
	}
	cfg, format, cfgErr := image.DecodeConfig(bytes.NewReader(data))
	if cfgErr == nil && (cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPreviewPixels/cfg.Height) {
		return nil, errors.New(tr("图片分辨率超出预览上限"))
	}
	src, err := decodeImageSource(data)
	if err != nil {
		return nil, err
	}
	info := &imageInfo{
		img:  src,
		size: int64(len(data)),
		data: data,
	}

	if cfgErr == nil {
		info.width = cfg.Width
		info.height = cfg.Height
		info.format = strings.ToUpper(format)
	} else {
		w, h := ui.ImageSize(src)
		info.width = int(w)
		info.height = int(h)
		header := data
		if len(header) > 512 {
			header = header[:512]
		}
		if bytes.Contains(header, []byte("<svg")) {
			info.format = "SVG"
		}
	}
	if info.format == "" {
		ext := strings.TrimPrefix(filepath.Ext(path), ".")
		info.format = strings.ToUpper(ext)
	}
	return info, nil
}

// formatFileSize 将字节数格式化为易读的字符串。
func formatFileSize(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(b)/1024)
	}
	return fmt.Sprintf("%.2f MB", float64(b)/(1024*1024))
}

// formatResolution 返回格式化的分辨率字符串。
func formatResolution(info *imageInfo) string {
	if info == nil || info.width <= 0 || info.height <= 0 {
		return ""
	}
	return fmt.Sprintf("%d × %d", info.width, info.height)
}

// formatSizeDiff 比较新旧大小差异。
func formatSizeDiff(oldSize, newSize int64) (string, bool) {
	diff := newSize - oldSize
	if diff == 0 {
		return tr("大小相同"), false
	}
	if diff > 0 {
		return "+" + formatFileSize(diff), false
	}
	return "-" + formatFileSize(-diff), true
}

// paintCheckerboard 绘制透明棋盘格背景。
func paintCheckerboard(p *ui.Painter, r ui.Rect, tileSize float32, c1, c2 style.Color) {
	if tileSize <= 0 {
		tileSize = 10
	}
	p.Fill(r, c1, 0)
	for y := r.Y; y < r.Y+r.H; y += tileSize {
		row := int((y - r.Y) / tileSize)
		h := min(tileSize, r.Y+r.H-y)
		for x := r.X; x < r.X+r.W; x += tileSize {
			col := int((x - r.X) / tileSize)
			if (row+col)%2 == 1 {
				w := min(tileSize, r.X+r.W-x)
				p.Fill(ui.Rect{X: x, Y: y, W: w, H: h}, c2, 0)
			}
		}
	}
}

// imageDiffControls 在顶栏渲染图片对比专用的视图控制与缩放切换按钮。
func (a *app) imageDiffControls(keyID int, imgDiff *imageDiff, viewMode *int, fitActual *bool) {
	c := ui.Current()
	theme := c.Theme()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if imgDiff != nil && imgDiff.old != nil && imgDiff.new != nil {
		seg := ui.SegmentedBase(draftSignal(viewMode))
		seg.Group.Key(fmt.Sprintf("img-view-mode-%d", keyID))
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		seg.Group.Style(style.Height(24)).Style(style.NoShrink(true)).Style(style.Align(style.Stretch)).Style(style.Padding(theme.Space(0.5))).Style(style.Gap(theme.Space(0.5))).Style(style.Radius(theme.Radius)).Style(style.Background(style.Palette.Surface)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Label(tr("显示方式"))
		seg.Group.Children(func() {
			names := [3]string{"并排", "新版", "旧版"}
			tips := [3]string{"并排对比新旧版本", "仅显示新版本图片", "仅显示原版本图片"}
			for i := 0; i < 3; i++ {
				// TODO(mygo 1.0): .Segment() takes no index in 1.0: the first call makes segment 0, the next segment 1, so call it in their order (it was i)
				// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
				// TODO(mygo 1.0): .Center is an attribute now: put s.Align(s.Center), s.Justify(s.Center) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
				s := seg.Segment().Label(tr(names[i])).Tooltip(tr(tips[i])).Style(style.Padding(0, 8)).Style(style.Radius(max(theme.Radius-theme.Space(0.5), 0))).Style(style.Align(style.Center), style.Justify(style.Center)).Style(colorMotion())
				if i == *viewMode {
					bg := style.Palette.Background
					if theme.Dark {
						bg = style.Palette.SurfacePressed
					}
					s.Style(style.Background(bg))
				}
				s.Children(func() {
					ui.Text(tr(names[i])).Style(style.FontSize(12), style.SingleLine(true))
				})
			}
		})
	}

	fitTip := "当前自适应窗口，点击切换至 1:1 实际尺寸"
	if *fitActual {
		fitTip = "当前 1:1 实际尺寸，点击切换至自适应缩放"
	}
	fitBtn := ui.ButtonBase().Key(fmt.Sprintf("img-fit-%d", keyID)).Style(style.Height(24), style.Padding(0, 8), style.Radius(theme.Radius), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Label(func() string {
		a.live()
		if *fitActual {
			return tr("1:1 尺寸")
		}
		return tr("自适应")
	}).Tooltip(tr(fitTip)).Style(colorMotion())
	if *fitActual {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		fitBtn.Style(style.Background(style.Palette.Accent.Alpha(0.16))).Style(style.TextColor(style.Palette.Accent)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.4)))
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		fitBtn.Style(style.Background(style.Palette.Surface)).Style(style.TextColor(style.Palette.TextMuted)).Style(style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	}
	fitBtn.Children(func() {
		ui.Text(func() string {
			a.live()
			if *fitActual {
				return tr("1:1 尺寸")
			}
			return tr("自适应")
		}).Style(style.FontSize(12), style.SingleLine(true))
	})
	// TODO(mygo 1.0): this handler changes *fitActual, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	fitBtn.OnClick(func() {
		*fitActual = !*fitActual
	})
}

// renderImageCard 渲染单个图片预览卡片，包含头部信息栏和带棋盘格背景的图像区域。
func (a *app) renderImageCard(key string, title string, badge string, badgeColor style.Color, info *imageInfo, fitActual bool, compareInfo *imageInfo) {
	c := ui.Current()
	theme := c.Theme()
	checkerC1 := style.RGBA(255, 255, 255, 255)
	checkerC2 := style.RGBA(238, 240, 243, 255)
	if theme.Dark {
		checkerC1 = style.RGBA(28, 29, 31, 255)
		checkerC2 = style.RGBA(38, 40, 44, 255)
	}

	ui.Column().Key(key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Radius(theme.Radius), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
		// 顶部信息栏
		ui.Row().Style(style.Width(style.Fill), style.Padding(6, 10), style.Gap(8), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.NoShrink(true), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(title).Style(style.FontWeight(600), style.FontSize(12), style.SingleLine(true))
			if badge != "" {
				chipSoft(key+"-badge", tr(badge), badgeColor, false)
			}
			ui.Box().Style(style.Grow(1))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if info != nil {
				if res := formatResolution(info); res != "" {
					ui.Text(res).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
					ui.Text("·").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				}
				sizeStr := formatFileSize(info.size)
				ui.Text(sizeStr).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				if compareInfo != nil && compareInfo.size != info.size {
					diffStr, decreased := formatSizeDiff(compareInfo.size, info.size)
					col := style.Palette.Accent
					if decreased {
						col = style.Palette.Success
					}
					ui.Textf("(%s)", diffStr).Style(style.FontSize(12), style.TextColor(col), style.SingleLine(true))
				}
				if info.format != "" {
					chip(key+"-format", info.format, chipStyle{Text: style.Palette.TextMuted, Background: style.Palette.Border.Alpha(0.5), FontSize: 12})
				}
			}
		})

		// 图像展示区
		info.ensureDecoded()
		if info == nil || info.img == nil {
			emptyHint(key+"-empty", emptyHintProps{Icon: iconImage, Title: tr("无图片内容")}).Style(style.Grow(1))
			return
		}
		ui.ScrollView().Key(key+"-scroll").Style(style.Grow(1), style.Width(style.Fill)).Children(func() {
			ui.Box().Key(key+"-canvas").Style(style.Grow(1), style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(220), style.Align(style.Center), style.Justify(style.Center), style.Padding(16)).Draw(func(p *ui.Painter, r ui.Rect) {
				paintCheckerboard(p, r, 12, checkerC1, checkerC2)
			}).Children(func() {
				w, h := ui.ImageSize(info.img)
				if fitActual {
					// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Image(func() ui.ImageSource { return info.img }).Fit(ui.NaturalSize).Style(style.Width(w), style.Height(h))
				} else {
					ui.Image(func() ui.ImageSource { return info.img }).Fit(ui.ScaleDown).Style(style.Width(style.Fill), style.Height(style.Fill))
				}
			})
		})
	})
}

// imageDiffView 渲染图片比对整体视图（支持并排、新增、删除及单侧查看）。
func (a *app) imageDiffView(imgDiff *imageDiff, viewMode int, fitActual bool) {
	ui.Column().Key("image-diff-view").Style(style.Grow(1), style.Padding(8)).Children(func() {
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case imgDiff.old == nil && imgDiff.new != nil:
			a.renderImageCard("img-added", tr("新增图片"), "新增", style.Palette.Success, imgDiff.new, fitActual, nil)
		case imgDiff.old != nil && imgDiff.new == nil:
			a.renderImageCard("img-deleted", tr("已删除图片"), "删除", style.Palette.Danger, imgDiff.old, fitActual, nil)
		case imgDiff.old != nil && imgDiff.new != nil:
			switch viewMode {
			case 1:
				a.renderImageCard("img-modified-new", tr("新版本"), "新版", style.Palette.Accent, imgDiff.new, fitActual, imgDiff.old)
			case 2:
				a.renderImageCard("img-modified-old", tr("原版本"), "原版", style.Palette.TextMuted, imgDiff.old, fitActual, nil)
			default:
				ui.Row().Style(style.Grow(1), style.Gap(8)).Children(func() {
					a.renderImageCard("img-split-old", tr("原版本"), "", style.Palette.TextMuted, imgDiff.old, fitActual, nil)
					a.renderImageCard("img-split-new", tr("新版本"), "", style.Palette.Accent, imgDiff.new, fitActual, imgDiff.old)
				})
			}
		default:
			emptyHint("image-diff-empty", emptyHintProps{Icon: iconImage, Title: tr("无图片内容")}).Style(style.Grow(1))
		}
	})
}

// imageSingleView 渲染单张图片全貌（用于完整文件标签页）。
func (a *app) imageSingleView(info *imageInfo, path string, fitActual bool) {
	ui.Column().Key("image-single-view").Style(style.Grow(1), style.Padding(8)).Children(func() {
		a.renderImageCard("img-single", displayPath(path), "", style.Palette.TextMuted, info, fitActual, nil)
	})
}
