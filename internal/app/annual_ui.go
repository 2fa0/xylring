package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	prov "github.com/2fa0/xylring/internal/provenance"
	"github.com/2fa0/xylring/internal/uikit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type annualScreenState struct {
	open, busy, deltasPending  bool
	all                        bool
	expandAgents, expandModels bool
	year, month, gen, page     int
	path                       string
	pathsLen                   int
	dark                       bool
	commitCount                int
	added, deleted             int
}

type annualView struct {
	open, busy, deltasPending  bool
	all                        bool
	expandAgents, expandModels bool
	cacheLoaded                bool
	year, month, gen, page     int
	loadedYear                 int
	paths                      []string
	loadedPaths                []string
	loadedHeads                map[string][20]byte
	loadedFingerprint          string
	path                       string
	cancel                     context.CancelFunc
	data                       annualData
	stats                      annualStats
	diskCache                  map[[20]byte]lineDelta
	screen                     *ui.Signal[annualScreenState]
}

func (a *app) annualScreenSnapshot() annualScreenState {
	v := &a.annual
	dark := false
	if a.viewContext != nil && a.viewContext.Theme() != nil {
		dark = a.viewContext.Theme().Dark
	}
	return annualScreenState{
		open:          v.open,
		busy:          v.busy,
		deltasPending: v.deltasPending,
		all:           v.all,
		expandAgents:  v.expandAgents,
		expandModels:  v.expandModels,
		year:          v.year,
		month:         v.month,
		gen:           v.gen,
		page:          v.page,
		path:          v.path,
		pathsLen:      len(v.paths),
		dark:          dark,
		commitCount:   len(v.data.commits),
		added:         v.stats.added,
		deleted:       v.stats.deleted,
	}
}

func (v *annualView) ensureDiskCache() map[[20]byte]lineDelta {
	if !v.cacheLoaded {
		v.cacheLoaded = true
		v.diskCache = loadAnnualDeltaCache()
	}
	if v.diskCache == nil {
		v.diskCache = map[[20]byte]lineDelta{}
	}
	for h, d := range v.data.cache {
		v.diskCache[h] = d
	}
	return v.diskCache
}

func (v *annualView) close() {
	if v.cancel != nil {
		v.cancel()
	}
	diskCache := v.diskCache
	cacheLoaded := v.cacheLoaded
	dataCache := v.data.cache
	screen := v.screen
	*v = annualView{
		gen:         v.gen + 1,
		data:        annualData{cache: dataCache},
		diskCache:   diskCache,
		cacheLoaded: cacheLoaded,
		screen:      screen,
	}
}

func (a *app) leaveAnnual() {
	if !a.annual.open {
		return
	}
	a.annual.open = false
	a.updateWindowPage()
}

func (v *annualView) filter(month int) {
	v.month = month
	v.page = 0
	v.expandAgents, v.expandModels = false, false
	v.stats = v.data.summarize(v.path, v.all, month)
	v.gen++
}

func (v *annualView) applyDeltas(changes map[[20]byte]lineDelta) {
	if len(changes) == 0 {
		return
	}
	if v.data.cache == nil {
		v.data.cache = map[[20]byte]lineDelta{}
	}
	if v.diskCache == nil {
		v.diskCache = map[[20]byte]lineDelta{}
	}
	for h, d := range changes {
		v.data.cache[h] = d
		v.diskCache[h] = d
	}
	for i := range v.data.commits {
		if d, ok := changes[v.data.commits[i].hash]; ok {
			v.data.commits[i].lineDelta = d
		}
	}
	v.stats = v.data.summarize(v.path, v.all, v.month)
	v.gen++
}

func formatGroupedInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	raw := strconv.Itoa(n)
	if len(raw) <= 3 {
		if neg {
			return "−" + raw
		}
		return raw
	}
	var b strings.Builder
	if neg {
		b.WriteString("−")
	}
	rem := len(raw) % 3
	if rem > 0 {
		b.WriteString(raw[:rem])
		b.WriteByte(',')
	}
	for i := rem; i < len(raw); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(raw[i : i+3])
	}
	return b.String()
}

func pathSuffix(p string, depth int) string {
	clean := filepath.Clean(p)
	parts := strings.Split(clean, string(filepath.Separator))
	filtered := parts[:0]
	for _, part := range parts {
		if part != "" {
			filtered = append(filtered, part)
		}
	}
	if len(filtered) == 0 {
		return p
	}
	if depth >= len(filtered) {
		return strings.Join(filtered, "/")
	}
	return strings.Join(filtered[len(filtered)-depth:], "/")
}

func annualRepoLabels(paths []string) []string {
	labels := make([]string, len(paths)+1)
	labels[0] = tr("已打开的本地仓库")
	depths := make([]int, len(paths))
	for i := range paths {
		depths[i] = 1
	}
	for {
		groups := make(map[string][]int, len(paths))
		for i, p := range paths {
			lbl := pathSuffix(p, depths[i])
			labels[i+1] = lbl
			groups[lbl] = append(groups[lbl], i)
		}
		expanded := false
		for _, idxs := range groups {
			if len(idxs) <= 1 {
				continue
			}
			for _, i := range idxs {
				if depths[i] < strings.Count(filepath.Clean(paths[i]), string(filepath.Separator))+1 {
					depths[i]++
					expanded = true
				}
			}
		}
		if !expanded {
			break
		}
	}
	return labels
}

func annualPalette(th *ui.Theme) [4]s.Color {
	if th.Dark {
		return [4]s.Color{
			s.Hex("#34B89E"), // Recorded AI
			s.Hex("#6AA0EA"), // Detected AI
			s.Hex("#E09A52"), // Human
			s.Hex("#7E8694"), // Unknown
		}
	}
	return [4]s.Color{
		s.Hex("#188976"), // Recorded AI
		s.Hex("#4B82D1"), // Detected AI
		s.Hex("#C9823A"), // Human
		s.Hex("#9EA6B3"), // Unknown
	}
}

func annualSourceColor(src prov.Source, colors [4]s.Color) s.Color {
	switch src {
	case prov.Recorded:
		return colors[0]
	case prov.Detected:
		return colors[1]
	case prov.Human:
		return colors[2]
	default:
		return colors[3]
	}
}

func annualCard(el ui.Element) ui.Element {
	th := ui.Current().Theme()
	return el.Style(
		s.Background(paletteForTheme(th).cardBg),
		s.BorderWidth(1),
		s.BorderColor(s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.08))),
		s.Radius(10),
	)
}

func (a *app) annualButton() {
	isActive := func() bool {
		if a.windowPage != nil {
			return a.windowPage.Get().annual
		}
		return a.annual.open
	}
	isInactive := func() bool { return !isActive() }
	th := ui.Current().Theme()
	wood := woodColor(th)
	row := ui.ButtonBase().Key("annual-open").
		Label(tr("我的编程年轮")).
		Style(s.Width(s.Fill), s.Padding(7, 10), s.Gap(9), s.Radius(7), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Margin(0, 0, 2, 0)).
		Style(colorMotion()).
		Style(
			s.Background(s.Transparent),
			s.When(isActive,
				s.Background(wood.Alpha(0.12)),
				s.Hover(s.Background(wood.Alpha(0.16))),
				s.Pressed(s.Background(wood.Alpha(0.20))),
			),
			s.When(isInactive,
				s.Hover(s.Background(s.LightDark(s.RGBA(15, 23, 42, 0.045), s.RGBA(255, 255, 255, 0.05)))),
				s.Pressed(s.Background(s.Palette.SurfacePressed)),
			),
		)
	row.OnClick(a.openAnnual).Children(func() {
		ui.Icon(iconTreeRings).Style(s.Width(16), s.Height(16), s.TextColor(wood), s.NoShrink(true))
		ui.Text(tr("我的编程年轮")).Style(
			s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text),
			s.SingleLine(true), s.MinWidth(0), s.Grow(1),
			s.When(isActive, s.FontWeight(600), s.TextColor(wood)),
		)
	})
}

func (a *app) collectAnnualPaths() []string {
	var paths []string
	for _, t := range a.tabs {
		if t.path != "" && !isDockerRepoPath(t.path) {
			paths = append(paths, t.path)
		}
	}
	return paths
}

func (a *app) openAnnual() {
	v := &a.annual
	a.leaveBoard()
	a.showHome = false
	v.open = true
	paths := a.collectAnnualPaths()
	targetYear := v.year
	if targetYear == 0 {
		targetYear = time.Now().Year()
	}
	sameScope := v.loadedYear == targetYear && slices.Equal(v.loadedPaths, paths)
	heads := a.currentAnnualHeads(paths)
	sameHeads := sameAnnualHeads(v.loadedHeads, heads)
	v.paths = paths
	if sameScope && sameHeads && !v.busy && len(v.paths) > 0 {
		if v.path != "" && !slices.Contains(v.paths, v.path) {
			v.path = ""
			v.filter(0)
		}
		a.updateWindowPage()
		// Revalidate refs and Git identity in the background so closed repos,
		// deleted/added branches, or identity changes never stay silently stale.
		wantFP := v.loadedFingerprint
		wantGen := v.gen
		checkPaths := slices.Clone(paths)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			fp := annualScopeFingerprint(ctx, checkPaths)
			a.post(func() {
				if a.closed || !v.open || v.busy || v.gen != wantGen || v.loadedYear != targetYear || !slices.Equal(v.loadedPaths, checkPaths) {
					return
				}
				if fp != wantFP {
					a.loadAnnual(targetYear)
				}
			})
		}()
		return
	}
	v.path = ""
	a.loadAnnual(targetYear)
}

func annualScopeFingerprint(ctx context.Context, paths []string) string {
	unique := uniqueAnnualPaths(paths)
	var b strings.Builder
	for _, p := range unique {
		b.WriteString(p)
		b.WriteByte('\x00')
		if out, err := runGit(ctx, p, "--no-optional-locks", "config", "--get", "user.email"); err == nil {
			b.WriteString(strings.TrimSpace(strings.ToLower(string(out))))
		}
		b.WriteByte('\x00')
		if out, err := runGit(ctx, p, "--no-optional-locks", "rev-parse", "--verify", "HEAD"); err == nil {
			b.WriteString(strings.TrimSpace(string(out)))
		}
		b.WriteByte('\x00')
		if out, err := runGit(ctx, p, "--no-optional-locks", "for-each-ref", "--format=%(objectname) %(refname)"); err == nil {
			b.Write(out)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (a *app) currentAnnualHeads(paths []string) map[string][20]byte {
	out := make(map[string][20]byte, len(paths))
	for _, p := range paths {
		if tab := a.tabByPath(p); tab != nil && tab.loaded {
			out[p] = tab.head
		}
	}
	return out
}

func sameAnnualHeads(a, b map[string][20]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func (a *app) loadAnnual(year int) {
	v := &a.annual
	if v.cancel != nil {
		v.cancel()
	}
	v.paths = a.collectAnnualPaths()
	if v.path != "" && !slices.Contains(v.paths, v.path) {
		v.path = ""
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	v.year = year
	v.busy = len(v.paths) > 0
	v.deltasPending = false
	v.gen++
	paths := slices.Clone(v.paths)
	// Seed cache from disk on first load (off the render path inside the goroutine if empty).
	cacheLoaded := v.cacheLoaded
	known := make(map[[20]byte]lineDelta, len(v.diskCache)+len(v.data.cache))
	for h, d := range v.diskCache {
		known[h] = d
	}
	for h, d := range v.data.cache {
		known[h] = d
	}
	a.updateWindowPage()
	if len(paths) == 0 {
		v.loadedYear = year
		v.loadedPaths = nil
		v.data = annualData{}
		v.stats = annualStats{}
		return
	}
	go func() {
		if !cacheLoaded {
			disk := loadAnnualDeltaCache()
			for h, d := range disk {
				if _, exists := known[h]; !exists {
					known[h] = d
				}
			}
		}
		fp := annualScopeFingerprint(ctx, paths)
		scanAnnualProgressive(ctx, paths, year, known,
			func(data annualData, deltasPending bool) {
				a.post(func() {
					if ctx.Err() != nil || a.closed {
						return
					}
					v.cacheLoaded = true
					if v.diskCache == nil {
						v.diskCache = make(map[[20]byte]lineDelta, len(known))
					}
					for h, d := range known {
						if _, exists := v.diskCache[h]; !exists {
							v.diskCache[h] = d
						}
					}
					v.busy = false
					v.deltasPending = deltasPending
					v.loadedYear = year
					v.loadedPaths = slices.Clone(paths)
					v.loadedHeads = a.currentAnnualHeads(paths)
					v.loadedFingerprint = fp
					v.data = data
					v.filter(0)
					a.updateWindowPage()
				})
			},
			func(changes map[[20]byte]lineDelta, errMsg string) {
				a.post(func() {
					if ctx.Err() != nil || a.closed {
						return
					}
					if errMsg != "" {
						v.data.errors = append(v.data.errors, errMsg)
						v.gen++
						a.updateWindowPage()
						return
					}
					v.applyDeltas(changes)
					a.updateWindowPage()
				})
			},
			func(allDeltas map[[20]byte]lineDelta) {
				if len(allDeltas) > 0 {
					mergeSaveAnnualDeltaCache(allDeltas)
				}
				a.post(func() {
					if len(allDeltas) > 0 {
						if v.diskCache == nil {
							v.diskCache = make(map[[20]byte]lineDelta, len(allDeltas))
						}
						for h, d := range allDeltas {
							v.diskCache[h] = d
						}
					}
					if ctx.Err() != nil || a.closed {
						return
					}
					v.deltasPending = false
					v.gen++
					a.updateWindowPage()
				})
			},
		)
	}()
}

func (a *app) exportAnnualCard() {
	v := &a.annual
	card := buildAnnualShareCard(v.data, v.path, v.all, v.year, v.month)
	outDir := ""
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		downloads := filepath.Join(home, "Downloads")
		if info, statErr := os.Stat(downloads); statErr == nil && info.IsDir() {
			outDir = downloads
		} else {
			outDir = home
		}
	}
	if outDir == "" {
		outDir = os.TempDir()
	}
	outPath, err := exportAnnualSharePNG(outDir, card)
	if err != nil {
		a.setBanner(tr("导出年轮卡片失败: ")+err.Error(), "")
		return
	}
	a.pendingToast = fmt.Sprintf(tr("已导出脱敏卡片 %s（%s）"), filepath.Base(outPath), card.scopeLabel())
}

func (a *app) annualChromeToolbar(padR, rightPadL, rightW float32) {
	v := &a.annual
	ui.Row().Key("annual-chrome-toolbar").Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Padding(0, padR, 0, rightPadL),
		s.Gap(8), s.Align(s.Center),
	).Children(func() {
		a.annualFilterBar()
		ui.Box().Style(s.Grow(1), s.MinWidth(4))
		if v.month != 0 {
			ui.Button(tr("全年")).Key("annual-reset").Style(s.Height(28), s.Padding(0, 10), s.NoShrink(true)).OnClick(func() {
				v.filter(0)
				a.updateWindowPage()
			})
		}
		canExport := !v.busy && slices.Max(v.stats.months[:]) > 0
		ui.Button(tr("导出脱敏卡片")).Key("annual-export-card").Disabled(!canExport).
			Style(s.Height(28), s.Padding(0, 10), s.NoShrink(true)).OnClick(a.exportAnnualCard)
		ui.Button(tr("刷新")).Key("annual-refresh").Disabled(v.busy || len(v.paths) == 0).
			Style(s.Height(28), s.Padding(0, 10), s.NoShrink(true)).OnClick(func() { a.loadAnnual(v.year) })
	})
}

func (a *app) annualContentState() annualScreenState {
	state := a.annual.screen.Get()
	state.expandAgents, state.expandModels = false, false
	return state
}

func (a *app) annualScreen() {
	c := ui.Current()
	v := &a.annual
	if v.screen == nil {
		v.screen = ui.NewSignal(a.annualScreenSnapshot())
	}
	t := c.Theme()
	canvasBg := paletteForTheme(t).canvasBg

	body := func() {
		ui.Column().Key("annual-workspace").Style(
			s.Grow(1), s.MinWidth(0), s.MinHeight(0),
			s.Background(canvasBg),
			s.BorderColor(s.Palette.Border.Alpha(0.65)),
			s.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			ui.DynamicOn(func() string { return a.workspaceView.Get().banner }, func(string) {
				a.globalAlertBanner(nil)
			})
			ui.DynamicOn(a.annualContentState, func(annualScreenState) {
				if len(v.paths) == 0 {
					ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() {
						ui.Text(tr("请先打开一个本地仓库。")).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(14))
					})
					return
				}
				if v.busy {
					ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() {
						uikit.BusyRow("annual-progress", tr("正在统计提交…"), "")
					})
					return
				}
				ui.ScrollView().Key("annual-scroll").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(20, 24, 28, 24)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.MaxWidth(1120), s.Gap(14)).Children(func() {
							for _, msg := range v.data.errors {
								ui.Text(msg).Style(s.TextColor(s.Palette.Danger), s.FontSize(12), s.SingleLine(true)).Tooltip(msg)
							}
							if !v.all && len(v.data.emails) == 0 {
								ui.Text(tr("未读取到 Git 邮箱，可切换至全部作者。")).Style(s.TextColor(s.Palette.TextMuted))
								return
							}
							if slices.Max(v.stats.months[:]) == 0 {
								ui.Text(tr("当前范围内没有提交。")).Style(s.TextColor(s.Palette.TextMuted))
								return
							}
							v.summary()
							a.annualRows()
						})
					})
				})
			})
		})
	}
	body()
}

func (a *app) annualFilterBar() {
	v := &a.annual
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		// Grouped year stepper pill.
		ui.Row().Style(
			s.Align(s.Center), s.Gap(0), s.Radius(8), s.NoShrink(true),
			s.Background(s.Palette.Surface.Alpha(0.65)),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.65)),
			s.Padding(1, 2), s.Height(28),
		).Children(func() {
			prev := ui.ButtonBase().Key("annual-prev").Label(tr("上一年")).Disabled(v.year <= 1970).
				Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
				OnClick(func() { a.loadAnnual(v.year - 1) })
			prev.Children(func() {
				ui.Text("‹").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
			})
			ui.Text(strconv.Itoa(v.year)).Style(s.FontWeight(600), s.FontSize(13.5), s.FontFeatures("tnum"), s.Padding(0, 8))
			next := ui.ButtonBase().Key("annual-next").Label(tr("下一年")).Disabled(v.year >= time.Now().Year()).
				Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
				OnClick(func() { a.loadAnnual(v.year + 1) })
			next.Children(func() {
				ui.Text("›").Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
			})
		})

		authors := tr("仅本人")
		if v.all {
			authors = tr("全部作者")
		}
		authorBtn := ui.Button(authors).Key("annual-author").Tooltip(tr("按已打开仓库的 Git 邮箱匹配本人")).Style(s.NoShrink(true), s.Height(28), s.Padding(0, 10)).OnClick(func() {
			v.all = !v.all
			v.filter(0)
			a.updateWindowPage()
		})
		if v.all {
			authorBtn.Style(s.Background(s.Palette.Accent.Alpha(0.12)), s.BorderColor(s.Palette.Accent.Alpha(0.35)))
		}

		if len(v.paths) > 0 {
			options := annualRepoLabels(v.paths)
			idx := slices.Index(v.paths, v.path) + 1
			selected := ui.NewSignal(options[idx])
			sel := ui.Select(selected, options).Key("annual-repo").Style(s.Width(220), s.MinWidth(140), s.MaxWidth(280), s.Height(28))
			if v.path != "" {
				sel.Tooltip(v.path)
			}
			sel.OnChange(func() {
				i := slices.Index(options, selected.Peek())
				v.path = ""
				if i > 0 {
					v.path = v.paths[i-1]
				}
				v.filter(0)
				a.updateWindowPage()
			})
		}
	})
}

func annualKpiCard(label string, body func()) {
	ui.Column().Style(
		s.Grow(1), s.Basis(0), s.MinWidth(0),
		s.Padding(9, 11), s.Gap(4), s.Radius(8),
		s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.5)),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		body()
	})
}

func annualLegendCell(label string, value int, dot s.Color, muted bool) {
	fg := s.Palette.Text
	if muted {
		fg = s.Palette.TextMuted
	}
	ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
		dotAlpha := float32(1)
		if muted {
			dotAlpha = 0.55
		}
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(dot.Alpha(dotAlpha)), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true)).Tooltip(label)
		ui.Text(formatGroupedInt(value)).Style(s.FontSize(12.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(fg), s.NoShrink(true))
	})
}

func (v *annualView) summary() {
	th := ui.Current().Theme()
	colors := annualPalette(th)
	wood := woodColor(th)
	st := &v.stats
	n := len(st.rows)
	recorded := n - st.human - st.unknown - st.detected
	ai := recorded + st.detected

	// Hero card: concentric rings on the left, structured KPIs + attribution on the right.
	annualCard(ui.Row()).Style(
		s.Width(s.Fill), s.Gap(22), s.Padding(16, 18), s.Align(s.Center),
	).Children(func() {
		ui.Column().Style(s.Width(312), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			v.drawRings(colors, wood)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(func() {
			// Primary headline figure.
			ui.Row().Style(s.Align(s.End), s.Gap(8)).Children(func() {
				ui.Text(formatGroupedInt(n)).Style(s.FontSize(34), s.FontWeight(600), s.FontFeatures("tnum"), s.LineHeight(1.0))
				ui.Text(tr("次提交")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(0, 0, 4, 0))
				if v.month > 0 {
					ui.Row().Style(
						s.Padding(2, 8), s.Radius(999), s.Margin(0, 0, 4, 4),
						s.Background(wood.Alpha(0.14)),
						s.BorderWidth(1), s.BorderColor(wood.Alpha(0.28)),
					).Children(func() {
						ui.Text(fmt.Sprintf(tr("%d 月"), v.month)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(wood))
					})
				}
			})

			// 2x2 KPI grid.
			ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
				annualKpiCard(tr("活跃天数"), func() {
					ui.Text(fmt.Sprintf(tr("%d 天"), st.active)).Style(s.FontSize(15), s.FontWeight(600), s.FontFeatures("tnum"))
				})
				annualKpiCard(tr("最长连续"), func() {
					ui.Text(fmt.Sprintf(tr("%d 天"), st.longest)).Style(s.FontSize(15), s.FontWeight(600), s.FontFeatures("tnum"))
				})
			})
			ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
				annualKpiCard(tr("最活跃时段"), func() {
					peak := "—"
					if n > 0 {
						h := slices.Index(st.hours[:], slices.Max(st.hours[:]))
						peak = fmt.Sprintf("%02d:00 – %02d:00", h, (h+1)%24)
					}
					ui.Text(peak).Style(s.FontSize(15), s.FontWeight(600), s.FontFeatures("tnum"), s.SingleLine(true))
				})
				annualKpiCard(tr("代码行"), func() {
					if v.deltasPending && st.added == 0 && st.deleted == 0 {
						ui.Text("…").Style(s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						return
					}
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("+"+formatGroupedInt(st.added)).Style(s.FontSize(13.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(s.Palette.Success), s.SingleLine(true))
						ui.Text("−"+formatGroupedInt(st.deleted)).Style(s.FontSize(13.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(s.Palette.Danger), s.SingleLine(true))
						if v.deltasPending {
							ui.Text("…").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
						}
					})
				})
			})

			if n == 0 {
				return
			}

			// Attribution breakdown card.
			ui.Column().Style(
				s.Width(s.Fill), s.Padding(10, 12), s.Gap(9), s.Radius(8),
				s.Background(s.Palette.Background),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.5)),
			).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(tr("AI 参与")).Style(s.FontSize(12.5), s.FontWeight(600), s.Grow(1))
					ui.Text(fmt.Sprintf("%s · %.1f%%", formatGroupedInt(ai), 100*float64(ai)/float64(n))).
						Style(s.FontSize(12.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(colors[0]))
					// Only show attributed rate when human commits make it distinct from AI share.
					if st.human > 0 {
						ui.Text(fmt.Sprintf("· %s %.1f%%", tr("已归因"), 100*float64(n-st.unknown)/float64(n))).
							Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
					}
				})
				ui.Row().Style(s.Height(8), s.Width(s.Fill), s.Gap(2), s.Radius(4), s.Overflow(s.Clip)).Children(func() {
					segments := []struct {
						count int
						color s.Color
					}{
						{recorded, colors[0]},
						{st.detected, colors[1]},
						{st.human, colors[2]},
						{st.unknown, colors[3].Alpha(0.45)},
					}
					for _, seg := range segments {
						if seg.count > 0 {
							ui.Box().Style(s.Grow(float32(seg.count)), s.Height(8), s.Radius(3), s.Background(seg.color))
						}
					}
				})
				ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
					ui.Row().Style(s.Gap(16), s.Width(s.Fill)).Children(func() {
						annualLegendCell(tr("已记录 AI"), recorded, colors[0], false)
						annualLegendCell(tr("自动识别 AI"), st.detected, colors[1], false)
					})
					ui.Row().Style(s.Gap(16), s.Width(s.Fill)).Children(func() {
						annualLegendCell(tr("人工声明"), st.human, colors[2], false)
						annualLegendCell(tr("来源未知"), st.unknown, colors[3], true)
					})
				})
			})
		})
	})

	// Monthly rhythm bar selector.
	v.monthRhythmBar(colors, wood)

	// Balanced Agent & Model distribution cards.
	if len(st.agents) > 0 || len(st.models) > 0 {
		ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
			if len(st.agents) > 0 {
				ui.DynamicOn(func() bool { return v.screen.Get().expandAgents }, func(bool) { v.rankCard("agents", tr("Agent 分布"), st.agents, colors[0], &v.expandAgents) })
			}
			if len(st.models) > 0 {
				ui.DynamicOn(func() bool { return v.screen.Get().expandModels }, func(bool) { v.rankCard("models", tr("模型分布"), st.models, colors[1], &v.expandModels) })
			}
		})
	}
}

func (v *annualView) monthRhythmBar(colors [4]s.Color, wood s.Color) {
	st := &v.stats
	peakMonth := slices.Max(st.months[:])
	annualCard(ui.Row()).Style(s.Width(s.Fill), s.Padding(10, 10, 8, 10), s.Gap(4)).Children(func() {
		for i, count := range st.months {
			m := i + 1
			selected := v.month == m
			dimmed := v.month != 0 && !selected
			bg := s.Transparent
			border := s.Transparent
			if selected {
				bg = wood.Alpha(0.14)
				border = wood.Alpha(0.45)
			}
			tip := fmt.Sprintf(tr("%d 月 · %d 次提交"), m, count)
			btn := ui.ButtonBase().Key(fmt.Sprintf("annual-month-%d", m)).
				Label(strconv.Itoa(m)).
				Tooltip(tip).
				Disabled(count == 0).
				Style(
					s.Grow(1), s.Basis(0), s.MinWidth(0),
					s.Padding(6, 2, 5, 2), s.Radius(7),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
					s.Cursor(s.CursorPointer),
					colorMotion(),
				).OnClick(func() { v.filter(m) })
			if selected {
				btn.Style(
					s.Hover(s.Background(wood.Alpha(0.18))),
					s.Pressed(s.Background(wood.Alpha(0.22))),
				)
			} else {
				btn.Style(
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
				)
			}
			btn.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Gap(5)).Children(func() {
					const maxBarH = float32(34)
					barH := float32(2)
					if count > 0 && peakMonth > 0 {
						barH = max(4, maxBarH*float32(count)/float32(peakMonth))
					}
					// Compute attribution split inside this month's mini bar.
					var mRec, mDet, mHum, mUnk int
					for _, day := range st.calendar[i] {
						mRec += day[prov.Recorded]
						mDet += day[prov.Detected]
						mHum += day[prov.Human]
						mUnk += day[prov.Unknown]
					}
					ui.Column().Style(s.Width(s.Fill), s.Height(maxBarH), s.Align(s.Center), s.Justify(s.End)).Children(func() {
						if count == 0 {
							ui.Box().Style(s.Width(20), s.Height(2), s.Radius(1), s.Background(s.Palette.Border.Alpha(0.65)))
							return
						}
						alpha := float32(1)
						if dimmed {
							alpha = 0.35
						}
						ui.Column().Style(s.Width(24), s.Height(barH), s.Radius(4), s.Overflow(s.Clip), s.Gap(0)).Children(func() {
							segs := []struct {
								n int
								c s.Color
							}{
								{mRec, colors[0].Alpha(alpha)},
								{mDet, colors[1].Alpha(alpha)},
								{mHum, colors[2].Alpha(alpha)},
								{mUnk, colors[3].Alpha(0.5 * alpha)},
							}
							for _, seg := range segs {
								if seg.n > 0 {
									ui.Box().Style(s.Grow(float32(seg.n)), s.Width(s.Fill), s.Background(seg.c))
								}
							}
						})
					})
					numColor := s.Palette.TextMuted
					numWeight := 500
					if selected {
						numColor = wood
						numWeight = 700
					} else if count == 0 {
						numColor = s.Palette.TextMuted
					}
					ui.Text(strconv.Itoa(m)).Style(s.FontSize(12), s.FontWeight(numWeight), s.FontFeatures("tnum"), s.TextColor(numColor))
				})
			})
		}
	})
}

func (v *annualView) rankCard(key, title string, counts map[string]int, accent s.Color, expanded *bool) {
	const limit = 6
	names := make([]string, 0, len(counts))
	for k := range counts {
		names = append(names, k)
	}
	slices.Sort(names)
	slices.SortStableFunc(names, func(a, b string) int { return counts[b] - counts[a] })
	maxCount := counts[names[0]]
	shown := names
	hasMore := len(names) > limit
	if hasMore && !*expanded {
		shown = names[:limit]
	}

	annualCard(ui.Column()).Key("annual-rank-"+key).Style(
		s.Grow(1), s.MinWidth(0), s.Basis(0),
		s.Padding(12, 14), s.Gap(6),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Margin(0, 0, 2, 0)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.Grow(1))
			if hasMore {
				toggleLabel := fmt.Sprintf(tr("展开全部 (%d)"), len(names))
				if *expanded {
					toggleLabel = tr("收起")
				}
				ui.ButtonBase().Key("annual-toggle-"+key).Label(toggleLabel).
					Style(s.Padding(2, 6), s.Radius(5), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover))).
					OnClick(func() { *expanded = !*expanded }).
					Children(func() {
						ui.Text(toggleLabel).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
			}
		})
		for _, name := range shown {
			n := counts[name]
			pct := float32(100) * float32(n) / float32(max(1, maxCount))
			ui.Row().Style(
				s.Width(s.Fill), s.Height(24), s.Padding(0, 8), s.Radius(5),
				s.Align(s.Center), s.Gap(8), s.Overflow(s.Clip),
			).Children(func() {
				ui.Box().Style(
					s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
					s.Width(s.Percent(max(2, pct))),
					s.Radius(5),
					s.Background(accent.Alpha(0.13)),
				)
				ui.Text(name).Style(s.FontSize(12.5), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(name)
				ui.Text(formatGroupedInt(n)).Style(s.FontSize(12.5), s.FontWeight(600), s.FontFeatures("tnum"), s.NoShrink(true))
			})
		}
	})
}

func (a *app) annualRows() {
	v := &a.annual
	rows := v.stats.rows
	const size = 10
	if len(rows) == 0 {
		return
	}
	colors := annualPalette(ui.Current().Theme())
	start := v.page * size
	pageRows := rows[start:min(start+size, len(rows))]
	totalPages := (len(rows) + size - 1) / size

	annualCard(ui.Column()).Key("annual-commits").Style(s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 14), s.Align(s.Center),
			s.BorderColor(s.Palette.Border.Alpha(0.45)), s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			ui.Text(tr("提交记录")).Style(s.FontSize(13), s.FontWeight(600), s.Grow(1))
			if totalPages > 1 {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Button(tr("上一页")).Key("annual-back").Disabled(start == 0).Style(s.Height(24), s.Padding(0, 8), s.FontSize(12)).OnClick(func() { v.page--; v.gen++ })
					ui.Textf("%d / %d", v.page+1, totalPages).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
					ui.Button(tr("下一页")).Key("annual-more").Disabled(start+size >= len(rows)).Style(s.Height(24), s.Padding(0, 8), s.FontSize(12)).OnClick(func() { v.page++; v.gen++ })
				})
			}
		})
		for i, c := range pageRows {
			src := c.origin.Source()
			source := c.origin.Description()
			if source == "" {
				source = tr("来源未知")
			}
			dateStr := c.at.Format("01-02")
			hashStr := shortHash(c.hash)
			tip := filepath.Base(c.path) + " · " + dateStr + " " + hashStr + " " + c.subject + "\n" + source
			row := ui.ButtonBase().Key("annual-"+hashHex(c.hash)).
				Label(c.subject).
				Tooltip(tip).
				Style(
					s.Width(s.Fill), s.Padding(8, 14), s.Gap(10), s.Align(s.Center),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
				).OnClick(func() {
				a.leaveAnnual()
				a.openRoot(c.path)
				if tab := a.activeTab(); tab != nil {
					tab.sourceMode = false
					if a.isReviewMode(tab) {
						a.exitReviewMode(tab)
					}
					a.locateCommitInGraph(tab, c.hash)
					a.updateWindowPage()
				}
			})
			if i > 0 {
				row.Style(s.BorderColor(s.Palette.Border.Alpha(0.32)), s.BorderWidth(1, 0, 0, 0))
			}
			row.Children(func() {
				ui.Text(dateStr).Style(s.Width(42), s.NoShrink(true), s.Font(currentMonoFont()), s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
				ui.Text(hashStr).Style(s.Width(60), s.NoShrink(true), s.Font(currentMonoFont()), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Text(c.subject).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(12.5))
				dotCol := annualSourceColor(src, colors)
				dotAlpha := float32(1)
				labelCol := s.Palette.TextMuted
				if src == prov.Unknown {
					dotAlpha = 0.65
					labelCol = s.Palette.TextMuted
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(5), s.MaxWidth(s.Percent(34)), s.NoShrink(true)).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(dotCol.Alpha(dotAlpha)), s.NoShrink(true))
					ui.Text(source).Style(s.FontSize(12), s.TextColor(labelCol), s.SingleLine(true), s.MinWidth(0))
				})
			})
		}
	})
}

// Each month is one gently organic concentric growth ring.
// Use the same polar transform for drawing and pointer picking.
func ringScale(theta float64) float64 {
	return 1 + .008*math.Sin(3*theta+.4) + .005*math.Sin(5*theta-.3)
}

func (v *annualView) drawRings(colors [4]s.Color, wood s.Color) {
	st := &v.stats
	year, month := v.year, v.month
	hover := ui.NewSignal(0)
	maxDay := 1
	for _, cal := range st.calendar {
		for _, counts := range cal {
			sum := 0
			for _, n := range counts {
				sum += n
			}
			if sum > maxDay {
				maxDay = sum
			}
		}
	}
	peakDay := math.Log1p(float64(maxDay))
	if peakDay <= 0 {
		peakDay = 1
	}

	ringGeometry := func(r ui.Rect) (cx, cy, innerR, step float64) {
		cx, cy = float64(r.X+r.W/2), float64(r.Y+r.H/2)
		maxR := float64(min(r.W, r.H))/2 - 12
		innerR = maxR * 0.24
		step = (maxR - innerR) / 12.6
		return
	}

	box := ui.Box().Key("annual-rings").Style(s.Width(296), s.Height(296), s.Cursor(s.CursorPointer))
	pick := func(x, y float32) int {
		r := box.Bounds()
		if r.W <= 0 || r.H <= 0 {
			return 0
		}
		_, _, innerR, step := ringGeometry(ui.Rect{W: r.W, H: r.H})
		dx, dy := float64(x-r.W/2), float64(y-r.H/2)
		dist := math.Hypot(dx, dy) / ringScale(math.Atan2(dy, dx))
		m := int(math.Round((dist-innerR)/step + 0.15))
		if m < 1 || m > 12 || st.months[m-1] == 0 {
			return 0
		}
		return m
	}
	box.OnPointerMove(func(x, y float32) { hover.Set(pick(x, y)) }).OnHover(func(in bool) {
		if !in {
			hover.Set(0)
		}
	}).OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 {
			if m := pick(ev.X, ev.Y); m > 0 {
				v.filter(m)
			}
		}
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, innerR, step := ringGeometry(r)
		maxR := innerR + step*12.6
		hovered := hover.Get()

		// Subtle radial cardinal hairlines (top = day 1, clockwise).
		for _, angle := range []float64{-math.Pi / 2, 0, math.Pi / 2, math.Pi} {
			var tick ui.Path
			cosA, sinA := math.Cos(angle), math.Sin(angle)
			tick.MoveTo(float32(cx+(innerR+2)*cosA), float32(cy+(innerR+2)*sinA))
			tick.LineTo(float32(cx+(maxR+3)*cosA), float32(cy+(maxR+3)*sinA))
			p.StrokePath(&tick, 0.75, wood.Alpha(0.09))
		}

		// Warm pith core.
		var pith ui.Path
		pith.Circle(float32(cx), float32(cy), float32(innerR-2))
		p.FillPathRadialGradient(&pith, ui.RadialGradient{
			Stops: []ui.GradientStop{
				{Color: wood.Alpha(0.16), At: 0},
				{Color: wood.Alpha(0.03), At: 1},
			},
			Center: ui.Point{X: 0.5, Y: 0.45},
			Radius: float32(innerR - 2),
			Oklab:  true,
		})
		p.StrokePath(&pith, 1, wood.Alpha(0.24))

		// 12 concentric monthly rings.
		for i, count := range st.months {
			m := i + 1
			radius := innerR + step*(float64(i)+0.85)
			var track ui.Path
			const steps = 180
			for j := 0; j <= steps; j++ {
				theta := float64(j) * 2 * math.Pi / steps
				d := radius * ringScale(theta)
				x, y := float32(cx+d*math.Cos(theta)), float32(cy+d*math.Sin(theta))
				if j == 0 {
					track.MoveTo(x, y)
				} else {
					track.LineTo(x, y)
				}
			}
			track.Close()

			focused := (hovered > 0 && hovered == m) || (hovered == 0 && month == m)
			dimmed := (hovered > 0 && hovered != m) || (hovered == 0 && month != 0 && month != m)

			trackAlpha := float32(0.16)
			trackW := float32(max(1.0, step*0.14))
			if focused {
				trackAlpha = 0.38
				trackW = float32(max(1.4, step*0.20))
			} else if dimmed {
				trackAlpha = 0.08
			}
			p.StrokePath(&track, trackW, wood.Alpha(trackAlpha))
			if count == 0 {
				continue
			}

			arcAlpha := float32(1)
			if dimmed {
				arcAlpha = 0.25
			}
			days := time.Date(year, time.Month(i+2), 0, 0, 0, 0, 0, time.UTC).Day()
			arc := 2 * math.Pi / float64(days)
			for day, counts := range st.calendar[i] {
				total := 0
				for _, n := range counts {
					total += n
				}
				if total == 0 {
					continue
				}
				intensity := math.Log1p(float64(total)) / peakDay
				baseW := float32(step * (0.34 + 0.28*intensity))
				if focused {
					baseW = float32(min(step*0.72, float64(baseW)+1.0))
				}
				start := float64(day)*arc - math.Pi/2
				// Count distinct attribution kinds on this day to choose clean caps.
				kinds := 0
				for _, source := range []prov.Source{prov.Recorded, prov.Detected, prov.Human, prov.Unknown} {
					if counts[source] > 0 {
						kinds++
					}
				}
				capStyle := ui.RoundCap
				if kinds > 1 {
					capStyle = ui.ButtCap
				}
				for index, source := range []prov.Source{prov.Recorded, prov.Detected, prov.Human, prov.Unknown} {
					n := counts[source]
					if n == 0 {
						continue
					}
					segLen := arc * float64(n) / float64(total)
					var mark ui.Path
					mark.Cap(capStyle)
					const segSteps = 8
					for j := 0; j <= segSteps; j++ {
						theta := start + segLen*float64(j)/segSteps
						d := radius * ringScale(theta)
						x, y := float32(cx+d*math.Cos(theta)), float32(cy+d*math.Sin(theta))
						if j == 0 {
							mark.MoveTo(x, y)
						} else {
							mark.LineTo(x, y)
						}
					}
					strokeW := baseW
					col := colors[index]
					if source == prov.Unknown {
						strokeW = float32(max(1.8, float64(baseW)*0.68))
						col = col.Alpha(0.52 * arcAlpha)
					} else {
						col = col.Alpha(arcAlpha)
					}
					p.StrokePath(&mark, strokeW, col)
					start += segLen
				}
			}
		}
	})
	box.Children(func() {
		ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(func() string {
				if m := hover.Get(); m > 0 {
					return fmt.Sprintf(tr("%d 月"), m)
				}
				if v.month > 0 {
					return fmt.Sprintf(tr("%d 月"), v.month)
				}
				return strconv.Itoa(v.year)
			}).Style(s.FontSize(13.5), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(wood))
		})
	})

	ui.Row().Style(
		s.Padding(2, 10), s.Radius(999),
		s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.45)),
	).Children(func() {
		ui.Text(func() string {
			if m := hover.Get(); m > 0 {
				return fmt.Sprintf(tr("%d 月 · %d 次提交"), m, st.months[m-1])
			}
			if v.month > 0 {
				return fmt.Sprintf(tr("%d 月 · %d 次提交"), v.month, st.months[v.month-1])
			}
			return tr("1 月 → 12 月")
		}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
	})
}
