package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

// annualShareCard is the single redacted data model shared by preview and PNG export.
// By construction it omits repository names, local paths, branches, commit summaries,
// commit hashes, author identities, and custom tool names.
type annualShareCard struct {
	Year         int
	Month        int // 0 means full year
	AllAuthors   bool
	TotalCommits int
	ActiveDays   int
	LongestRun   int
	HumanCount   int
	UnknownCount int
	AICount      int
	DetectedCnt  int
	AddedLines   int
	DeletedLines int
	Months       [12]int
}

func buildAnnualShareCard(d annualData, path string, allAuthors bool, year, month int) annualShareCard {
	s := d.summarize(path, allAuthors, month)
	total := len(s.rows)
	ai := max(0, total-s.human-s.unknown)
	return annualShareCard{
		Year:         year,
		Month:        month,
		AllAuthors:   allAuthors,
		TotalCommits: total,
		ActiveDays:   s.active,
		LongestRun:   s.longest,
		HumanCount:   s.human,
		UnknownCount: s.unknown,
		AICount:      ai,
		DetectedCnt:  s.detected,
		AddedLines:   s.added,
		DeletedLines: s.deleted,
		Months:       s.months,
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

// renderAnnualSharePNG encodes a crisp, metadata-free PNG poster containing only
// the redacted ring/bar geometry and distribution from card.
func renderAnnualSharePNG(card annualShareCard) ([]byte, error) {
	const w, h = 960, 540
	img := image.NewNRGBA(image.Rect(0, 0, w, h))

	bg := color.NRGBA{R: 18, G: 20, B: 28, A: 255}
	surface := color.NRGBA{R: 28, G: 31, B: 42, A: 255}
	border := color.NRGBA{R: 52, G: 58, B: 74, A: 255}
	aiCol := color.NRGBA{R: 99, G: 132, B: 255, A: 255}
	humanCol := color.NRGBA{R: 56, G: 189, B: 148, A: 255}
	unknownCol := color.NRGBA{R: 120, G: 128, B: 145, A: 255}

	fillRect := func(x0, y0, x1, y1 int, col color.NRGBA) {
		for y := max(0, y0); y < min(h, y1); y++ {
			for x := max(0, x0); x < min(w, x1); x++ {
				img.SetNRGBA(x, y, col)
			}
		}
	}

	// Background and card frame.
	fillRect(0, 0, w, h, bg)
	fillRect(32, 32, w-32, h-32, surface)
	fillRect(32, 32, w-32, 34, border)
	fillRect(32, h-34, w-32, h-32, border)
	fillRect(32, 32, 34, h-32, border)
	fillRect(w-34, 32, w-32, h-32, border)

	// Draw 12-month activity bars using only aggregate counts (no repo/author/message text).
	maxMonth := 1
	for _, n := range card.Months {
		if n > maxMonth {
			maxMonth = n
		}
	}
	const chartX, chartY, chartW, chartH = 72, 120, 816, 260
	barGap := 12
	barW := (chartW - barGap*11) / 12
	for i, n := range card.Months {
		x0 := chartX + i*(barW+barGap)
		barH := (n * chartH) / maxMonth
		if n > 0 && barH < 8 {
			barH = 8
		}
		col := color.NRGBA{R: 48, G: 54, B: 70, A: 255}
		if n > 0 {
			col = aiCol
		}
		if card.Month != 0 && i+1 != card.Month {
			col.A = 90
		}
		fillRect(x0, chartY+chartH-barH, x0+barW, chartY+chartH, col)
	}

	// Draw stacked provenance distribution bar: AI / Human / Unknown (explicitly preserved).
	total := max(1, card.TotalCommits)
	const distX, distY, distW, distH = 72, 424, 816, 28
	fillRect(distX, distY, distX+distW, distY+distH, border)
	aiW := (card.AICount * distW) / total
	humanW := (card.HumanCount * distW) / total
	unknownW := max(0, distW-aiW-humanW)
	if card.TotalCommits == 0 {
		aiW, humanW, unknownW = 0, 0, distW
	}
	cur := distX
	if aiW > 0 {
		fillRect(cur, distY, cur+aiW, distY+distH, aiCol)
		cur += aiW
	}
	if humanW > 0 {
		fillRect(cur, distY, cur+humanW, distY+distH, humanCol)
		cur += humanW
	}
	if unknownW > 0 {
		fillRect(cur, distY, cur+unknownW, distY+distH, unknownCol)
	}

	var buf bytes.Buffer
	// Standard PNG encoder writes only IHDR/IDAT/IEND (no EXIF, tEXt, or local metadata).
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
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
