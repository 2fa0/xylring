package app

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	maxMarkdownAssets          = 32
	maxMarkdownAssetBytes      = 4 << 20
	maxMarkdownTotalAssetBytes = 12 << 20
)

var (
	markdownImageLinkRe = regexp.MustCompile(`!\[[^\]]*\]\((?:<([^>]+)>|([^)\s]+))(?:\s+(?:"[^"]*"|'[^']*'))?\)`)
	markdownImgTagSrcRe = regexp.MustCompile(`(?i)<img\b[^>]*\bsrc=["']([^"']+)["']`)
)

// isMarkdownFile 判断给定路径是否为支持预览的 Markdown 文档。
func isMarkdownFile(filePath string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".md", ".markdown", ".mdown", ".mkd":
		return true
	}
	return false
}

func hasURISchemeOrDrive(ref string) bool {
	colon := strings.IndexByte(ref, ':')
	if colon <= 0 {
		return false
	}
	for i := 0; i < colon; i++ {
		c := ref[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isAlpha {
				return false
			}
		} else if !isAlpha && !isDigit && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

// resolveMarkdownAssetPath 将 Markdown 文档中的相对资源引用解析为仓库内的规范斜杠路径。
// 跳过外部 URL、URI scheme、Windows 盘符、纯锚点、绝对路径及越出仓库根目录的引用。
func resolveMarkdownAssetPath(docPath, rawRef string) (string, bool) {
	ref := strings.TrimSpace(rawRef)
	if strings.HasPrefix(ref, "<") && strings.HasSuffix(ref, ">") && len(ref) > 2 {
		ref = strings.TrimSpace(ref[1 : len(ref)-1])
	}
	if ref == "" || strings.HasPrefix(ref, "#") || strings.Contains(ref, "://") || hasURISchemeOrDrive(ref) {
		return "", false
	}
	refNoFrag, _, _ := strings.Cut(ref, "#")
	refNoQuery, _, _ := strings.Cut(refNoFrag, "?")
	if refNoQuery == "" {
		return "", false
	}
	if unescaped, err := url.PathUnescape(refNoQuery); err == nil {
		refNoQuery = unescaped
	}
	refNoQuery = strings.ReplaceAll(refNoQuery, "\\", "/")
	if path.IsAbs(refNoQuery) || hasURISchemeOrDrive(refNoQuery) {
		return "", false
	}
	cleanDoc := path.Clean(strings.ReplaceAll(docPath, "\\", "/"))
	baseDir := path.Dir(cleanDoc)
	resolved := path.Clean(path.Join(baseDir, refNoQuery))
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") || path.IsAbs(resolved) {
		return "", false
	}
	return resolved, true
}

func extractMarkdownImageRefs(doc string) []string {
	var refs []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || seen[raw] {
			return
		}
		seen[raw] = true
		refs = append(refs, raw)
	}
	for _, m := range markdownImageLinkRe.FindAllStringSubmatch(doc, -1) {
		if m[1] != "" {
			add(m[1])
		} else {
			add(m[2])
		}
	}
	for _, m := range markdownImgTagSrcRe.FindAllStringSubmatch(doc, -1) {
		add(m[1])
	}
	return refs
}

// readHistoricalMarkdown reads a Markdown document and any local relative assets
// referenced by it strictly from the specified Git revision, so changes in the
// working tree never contaminate historical previews.
func readHistoricalMarkdown(ctx context.Context, dir, rev, docPath string) (doc string, assets map[string][]byte, err error) {
	cleanDoc := path.Clean(strings.ReplaceAll(docPath, "\\", "/"))
	b, note, err := readBlob(ctx, dir, rev, cleanDoc)
	if err != nil {
		return "", nil, err
	}
	if note != "" {
		return "", nil, nil
	}
	doc = string(b)
	assets = readMarkdownAssets(ctx, dir, reviewVersionRef{kind: "commit", rev: rev, path: cleanDoc}, b)
	return doc, assets, nil
}

// readMarkdownAssets 严格从与 Markdown 文档相同的版本来源读取其引用的本地相对图片资产。
// 返回的 map 同时按原始引用与规范仓库路径索引（若两者不同），避免 ./ 前缀或 URL 编码导致未命中。
func readMarkdownAssets(ctx context.Context, repoPath string, docRef reviewVersionRef, docBytes []byte) map[string][]byte {
	if len(docBytes) == 0 || docRef.path == "" {
		return nil
	}
	refs := extractMarkdownImageRefs(string(docBytes))
	if len(refs) == 0 {
		return nil
	}
	assets := make(map[string][]byte, len(refs))
	fetched := make(map[string][]byte, len(refs))
	var totalBytes int64
	count := 0
	for _, rawRef := range refs {
		resolved, ok := resolveMarkdownAssetPath(docRef.path, rawRef)
		if !ok {
			continue
		}
		if data, exists := fetched[resolved]; exists {
			if data != nil {
				assets[rawRef] = data
			}
			continue
		}
		if count >= maxMarkdownAssets {
			break
		}
		assetRef := docRef
		assetRef.path = resolved
		data, assetNote, assetErr := readReviewVersion(ctx, repoPath, assetRef)
		if assetErr != nil || assetNote != "" || len(data) == 0 {
			fetched[resolved] = nil
			continue
		}
		if len(data) > maxMarkdownAssetBytes || totalBytes+int64(len(data)) > maxMarkdownTotalAssetBytes {
			fetched[resolved] = nil
			continue
		}
		count++
		totalBytes += int64(len(data))
		fetched[resolved] = data
		assets[rawRef] = data
	}
	if len(assets) == 0 {
		return nil
	}
	return assets
}

// sourceMarkdownOptions 为源码视图和审查模式构建文档级 Markdown 渲染配置。
func sourceMarkdownOptions(docPath string, assets map[string][]byte, onLink func(dest string) bool) *markdown.Options {
	codeBg := s.LightDark(s.RGBA(15, 23, 42, 0.055), s.RGBA(255, 255, 255, 0.08))
	blockBg := s.LightDark(s.RGBA(15, 23, 42, 0.035), s.RGBA(255, 255, 255, 0.045))
	tableHdr := s.LightDark(s.RGBA(15, 23, 42, 0.04), s.RGBA(255, 255, 255, 0.055))
	tableStripe := s.LightDark(s.RGBA(15, 23, 42, 0.018), s.RGBA(255, 255, 255, 0.02))
	borderCol := s.Palette.Border.Alpha(0.7)

	opts := &markdown.Options{
		WrapCode: false,
		Theme: &markdown.Theme{
			FontSize:            14,
			LineHeight:          1.62,
			CodeFont:            currentMonoFont(),
			CodeLineHeight:      1.48,
			CodeSize:            0.88,
			InlineCodeSize:      0.9,
			InlineCodeMargin:    0.12,
			InlineCodePadding:   0.2,
			BlockSpacing:        0.85,
			ItemSpacing:         0.3,
			ListIndent:          1.65,
			Text:                s.Palette.Text,
			Muted:               s.Palette.TextMuted,
			Link:                s.Palette.Accent,
			LinkWeight:          500,
			Strong:              s.Palette.Text,
			StrongWeight:        600,
			Code:                s.Palette.Text,
			CodeBackground:      codeBg,
			QuoteBar:            s.Palette.Border,
			QuoteBarWidth:       3,
			QuoteText:           s.Palette.TextMuted,
			Rule:                borderCol,
			CodeBlockBackground: blockBg,
			CodeBlockBorder:     borderCol,
			CodeBlockRadius:     8,
			CodeBlockPadding:    0.85,
			CodeColors:          markdown.DefaultCodeColors(),
			TableBorder:         borderCol,
			TableHeader:         tableHdr,
			TableStripe:         tableStripe,
			TableCellPadding:    [2]float32{0.65, 0.4},
			Checkbox:            s.Palette.Accent,
			Headings: [6]markdown.HeadingStyle{
				{Size: 1.75, Weight: 700, Top: 0.4, Bottom: 0.55, Rule: true},
				{Size: 1.38, Weight: 600, Top: 1.25, Bottom: 0.45, Rule: true},
				{Size: 1.18, Weight: 600, Top: 1.1, Bottom: 0.35},
				{Size: 1.04, Weight: 600, Top: 0.95, Bottom: 0.3},
				{Size: 0.96, Weight: 600, Top: 0.85, Bottom: 0.25},
				{Size: 0.9, Weight: 600, Top: 0.8, Bottom: 0.25, Color: s.Palette.TextMuted},
			},
		},
		OnLink: onLink,
		Code: map[string]func(*markdown.CodeBlockView){
			"mermaid": renderMermaidCodeBlock,
		},
	}
	opts.EnableFrontmatter()

	if len(assets) > 0 {
		// 预先按规范路径建立索引，兼容 ./ 前缀或 URL 编码差异。
		byResolved := make(map[string][]byte, len(assets))
		for k, v := range assets {
			if resolved, ok := resolveMarkdownAssetPath(docPath, k); ok {
				byResolved[resolved] = v
			}
		}
		opts.LoadImage = func(rawURL string) (ui.ImageSource, error) {
			data, ok := assets[rawURL]
			if !ok {
				if resolved, rok := resolveMarkdownAssetPath(docPath, rawURL); rok {
					data, ok = byResolved[resolved]
				}
			}
			if !ok || len(data) == 0 {
				return nil, errors.New("image not found")
			}
			return decodePreviewImageSource(data)
		}
	}

	return opts
}

// renderMarkdownPreview 渲染居中的文档级 Markdown 阅读视图。
func renderMarkdownPreview(key, doc string, opts *markdown.Options, scroll *ui.ScrollState) {
	if strings.TrimSpace(doc) == "" {
		emptyHint(key+"-empty", emptyHintProps{
			Icon:  iconFileText,
			Title: tr("文件内容为空"),
		}).Style(s.Grow(1))
		return
	}
	sv := ui.ScrollView().Key(key).Style(
		s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(s.Palette.Background),
	)
	if scroll != nil {
		sv.TrackScroll(scroll)
	}
	sv.Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Align(s.Center),
			s.Padding(24, 32, 48, 32),
		).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.MaxWidth(840), s.MinWidth(0)).Children(func() {
				markdown.View(doc, opts).Key(key+"-doc").Style(s.Width(s.Fill), s.MinWidth(0))
			})
		})
	})
}

// markdownModeSwitch 渲染紧凑的「预览 | 原文」分段切换胶囊，避免与审查模式顶栏/左栏的「源码」文案冲突。
func markdownModeSwitch(key string, showSource bool, onChange func(bool)) {
	th := ui.Current().Theme()
	trackBg := s.RGBA(15, 23, 42, 0.045)
	pillActiveBg := paletteForTheme(th).pillActiveBg
	if th.Dark {
		trackBg = s.RGBA(255, 255, 255, 0.05)
	}
	mode := 0
	if showSource {
		mode = 1
	}
	modeSig := draftSignal(&mode)
	seg := ui.SegmentedBase(modeSig)
	seg.Group.Key(key).Style(
		s.Height(24), s.NoShrink(true), s.Align(s.Stretch),
		s.Padding(2), s.Gap(2), s.Radius(12),
		s.Background(trackBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)),
	).Label(tr("显示方式"))
	seg.Group.Children(func() {
		items := [2]struct {
			label string
			tip   string
		}{
			{"预览", "预览 Markdown 文档"},
			{"原文", "查看 Markdown 原文"},
		}
		for i, it := range items {
			active := i == mode
			item := seg.Segment().Label(tr(it.label)).Tooltip(tr(it.tip)).Style(
				s.Padding(0, 9), s.Radius(10),
				s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), colorMotion(),
			)
			if active {
				item.Style(s.Background(pillActiveBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.55)))
			} else {
				item.Style(s.Hover(s.Background(s.Palette.SurfaceHover.Alpha(0.75))))
			}
			item.Children(func() {
				fg := s.Palette.TextMuted
				weight := s.Weight(500)
				if active {
					fg = s.Palette.Text
					weight = s.Weight(600)
				}
				ui.Text(tr(it.label)).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(fg), s.SingleLine(true))
			})
		}
	})
	seg.Group.OnChange(func() {
		next := modeSig.Peek() == 1
		if next != showSource && onChange != nil {
			onChange(next)
		}
	})
}

// sourceTogglePillButton 渲染源码视图顶部右侧的「源码 / 预览」胶囊切换按钮（供 SVG 使用）。
func sourceTogglePillButton(key string, active bool, label, tip string, onClick func()) ui.Element {
	btn := ui.ButtonBase().Key(key).Style(
		s.Height(24), s.Padding(0, 9), s.Radius(12), s.Cursor(s.CursorPointer), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), colorMotion(),
	).Label(tr(label)).Tooltip(tr(tip))
	if active {
		btn.Style(
			s.Background(s.Palette.Accent.Alpha(0.16)),
			s.TextColor(s.Palette.Accent),
			s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.45)),
		)
	} else {
		btn.Style(
			s.Background(s.Palette.Surface), s.TextColor(s.Palette.TextMuted),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.8)),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text), s.BorderColor(s.Palette.Border)),
			s.Pressed(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text), s.BorderColor(s.Palette.Border)),
		)
	}
	btn.Children(func() {
		ui.Text(tr(label)).Style(s.FontSize(12), s.SingleLine(true))
	})
	btn.OnClick(onClick)
	return btn
}

func (a *app) openMarkdownLinkInReview(tab *repoTab, ver reviewVersionRef, dest string) bool {
	if tab == nil || strings.HasPrefix(dest, "#") || strings.Contains(dest, "://") || strings.HasPrefix(strings.ToLower(dest), "mailto:") {
		return false
	}
	resolved, ok := resolveMarkdownAssetPath(ver.path, dest)
	if !ok {
		return false
	}
	if ver.kind == "commit" {
		rev := ver.rev
		if rev == "" && ver.hash != zeroHash {
			rev = hashHex(ver.hash)
		}
		if rev == "" {
			return false
		}
		label := ver.label
		if label == "" && ver.hash != zeroHash {
			label = shortHash(ver.hash)
		}
		return a.openReviewFileAtLine(tab, resolved, rev, label, 0)
	}
	if !isDockerRepoPath(tab.path) {
		full := filepath.Join(tab.path, filepath.FromSlash(resolved))
		if st, err := os.Stat(full); err != nil || st.IsDir() {
			return false
		}
	}
	return a.openQuickOpenFileInReview(tab, resolved, 0)
}

func (a *app) openMarkdownLinkInSourceView(tab *repoTab, sv *sourceViewState, docPath, dest string) bool {
	if tab == nil || sv == nil || strings.HasPrefix(dest, "#") || strings.Contains(dest, "://") || strings.HasPrefix(strings.ToLower(dest), "mailto:") {
		return false
	}
	resolved, ok := resolveMarkdownAssetPath(docPath, dest)
	if !ok {
		return false
	}
	if len(sv.files) > 0 && !slices.Contains(sv.files, resolved) {
		return false
	}
	a.selectSourceFile(tab, resolved, 0)
	return true
}
