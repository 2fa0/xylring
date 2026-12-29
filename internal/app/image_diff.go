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

// decodePreviewImageSource 解码预览图片前先检查像素总量上限，避免高压缩比大图触发 OOM。
func decodePreviewImageSource(data []byte) (ui.ImageSource, error) {
	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(data))
	if cfgErr == nil && (cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPreviewPixels/cfg.Height) {
		return nil, errors.New(tr("图片分辨率超出预览上限"))
	}
	return decodeImageSource(data)
}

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
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if tileSize <= 0 {
		tileSize = 10
	}
	const maxCheckerTiles = 2500
	for (r.W/tileSize)*(r.H/tileSize) > maxCheckerTiles {
		tileSize *= 2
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

const (
	imageBackdropChecker = 0
	imageBackdropLight   = 1
	imageBackdropDark    = 2
)

func (a *app) imageBackdropSignal() *ui.Signal[int] {
	if a.imageBackdrop == nil {
		a.imageBackdrop = ui.NewSignal(imageBackdropChecker)
	}
	return a.imageBackdrop
}

// paintImageStudioCanvas 绘制铺满整块视口的柔和画布背景与细微点阵，避免大面积空白灰底。
func paintImageStudioCanvas(p *ui.Painter, r ui.Rect, pal themePalette) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	bg := pal.studioBg
	dot := style.RGBA(15, 23, 42, 0.065)
	if pal.dark {
		dot = style.RGBA(255, 255, 255, 0.055)
	}
	p.Fill(r, bg, 0)
	var step float32 = 20
	const maxCanvasDots = 3500
	for (r.W/step)*(r.H/step) > maxCanvasDots {
		step *= 2
	}
	const dotSize float32 = 1.5
	for y := r.Y + step/2; y < r.Y+r.H; y += step {
		for x := r.X + step/2; x < r.X+r.W; x += step {
			p.Fill(ui.Rect{X: x, Y: y, W: dotSize, H: dotSize}, dot, dotSize/2)
		}
	}
}

// scaledImageRect 计算图片在给定区域内按 ScaleDown 或 NaturalSize 居中渲染时的精确矩形。
func scaledImageRect(r ui.Rect, imgW, imgH float32, fitActual bool) ui.Rect {
	if imgW <= 0 || imgH <= 0 || r.W <= 0 || r.H <= 0 {
		return r
	}
	drawW, drawH := imgW, imgH
	if !fitActual {
		scale := min(float32(1), min(r.W/imgW, r.H/imgH))
		drawW = imgW * scale
		drawH = imgH * scale
	}
	return ui.Rect{
		X: r.X + (r.W-drawW)/2,
		Y: r.Y + (r.H-drawH)/2,
		W: drawW,
		H: drawH,
	}
}

// paintImageFrame 在图片实际渲染边界处绘制柔和阴影、1px 细边框与所选底色，使白底或透明图边缘清晰。
func paintImageFrame(p *ui.Painter, imgRect ui.Rect, backdrop int, pal themePalette) {
	dark := pal.dark
	if imgRect.W <= 0 || imgRect.H <= 0 {
		return
	}
	// 柔和双层投影，让浅色/白底图片自然浮起。
	if dark {
		p.Fill(ui.Rect{X: imgRect.X - 6, Y: imgRect.Y - 2, W: imgRect.W + 12, H: imgRect.H + 12}, style.RGBA(0, 0, 0, 0.28), 6)
		p.Fill(ui.Rect{X: imgRect.X - 2, Y: imgRect.Y, W: imgRect.W + 4, H: imgRect.H + 5}, style.RGBA(0, 0, 0, 0.34), 3)
	} else {
		p.Fill(ui.Rect{X: imgRect.X - 6, Y: imgRect.Y - 2, W: imgRect.W + 12, H: imgRect.H + 12}, style.RGBA(15, 23, 42, 0.055), 6)
		p.Fill(ui.Rect{X: imgRect.X - 2, Y: imgRect.Y, W: imgRect.W + 4, H: imgRect.H + 5}, style.RGBA(15, 23, 42, 0.075), 3)
	}

	// 1px 外描边，确保任何底色下图片边界都清晰可辨。
	borderCol := style.RGBA(15, 23, 42, 0.12)
	if dark {
		borderCol = style.RGBA(255, 255, 255, 0.14)
	}
	p.Fill(ui.Rect{X: imgRect.X - 1, Y: imgRect.Y - 1, W: imgRect.W + 2, H: imgRect.H + 2}, borderCol, 2)

	// 仅在图片实际边界内绘制透明棋盘格或纯色底板。
	switch backdrop {
	case imageBackdropLight:
		p.Fill(imgRect, style.Hex("#FFFFFF"), 0)
	case imageBackdropDark:
		darkBg := pal.backdropBg
		if !dark {
			darkBg = darkThemePalette("").backdropBg
		}
		p.Fill(imgRect, darkBg, 0)
	default:
		c1 := style.RGBA(255, 255, 255, 1)
		c2 := style.RGBA(236, 239, 243, 1)
		if dark {
			c1 = style.RGBA(36, 39, 46, 1)
			c2 = style.RGBA(48, 52, 61, 1)
		}
		paintCheckerboard(p, imgRect, 10, c1, c2)
	}
}

// imageBackdropSwitch 渲染紧凑的图片预览底色切换胶囊（棋盘格 / 浅色 / 深色）。
func (a *app) imageBackdropSwitch(key string) {
	c := ui.Current()
	theme := c.Theme()
	bgSig := a.imageBackdropSignal()
	trackBg := style.RGBA(15, 23, 42, 0.045)
	pillActiveBg := paletteForTheme(theme).pillActiveBg
	if theme.Dark {
		trackBg = style.RGBA(255, 255, 255, 0.05)
	}

	ui.Row().Key(key).Style(
		style.Height(24), style.NoShrink(true), style.Align(style.Center),
		style.Padding(2), style.Gap(2), style.Radius(12),
		style.Background(trackBg), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)),
	).Label(tr("预览背景")).Children(func() {
		items := [3]struct {
			mode  int
			label string
			tip   string
		}{
			{imageBackdropChecker, "棋盘格", "透明棋盘格背景"},
			{imageBackdropLight, "浅色背景", "浅色背景，适合检查深色透明图像"},
			{imageBackdropDark, "深色背景", "深色背景，适合检查浅色透明图像"},
		}
		for _, item := range items {
			m := item.mode
			btn := ui.ButtonBase().Key(fmt.Sprintf("%s-%d", key, m)).
				Label(tr(item.label)).Tooltip(tr(item.tip)).
				Style(
					style.Width(24), style.Height(20), style.Radius(10),
					style.Align(style.Center), style.Justify(style.Center),
					style.Cursor(style.CursorPointer), style.NoShrink(true),
					style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.75))),
					style.When(func() bool { return bgSig.Get() == m },
						style.Background(pillActiveBg),
						style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)),
					),
					colorMotion(),
				).OnClick(func() {
				bgSig.Set(m)
			})
			btn.Children(func() {
				swatch := ui.Box().Style(
					style.Width(12), style.Height(12), style.Radius(3),
					style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.85)),
					style.Overflow(style.Clip),
				).IgnoreInput(true)
				switch m {
				case imageBackdropChecker:
					swatch.Draw(func(p *ui.Painter, r ui.Rect) {
						paintCheckerboard(p, r, 6, style.RGBA(255, 255, 255, 1), style.RGBA(203, 213, 225, 1))
					})
				case imageBackdropLight:
					swatch.Style(style.Background(style.Hex("#FFFFFF")))
				case imageBackdropDark:
					swatch.Style(style.Background(darkThemePalette(a.darkTheme).backdropBg))
				}
			})
		}
	})
}

// imageFitToggleButton 渲染统一的自适应 / 1:1 尺寸切换胶囊按钮。
func (a *app) imageFitToggleButton(key string, fitActual *bool, onToggle func()) {
	btn := ui.ButtonBase().Key(key).Style(
		style.Height(24), style.Padding(0, 9), style.Radius(12),
		style.Cursor(style.CursorPointer), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center),
		style.Background(style.Palette.Surface), style.TextColor(style.Palette.TextMuted),
		style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.8)),
		style.When(func() bool {
			a.live()
			return *fitActual
		},
			style.Background(style.Palette.Accent.Alpha(0.16)),
			style.TextColor(style.Palette.Accent),
			style.BorderColor(style.Palette.Accent.Alpha(0.45)),
		),
		style.When(func() bool {
			a.live()
			return !*fitActual
		},
			style.Hover(style.Background(style.Palette.SurfaceHover), style.TextColor(style.Palette.Text), style.BorderColor(style.Palette.Border)),
			style.Pressed(style.Background(style.Palette.SurfacePressed), style.TextColor(style.Palette.Text), style.BorderColor(style.Palette.Border)),
		),
		colorMotion(),
	).Label(func() string {
		a.live()
		if *fitActual {
			return tr("1:1 尺寸")
		}
		return tr("自适应")
	}).Tooltip(func() string {
		a.live()
		if *fitActual {
			return tr("当前 1:1 实际尺寸，点击切换至自适应缩放")
		}
		return tr("当前自适应窗口，点击切换至 1:1 实际尺寸")
	})
	btn.Children(func() {
		ui.Text(func() string {
			a.live()
			if *fitActual {
				return tr("1:1 尺寸")
			}
			return tr("自适应")
		}).Style(style.FontSize(12), style.SingleLine(true))
	})
	btn.OnClick(onToggle)
}

// imageDiffControls 在顶栏渲染图片对比专用的视图控制、底色切换与缩放切换按钮。
func (a *app) imageDiffControls(keyID int, imgDiff *imageDiff, viewMode *int, fitActual *bool) {
	c := ui.Current()
	theme := c.Theme()
	if imgDiff != nil && imgDiff.old != nil && imgDiff.new != nil {
		trackBg := style.RGBA(15, 23, 42, 0.045)
		pillActiveBg := paletteForTheme(theme).pillActiveBg
		if theme.Dark {
			trackBg = style.RGBA(255, 255, 255, 0.05)
		}
		seg := ui.SegmentedBase(draftSignal(viewMode))
		seg.Group.Key(fmt.Sprintf("img-view-mode-%d", keyID))
		seg.Group.Style(
			style.Height(24), style.NoShrink(true), style.Align(style.Stretch),
			style.Padding(2), style.Gap(2), style.Radius(12),
			style.Background(trackBg), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)),
		).Label(tr("显示方式"))
		seg.Group.Children(func() {
			names := [3]string{"并排", "新版", "旧版"}
			tips := [3]string{"并排对比新旧版本", "仅显示新版本图片", "仅显示原版本图片"}
			for i := 0; i < 3; i++ {
				active := i == *viewMode
				s := seg.Segment().Label(tr(names[i])).Tooltip(tr(tips[i])).Style(
					style.Padding(0, 9), style.Radius(10),
					style.Align(style.Center), style.Justify(style.Center),
					style.Cursor(style.CursorPointer), colorMotion(),
				)
				if active {
					s.Style(style.Background(pillActiveBg), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.55)))
				} else {
					s.Style(style.Hover(style.Background(style.Palette.SurfaceHover.Alpha(0.75))))
				}
				s.Children(func() {
					fg := style.Palette.TextMuted
					weight := style.Weight(500)
					if active {
						fg = style.Palette.Text
						weight = style.Weight(600)
					}
					ui.Text(tr(names[i])).Style(style.FontSize(12), style.FontWeight(weight), style.TextColor(fg), style.SingleLine(true))
				})
			}
		})
	}

	a.imageBackdropSwitch(fmt.Sprintf("img-diff-backdrop-%d", keyID))
	a.imageFitToggleButton(fmt.Sprintf("img-fit-%d", keyID), fitActual, func() {
		*fitActual = !*fitActual
	})
}

// renderImageMeta 渲染图片的分辨率、体积、体积变化与格式徽章。
func renderImageMeta(key string, info *imageInfo, compareInfo *imageInfo) {
	if info == nil {
		return
	}
	if res := formatResolution(info); res != "" {
		ui.Text(res).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		ui.Text("·").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted.Alpha(0.6)))
	}
	ui.Text(formatFileSize(info.size)).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
	if compareInfo != nil && compareInfo.size != info.size {
		diffStr, decreased := formatSizeDiff(compareInfo.size, info.size)
		col := style.Palette.Accent
		if decreased {
			col = style.Palette.Success
		}
		ui.Textf("(%s)", diffStr).Style(style.FontSize(12), style.FontFeatures("tnum"), style.TextColor(col), style.SingleLine(true))
	}
	if info.format != "" {
		chip(key+"-format", info.format, chipStyle{Text: style.Palette.TextMuted, Background: style.Palette.Border.Alpha(0.45), FontSize: 11})
	}
}

// renderImageStage 渲染铺满整个可用高度的图片画布与精确定位的图片边框/底板。
func (a *app) renderImageStage(key string, info *imageInfo, fitActual bool) {
	c := ui.Current()
	theme := c.Theme()
	info.ensureDecoded()
	if info == nil || info.img == nil {
		emptyHint(key+"-empty", emptyHintProps{Icon: iconImage, Title: tr("无图片内容")}).Style(style.Grow(1))
		return
	}
	w, h := ui.ImageSize(info.img)
	const stagePad float32 = 28
	const frameMargin float32 = 12

	pal := paletteForTheme(theme)
	ui.DynamicOn(a.imageBackdropSignal().Get, func(backdrop int) {
		if fitActual {
			ui.ScrollView().Key(key+"-scroll").Style(
				style.Grow(1), style.Width(style.Fill), style.MinWidth(0), style.MinHeight(0),
			).Draw(func(p *ui.Painter, r ui.Rect) {
				paintImageStudioCanvas(p, r, pal)
			}).Children(func() {
				ui.Box().Key(key+"-canvas").Style(
					style.Width(style.Fill),
					style.MinWidth(w+stagePad*2), style.MinHeight(h+stagePad*2),
					style.Padding(stagePad-frameMargin),
					style.Align(style.Center), style.Justify(style.Center),
				).Children(func() {
					ui.Box().Key(key+"-frame").Style(
						style.Width(w+frameMargin*2), style.Height(h+frameMargin*2),
						style.Padding(frameMargin), style.NoShrink(true),
						style.Align(style.Center), style.Justify(style.Center),
					).Draw(func(p *ui.Painter, r ui.Rect) {
						imgRect := ui.Rect{X: r.X + frameMargin, Y: r.Y + frameMargin, W: w, H: h}
						paintImageFrame(p, imgRect, backdrop, pal)
					}).Children(func() {
						ui.Image(func() ui.ImageSource { return info.img }).Fit(ui.NaturalSize).Style(style.Width(w), style.Height(h))
					})
				})
			})
			return
		}

		ui.Box().Key(key+"-stage").Style(
			style.Grow(1), style.Width(style.Fill), style.MinWidth(0), style.MinHeight(0),
			style.Padding(stagePad), style.Align(style.Center), style.Justify(style.Center),
		).Draw(func(p *ui.Painter, r ui.Rect) {
			paintImageStudioCanvas(p, r, pal)
			inner := ui.Rect{
				X: r.X + stagePad,
				Y: r.Y + stagePad,
				W: max(float32(0), r.W-stagePad*2),
				H: max(float32(0), r.H-stagePad*2),
			}
			imgRect := scaledImageRect(inner, w, h, false)
			paintImageFrame(p, imgRect, backdrop, pal)
		}).Children(func() {
			ui.Image(func() ui.ImageSource { return info.img }).Fit(ui.ScaleDown).Style(style.Width(style.Fill), style.Height(style.Fill))
		})
	})
}

// renderImageCard 渲染图片对比卡片，包含头部角色/元数据栏和铺满高度的画布区域。
func (a *app) renderImageCard(key string, title string, badge string, badgeColor style.Color, info *imageInfo, fitActual bool, compareInfo *imageInfo) {
	ui.Column().Key(key).Style(
		style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0),
		style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border.Alpha(0.85)),
		style.Background(style.Palette.Surface), style.Overflow(style.Clip),
	).Children(func() {
		// 顶部信息栏
		ui.Row().Style(
			style.Width(style.Fill), style.Padding(7, 12), style.Gap(8), style.Align(style.Center),
			style.NoShrink(true), style.Background(style.Palette.Surface),
			style.BorderColor(style.Palette.Border.Alpha(0.7)), style.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			ui.Text(title).Style(style.FontWeight(600), style.FontSize(12), style.SingleLine(true))
			if badge != "" {
				chipSoft(key+"-badge", tr(badge), badgeColor, false)
			}
			ui.Box().Style(style.Grow(1))
			renderImageMeta(key, info, compareInfo)
		})

		a.renderImageStage(key, info, fitActual)
	})
}

// imageDiffView 渲染图片比对整体视图（支持并排、新增、删除及单侧查看）。
func (a *app) imageDiffView(imgDiff *imageDiff, viewMode int, fitActual bool) {
	ui.Column().Key("image-diff-view").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Padding(10)).Children(func() {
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
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Gap(10)).Children(func() {
					a.renderImageCard("img-split-old", tr("原版本"), "", style.Palette.TextMuted, imgDiff.old, fitActual, nil)
					a.renderImageCard("img-split-new", tr("新版本"), "", style.Palette.Accent, imgDiff.new, fitActual, imgDiff.old)
				})
			}
		default:
			emptyHint("image-diff-empty", emptyHintProps{Icon: iconImage, Title: tr("无图片内容")}).Style(style.Grow(1))
		}
	})
}

// imageSingleView 渲染单张图片全貌（铺满整块预览画布 + 底部紧凑信息与底色切换栏，不重复显示顶部已有的文件名）。
func (a *app) imageSingleView(info *imageInfo, _ string, fitActual bool) {
	ui.Column().Key("image-single-view").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
		a.renderImageStage("img-single", info, fitActual)
		if info != nil && info.img != nil {
			ui.Row().Key("img-single-footer").Style(
				style.Width(style.Fill), style.Height(36), style.Padding(0, 14), style.Gap(8),
				style.Align(style.Center), style.NoShrink(true),
				style.Background(style.Palette.Surface.Alpha(0.88)),
				style.BorderColor(style.Palette.Border.Alpha(0.7)), style.BorderWidth(1, 0, 0, 0),
			).Children(func() {
				renderImageMeta("img-single", info, nil)
				ui.Box().Style(style.Grow(1))
				a.imageBackdropSwitch("img-single-backdrop")
			})
		}
	})
}
