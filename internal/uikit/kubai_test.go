package uikit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/kubai087/kubai-icons/packages/mygo/duotone"
	"github.com/kubai087/kubai-icons/packages/mygo/kubai"
	"github.com/kubai087/kubai-icons/packages/mygo/line"
)

func TestKubaiIconsSVGAndRender(t *testing.T) {
	accent := style.Hex("#5393FF")

	if svg := kubai.Folder().SVG(kubai.Options{Size: 24, Color: accent}, false); svg == nil {
		t.Fatal("expected kubai.Folder SVG")
	}
	if svg := duotone.Folder().SVG(duotone.Options{Size: 24, Color: accent}, false); svg == nil {
		t.Fatal("expected duotone.Folder SVG")
	}
	if svg := line.Folder().SVG(line.Options{Size: 24, Color: accent, Variant: line.LineDuo}, false); svg == nil {
		t.Fatal("expected line.Folder SVG")
	}

	tt := ui.NewTester(func() {
		ui.Row().Style(style.Gap(8), style.Padding(8)).Children(func() {
			KubaiIcon(kubai.Folder(), kubai.Options{Size: 24, Color: accent, Label: "folder-layered"})
			KubaiDuotone(duotone.Folder(), duotone.Options{Size: 24, Color: accent, Label: "folder-duotone"})
			KubaiLine(line.Folder(), line.Options{Size: 24, Color: accent, Variant: line.Outline, Label: "folder-line"})
		})
	}, 200, 80)
	defer tt.Close()

	tt.Frame()
	for _, label := range []string{"folder-layered", "folder-duotone", "folder-line"} {
		if _, ok := tt.AccessNamed(label); !ok {
			t.Fatalf("missing rendered icon %q", label)
		}
		if err := tt.Hover(label); err != nil {
			t.Fatalf("hover %q: %v", label, err)
		}
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
	}
}
