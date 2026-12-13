package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mazznoer/csscolorparser"
	"oss.terrastruct.com/d2/d2graph"
	"oss.terrastruct.com/d2/lib/label"
)

func TestContrastInk(t *testing.T) {
	for _, c := range []struct{ fill, want string }{
		{"#dcfce7", contrastDarkInk},  // light pastel green
		{"#ffedd5", contrastDarkInk},  // light pastel orange
		{"#ffffff", contrastDarkInk},  // white
		{"#1e1e2e", contrastLightInk}, // theme-dark base
		{"#000000", contrastLightInk}, // black
		{"#2563eb", contrastLightInk}, // mid-dark blue (L≈0.38)
	} {
		if got := contrastInk(c.fill); got != c.want {
			t.Errorf("contrastInk(%s) = %s, want %s", c.fill, got, c.want)
		}
	}
}

// renderSrc compiles d2 source to SVG through the real pipeline — sketch off for
// determinism, dark theme so theme-default labels are light (never our inks).
func renderSrc(t *testing.T, src string) string {
	t.Helper()
	return renderSrcTheme(t, "200", src)
}

// renderSrcTheme is renderSrc with an explicit d2 theme, so a case can run under
// the light palette where a wrongly-inked label actually vanishes.
func renderSrcTheme(t *testing.T, theme, src string) string {
	t.Helper()
	t.Setenv("AEYE_D2_SKETCH", "0")
	t.Setenv("AEYE_D2_THEME", theme)
	p := filepath.Join(t.TempDir(), "d.d2")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	svg, err := renderD2SVG(p)
	if err != nil {
		t.Fatalf("renderD2SVG: %v", err)
	}
	return string(svg)
}

// labelFill returns the fill of the <text> element whose body is exactly label,
// so a case can compare two labels' inks rather than merely spot an ink.
func labelFill(t *testing.T, svg, label string) string {
	t.Helper()
	re := regexp.MustCompile(`<text[^>]*fill="([^"]*)"[^>]*>` + regexp.QuoteMeta(label) + `</text>`)
	m := re.FindStringSubmatch(svg)
	if m == nil {
		t.Fatalf("no text label %q in svg", label)
	}
	return m[1]
}

func TestContrastLabelsUserLightFillGetsDarkInk(t *testing.T) {
	svg := renderSrcTheme(t, "105", `a: A {style.fill: "#fde8e8"}`+"\n")
	if !strings.Contains(svg, contrastDarkInk) {
		t.Fatalf("a light user fill should darken its label (%s); not found", contrastDarkInk)
	}
}

func TestContrastLabelsUserDarkFillGetsLightInk(t *testing.T) {
	svg := renderSrc(t, `a: A {style.fill: "#1e1e2e"}`+"\n")
	if !strings.Contains(svg, contrastLightInk) {
		t.Fatalf("a dark user fill should lighten its label (%s); not found", contrastLightInk)
	}
}

// Named CSS colors and #rgb shorthand must contrast too — the hex-only gate used
// to skip them, so a light named fill (roster.d2's lightgreen/gold) sat
// light-on-light under the dark theme.
func TestContrastLabelsResolvesNamedAndShorthandFills(t *testing.T) {
	for _, c := range []struct {
		name, fill, wantInk string
	}{
		{"light named", "lightgreen", contrastDarkInk},
		{"light named gold", "gold", contrastDarkInk},
		{"dark named", "navy", contrastLightInk},
		{"light shorthand", `"#efe"`, contrastDarkInk},
		{"dark shorthand", `"#123"`, contrastLightInk},
	} {
		t.Run(c.name, func(t *testing.T) {
			svg := renderSrcTheme(t, "105", "a: A {style.fill: "+c.fill+"}\n")
			if !strings.Contains(svg, c.wantInk) {
				t.Fatalf("fill %s should ink %s; not found", c.fill, c.wantInk)
			}
		})
	}
}

// A fully transparent fill is no fill: the shape keeps the theme label color
// exactly like an unfilled one, under every theme.
func TestContrastLabelsTransparentFillKeepsThemeInk(t *testing.T) {
	for _, theme := range []string{"105", "200"} {
		t.Run("theme"+theme, func(t *testing.T) {
			src := "a: \"no fill\"\nb: \"transparent\" { style: { fill: transparent } }\n"
			svg := renderSrcTheme(t, theme, src)
			unfilled := labelFill(t, svg, "no fill")
			transparent := labelFill(t, svg, "transparent")
			if transparent != unfilled {
				t.Errorf("transparent fill label = %s, want the unfilled label's %s", transparent, unfilled)
			}
		})
	}
}

// Every full-transparency spelling csscolorparser accepts must be rejected as a
// fill, not just the keyword. d2's own grammar only takes "transparent" (it
// refuses rgba()/8-digit hex as a fill value), so the other spellings are pinned
// here at the gate; a partially transparent fill is still a fill.
func TestResolvableFillRejectsFullyTransparent(t *testing.T) {
	for _, fill := range []string{"transparent", "rgba(0,0,0,0)", "#00000000", "#0000", "hsla(0,0%,0%,0)"} {
		if resolvableFill(fill) {
			t.Errorf("resolvableFill(%q) = true, want false (fully transparent)", fill)
		}
	}
	for _, fill := range []string{"rgba(0,0,0,0.5)", "lightgreen", "#efe", "#1e1e2e"} {
		if !resolvableFill(fill) {
			t.Errorf("resolvableFill(%q) = false, want true", fill)
		}
	}
	for _, fill := range []string{"url(#grad)", "N1"} {
		if resolvableFill(fill) {
			t.Errorf("resolvableFill(%q) = true, want false (not a concrete color)", fill)
		}
	}
}

func TestContrastLabelsLeavesThemeShapesAlone(t *testing.T) {
	// No custom fills: every label keeps its theme color, so our inks never appear.
	svg := renderSrc(t, "a -> b -> c\n")
	if strings.Contains(svg, contrastDarkInk) || strings.Contains(svg, contrastLightInk) {
		t.Fatalf("theme-default labels must not be recolored; an ink leaked:\n%.200s", svg)
	}
}

func TestContrastLabelsLeavesContainerLabelAlone(t *testing.T) {
	// A container's label is drawn above its fill, on the canvas — it must keep the
	// theme color (here: light, readable on the dark canvas), not be inked dark
	// against the fill. No edge labels, so nothing should darken.
	svg := renderSrc(t, "c: Outer {\n  style.fill: \"#fde8e8\"\n  a -> b\n}\n")
	if strings.Contains(svg, contrastDarkInk) {
		t.Fatalf("a container's outside label must not be inked against its fill:\n%.200s", svg)
	}
}

func TestContrastLabelsEdgeInsideFilledContainer(t *testing.T) {
	// An edge label drawn inside a light-filled container must darken too — the
	// connection carries no fill, so the old shape-only pass missed it.
	svg := renderSrcTheme(t, "105", "c: \"\" {\n  style.fill: \"#fde8e8\"\n  a -> b: hi\n}\n")
	if !strings.Contains(svg, contrastDarkInk) {
		t.Fatal("an edge label inside a light-filled container should darken")
	}
}

func TestContrastLabelsRespectsUserFontColor(t *testing.T) {
	// User chose both fill and font-color: the explicit font-color must win.
	svg := renderSrc(t, "a: A {\n  style.fill: \"#fde8e8\"\n  style.font-color: \"#00ff00\"\n}\n")
	if strings.Contains(svg, contrastDarkInk) {
		t.Fatal("an explicit font-color must not be overridden by the contrast pass")
	}
}

// shapeFills returns the rect fills of the svg's shapes in source order.
func shapeFills(t *testing.T, svg string) []string {
	t.Helper()
	var out []string
	re := regexp.MustCompile(`<g class="shape" ><rect[^>]*fill="(#[0-9a-fA-F]{6})"`)
	for _, m := range re.FindAllStringSubmatch(svg, -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		t.Fatal("no shape fills in svg")
	}
	return out
}

// shapeFill returns the fill and label ink of the sole shape labelled text.
func shapeFill(t *testing.T, svg, text string) (fill, ink string) {
	t.Helper()
	return shapeFills(t, svg)[0], labelFill(t, svg, text)
}

func hueOf(t *testing.T, c string) float64 {
	t.Helper()
	p, err := csscolorparser.Parse(c)
	if err != nil {
		t.Fatal(err)
	}
	return p.Hsl()[0]
}

func hueDiff(a, b float64) float64 {
	d := math.Abs(a - b)
	return math.Min(d, 360-d)
}

var pastels = []string{"#fde68a", "#d4f7dc", "#d5f5e3", "#fde2e2"}

func TestAdaptFillDark(t *testing.T) {
	for _, f := range append(pastels, "#c6e6ff", "#ffffff") {
		got := adaptFill(f, true)
		if l := wcagLuminance(got); l > 0.16 {
			t.Errorf("adaptFill(%s, dark) = %s, luminance %.3f > 0.16", f, got, l)
		}
		if f != "#ffffff" && hueDiff(hueOf(t, f), hueOf(t, got)) > 10 {
			t.Errorf("adaptFill(%s, dark) = %s changed hue", f, got)
		}
		if c := bestInkContrast(got); c < 4.5 {
			t.Errorf("adaptFill(%s, dark) = %s ink contrast %.2f", f, got, c)
		}
	}
	if got := adaptFill("#1e1e2e", true); got != "#1e1e2e" {
		t.Errorf("dark fill changed: %s", got)
	}
}

func TestAdaptFillLight(t *testing.T) {
	for _, f := range pastels {
		if got := adaptFill(f, false); got != f {
			t.Errorf("adaptFill(%s, light) = %s, want unchanged", f, got)
		}
	}
	// Sweep the grey ramp: every result reads at AA, and fills outside the
	// dead band are untouched.
	for v := 0; v <= 255; v++ {
		f := fmt.Sprintf("#%02x%02x%02x", v, v, v)
		for _, dark := range []bool{false, true} {
			got := adaptFill(f, dark)
			if c := bestInkContrast(got); c < 4.5 {
				t.Errorf("adaptFill(%s, dark=%v) = %s ink contrast %.2f", f, dark, got, c)
			}
			if !dark && bestInkContrast(f) >= 4.5 && got != f {
				t.Errorf("adaptFill(%s, light) = %s, want unchanged", f, got)
			}
		}
	}
}

func TestAdaptFillDarkBandStillTinted(t *testing.T) {
	// Luminance ~0.17: just above the dark cut, so it is tinted down.
	f := "#757575"
	if l := wcagLuminance(f); l < 0.164 || l > 0.18 {
		t.Fatalf("fixture luminance %.3f outside 0.164-0.18", l)
	}
	if got := adaptFill(f, true); wcagLuminance(got) > 0.16 {
		t.Errorf("adaptFill(%s, dark) = %s not tinted", f, got)
	}
}

func TestAdaptFillLightMidBand(t *testing.T) {
	for _, f := range []string{"#707070", "#747474", "#777777", "#7b7b7b", "#7e7e7e"} {
		l := wcagLuminance(f)
		if l < 0.16 || l > 0.21 {
			t.Fatalf("fixture %s luminance %.3f outside the band", f, l)
		}
		got := adaptFill(f, false)
		if c := bestInkContrast(got); c < 4.5 {
			t.Errorf("adaptFill(%s, light) = %s ink contrast %.2f", f, got, c)
		}
	}
}

func TestContrastFillsEndToEnd(t *testing.T) {
	for _, f := range pastels {
		src := "a: A {style.fill: \"" + f + "\"}\n"
		fill, ink := shapeFill(t, renderSrcTheme(t, "200", src), "A")
		if l := wcagLuminance(fill); l > 0.16 {
			t.Errorf("dark %s: fill %s luminance %.3f", f, fill, l)
		}
		if hueDiff(hueOf(t, f), hueOf(t, fill)) > 10 {
			t.Errorf("dark %s: fill %s changed hue", f, fill)
		}
		if c := wcagContrast(fill, ink); c < 4.5 {
			t.Errorf("dark %s: ink contrast %.2f", f, c)
		}
		fill, ink = shapeFill(t, renderSrcTheme(t, "105", src), "A")
		if fill != f {
			t.Errorf("light %s: fill changed to %s", f, fill)
		}
		if c := wcagContrast(fill, ink); c < 4.5 {
			t.Errorf("light %s: ink contrast %.2f", f, c)
		}
	}
}

func TestContrastFillsLeaveUnfilledAndRoleClassAlone(t *testing.T) {
	for _, theme := range []string{"105", "200"} {
		plain := renderSrcTheme(t, theme, "a: A\n")
		fillA := shapeFills(t, plain)[0]
		mixed := renderSrcTheme(t, theme, "a: A\nb: B {style.fill: \"#fde68a\"}\n")
		if got := shapeFills(t, mixed)[0]; got != fillA {
			t.Errorf("theme %s: unfilled fill %s, want %s", theme, got, fillA)
		}
		warn := renderSrcTheme(t, theme, "w: W {class: warn}\n")
		want := palette["warn"].light.fill
		if theme == "200" {
			want = palette["warn"].dark.fill
		}
		if want == "" { // dark role carries no fill: the theme's own shape fill
			want = fillA
		}
		if got := shapeFills(t, warn)[0]; !strings.EqualFold(got, want) {
			t.Errorf("theme %s: warn fill %s, want %s", theme, got, want)
		}
	}
}

func TestContrastEdgeLabelInsideFilledContainerReads(t *testing.T) {
	src := "c: \"\" {\n  style.fill: \"#fde68a\"\n  a -> b: hi\n}\n"
	for _, theme := range []string{"105", "200"} {
		svg := renderSrcTheme(t, theme, src)
		fill := shapeFills(t, svg)[0]
		if c := wcagContrast(fill, labelFill(t, svg, "hi")); c < 4.5 {
			t.Errorf("theme %s: edge label contrast %.2f on %s", theme, c, fill)
		}
	}
}

// Every user-filled label and every edge label inside a user-filled container in
// the committed diagrams reads at AA under a light and a dark theme.
func TestContrastDocsDiagramsReadable(t *testing.T) {
	files, err := filepath.Glob("docs/diagrams/*.d2")
	if err != nil || len(files) == 0 {
		t.Fatalf("no diagrams: %v", err)
	}
	for _, theme := range []string{"105", "200"} {
		t.Setenv("AEYE_D2_SKETCH", "0")
		t.Setenv("AEYE_D2_THEME", theme)
		for _, f := range files {
			src, err := os.ReadFile(f) //nolint:gosec // repo fixture
			if err != nil {
				t.Fatal(err)
			}
			diagram, graph, opts, err := compileD2(string(src), f)
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			contrastLabels(diagram, graph, paletteMode(*opts.ThemeID) == "dark")
			fills := map[string]string{}
			for _, obj := range graph.Objects {
				if obj.Style.Fill != nil && obj.Style.FontColor == nil && resolvableFill(obj.Style.Fill.Value) {
					fills[obj.AbsID()] = ""
				}
			}
			for _, s := range diagram.Shapes {
				if _, ok := fills[s.ID]; !ok {
					continue
				}
				fills[s.ID] = s.Fill
				if label.FromString(s.LabelPosition).IsOutside() {
					continue
				}
				if c := wcagContrast(s.Fill, s.Color); c < 4.5 {
					t.Errorf("%s theme %s: shape %s ink %s on %s = %.2f", f, theme, s.ID, s.Color, s.Fill, c)
				}
			}
			edges := map[string]*d2graph.Edge{}
			for _, e := range graph.Edges {
				edges[e.AbsID()] = e
			}
			for _, c := range diagram.Connections {
				e := edges[c.ID]
				if e == nil || e.Style.FontColor != nil {
					continue
				}
				if fill, ok := enclosingFill(commonContainer(e.Src, e.Dst), fills); ok {
					if r := wcagContrast(fill, c.Color); r < 4.5 {
						t.Errorf("%s theme %s: edge %s ink %s on %s = %.2f", f, theme, c.ID, c.Color, fill, r)
					}
				}
			}
		}
	}
}

// A translucent fill stays translucent when it is tinted, so a parent or the
// canvas still shows through.
func TestAdaptFillKeepsAlpha(t *testing.T) {
	out := adaptFill("rgba(253,230,138,0.5)", true)
	c, err := csscolorparser.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(c.A-0.5) > 0.01 {
		t.Errorf("adaptFill alpha = %.2f, want 0.5 (%s)", c.A, out)
	}
}
