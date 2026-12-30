package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	prov "github.com/2fa0/xylring/internal/provenance"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	annualShareWidth  = 960
	annualShareHeight = 540
	annualShareScale  = 2
)

// annualShareCard is the single redacted data model shared by preview and PNG export.
// By construction it omits repository names, local paths, branches, commit summaries,
// commit hashes, author identities, and custom tool names.
type annualShareCard struct {
	Year          int
	Month         int // 0 means full year
	AllAuthors    bool
	Dark          bool
	TotalCommits  int
	ActiveDays    int
	LongestRun    int
	RecordedCount int
	DetectedCnt   int
	HumanCount    int
	UnknownCount  int
	AICount       int
	AddedLines    int
	DeletedLines  int
	Months        [12]int
	Calendar      [12][31][4]int
}

func buildAnnualShareCard(d annualData, path string, allAuthors bool, year, month int) annualShareCard {
	st := d.summarize(path, allAuthors, month)
	total := len(st.rows)
	recorded := max(0, total-st.human-st.unknown-st.detected)
	ai := recorded + st.detected
	return annualShareCard{
		Year:          year,
		Month:         month,
		AllAuthors:    allAuthors,
		TotalCommits:  total,
		ActiveDays:    st.active,
		LongestRun:    st.longest,
		RecordedCount: recorded,
		DetectedCnt:   st.detected,
		HumanCount:    st.human,
		UnknownCount:  st.unknown,
		AICount:       ai,
		AddedLines:    st.added,
		DeletedLines:  st.deleted,
		Months:        st.months,
		Calendar:      st.calendar,
	}
}

func annualShareFileName(card annualShareCard) string {
	if card.Month >= 1 && card.Month <= 12 {
		return fmt.Sprintf("xylring-annual-%04d-%02d.png", card.Year, card.Month)
	}
	return fmt.Sprintf("xylring-annual-%04d.png", card.Year)
}

func (c annualShareCard) scopeLabel() string {
	scope := fmt.Sprintf("%04d", c.Year)
	if c.Month >= 1 && c.Month <= 12 {
		scope = fmt.Sprintf("%04d-%02d", c.Year, c.Month)
	}
	if c.AllAuthors {
		scope += " · " + tr("全部作者")
	}
	return scope
}

func (c annualShareCard) resolutionLabel() string {
	return fmt.Sprintf("%d×%d", annualShareWidth*annualShareScale, annualShareHeight*annualShareScale)
}

func (c annualShareCard) normalizedRecordedCount() int {
	if c.RecordedCount > 0 {
		return c.RecordedCount
	}
	return max(0, c.AICount-c.DetectedCnt)
}

func drawPosterText(p *ui.Painter, text string, x, y, maxW float32, st styleAttr, col s.Color) (w, h float32) {
	l := p.ShapeText(text, st, maxW)
	p.Text(l, x, y, col)
	return l.Width, l.Height
}

type styleAttr = s.Attr

func drawShareRings(p *ui.Painter, rect ui.Rect, card annualShareCard, colors [4]s.Color, wood, muted s.Color) {
	cx := float64(rect.X + rect.W/2)
	cy := float64(rect.Y + rect.H/2)
	maxR := float64(min(rect.W, rect.H))/2 - 10
	innerR := maxR * 0.255
	step := (maxR - innerR) / 12.6

	maxDay := 1
	for _, cal := range card.Calendar {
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

	// Soft warm ambient glow behind the growth rings.
	var halo ui.Path
	halo.Circle(float32(cx), float32(cy), float32(maxR+26))
	p.FillPathRadialGradient(&halo, ui.RadialGradient{
		Stops: []ui.GradientStop{
			{Color: wood.Alpha(0.10), At: 0},
			{Color: wood.Alpha(0.03), At: 0.58},
			{Color: wood.Alpha(0), At: 1},
		},
		Center: ui.Point{X: 0.5, Y: 0.5},
		Radius: float32(maxR + 26),
		Oklab:  true,
	})

	// Subtle cardinal hairlines (top = day 1, clockwise).
	for _, angle := range []float64{-math.Pi / 2, 0, math.Pi / 2, math.Pi} {
		var tick ui.Path
		cosA, sinA := math.Cos(angle), math.Sin(angle)
		tick.MoveTo(float32(cx+(innerR+2)*cosA), float32(cy+(innerR+2)*sinA))
		tick.LineTo(float32(cx+(maxR+5)*cosA), float32(cy+(maxR+5)*sinA))
		p.StrokePath(&tick, 0.7, wood.Alpha(0.10))
	}

	// Warm pith core.
	var pith ui.Path
	pith.Circle(float32(cx), float32(cy), float32(innerR-2))
	p.FillPathRadialGradient(&pith, ui.RadialGradient{
		Stops: []ui.GradientStop{
			{Color: wood.Alpha(0.16), At: 0},
			{Color: wood.Alpha(0.04), At: 1},
		},
		Center: ui.Point{X: 0.5, Y: 0.42},
		Radius: float32(innerR - 2),
		Oklab:  true,
	})
	p.StrokePath(&pith, 0.9, wood.Alpha(0.28))

	// 12 organic concentric monthly rings.
	for i, count := range card.Months {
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

		focused := card.Month > 0 && card.Month == m
		dimmed := card.Month > 0 && card.Month != m

		trackAlpha := float32(0.14)
		trackW := float32(max(0.85, step*0.12))
		if focused {
			trackAlpha = 0.40
			trackW = float32(max(1.3, step*0.18))
		} else if dimmed {
			trackAlpha = 0.06
		}
		p.StrokePath(&track, trackW, wood.Alpha(trackAlpha))
		if count == 0 {
			continue
		}

		arcAlpha := float32(0.95)
		if dimmed {
			arcAlpha = 0.22
		}
		days := time.Date(max(1, card.Year), time.Month(i+2), 0, 0, 0, 0, 0, time.UTC).Day()
		arc := 2 * math.Pi / float64(days)
		for day, counts := range card.Calendar[i] {
			total := 0
			for _, n := range counts {
				total += n
			}
			if total == 0 {
				continue
			}
			intensity := math.Log1p(float64(total)) / peakDay
			baseW := float32(step * (0.34 + 0.26*intensity))
			if focused {
				baseW = float32(min(step*0.70, float64(baseW)+0.9))
			}
			start := float64(day)*arc - math.Pi/2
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
					strokeW = float32(max(1.6, float64(baseW)*0.62))
					col = col.Alpha(0.50 * arcAlpha)
				} else {
					col = col.Alpha(arcAlpha)
				}
				p.StrokePath(&mark, strokeW, col)
				start += segLen
			}
		}
	}

	// Center label (year or selected month).
	centerLabel := strconv.Itoa(card.Year)
	if card.Month >= 1 && card.Month <= 12 {
		centerLabel = fmt.Sprintf(tr("%d 月"), card.Month)
	}
	cl := p.ShapeText(centerLabel, s.Of(s.FontSize(18), s.FontWeight(650), s.FontFeatures("tnum")), float32(innerR*2))
	p.Text(cl, float32(cx)-cl.Width/2, float32(cy)-cl.Height/2, wood)

	// Bottom caption under rings.
	capText := tr("1 月 → 12 月")
	if card.Month >= 1 && card.Month <= 12 {
		capText = fmt.Sprintf(tr("%d 月 · %d 次提交"), card.Month, card.Months[card.Month-1])
	}
	capLayout := p.ShapeText(capText, s.Of(s.FontSize(11.5), s.FontFeatures("tnum")), rect.W)
	p.Text(capLayout, rect.X+(rect.W-capLayout.Width)/2, rect.Y+rect.H+10, muted)
}

// Allocate the smallest segments first so the minimum never clips the last category.
func annualShareBarWidths(counts [4]int, width float32) (widths [4]float32) {
	total := 0
	for _, n := range counts {
		total += n
	}
	for total > 0 {
		smallest := -1
		for i, n := range counts {
			if n > 0 && (smallest < 0 || n < counts[smallest]) {
				smallest = i
			}
		}
		n := counts[smallest]
		w := min(width, max(float32(2), width*float32(n)/float32(total)))
		widths[smallest] = w
		width -= w
		total -= n
		counts[smallest] = 0
	}
	return widths
}

func renderAnnualShareScene(p *ui.Painter, r ui.Rect, card annualShareCard) {
	th := &ui.Theme{Dark: card.Dark}
	colors := annualPalette(th)
	wood := woodColor(th)

	var (
		bgTop, bgBottom           s.Color
		hairline, frameLine       s.Color
		trackBg, zeroBarBg        s.Color
		textPrimary, textSecond   s.Color
		textMuted, textDim        s.Color
		addedCol, deletedCol      s.Color
		glowAlpha, unknownOpacity float32
	)
	if card.Dark {
		bgTop = s.Hex("#111318")
		bgBottom = s.Hex("#0d0f13")
		hairline = s.RGBA(255, 255, 255, 0.085)
		frameLine = s.RGBA(255, 255, 255, 0.055)
		trackBg = s.RGBA(255, 255, 255, 0.07)
		zeroBarBg = s.RGBA(255, 255, 255, 0.09)
		textPrimary = s.Hex("#f1efe9")
		textSecond = s.Hex("#b8beca")
		textMuted = s.Hex("#8890a0")
		textDim = s.Hex("#636b7b")
		addedCol = s.Hex("#4cc39d")
		deletedCol = s.Hex("#e07c86")
		glowAlpha = 0.09
		unknownOpacity = 0.72
	} else {
		// Warm paper-light poster aligned with Xylring's light theme and wood rings.
		bgTop = s.Hex("#fbfaf7")
		bgBottom = s.Hex("#f3efe8")
		hairline = s.RGBA(30, 26, 22, 0.095)
		frameLine = s.RGBA(30, 26, 22, 0.075)
		trackBg = s.RGBA(30, 26, 22, 0.07)
		zeroBarBg = s.RGBA(30, 26, 22, 0.11)
		textPrimary = s.Hex("#1c1a17")
		textSecond = s.Hex("#4c463e")
		textMuted = s.Hex("#736b61")
		textDim = s.Hex("#8f867b")
		addedCol = s.Hex("#188976")
		deletedCol = s.Hex("#c45555")
		glowAlpha = 0.11
		unknownOpacity = 0.78
	}

	// Full-bleed poster background with subtle vertical gradient.
	p.FillGradient(r, ui.LinearGradient{
		Stops: []ui.GradientStop{
			{Color: bgTop, At: 0},
			{Color: bgBottom, At: 1},
		},
		Angle: 160,
		Oklab: true,
	}, 0)

	// Warm ambient light anchored behind the growth rings on the left.
	p.FillRadialGradient(r, ui.RadialGradient{
		Stops: []ui.GradientStop{
			{Color: wood.Alpha(glowAlpha), At: 0},
			{Color: bgTop.Alpha(0), At: 1},
		},
		Center: ui.Point{X: 0.24, Y: 0.49},
		Radius: 430,
		Oklab:  true,
	}, 0)

	// Delicate inset frame line for print-poster finish.
	frameRect := ui.Rect{X: 22, Y: 22, W: r.W - 44, H: r.H - 44}
	p.Border(frameRect, frameLine, 1, 14)

	// Left column: organic growth rings as the undisputed focal centerpiece.
	ringRect := ui.Rect{X: 52, Y: 80, W: 356, H: 356}
	drawShareRings(p, ringRect, card, colors, wood, textMuted)

	// Right column: editorial typography, clear hierarchy, generous breathing room.
	rx := float32(458)
	rw := r.W - rx - 58

	// 1. Top meta row: brand wordmark (left) and scope (right).
	brandText := "XYLRING  ·  " + tr("编程年轮")
	drawPosterText(p, brandText, rx, 56, rw-190, s.Of(s.FontSize(11.5), s.FontWeight(600), s.LetterSpacing(0.8)), textMuted)
	scopeLayout := p.ShapeText(card.scopeLabel(), s.Of(s.FontSize(12), s.FontWeight(600), s.FontFeatures("tnum")), 200)
	p.Text(scopeLayout, rx+rw-scopeLayout.Width, 55, wood)

	p.Line(rx, 84, rx+rw, 84, 1, hairline)

	// 2. Hero metric: total commits (strong typographic hierarchy, zero enclosing box).
	heroY := float32(106)
	totalStr := formatGroupedInt(card.TotalCommits)
	totalLayout := p.ShapeText(totalStr, s.Of(s.FontSize(58), s.FontWeight(700), s.FontFeatures("tnum"), s.LetterSpacing(-1.2)), rw-120)
	p.Text(totalLayout, rx, heroY, textPrimary)
	unitLayout := p.ShapeText(tr("提交"), s.Of(s.FontSize(15), s.FontWeight(500)), 120)
	p.Text(unitLayout, rx+totalLayout.Width+10, heroY+totalLayout.Height-unitLayout.Height-10, textMuted)

	// Inline secondary metrics row (no card borders, separated by generous spacing).
	statY := heroY + 80
	colW := float32(108)
	// Active days
	drawPosterText(p, tr("活跃天数"), rx, statY, colW, s.Of(s.FontSize(11), s.FontWeight(500)), textDim)
	drawPosterText(p, fmt.Sprintf(tr("%d 天"), card.ActiveDays), rx, statY+18, colW, s.Of(s.FontSize(17), s.FontWeight(650), s.FontFeatures("tnum")), textPrimary)

	// Longest streak
	s2x := rx + 114
	drawPosterText(p, tr("最长连续"), s2x, statY, colW, s.Of(s.FontSize(11), s.FontWeight(500)), textDim)
	drawPosterText(p, fmt.Sprintf(tr("%d 天"), card.LongestRun), s2x, statY+18, colW, s.Of(s.FontSize(17), s.FontWeight(650), s.FontFeatures("tnum")), textPrimary)

	// Code delta with proper visual separation and true minus sign.
	s3x := s2x + 114
	drawPosterText(p, tr("代码变动"), s3x, statY, rw-(s3x-rx), s.Of(s.FontSize(11), s.FontWeight(500)), textDim)
	addStr := "+" + formatGroupedInt(card.AddedLines)
	delStr := "−" + formatGroupedInt(card.DeletedLines)
	aw, _ := drawPosterText(p, addStr, s3x, statY+19, 110, s.Of(s.FontSize(15), s.FontWeight(650), s.FontFeatures("tnum")), addedCol)
	drawPosterText(p, delStr, s3x+aw+14, statY+19, 110, s.Of(s.FontSize(15), s.FontWeight(650), s.FontFeatures("tnum")), deletedCol)

	p.Line(rx, 248, rx+rw, 248, 1, hairline)

	// 3. Provenance distribution bar & clean 2x2 legend.
	provTop := float32(268)
	drawPosterText(p, tr("来源分布"), rx, provTop, 160, s.Of(s.FontSize(11.5), s.FontWeight(600)), textMuted)

	recorded := card.normalizedRecordedCount()
	counts := [4]int{recorded, card.DetectedCnt, card.HumanCount, card.UnknownCount}
	total := card.TotalCommits
	barY := provTop + 24
	barH := float32(9)
	barRect := ui.Rect{X: rx, Y: barY, W: rw, H: barH}
	p.Fill(barRect, trackBg, 4.5)
	if total > 0 {
		p.Clip(barRect, 4.5, func() {
			curX := rx
			for i, segW := range annualShareBarWidths(counts, rw) {
				if segW == 0 {
					continue
				}
				col := colors[i]
				if i == 3 {
					col = col.Alpha(unknownOpacity)
				}
				p.Fill(ui.Rect{X: curX, Y: barY, W: segW, H: barH}, col, 0)
				curX += segW
			}
		})
	}

	labels := [4]string{tr("AI 记录"), tr("自动识别"), tr("人工提交"), tr("未知来源")}
	legTop := barY + 20
	legW := rw / 2
	for i := 0; i < 4; i++ {
		colIdx := i % 2
		rowIdx := i / 2
		lx := rx + float32(colIdx)*legW
		ly := legTop + float32(rowIdx)*22
		p.Fill(ui.Rect{X: lx, Y: ly + 4, W: 7, H: 7}, colors[i], 3.5)
		pct := 0
		if total > 0 {
			pct = int(math.Round(float64(counts[i]) * 100 / float64(total)))
		}
		nameCol := textSecond
		if counts[i] == 0 {
			nameCol = textDim
		}
		nw, _ := drawPosterText(p, labels[i], lx+14, ly, 92, s.Of(s.FontSize(12)), nameCol)
		valText := fmt.Sprintf("%s · %d%%", formatGroupedInt(counts[i]), pct)
		valCol := textPrimary
		if counts[i] == 0 {
			valCol = textDim
		}
		drawPosterText(p, valText, lx+14+nw+8, ly, legW-nw-28, s.Of(s.FontSize(12), s.FontFeatures("tnum")), valCol)
	}

	p.Line(rx, 372, rx+rw, 372, 1, hairline)

	// 4. Monthly rhythm — refined slim bars, clear baseline, generous bottom margin.
	chartLabelTop := float32(390)
	drawPosterText(p, tr("月度节奏"), rx, chartLabelTop, 160, s.Of(s.FontSize(11.5), s.FontWeight(600)), textMuted)

	maxMonth := 0
	for _, n := range card.Months {
		if n > maxMonth {
			maxMonth = n
		}
	}
	if maxMonth > 0 {
		peakLabel := fmt.Sprintf("%s %d", tr("峰值"), maxMonth)
		pl := p.ShapeText(peakLabel, s.Of(s.FontSize(11), s.FontFeatures("tnum")), 120)
		p.Text(pl, rx+rw-pl.Width, chartLabelTop+0.5, textDim)
	}

	chartTop := float32(416)
	chartH := float32(62)
	baseMax := max(1, maxMonth)
	barGap := float32(10)
	slotW := (rw - barGap*11) / 12
	slimW := min(slotW, float32(18))

	// Subtle baseline beneath all 12 monthly bars.
	p.Line(rx, chartTop+chartH, rx+rw, chartTop+chartH, 1, hairline)

	accentBar := colors[0]
	if recorded == 0 && card.DetectedCnt > 0 {
		accentBar = colors[1]
	} else if recorded == 0 && card.DetectedCnt == 0 && card.HumanCount > 0 {
		accentBar = colors[2]
	} else if recorded == 0 && card.DetectedCnt == 0 && card.HumanCount == 0 {
		accentBar = colors[3]
	}

	for i, n := range card.Months {
		sx := rx + float32(i)*(slotW+barGap)
		bx := sx + (slotW-slimW)/2
		if n > 0 {
			bh := chartH * float32(n) / float32(baseMax)
			if bh < 5 {
				bh = 5
			}
			col := accentBar
			if card.Month > 0 && card.Month != i+1 {
				col = col.Alpha(0.24)
			}
			p.FillGradient(ui.Rect{X: bx, Y: chartTop + chartH - bh, W: slimW, H: bh}, ui.LinearGradient{
				Stops: []ui.GradientStop{
					{Color: col.Alpha(0.95), At: 0},
					{Color: col.Alpha(0.55), At: 1},
				},
				Angle: 180,
				Oklab: true,
			}, 3)
		} else {
			p.Fill(ui.Rect{X: bx, Y: chartTop + chartH - 2, W: slimW, H: 2}, zeroBarBg, 1)
		}
		ml := p.ShapeText(strconv.Itoa(i+1), s.Of(s.FontSize(10.5), s.FontFeatures("tnum")), slotW+4)
		mCol := textDim
		if card.Month == i+1 || (card.Month == 0 && n > 0) {
			mCol = textMuted
		}
		p.Text(ml, sx+(slotW-ml.Width)/2, chartTop+chartH+6, mCol)
	}
}

func renderAnnualShareImage(card annualShareCard) (*image.RGBA, error) {
	img := ui.RenderDraw(annualShareWidth, annualShareHeight, annualShareScale, func(p *ui.Painter, r ui.Rect) {
		renderAnnualShareScene(p, r, card)
	})
	if img == nil {
		return nil, fmt.Errorf("render share image returned nil")
	}
	return img, nil
}

// renderAnnualSharePNG encodes a crisp, metadata-free PNG poster containing only
// the redacted rings, aggregate stats, monthly rhythm, and provenance distribution.
func renderAnnualSharePNG(card annualShareCard) ([]byte, error) {
	img, err := renderAnnualShareImage(card)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	// Standard PNG encoder writes only IHDR/IDAT/IEND (no EXIF, tEXt, or local metadata).
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeAnnualSharePNGFile(outPath string, data []byte) error {
	if strings.TrimSpace(outPath) == "" {
		return fmt.Errorf("empty output path")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(outPath), ".xylring-share-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func exportAnnualSharePNG(dir string, card annualShareCard) (string, error) {
	data, err := renderAnnualSharePNG(card)
	if err != nil {
		return "", err
	}
	name := annualShareFileName(card)
	if strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("invalid share filename: %s", name)
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for attempt := 0; attempt < 1000; attempt++ {
		candidate := name
		if attempt > 0 {
			candidate = fmt.Sprintf("%s-%d%s", stem, attempt+1, ext)
		}
		outPath := filepath.Join(dir, candidate)
		f, err := os.OpenFile(outPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			_ = os.Remove(outPath)
			return "", err
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(outPath)
			return "", err
		}
		return outPath, nil
	}
	return "", fmt.Errorf("导出文件重名次数过多：%s", name)
}
