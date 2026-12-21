package app

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	prov "github.com/2fa0/xylring/internal/provenance"
	"github.com/2fa0/xylring/internal/uikit"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type annualView struct {
	open, busy, all        bool
	year, month, gen, page int
	paths                  []string
	path                   string
	cancel                 context.CancelFunc
	data                   annualData
	stats                  annualStats
}

func (v *annualView) close() {
	if v.cancel != nil {
		v.cancel()
	}
	*v = annualView{gen: v.gen + 1, data: annualData{cache: v.data.cache}}
}

func (v *annualView) filter(month int) {
	v.month = month
	v.page = 0
	v.stats = v.data.summarize(v.path, v.all, month)
	v.gen++
}

func (a *app) annualButton() {
	ui.ButtonBase().Key("annual-open").Label(tr("我的编程年轮")).Style(s.Width(s.Fill), s.Padding(9, 12), s.Gap(9), s.Radius(8), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Margin(0, 0, 6, 0), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(.55)), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(a.openAnnual).Children(func() {
		ui.Icon(iconTreeRings).Style(s.Width(16), s.Height(16), s.TextColor(woodColor(ui.Current().Theme())))
		ui.Text(tr("我的编程年轮")).Style(s.FontSize(13.5), s.SingleLine(true), s.MinWidth(0))
	})
}

func (a *app) openAnnual() {
	v := &a.annual
	v.close()
	v.open = true
	for _, t := range a.tabs {
		if t.path != "" && !isDockerRepoPath(t.path) {
			v.paths = append(v.paths, t.path)
		}
	}
	a.loadAnnual(time.Now().Year())
}

func (a *app) loadAnnual(year int) {
	v := &a.annual
	if v.cancel != nil {
		v.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	v.year = year
	v.busy = true
	v.gen++
	paths, cache := v.paths, v.data.cache
	a.updateWindowPage()
	go func() {
		data := scanAnnual(ctx, paths, year, cache)
		a.post(func() {
			if ctx.Err() != nil || a.closed {
				return
			}
			v.busy = false
			v.data = data
			v.filter(0)
		})
	}()
}

func (a *app) annualModal() {
	v := &a.annual
	a.keyedModal("annual", &v.open, tr("我的编程年轮"), 760, false, func() {
		if len(v.paths) == 0 {
			ui.Text(tr("请先打开一个本地仓库。"))
			return
		}
		if v.busy {
			uikit.BusyRow("annual-progress", tr("正在统计提交…"), "")
			return
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Button("‹").Label(tr("上一年")).Key("annual-prev").Disabled(v.year <= 1970).OnClick(func() { a.loadAnnual(v.year - 1) })
			ui.Text(strconv.Itoa(v.year)).Style(s.FontWeight(600), s.FontSize(17))
			ui.Button("›").Label(tr("下一年")).Key("annual-next").Disabled(v.year >= time.Now().Year()).OnClick(func() { a.loadAnnual(v.year + 1) })
			authors := tr("仅本人")
			if v.all {
				authors = tr("全部作者")
			}
			ui.Button(authors).Key("annual-author").Tooltip(tr("按已打开仓库的 Git 邮箱匹配本人")).OnClick(func() { v.all = !v.all; v.filter(0) })
			options := append([]string{tr("已打开的本地仓库")}, v.paths...)
			selected := ui.NewSignal(options[slices.Index(v.paths, v.path)+1])
			ui.Select(selected, options).Key("annual-repo").Style(s.Grow(1), s.MinWidth(0)).OnChange(func() {
				i := slices.Index(options, selected.Peek())
				v.path = ""
				if i > 0 {
					v.path = v.paths[i-1]
				}
				v.filter(0)
			})
		})
		for _, msg := range v.data.errors {
			ui.Text(msg).Style(s.TextColor(s.Palette.Danger), s.SingleLine(true)).Tooltip(msg)
		}
		if !v.all && len(v.data.emails) == 0 {
			ui.Text(tr("未读取到 Git 邮箱，可切换至全部作者。"))
			return
		}
		if slices.Max(v.stats.months[:]) == 0 {
			ui.Text(tr("当前范围内没有提交。"))
			return
		}
		v.summary()
		a.annualRows()
	}, func() {
		if v.month != 0 {
			ui.Button(tr("全年")).Key("annual-reset").OnClick(func() { v.filter(0) })
		}
		ui.Button(tr("刷新")).Key("annual-refresh").Disabled(v.busy || len(v.paths) == 0).OnClick(func() { a.loadAnnual(v.year) })
	}, v.close)
}

func annualMetric(label, value string, dot ...s.Color) {
	ui.Row().Style(s.Align(s.Center), s.Width(s.Fill), s.Gap(8)).Children(func() {
		if len(dot) > 0 {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(dot[0]))
		}
		ui.Text(label).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(13), s.Grow(1), s.SingleLine(true)).Tooltip(label)
		ui.Text(value).Style(s.FontFeatures("tnum"), s.FontWeight(600), s.FontSize(14))
	})
}

func (v *annualView) summary() {
	st := &v.stats
	n := len(st.rows)
	ai := n - st.human - st.unknown
	ui.Row().Style(s.Gap(20), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.Align(s.Center)).Children(func() {
			v.drawRings()
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.Gap(7)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(strconv.Itoa(n)).Style(s.FontSize(32), s.FontWeight(700))
				ui.Text(tr("次提交")).Style(s.TextColor(s.Palette.TextMuted))
			})
			annualMetric(tr("代码行"), fmt.Sprintf("+%d   −%d", st.added, st.deleted))
			annualMetric(tr("活跃天数"), strconv.Itoa(st.active))
			annualMetric(tr("最长连续天数"), strconv.Itoa(st.longest))
			if n == 0 {
				return
			}
			h := slices.Index(st.hours[:], slices.Max(st.hours[:]))
			annualMetric(tr("最活跃时段"), fmt.Sprintf("%02d:00 – %02d:00", h, (h+1)%24))
			ui.Row().Style(s.Height(6), s.Width(s.Fill), s.Radius(3)).Children(func() {
				for i, count := range []int{ai - st.detected, st.detected, st.human, st.unknown} {
					if count > 0 {
						ui.Box().Style(s.Grow(float32(count)), s.Height(6), s.Background(annualColors[i]))
					}
				}
			})
			annualMetric(tr("AI 参与"), fmt.Sprintf("%d  ·  %.1f%%", ai, 100*float64(ai)/float64(n)))
			annualMetric(tr("已记录的 AI 提交"), strconv.Itoa(ai-st.detected), annualColors[0])
			annualMetric(tr("自动识别的 AI 提交"), strconv.Itoa(st.detected), annualColors[1])
			annualMetric(tr("人工声明"), strconv.Itoa(st.human), annualColors[2])
			annualMetric(tr("来源未知"), strconv.Itoa(st.unknown), annualColors[3])
			annualMetric(tr("溯源覆盖率"), fmt.Sprintf("%.1f%%", 100*float64(n-st.unknown)/float64(n)))
		})
	})
	ui.Row().Style(s.Gap(3)).Children(func() {
		for i, count := range st.months {
			m := i + 1
			btn := ui.Button(strconv.Itoa(m)).Key(fmt.Sprintf("annual-month-%d", m)).Label(fmt.Sprintf(tr("%d 月"), m)).Style(s.Grow(1), s.MinWidth(0), s.Padding(4, 0)).Disabled(count == 0)
			if v.month == m {
				btn.Style(s.Background(s.Palette.Accent.Alpha(.22)))
			}
			btn.OnClick(func() { v.filter(m) })
		}
	})
	ui.Row().Style(s.Gap(24), s.Align(s.Start)).Children(func() {
		annualRank(tr("Agent 分布"), st.agents)
		annualRank(tr("模型分布"), st.models)
	})
}

func annualRank(title string, counts map[string]int) {
	if len(counts) == 0 {
		return
	}
	names := make([]string, 0, len(counts))
	for k := range counts {
		names = append(names, k)
	}
	slices.Sort(names)
	slices.SortStableFunc(names, func(a, b string) int { return counts[b] - counts[a] })
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.Gap(4)).Children(func() {
		ui.Text(title).Style(s.FontWeight(600))
		for _, name := range names {
			annualMetric(name, strconv.Itoa(counts[name]))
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
	start := v.page * size
	for _, c := range rows[start:min(start+size, len(rows))] {
		label := c.at.Format("01-02") + "   " + shortHash(c.hash) + "   " + c.subject
		source := c.origin.Description()
		if source == "" {
			source = tr("来源未知")
		}
		ui.ButtonBase().Key("annual-"+hashHex(c.hash)).Label(label).Tooltip(filepath.Base(c.path)+" · "+label+"\n"+source).Style(s.Width(s.Fill), s.Padding(5, 6), s.Radius(5), s.Gap(8), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
			v.close()
			a.openRoot(c.path)
			if tab := a.activeTab(); tab != nil {
				tab.contentTab = 0
				a.locateCommitInGraph(tab, c.hash)
			}
		}).Children(func() {
			ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.FontSize(13))
			ui.Text(source).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MaxWidth(s.Percent(38)), s.FontSize(12))
		})
	}
	if len(rows) > size {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Button(tr("上一页")).Key("annual-back").Disabled(start == 0).OnClick(func() { v.page--; v.gen++ })
			ui.Textf("%d / %d", v.page+1, (len(rows)+size-1)/size)
			ui.Button(tr("下一页")).Key("annual-more").Disabled(start+size >= len(rows)).OnClick(func() { v.page++; v.gen++ })
		})
	}
}

var annualColors = []s.Color{s.Hex("#188976"), s.Hex("#578BD2"), s.Hex("#C88139"), s.Hex("#89919D")}

// Each month is one growth ring. Use the same polar transform for picking.
func ringScale(theta float64) float64 {
	return 1 + .037*math.Sin(3*theta+.4) + .024*math.Sin(5*theta) + .014*math.Cos(9*theta)
}
func (v *annualView) drawRings() {
	st := &v.stats
	year, month := v.year, v.month
	hover := ui.NewSignal(0)
	box := ui.Box().Key("annual-rings").Style(s.Width(s.Fill), s.Height(280), s.Cursor(s.CursorPointer))
	pick := func(x, y float32) int {
		r := box.Bounds()
		dx, dy := float64(x-r.W/2), float64(y-r.H/2)
		step := float64(min(r.W, r.H)) / 29
		if step <= 0 {
			return 0
		}
		m := int(math.Round(math.Hypot(dx, dy)/ringScale(math.Atan2(dy, dx))/step - 1))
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
		step := float64(min(r.W, r.H)) / 29
		peak := math.Log1p(float64(slices.Max(st.months[:])))
		for i, count := range st.months {
			radius := step * float64(i+2)
			var path ui.Path
			for j := 0; j <= 160; j++ {
				theta := float64(j) * math.Pi / 80
				d := radius * ringScale(theta)
				x, y := r.X+r.W/2+float32(d*math.Cos(theta)), r.Y+r.H/2+float32(d*math.Sin(theta))
				if j == 0 {
					path.MoveTo(x, y)
				} else {
					path.LineTo(x, y)
				}
			}
			width := float32(1 + .48*step*math.Log1p(float64(count))/peak)
			alpha := float32(1)
			if month != 0 && month != i+1 {
				alpha = .35
			}
			p.StrokePath(&path, width, annualColors[3].Alpha(.18*alpha))
			if count == 0 {
				continue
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
				start := float64(day)*arc - math.Pi/2
				for index, source := range []prov.Source{prov.Recorded, prov.Detected, prov.Human, prov.Unknown} {
					n := counts[source]
					if n == 0 {
						continue
					}
					length := arc * float64(n) / float64(total)
					var mark ui.Path
					for j := 0; j <= 6; j++ {
						theta := start + length*float64(j)/6
						d := radius * ringScale(theta)
						x, y := r.X+r.W/2+float32(d*math.Cos(theta)), r.Y+r.H/2+float32(d*math.Sin(theta))
						if j == 0 {
							mark.MoveTo(x, y)
						} else {
							mark.LineTo(x, y)
						}
					}
					p.StrokePath(&mark, min(float32(.8*step), width+float32(math.Log1p(float64(total)))), annualColors[index].Alpha(alpha))
					start += length
				}
			}
		}
	})
	ui.Text(func() string {
		if m := hover.Get(); m > 0 {
			return fmt.Sprintf(tr("%d 月 · %d 次提交"), m, st.months[m-1])
		}
		if v.month > 0 {
			return fmt.Sprintf(tr("%d 月"), v.month)
		}
		return tr("1 月 → 12 月")
	}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
}
