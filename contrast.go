package main

import (
	"math"

	"github.com/mazznoer/csscolorparser"

	"oss.terrastruct.com/d2/d2graph"
	"oss.terrastruct.com/d2/d2target"
	"oss.terrastruct.com/d2/lib/label"
)

// Soft ink endpoints — high contrast without the harshness of pure black/white,
// keeping the sketch register.
const (
	contrastDarkInk  = "#13111C"
	contrastLightInk = "#F5F5F5"
)

// resolvableFill reports whether a user fill resolves to a concrete, visible
// color — true for hex (#rgb, #rrggbb), named CSS colors (lightgreen), and
// rgb()/hsl(). A fully transparent fill is no fill: the canvas shows through, so
// it keeps the theme label color like an unfilled shape. Gradients (url(...))
// and anything else csscolorparser can't parse stay false, as before.
func resolvableFill(fill string) bool {
	c, err := csscolorparser.Parse(fill)
	return err == nil && c.A > 0
}

// contrastLabels recolors a shape's label to contrast its fill, but only for
// shapes the user explicitly filled without also picking a font color — d2's
// theme already chooses a readable label color for its own shapes, and
// overriding those would flatten the theme's text palette.
//
// It works on the compiled graph + diagram rather than the rendered SVG, so
// fills are resolved color values with none of the class-vs-hex ambiguity the
// old SVG-regex pass tripped over. d2's exporter builds diagram.Shapes/Connections
// 1:1 from graph.Objects/Edges with matching AbsID, so a shape is user-filled
// exactly when its object's Style.Fill is set.
//
// The fill itself is adapted per theme (adaptFill) so a hand-set pastel does not
// glare on a dark canvas and no fill lands in the band where neither ink reads.
//
// Edge labels are handled too: an edge label is drawn inside the lowest container
// shared by both ends, so if that container (or a filled ancestor) is user-filled
// the label — which keeps its theme color — would otherwise sit light-on-light.
func contrastLabels(diagram *d2target.Diagram, graph *d2graph.Graph, dark bool) {
	fill := make(map[string]string, len(graph.Objects))
	for _, obj := range graph.Objects {
		if obj.Style.Fill != nil && obj.Style.FontColor == nil && resolvableFill(obj.Style.Fill.Value) {
			fill[obj.AbsID()] = adaptFill(obj.Style.Fill.Value, dark)
		}
	}
	for i := range diagram.Shapes {
		s := &diagram.Shapes[i]
		f, ok := fill[s.ID]
		if !ok {
			continue
		}
		s.Fill = f
		// A container's label is drawn outside its body (above it, on the canvas),
		// not on the fill — so contrast it against the canvas, i.e. leave the theme
		// color. Only labels sitting on the fill (leaf shapes, centered) get inked.
		if !label.FromString(s.LabelPosition).IsOutside() {
			s.Color = contrastInk(f)
		}
	}

	edges := make(map[string]*d2graph.Edge, len(graph.Edges))
	for _, e := range graph.Edges {
		edges[e.AbsID()] = e
	}
	for i := range diagram.Connections {
		e := edges[diagram.Connections[i].ID]
		if e == nil || e.Style.FontColor != nil {
			continue
		}
		if f, ok := enclosingFill(commonContainer(e.Src, e.Dst), fill); ok {
			diagram.Connections[i].Color = contrastInk(f)
		}
	}
}

// commonContainer returns the lowest object that contains both a and b.
func commonContainer(a, b *d2graph.Object) *d2graph.Object {
	for p := a; p != nil; p = p.Parent {
		if b == p || b.IsDescendantOf(p) {
			return p
		}
	}
	return nil
}

// enclosingFill walks up from obj (inclusive) and returns the fill of the nearest
// ancestor the user filled — the color behind a label drawn at obj's level.
func enclosingFill(obj *d2graph.Object, fill map[string]string) (string, bool) {
	for p := obj; p != nil; p = p.Parent {
		if f, ok := fill[p.AbsID()]; ok {
			return f, true
		}
	}
	return "", false
}

// contrastInk returns the ink — dark or light — with the higher WCAG contrast on
// fill. fill is any color resolvableFill accepts; one that fails to parse scores
// as black and takes the light ink.
func contrastInk(fill string) string {
	if wcagContrast(fill, contrastDarkInk) > wcagContrast(fill, contrastLightInk) {
		return contrastDarkInk
	}
	return contrastLightInk
}

const (
	minInkContrast = 4.5
	// Above this luminance a fill is a pastel that glares on a dark canvas.
	darkFillMaxLuminance = 0.16
	darkFillSaturation   = 0.45
	darkFillLightness    = 0.22
)

// wcagLuminance is the WCAG 2.x relative luminance of color; unparseable is 0.
func wcagLuminance(color string) float64 {
	c, err := csscolorparser.Parse(color)
	if err != nil {
		return 0
	}
	lin := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

// wcagContrast is the WCAG contrast ratio of a and b, in [1,21].
func wcagContrast(a, b string) float64 {
	la, lb := wcagLuminance(a), wcagLuminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

// adaptFill makes a hand-set fill fit the theme and guarantees that one of the
// two inks reads on the result at WCAG AA (scored on the fill's own RGB, so
// for opaque fills; a translucent fill is judged ignoring its backdrop). On dark
// a pastel becomes a dark tint of the same hue; on light the fill is kept unless
// it falls in the mid band where neither ink reaches AA, and is then nudged just
// far enough.
func adaptFill(fill string, dark bool) string {
	c, err := csscolorparser.Parse(fill)
	if err != nil {
		return fill
	}
	h, s, l, a := hsl(c)
	adapted := false
	if dark && wcagLuminance(fill) > darkFillMaxLuminance {
		s, l, adapted = math.Min(s, darkFillSaturation), darkFillLightness, true
	}
	out := fill
	if adapted {
		out = csscolorparser.FromHsl(h, s, l, a).HexString()
	}
	if bestInkContrast(out) >= minInkContrast {
		return out
	}
	step := 0.01
	if wcagLuminance(out) < 0.185 { // nearer the light ink: darken
		step = -step
	}
	for l = hslLightness(out); l > 0 && l < 1 && bestInkContrast(out) < minInkContrast; {
		l += step
		out = csscolorparser.FromHsl(h, s, l, a).HexString()
	}
	return out
}

func bestInkContrast(fill string) float64 {
	return math.Max(wcagContrast(fill, contrastDarkInk), wcagContrast(fill, contrastLightInk))
}

func hsl(c csscolorparser.Color) (h, s, l, a float64) {
	v := c.Hsl()
	return v[0], v[1], v[2], v[3]
}

func hslLightness(fill string) float64 {
	c, _ := csscolorparser.Parse(fill)
	_, _, l, _ := hsl(c)
	return l
}
