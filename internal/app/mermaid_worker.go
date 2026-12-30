package app

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/2fa0/xylring/internal/gitx"
)

const (
	mermaidCLIBaseName   = "nsh-mermaid-cli"
	mermaidEnvCLIPath    = "XYLRING_MERMAID_CLI"
	mermaidRenderTimeout = 15 * time.Second
	maxMermaidCacheSize  = 128
	maxMermaidStdoutLine = 8 << 20 // matches nsh-mermaid-cli 8 MiB line cap
	svgDataURIPrefix     = "data:image/svg+xml;base64,"
	minMermaidZoom       = float32(0.5)
	maxMermaidZoom       = float32(4.0)
	mermaidZoomStep      = float32(0.25)
	defaultMermaidZoom   = float32(1.0)
	mermaidBaseMaxW      = float32(780)
	// mygo/ui/image.go silently skips SVG painting when either rasterized pixel
	// dimension exceeds 4096px; cap logical raster side so 2x/3x Retina stays safely below 4096px.
	mermaidMaxRasterSide = float32(1300)
)

var (
	errMermaidCLIUnavailable = errors.New("nsh-mermaid-cli not found")
	defaultMermaidWorker     = newMermaidWorker(findMermaidCLI)
)

type mermaidRequest struct {
	ID          uint64 `json:"id"`
	Code        string `json:"code"`
	Theme       string `json:"theme"`
	Transparent bool   `json:"transparent"`
	Strict      bool   `json:"strict"`
}

type mermaidResponse struct {
	ID        uint64  `json:"id"`
	OK        bool    `json:"ok"`
	DataURI   string  `json:"dataUri"`
	Width     float32 `json:"width"`
	Height    float32 `json:"height"`
	Error     string  `json:"error"`
	ErrorCode string  `json:"errorCode"`
	Line      uint32  `json:"line"`
	Column    uint32  `json:"column"`
}

type mermaidCacheKey struct {
	code  string
	theme string
}

type mermaidRenderResult struct {
	svg    *ui.SVG
	width  float32
	height float32
	err    error
}

type mermaidWorker struct {
	findCLI func() (string, error)

	procSlot chan struct{}
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   *bufio.Reader
	nextID   uint64

	cacheMu    sync.Mutex
	cache      map[mermaidCacheKey]mermaidRenderResult
	cacheOrder []mermaidCacheKey
}

func newMermaidWorker(findCLI func() (string, error)) *mermaidWorker {
	return &mermaidWorker{
		findCLI:  findCLI,
		procSlot: make(chan struct{}, 1),
		cache:    make(map[mermaidCacheKey]mermaidRenderResult),
	}
}

func mermaidBinaryName() string {
	if runtime.GOOS == "windows" {
		return mermaidCLIBaseName + ".exe"
	}
	return mermaidCLIBaseName
}

// findMermaidCLI 按优先级定位 nsh-mermaid-cli：
// 1. 环境变量 XYLRING_MERMAID_CLI
// 2. 应用包内相对路径（macOS .app 的 Contents/Resources、Contents/Helpers，或同目录）
// 3. 系统 PATH
// 4. 开发环境回退（按当前工作目录查找相邻 nsh-mermaid 仓库的 release 构建产物）
func findMermaidCLI() (string, error) {
	if env := strings.TrimSpace(os.Getenv(mermaidEnvCLIPath)); env != "" {
		if info, err := os.Stat(env); err == nil && !info.IsDir() {
			return env, nil
		}
		return "", fmt.Errorf("%w: %s", errMermaidCLIUnavailable, env)
	}

	binName := mermaidBinaryName()
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates := []string{
			filepath.Join(exeDir, binName),
		}
		if runtime.GOOS == "darwin" {
			candidates = append(
				[]string{
					filepath.Join(exeDir, "..", "Resources", binName),
					filepath.Join(exeDir, "..", "Helpers", binName),
				},
				candidates...,
			)
		}
		for _, c := range candidates {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				return c, nil
			}
		}
	}

	if path, err := exec.LookPath(mermaidCLIBaseName); err == nil {
		return path, nil
	}

	// 开发环境回退（如 go tool mygo dev）：按当前工作目录查找相邻仓库的构建产物。
	if wd, err := os.Getwd(); err == nil {
		devCandidates := []string{
			filepath.Join(wd, "..", "nsh-mermaid", "target", "release", binName),
			filepath.Join(wd, "..", "..", "..", "nsh-mermaid", "target", "release", binName),
		}
		for _, c := range devCandidates {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				return filepath.Clean(c), nil
			}
		}
	}

	return "", errMermaidCLIUnavailable
}

func (w *mermaidWorker) getCached(code, theme string) (mermaidRenderResult, bool) {
	key := mermaidCacheKey{code: code, theme: theme}
	w.cacheMu.Lock()
	defer w.cacheMu.Unlock()
	res, ok := w.cache[key]
	return res, ok
}

func (w *mermaidWorker) putCached(code, theme string, res mermaidRenderResult) {
	key := mermaidCacheKey{code: code, theme: theme}
	w.cacheMu.Lock()
	defer w.cacheMu.Unlock()
	if _, exists := w.cache[key]; !exists {
		if len(w.cacheOrder) >= maxMermaidCacheSize {
			oldest := w.cacheOrder[0]
			w.cacheOrder = w.cacheOrder[1:]
			delete(w.cache, oldest)
		}
		w.cacheOrder = append(w.cacheOrder, key)
	}
	w.cache[key] = res
}

func (w *mermaidWorker) stopLocked() {
	if w.stdin != nil {
		_ = w.stdin.Close()
		w.stdin = nil
	}
	if w.cmd != nil {
		if w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
		_ = w.cmd.Wait()
		w.cmd = nil
	}
	w.stdout = nil
}

// Stop 关闭常驻 worker 子进程（用于测试清理或退出）。
func (w *mermaidWorker) Stop() {
	w.procSlot <- struct{}{}
	defer func() { <-w.procSlot }()
	w.stopLocked()
}

func (w *mermaidWorker) ensureStartedLocked() error {
	if w.cmd != nil && w.stdin != nil && w.stdout != nil {
		return nil
	}
	cliPath, err := w.findCLI()
	if err != nil {
		return err
	}
	cmd := exec.Command(cliPath, "--worker")
	gitx.HideConsoleWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return err
	}
	w.cmd = cmd
	w.stdin = stdin
	w.stdout = bufio.NewReaderSize(stdout, 64<<10)
	return nil
}

func decodeMermaidDataURI(uri string) ([]byte, error) {
	if !strings.HasPrefix(uri, svgDataURIPrefix) {
		return nil, errors.New("unexpected mermaid dataUri format")
	}
	b64 := strings.TrimPrefix(uri, svgDataURIPrefix)
	return base64.StdEncoding.DecodeString(b64)
}

func (w *mermaidWorker) render(ctx context.Context, code, theme string) mermaidRenderResult {
	if strings.TrimSpace(code) == "" {
		return mermaidRenderResult{err: errors.New("empty mermaid diagram")}
	}
	if cached, ok := w.getCached(code, theme); ok {
		return cached
	}

	select {
	case w.procSlot <- struct{}{}:
		defer func() { <-w.procSlot }()
	case <-ctx.Done():
		return mermaidRenderResult{err: ctx.Err()}
	}
	if err := ctx.Err(); err != nil {
		return mermaidRenderResult{err: err}
	}

	// 加锁后再次查缓存，避免并发请求重复渲染同一图表。
	if cached, ok := w.getCached(code, theme); ok {
		return cached
	}

	if err := w.ensureStartedLocked(); err != nil {
		res := mermaidRenderResult{err: err}
		// 二进制缺失时不永久缓存（允许用户在运行期间安装后重试）；其他启动错误也直接返回。
		return res
	}

	w.nextID++
	reqID := w.nextID
	payload, err := json.Marshal(mermaidRequest{
		ID:          reqID,
		Code:        code,
		Theme:       theme,
		Transparent: true,
		Strict:      true,
	})
	if err != nil {
		return mermaidRenderResult{err: err}
	}
	payload = append(payload, '\n')

	timeoutCtx, cancel := context.WithTimeout(ctx, mermaidRenderTimeout)
	defer cancel()

	// 先终止进程以解除阻塞的写入。释放进程使用权前必须保证取消回调已停止。
	process := w.cmd.Process
	stopped := make(chan struct{})
	disarm := context.AfterFunc(timeoutCtx, func() {
		_ = process.Kill()
		close(stopped)
	})
	var line []byte
	if _, err = w.stdin.Write(payload); err == nil {
		line, err = readBoundedLine(w.stdout, maxMermaidStdoutLine)
	}
	if !disarm() {
		<-stopped
	}
	if timeoutCtx.Err() != nil {
		err = timeoutCtx.Err()
	}
	if err != nil {
		w.stopLocked()
		return mermaidRenderResult{err: err}
	}

	var resp mermaidResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		w.stopLocked()
		return mermaidRenderResult{err: err}
	}
	if resp.ID != reqID {
		w.stopLocked()
		return mermaidRenderResult{err: fmt.Errorf("mermaid response id %d, expected %d", resp.ID, reqID)}
	}
	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = resp.ErrorCode
		}
		res := mermaidRenderResult{err: errors.New(msg)}
		// 临时失败允许下次预览重试。
		switch resp.ErrorCode {
		case "render_cancelled", "queue_busy", "renderer_panic":
		default:
			w.putCached(code, theme, res)
		}
		return res
	}

	svgBytes, err := decodeMermaidDataURI(resp.DataURI)
	if err != nil {
		return mermaidRenderResult{err: err}
	}
	svg, err := ui.ParseSVG(svgBytes)
	if err != nil {
		return mermaidRenderResult{err: err}
	}
	res := mermaidRenderResult{
		svg:    svg,
		width:  resp.Width,
		height: resp.Height,
	}
	w.putCached(code, theme, res)
	return res
}

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(out)+len(chunk) > limit {
			return nil, errors.New("mermaid worker response exceeds limit")
		}
		out = append(out, chunk...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return out, err
	}
}

func mermaidThemeName(dark bool) string {
	if dark {
		return "github-dark"
	}
	return "github-light"
}

func clampMermaidZoom(z float32) float32 {
	if z < minMermaidZoom {
		return minMermaidZoom
	}
	if z > maxMermaidZoom {
		return maxMermaidZoom
	}
	return z
}

func mermaidZoomLabel(z float32) string {
	return fmt.Sprintf("%d%%", int(z*100+0.5))
}

func mermaidWheelZoom(current, dy float32, precise bool) float32 {
	if dy == 0 {
		return current
	}
	if precise {
		return clampMermaidZoom(current * float32(math.Exp(float64(-dy)*0.008)))
	}
	if dy < 0 {
		return clampMermaidZoom(current + mermaidZoomStep)
	}
	return clampMermaidZoom(current - mermaidZoomStep)
}

// mermaidDrawSizes splits the target zoom size into a rasterized SVG element size
// (kept within mygo's 4096px per-side SVG limit on Retina displays) and a residual
// GPU scale transform.
func mermaidDrawSizes(srcW, srcH, zoom float32) (imgW, imgH, gpuScale float32) {
	if srcW <= 0 || srcH <= 0 {
		return 0, 0, zoom
	}
	baseW := srcW
	if baseW > mermaidBaseMaxW {
		baseW = mermaidBaseMaxW
	}
	targetW := baseW * zoom
	targetH := targetW * (srcH / srcW)
	maxSide := targetW
	if targetH > maxSide {
		maxSide = targetH
	}
	if maxSide <= mermaidMaxRasterSide {
		return targetW, targetH, 1
	}
	factor := mermaidMaxRasterSide / maxSide
	return targetW * factor, targetH * factor, 1 / factor
}

func mermaidZoomIconButton(icon *ui.SVG, tip string, disabled bool, onClick func()) ui.Element {
	btn := ui.ButtonBase().Label(tip).Tooltip(tip).Disabled(disabled).Style(
		s.Width(22), s.Height(22), s.Radius(6),
		s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(s.Palette.TextMuted),
		colorMotion(),
	)
	if disabled {
		btn.Style(s.Opacity(0.4))
	} else {
		btn.Style(
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
			s.Pressed(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)),
		)
	}
	btn.Children(func() {
		ui.Icon(icon).Style(s.FontSize(12))
	})
	btn.OnClick(onClick)
	return btn
}

type mermaidViewState struct {
	ready bool
	res   mermaidRenderResult
}

// renderMermaidCodeBlock 为 markdown.Options.Code["mermaid"] 渲染矢量图表；
// 流式未闭合、缺少二进制或渲染失败时自动回退到默认代码块。
func renderMermaidCodeBlock(b *markdown.CodeBlockView) {
	ui.Show(b.Open, func() {
		markdown.DefaultCodeBlock(b)
	}, func() {
		zoomSig := ui.NewSignal(defaultMermaidZoom)
		panSig := ui.NewSignal(ui.Point{})
		draggingSig := ui.NewSignal(false)

		ui.DynamicOn(func() mermaidCacheKey {
			return mermaidCacheKey{code: b.Code(), theme: mermaidThemeName(ui.Current().Theme().Dark)}
		}, func(key mermaidCacheKey) {
			code, theme := key.code, key.theme
			initial := mermaidViewState{}
			if cached, ok := defaultMermaidWorker.getCached(code, theme); ok {
				initial = mermaidViewState{ready: true, res: cached}
			}
			stateSig := ui.NewSignal(initial)
			if !initial.ready {
				winCtx := ui.Current()
				ctx, cancel := context.WithCancel(context.Background())
				ui.OnCleanup(cancel)
				go func() {
					res := defaultMermaidWorker.render(ctx, code, theme)
					if ctx.Err() == nil {
						winCtx.Post(func() {
							if ctx.Err() == nil {
								stateSig.Set(mermaidViewState{ready: true, res: res})
							}
						})
					}
				}()
			}

			ui.DynamicOn(stateSig.Get, func(st mermaidViewState) {
				if !st.ready || st.res.err != nil || st.res.svg == nil {
					markdown.DefaultCodeBlock(b)
					return
				}
				renderMermaidDiagramCard(b, st.res, zoomSig, panSig, draggingSig)
			})
		})
	})
}

func renderMermaidDiagramCard(_ *markdown.CodeBlockView, res mermaidRenderResult, zoomSig *ui.Signal[float32], panSig *ui.Signal[ui.Point], draggingSig *ui.Signal[bool]) {
	borderCol := s.Palette.Border.Alpha(0.7)
	blockBg := s.LightDark(s.RGBA(15, 23, 42, 0.02), s.RGBA(255, 255, 255, 0.03))
	pillBg := s.LightDark(s.RGBA(15, 23, 42, 0.045), s.RGBA(255, 255, 255, 0.06))
	ui.Column().Style(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Gap(8),
		s.Background(blockBg),
		s.BorderWidth(1),
		s.BorderColor(borderCol),
		s.Radius(8),
		s.Padding(8, 12, 12, 12),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(zoomSig.Get, func(z float32) {
				ui.Row().Style(
					s.Gap(2), s.Padding(2), s.Radius(8),
					s.Align(s.Center),
					s.Background(pillBg),
					s.BorderWidth(1), s.BorderColor(borderCol),
				).Children(func() {
					mermaidZoomIconButton(iconMinus, tr("缩小"), z <= minMermaidZoom, func() {
						zoomSig.Set(clampMermaidZoom(z - mermaidZoomStep))
					})
					ui.ButtonBase().Label(tr("重置缩放")).Tooltip(tr("重置缩放")).Style(
						s.Height(22), s.Padding(0, 6), s.Radius(6),
						s.Align(s.Center), s.Justify(s.Center),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
						colorMotion(),
					).Children(func() {
						ui.Text(mermaidZoomLabel(z)).Style(
							s.FontSize(11),
							s.TextColor(s.Palette.TextMuted),
							s.SingleLine(true),
						)
					}).OnClick(func() {
						zoomSig.Set(defaultMermaidZoom)
						panSig.Set(ui.Point{})
					})
					mermaidZoomIconButton(iconPlus, tr("放大"), z >= maxMermaidZoom, func() {
						zoomSig.Set(clampMermaidZoom(z + mermaidZoomStep))
					})
				})
			})
		})

		viewport := ui.Box().Style(
			s.Width(s.Fill),
			s.MinWidth(0),
			s.Overflow(s.Clip),
			s.Align(s.Center),
			s.Justify(s.Center),
		).OnScroll(func(ev ui.ScrollEvent) bool {
			if ev.Mods&(ui.Ctrl|ui.Cmd) == 0 || ev.DY == 0 {
				return false
			}
			zoomSig.Set(mermaidWheelZoom(zoomSig.Peek(), ev.DY, ev.Precise))
			return true
		}).OnPinch(func(p ui.Pinch) {
			if p.Scale > 0 && p.Scale != 1 {
				zoomSig.Set(clampMermaidZoom(zoomSig.Peek() * p.Scale))
			}
		})
		viewport.Children(func() {
			drag := ui.Box().Draggable(panSig, ui.DraggableOptions{
				Dragging: draggingSig,
			}).Style(
				s.Cursor(func() s.CursorShape {
					if draggingSig.Get() {
						return s.CursorGrabbing
					}
					return s.CursorGrab
				}),
			)
			drag.Children(func() {
				ui.DynamicOn(zoomSig.Get, func(z float32) {
					if res.width > 0 && res.height > 0 {
						imgW, imgH, gpuScale := mermaidDrawSizes(res.width, res.height, z)
						targetW := imgW * gpuScale
						targetH := imgH * gpuScale
						frame := ui.Box().Style(
							s.Width(targetW),
							s.Height(targetH),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.NoShrink(true),
						)
						if z == defaultMermaidZoom {
							frame.Style(s.MaxWidth(s.Fill))
						}
						frame.Children(func() {
							img := ui.Image(res.svg).Fit(ui.Contain).Style(
								s.Width(imgW),
								s.Height(imgH),
								s.NoShrink(true),
							)
							if gpuScale != 1 {
								img.Style(s.Scale(gpuScale))
							}
						})
					} else {
						ui.Image(res.svg).Fit(ui.Contain).Style(
							s.Width(s.Fill),
							s.MinWidth(0),
							s.NoShrink(true),
						)
					}
				})
			})
		})
	})
}
