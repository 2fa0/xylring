package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	prov "github.com/2fa0/xylring/internal/provenance"
	"github.com/egoist/mygo"
)

func parsePNGChunkTypes(t *testing.T, data []byte) []string {
	t.Helper()
	const sig = "\x89PNG\r\n\x1a\n"
	if len(data) < len(sig) || string(data[:len(sig)]) != sig {
		t.Fatalf("invalid PNG signature")
	}
	var types []string
	pos := len(sig)
	for pos+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		ctype := string(data[pos+4 : pos+8])
		types = append(types, ctype)
		pos += 12 + length
	}
	return types
}

func TestRenderAnnualSharePNGResolutionAndMetadataFree(t *testing.T) {
	card := annualShareCard{
		Year:          2026,
		Month:         0,
		AllAuthors:    true,
		TotalCommits:  142,
		ActiveDays:    58,
		LongestRun:    11,
		RecordedCount: 64,
		DetectedCnt:   18,
		HumanCount:    45,
		UnknownCount:  15,
		AICount:       82,
		AddedLines:    4820,
		DeletedLines:  1930,
		Months:        [12]int{8, 12, 15, 9, 14, 18, 11, 7, 13, 16, 10, 9},
	}
	card.Calendar[0][2][prov.Recorded] = 3
	card.Calendar[1][10][prov.Detected] = 2
	card.Calendar[2][5][prov.Human] = 4
	card.Calendar[3][8][prov.Unknown] = 1

	data, err := renderAnnualSharePNG(card)
	if err != nil {
		t.Fatalf("renderAnnualSharePNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != annualShareWidth*annualShareScale || b.Dy() != annualShareHeight*annualShareScale {
		t.Fatalf("dimensions = %dx%d, want %dx%d", b.Dx(), b.Dy(), annualShareWidth*annualShareScale, annualShareHeight*annualShareScale)
	}

	// Ensure no text/EXIF metadata chunks are emitted.
	for _, ct := range parsePNGChunkTypes(t, data) {
		switch ct {
		case "tEXt", "iTXt", "zTXt", "eXIf", "tIME":
			t.Fatalf("unexpected metadata chunk %q in exported PNG", ct)
		}
	}

	// Ensure the rendered image has rich distinct colors across the rings & KPI area (not flat blank rectangles).
	colors := make(map[uint32]struct{})
	for y := 80; y < b.Dy()-80; y += 8 {
		for x := 80; x < b.Dx()-80; x += 8 {
			r, g, bl, _ := img.At(x, y).RGBA()
			key := (r>>8)<<16 | (g>>8)<<8 | (bl >> 8)
			colors[key] = struct{}{}
		}
	}
	if len(colors) < 20 {
		t.Fatalf("rendered poster has too few distinct colors (%d); likely missing rings/text/graphics", len(colors))
	}
}

func TestAnnualShareCardOmitsSensitiveFieldsAndKeepsUnknown(t *testing.T) {
	sensitiveRepo := "/home/alice/projects/secret-internal-repo"
	sensitiveSummary := "TOP_SECRET_COMMIT_MESSAGE_XYZ"
	sensitiveAgent := "CustomPrivateAgent999"
	sensitiveModel := "internal-model-v42"
	d := annualData{
		emails: map[string]bool{"alice@example.com": true},
		commits: []annualCommit{
			{
				path:      sensitiveRepo,
				email:     "alice@example.com",
				subject:   sensitiveSummary,
				at:        time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC),
				origin:    provenance{},
				lineDelta: lineDelta{added: 12, deleted: 3},
			},
		},
	}

	card := buildAnnualShareCard(d, "", false, 2026, 6)
	if card.TotalCommits != 1 || card.UnknownCount != 1 || card.HumanCount != 0 || card.AICount != 0 {
		t.Fatalf("unexpected provenance counts for unknown-only commit: %+v", card)
	}
	name := annualShareFileName(card)
	if name != "xylring-annual-2026-06.png" {
		t.Fatalf("file name = %q, want xylring-annual-2026-06.png", name)
	}
	c := &d.commits[0]
	c.origin = provenance{Agent: sensitiveAgent, Model: sensitiveModel}
	first := buildAnnualShareCard(d, "", false, 2026, 6)
	c.path, c.email, c.subject = "/home/alice/projects/demo-app", "bob@example.com", "demo"
	d.emails = map[string]bool{c.email: true}
	c.origin = provenance{Agent: "DemoAgent", Model: "demo-model"}
	second := buildAnnualShareCard(d, "", false, 2026, 6)
	if first.RecordedCount != 1 || first != second || annualShareFileName(first) != name {
		t.Fatal("sensitive fields affected share card or file name")
	}
	render := func(card annualShareCard) []byte {
		t.Helper()
		data, err := renderAnnualSharePNG(card)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if !bytes.Equal(render(first), render(second)) {
		t.Fatal("sensitive fields affected rendered PNG")
	}
}

func TestAnnualShareBarWidths(t *testing.T) {
	for counts, want := range map[[4]int][4]float32{
		{}:             {},
		{1, 1, 997, 1}: {2, 2, 438, 2},
		{997, 1, 1, 1}: {438, 2, 2, 2},
		{0, 1, 0, 3}:   {0, 111, 0, 333},
	} {
		if got := annualShareBarWidths(counts, 444); got != want {
			t.Errorf("%v: got %v, want %v", counts, got, want)
		}
	}
}

func TestAnnualShareCopyAndSaveDialogFlows(t *testing.T) {
	origSave := saveAnnualShareDialog
	origCopy := copyAnnualShareImage
	defer func() {
		saveAnnualShareDialog = origSave
		copyAnnualShareImage = origCopy
	}()

	queue := make(chan func(), 16)
	drain := func() {
		for {
			select {
			case fn := <-queue:
				fn()
			default:
				return
			}
		}
	}
	waitUntil := func(cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			drain()
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timed out waiting for async annual share operation")
	}

	a := &app{dispatch: func(fn func()) { queue <- fn }}
	p := a.ensureAnnualShare()
	samplePNG := []byte("\x89PNG\r\n\x1a\nfake")
	p.pngBytes = samplePNG
	p.card.Set(annualShareCard{Year: 2026, TotalCommits: 5})
	p.open.Set(true)

	// Copy image success path.
	var copied []byte
	copyAnnualShareImage = func(data []byte) error {
		copied = append([]byte(nil), data...)
		return nil
	}
	a.copyAnnualShareCard()
	waitUntil(func() bool { return !p.copying.Peek() })
	if !bytes.Equal(copied, samplePNG) {
		t.Fatalf("copied bytes mismatch: got %q, want %q", copied, samplePNG)
	}
	if p.notice.Peek() == "" || p.errText.Peek() != "" {
		t.Fatalf("unexpected copy state: notice=%q err=%q", p.notice.Peek(), p.errText.Peek())
	}

	// Copy image failure path.
	copyAnnualShareImage = func([]byte) error { return errors.New("clipboard busy") }
	a.copyAnnualShareCard()
	waitUntil(func() bool { return !p.copying.Peek() })
	if !strings.Contains(p.errText.Peek(), "clipboard busy") {
		t.Fatalf("expected copy error, got %q", p.errText.Peek())
	}

	// Save dialog cancel path: should not set error or close modal.
	saveAnnualShareDialog = func(*mygo.Window, string) (string, error) { return "", nil }
	p.errText.Set("")
	a.saveAnnualShareCard()
	waitUntil(func() bool { return !p.saving.Peek() && !a.picking })
	if p.errText.Peek() != "" || !p.open.Peek() {
		t.Fatalf("cancel should keep modal open without error: err=%q open=%v", p.errText.Peek(), p.open.Peek())
	}

	// Save dialog success path: writes file and closes modal.
	dir := t.TempDir()
	target := filepath.Join(dir, "custom-name")
	saveAnnualShareDialog = func(*mygo.Window, string) (string, error) { return target, nil }
	a.saveAnnualShareCard()
	waitUntil(func() bool { return !p.saving.Peek() && !a.picking })
	written, err := os.ReadFile(target + ".png")
	if err != nil {
		t.Fatalf("expected saved file %s.png: %v", target, err)
	}
	if !bytes.Equal(written, samplePNG) {
		t.Fatalf("saved bytes mismatch")
	}
	if p.open.Peek() {
		t.Fatal("expected modal to close after successful save")
	}
	if !strings.Contains(a.pendingToast, "custom-name.png") {
		t.Fatalf("expected toast with saved filename, got %q", a.pendingToast)
	}

	// A new preview opens before the previous save callback is dispatched.
	a.pendingToast = ""
	p.open.Set(true)
	a.saveAnnualShareCard()
	p.renderGen++
	p.saving.Set(false)
	waitUntil(func() bool { return !a.picking })
	if !p.open.Peek() || a.pendingToast != "" || p.errText.Peek() != "" {
		t.Fatal("stale save affected the new preview")
	}
}
