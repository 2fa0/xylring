package flat

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type color = style.Color

var defaultBlue = style.Hex("#5A76F2")

func rgb(c color) (int, int, int) { return int(c.R), int(c.G), int(c.B) }

func hex(c color) string { r, g, b := rgb(c); return fmt.Sprintf("#%02X%02X%02X", r, g, b) }

type Options struct {
	Size float32
	// Color is a line icon's lines (black by default) or a two-tone icon's accent (#5A76F2 by default).
	Color style.Color
	// Light is the light tone: a two-tone icon's body, and the light parts of a LineDuo line icon. By default it is mixed from Color.
	Light style.Color
	// FillColor is the tone a SolidTint line icon fills its areas with. By default it is mixed from Color.
	FillColor style.Color
	// BadgeColor is the corner badge (a plus, a check, a slash...). By default it takes Color.
	BadgeColor style.Color
	// SemanticBadge inks a line icon's corner badge in its own meaning's color, green for add and red for remove, over BadgeColor.
	SemanticBadge bool
	// Variant is how a line icon is drawn: Outline by default.
	Variant Variant
	// StrokeWidth is a line icon's stroke width: any width above 0, 2 by default.
	StrokeWidth float64
	// Fill is the same as Variant: Fill, kept for older code.
	Fill           bool
	Hovered, Still bool
	// HoveredFn is checked on each paint frame so a parent button signal can drive motion without rebuilding the icon element.
	HoveredFn func() bool
	Label     string
}

func (ic *Icon) SVG(o Options, hovered bool) *ui.SVG {
	var p Player
	p.Set(ic, o.variant(), o.StrokeWidth, hovered, true, time.Time{})
	svg, _ := p.Frame(time.Time{}, ic.paint(o))
	return ui.MustParseSVG(svg)
}

func resolveOptions(o Options, t *ui.Theme) Options {
	if t == nil {
		return o
	}
	if o.Color != (style.Color{}) {
		o.Color = t.Resolve(o.Color)
	}
	if o.Light != (style.Color{}) {
		o.Light = t.Resolve(o.Light)
	}
	if o.FillColor != (style.Color{}) {
		o.FillColor = t.Resolve(o.FillColor)
	}
	if o.BadgeColor != (style.Color{}) {
		o.BadgeColor = t.Resolve(o.BadgeColor)
	}
	return o
}

func (ic *Icon) View(o Options) ui.Element {
	size := o.Size
	if size <= 0 {
		size = 24
	}
	box := ui.Box().Style(style.Width(size), style.Height(size))
	if o.Label != "" {
		box = box.Label(o.Label)
	}
	var p Player
	variant := o.variant()
	var cached *ui.SVG
	var cachedPaint Paint
	var cachedHover bool
	return box.Draw(func(pt *ui.Painter, r ui.Rect) {
		now := pt.Now()
		hovered := o.Hovered || (o.HoveredFn != nil && o.HoveredFn()) || (!o.Still && pt.Hovered())
		p.Set(ic, variant, o.StrokeWidth, hovered, pt.ReduceMotion(), now)
		ink := ic.paint(resolveOptions(o, pt.Theme()))
		if !p.running && cached != nil && cachedPaint == ink && cachedHover == hovered {
			pt.Image(cached, r, ui.Contain)
			return
		}
		svg, more := p.Frame(now, ink)
		frame := ui.MustParseSVG(svg)
		if more {
			pt.AnimationFrame()
		} else {
			cached, cachedPaint, cachedHover = frame, ink, hovered
		}
		pt.Image(frame, r, ui.Contain)
	})
}
