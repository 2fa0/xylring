package app

import (
	"context"
	"encoding/base64"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestDecodeMermaidDataURI(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`
	uri := svgDataURIPrefix + base64.StdEncoding.EncodeToString([]byte(svg))

	got, err := decodeMermaidDataURI(uri)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != svg {
		t.Fatalf("got %q, want %q", got, svg)
	}

	if _, err := decodeMermaidDataURI("data:image/png;base64,AAAA"); err == nil {
		t.Fatal("expected error for non-svg data URI")
	}
	if _, err := decodeMermaidDataURI(svgDataURIPrefix + "!!!not-base64!!!"); err == nil {
		t.Fatal("expected error for invalid base64 payload")
	}
}

func TestMermaidThemeName(t *testing.T) {
	if got := mermaidThemeName(false); got != "github-light" {
		t.Fatalf("light theme = %q, want github-light", got)
	}
	if got := mermaidThemeName(true); got != "github-dark" {
		t.Fatalf("dark theme = %q, want github-dark", got)
	}
}

func TestMermaidZoomHelpers(t *testing.T) {
	if got := clampMermaidZoom(0.1); got != minMermaidZoom {
		t.Fatalf("clamp low = %v, want %v", got, minMermaidZoom)
	}
	if got := clampMermaidZoom(10.0); got != maxMermaidZoom {
		t.Fatalf("clamp high = %v, want %v", got, maxMermaidZoom)
	}
	if got := clampMermaidZoom(1.5); got != 1.5 {
		t.Fatalf("clamp mid = %v, want 1.5", got)
	}
	if got := mermaidZoomLabel(1.25); got != "125%" {
		t.Fatalf("label = %q, want 125%%", got)
	}
	if got := mermaidWheelZoom(1.0, -40, false); got != 1.25 {
		t.Fatalf("wheel up = %v, want 1.25", got)
	}
	if got := mermaidWheelZoom(1.0, 40, false); got != 0.75 {
		t.Fatalf("wheel down = %v, want 0.75", got)
	}
	if got := mermaidWheelZoom(1.0, -25, true); got <= 1.0 {
		t.Fatalf("precise wheel up = %v, want > 1.0", got)
	}
	if got := mermaidWheelZoom(1.0, 25, true); got >= 1.0 {
		t.Fatalf("precise wheel down = %v, want < 1.0", got)
	}

	// Tall diagram zoomed to 400% must keep rasterized SVG side safely below 4096px even at 3x Retina.
	imgW, imgH, gpuScale := mermaidDrawSizes(780, 1700, 4.0)
	if imgW*3 > 4096 || imgH*3 > 4096 {
		t.Fatalf("raster size %vx%v exceeds 4096px limit at 3x Retina", imgW, imgH)
	}
	if gpuScale <= 1 {
		t.Fatalf("expected residual GPU scale > 1 for tall diagram at 400%%, got %v", gpuScale)
	}
	if gotW := imgW * gpuScale; gotW < 3119 || gotW > 3121 {
		t.Fatalf("visual width = %v, want ~3120", gotW)
	}
}

func TestFindMermaidCLIEnvOverride(t *testing.T) {
	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, mermaidBinaryName())
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv(mermaidEnvCLIPath, fakeBin)
	got, err := findMermaidCLI()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != fakeBin {
		t.Fatalf("got %q, want %q", got, fakeBin)
	}

	t.Setenv(mermaidEnvCLIPath, filepath.Join(tmp, "missing-cli"))
	if _, err := findMermaidCLI(); !errors.Is(err, errMermaidCLIUnavailable) {
		t.Fatalf("got err %v, want errMermaidCLIUnavailable", err)
	}
}

func TestMermaidWorkerUnavailableAndCacheEviction(t *testing.T) {
	w := newMermaidWorker(func() (string, error) {
		return "", errMermaidCLIUnavailable
	})
	defer w.Stop()

	res := w.render(context.Background(), "flowchart LR\nA-->B", "github-light")
	if !errors.Is(res.err, errMermaidCLIUnavailable) {
		t.Fatalf("got err %v, want errMermaidCLIUnavailable", res.err)
	}
	if _, cached := w.getCached("flowchart LR\nA-->B", "github-light"); cached {
		t.Fatal("unavailable CLI error must not be cached")
	}

	// Verify bounded cache eviction.
	for i := 0; i < maxMermaidCacheSize+5; i++ {
		w.putCached(string(rune('a'+i%26))+string(rune('A'+i/26)), "github-light", mermaidRenderResult{width: float32(i)})
	}
	if len(w.cache) > maxMermaidCacheSize {
		t.Fatalf("cache size %d exceeds limit %d", len(w.cache), maxMermaidCacheSize)
	}
}

func TestSourceMarkdownOptionsRegistersMermaid(t *testing.T) {
	opts := sourceMarkdownOptions("docs/demo.md", nil, nil)
	if opts == nil || opts.Code == nil {
		t.Fatal("expected opts.Code to be configured")
	}
	if opts.Code["mermaid"] == nil {
		t.Fatal("expected mermaid code block handler to be registered")
	}
}

func TestMermaidWorkerEndToEnd(t *testing.T) {
	cliPath := os.Getenv(mermaidEnvCLIPath)
	if cliPath == "" {
		cliPath = filepath.Join("..", "..", "..", "nsh-mermaid", "target", "release", mermaidBinaryName())
		if info, err := os.Stat(cliPath); err != nil || info.IsDir() {
			t.Skipf("nsh-mermaid-cli not built at %s", cliPath)
		}
	}

	w := newMermaidWorker(func() (string, error) {
		return cliPath, nil
	})
	defer w.Stop()

	res := w.render(context.Background(), "flowchart LR\n  A[Start] --> B[End]", "github-light")
	if res.err != nil {
		t.Fatalf("render failed: %v", res.err)
	}
	if res.svg == nil || res.width <= 0 || res.height <= 0 {
		t.Fatalf("unexpected render output: svg=%v size=%vx%v", res.svg != nil, res.width, res.height)
	}

	// Second call with identical input should hit cache cleanly.
	res2 := w.render(context.Background(), "flowchart LR\n  A[Start] --> B[End]", "github-light")
	if res2.err != nil || res2.svg != res.svg {
		t.Fatalf("expected cached SVG reuse: err=%v same=%v", res2.err, res2.svg == res.svg)
	}

	// Invalid diagram should return an error without crashing the worker.
	bad := w.render(context.Background(), "not a valid mermaid diagram %%%", "github-light")
	if bad.err == nil {
		t.Fatal("expected error for invalid mermaid syntax")
	}

	// The compact build exits on panic. A failed request must not poison the cache.
	if err := w.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	const next = "flowchart LR\n  B --> C"
	if failed := w.render(t.Context(), next, "github-light"); failed.err == nil || w.cmd != nil {
		t.Fatalf("expected stopped worker after process exit: %v", failed.err)
	}
	if retry := w.render(t.Context(), next, "github-light"); retry.err != nil || retry.svg == nil {
		t.Fatalf("worker did not recover: %v", retry.err)
	}
}

func TestMermaidZoomRendersVisiblePixelsAbove120Percent(t *testing.T) {
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="760" height="300" viewBox="0 0 760 300">
		<rect x="0" y="0" width="760" height="300" fill="#1d4ed8"/>
		<rect x="100" y="80" width="560" height="140" fill="#ef4444"/>
	</svg>`)
	svg, err := ui.ParseSVG(svgData)
	if err != nil {
		t.Fatalf("ParseSVG failed: %v", err)
	}
	res := mermaidRenderResult{svg: svg, width: 760, height: 300}
	bg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	zoomSig := ui.NewSignal(float32(1.0))
	panSig := ui.NewSignal(ui.Point{})
	draggingSig := ui.NewSignal(false)
	doc := "```mermaid\nflowchart LR\nA-->B\n```"
	opts := sourceMarkdownOptions("docs/test.md", nil, nil)
	opts.Code = map[string]func(*markdown.CodeBlockView){
		"mermaid": func(b *markdown.CodeBlockView) {
			renderMermaidDiagramCard(b, res, zoomSig, panSig, draggingSig)
		},
	}
	tt := ui.NewTester(func() {
		ui.ScrollView().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Background(s.RGB(255, 255, 255)),
		).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Align(s.Center),
				s.Padding(24, 32, 48, 32),
			).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.MaxWidth(840), s.MinWidth(0)).Children(func() {
					markdown.View(doc, opts).Style(s.Width(s.Fill), s.MinWidth(0))
				})
			})
		})
	}, 900, 600)
	defer tt.Close()

	for _, z := range []float32{1.0, 1.25, 1.5, 2.0, 3.0} {
		zoomSig.Set(z)
		tt.Frame()
		img := tt.Image()
		nonBg := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.RGBAAt(x, y)
				if c.R != bg.R || c.G != bg.G || c.B != bg.B {
					if c.B > 180 && c.R < 80 || c.R > 200 && c.G < 100 {
						nonBg++
					}
				}
			}
		}
		if nonBg == 0 {
			t.Fatalf("zoom %.0f%% rendered NO visible diagram pixels (blank!)", z*100)
		}
		t.Logf("zoom %.0f%%: visible diagram pixels=%d", z*100, nonBg)
	}
}

func TestMermaidCanceledWhileQueued(t *testing.T) {
	w := newMermaidWorker(func() (string, error) { return "", errMermaidCLIUnavailable })
	w.procSlot <- struct{}{}
	defer func() { <-w.procSlot }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	done := make(chan error, 1)
	go func() { done <- w.render(ctx, "graph LR", "github-light").err }()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("queued render: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled render blocked behind another request")
	}
}

func TestMermaidWorkerRecovery(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	path := filepath.Join(t.TempDir(), "worker")
	w := newMermaidWorker(func() (string, error) { return path, nil })
	defer w.Stop()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write("exec sleep 5")
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if res := w.render(ctx, "graph LR", "github-light"); !errors.Is(res.err, context.DeadlineExceeded) || w.cmd != nil {
		t.Fatalf("timeout did not reset worker: %v", res.err)
	}
	write("read -r request\necho '{\"id\":999,\"ok\":false,\"error\":\"wrong request\"}'")
	if res := w.render(t.Context(), "graph LR", "github-light"); res.err == nil || w.cmd != nil {
		t.Fatalf("mismatched response did not reset worker: %v", res.err)
	}
	if _, ok := w.getCached("graph LR", "github-light"); ok {
		t.Fatal("cached unrelated response")
	}
}

func TestMermaidTransientErrorsRetry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sh")
	}
	path := filepath.Join(t.TempDir(), "worker")
	script := `#!/bin/sh
i=0
for reason in render_cancelled queue_busy renderer_panic no_diagram; do
 read -r request || exit
 i=$((i+1))
 printf '{"id":%d,"ok":false,"errorCode":"%s"}\n' "$i" "$reason"
done
`
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	w := newMermaidWorker(func() (string, error) { return path, nil })
	defer w.Stop()
	for _, reason := range []string{"render_cancelled", "queue_busy", "renderer_panic", "no_diagram", "no_diagram"} {
		res := w.render(t.Context(), "demo", "github-light")
		if res.err == nil || res.err.Error() != reason {
			t.Fatalf("want %s, got %v", reason, res.err)
		}
	}
	if w.nextID != 4 {
		t.Fatalf("requests: %d", w.nextID)
	}
}
