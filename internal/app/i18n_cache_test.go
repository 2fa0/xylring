package app

import (
	"context"
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
)

func TestCommitDetailsLanguageSwitchPreservesUserText(t *testing.T) {
	old := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(old) })
	englishUI.Store(false)
	d := &commitDetails{hash: "abc123", author: "中文作者", authorEmail: "author@example.com", committer: "Test", commitEmail: "test@example.com", message: "用户提交说明\n中文正文", prov: provenance{Agent: "human"}}
	d.updateViewLanguage()
	chineseView := d.viewText
	if !strings.HasPrefix(d.text(), "年轮印记：") || !strings.Contains(chineseView, "父提交：无（初始提交）") {
		t.Fatal("missing Chinese commit metadata")
	}
	englishUI.Store(true)
	d.updateViewLanguage()
	if d.viewText == chineseView {
		t.Fatal("cached details text did not update after language switch")
	}
	englishText := d.viewText
	if englishText != d.text() {
		t.Fatal("displayed and copied commit information use different languages")
	}
	if !strings.Contains(englishText, "Parents: None (initial commit)") || !strings.Contains(englishText, "Human (Explicit)") {
		t.Fatalf("missing English commit metadata: %s", englishText)
	}
	for _, original := range []string{d.author, d.message} {
		if !strings.Contains(englishText, original) {
			t.Fatalf("user text changed: %q", original)
		}
		englishText = strings.ReplaceAll(englishText, original, "")
	}
	for _, r := range englishText {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("Chinese app text remains: %s", englishText)
		}
	}
	englishUI.Store(false)
	d.updateViewLanguage()
	if d.viewText != d.text() || !strings.Contains(d.text(), "父提交：") {
		t.Fatal("cannot switch cached details back to Chinese")
	}
}

func TestCachedProvenanceBadgesFollowLanguage(t *testing.T) {
	old := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(old) })
	englishUI.Store(false)
	pool := &provenanceTable{}
	human := pool.Intern(provenance{Agent: "human"})
	custom := pool.Intern(provenance{Agent: "人工", Model: "中文模型"})
	if pool.Get(human).Badge != "人工" {
		t.Fatal("missing original human badge")
	}
	englishUI.Store(true)
	if pool.Get(human).Badge != "Human" {
		t.Fatalf("cached badge retained Chinese: %q", pool.Get(human).Badge)
	}
	if pool.Snapshot()[human].Badge != "人工" {
		t.Fatal("display translation mutated stored provenance")
	}
	if pool.Get(custom).Badge != "◎ 人工 · 中文模型" {
		t.Fatal("custom agent or model was translated")
	}
	if pool.Get(1).Badge != "◎ Other" {
		t.Fatal("overflow badge retained Chinese")
	}
	englishUI.Store(false)
	if pool.Get(human).Badge != "人工" {
		t.Fatal("cached badge cannot switch back to Chinese")
	}
}

func TestCachedRingStatusFollowsLanguage(t *testing.T) {
	old := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(old) })
	englishUI.Store(false)
	tab := &repoTab{ring: ringUI{status: "未开启"}}
	a := &app{}
	mount := func() *ui.Tester {
		return ui.NewTester(func() { a.ringStatusControl(tab, "ring") }, 420, 300)
	}
	tt := mount()
	defer func() { retireTester(tt) }()
	tt.Frame()
	if !tt.HasText("未开启") {
		t.Fatal("missing Chinese ring status")
	}
	englishUI.Store(true)
	// A view is made once: a new language makes it again, as the app's view
	// is made again when its locale changes, the cached status translated
	// as it shows.
	tt.Close()
	tt = mount()
	tt.Frame()
	if !tt.HasText("Disabled") || tt.HasText("未开启") {
		t.Fatal("cached ring status did not switch language")
	}
	if tab.ring.status != "未开启" {
		t.Fatal("display mutated the stored ring status")
	}
}

func TestImageDiffNoteKeepsSourceAcrossLanguageSwitch(t *testing.T) {
	old := englishUI.Load()
	englishUI.Store(true)
	t.Cleanup(func() { englishUI.Store(old) })
	source := &fileDiffSource{new: []byte("invalid image")}
	_, _, _, note, err := source.prepare(context.Background(), "image.png", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(note, "新图片解码失败：") {
		t.Fatalf("cached note was translated before display: %q", note)
	}
	for _, r := range trMessage(note) {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("untranslated image error: %q", trMessage(note))
		}
	}
	englishUI.Store(false)
	if trMessage(note) != note {
		t.Fatal("switching back lost the original diagnostic")
	}
}
