package main

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var offsetValueRe = regexp.MustCompile(`stroke-dashoffset:[^;]*;`)

func TestAnimFrameSVG_D2OneAnimatedEdge(t *testing.T) {
	for _, sketch := range []string{"0", "1"} {
		t.Run("sketch="+sketch, func(t *testing.T) {
			t.Setenv("AEYE_D2_THEME", "200")
			t.Setenv("AEYE_D2_SKETCH", sketch)
			svg, err := compileD2SVG("a -> b: {style.animated: true}", "")
			if err != nil {
				t.Fatal(err)
			}
			if !svgAnimates(svg) {
				t.Fatal("svgAnimates = false for an animated edge")
			}
			const n = 12
			want := offsetValueRe.ReplaceAll(svg, nil)
			frames := make([][]byte, n)
			for k := range frames {
				frames[k] = animFrameSVG(svg, k, n)
				if !bytes.Equal(offsetValueRe.ReplaceAll(frames[k], nil), want) {
					t.Fatalf("frame %d differs from input outside the offset value", k)
				}
			}
			for i := range frames {
				for j := i + 1; j < n; j++ {
					if bytes.Equal(frames[i], frames[j]) {
						t.Fatalf("frames %d and %d are identical", i, j)
					}
				}
			}
			if !bytes.Equal(animFrameSVG(svg, 12, n), frames[0]) {
				t.Error("frame 12 != frame 0")
			}
			if !bytes.Equal(animFrameSVG(svg, 13, n), frames[1]) {
				t.Error("frame 13 != frame 1")
			}
			if !bytes.Contains(frames[0], []byte("stroke-dashoffset:0.0000;")) {
				t.Error("frame 0 lacks stroke-dashoffset:0.0000;")
			}
			// One loop is one dash period, so each frame shifts by period/n.
			edge := func(svg []byte) []byte {
				for _, tag := range animPathTagRe.FindAll(svg, -1) {
					if animEdgeRe.Match(tag) {
						return tag
					}
				}
				return nil
			}
			dash := animDasharrayRe.FindSubmatch(edge(svg))
			off := animOffsetRe.FindSubmatch(edge(frames[1]))
			if dash == nil || off == nil {
				t.Fatal("no dasharray / dashoffset in the animated edge")
			}
			d, _ := strconv.ParseFloat(string(dash[1]), 64)
			g, _ := strconv.ParseFloat(string(dash[2]), 64)
			o, _ := strconv.ParseFloat(string(off[2]), 64)
			if got := math.Abs(o) * n; math.Abs(got-(d+g)) > 1e-3 {
				t.Errorf("|offset(1)|*n = %v, want the dash period %v", got, d+g)
			}
		})
	}
}

func TestAnimNum(t *testing.T) {
	negZero := 0.0
	negZero = -negZero
	for _, tc := range []struct {
		in   float64
		want string
	}{
		{0, "0.0000"},
		{negZero, "0.0000"},
		{-0.00001, "0.0000"},
		{-2.5, "-2.5000"},
		{2.5, "2.5000"},
	} {
		if got := animNum(tc.in); got != tc.want {
			t.Errorf("animNum(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAnimFrameSVG_NoAnimatedEdge(t *testing.T) {
	t.Setenv("AEYE_D2_THEME", "200")
	svg, err := compileD2SVG("a -> b", "")
	if err != nil {
		t.Fatal(err)
	}
	if svgAnimates(svg) {
		t.Fatal("svgAnimates = true for a static diagram")
	}
	if got := animFrameSVG(svg, 5, 12); !bytes.Equal(got, svg) {
		t.Error("static svg changed")
	}
}

func TestAnimFrameSVG_Direction(t *testing.T) {
	tag := func(offset, extra string) []byte {
		return fmt.Appendf(nil, `<svg><path class="connection animated-connection" style="stroke-width:2;stroke-dasharray:6,4;stroke-dashoffset:%s;animation: dashdraw 1s linear infinite;%s"/></svg>`, offset, extra)
	}
	for _, tc := range []struct {
		name string
		svg  []byte
		want string
	}{
		{"negative", tag("-100", ""), "stroke-dashoffset:-2.5000;"},
		{"positive", tag("100", ""), "stroke-dashoffset:2.5000;"},
		{"reverse", tag("-100", "animation-direction: reverse;"), "stroke-dashoffset:2.5000;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := animFrameSVG(tc.svg, 3, 12); !bytes.Contains(got, []byte(tc.want)) {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestAnimFrameSVG_ClassHooks(t *testing.T) {
	svg := []byte(`<svg viewBox="0 0 10 10"><g class="edge aeye-flow"><path d="M0 0L5 5"/></g><g class="aeye-pulse"/><g class="aeye-glow"/></svg>`)
	if !svgAnimates(svg) {
		t.Fatal("svgAnimates = false for class hooks")
	}
	const n = 12
	for k := range n {
		got := string(animFrameSVG(svg, k, n))
		if c := strings.Count(got, "<style>"); c != 1 {
			t.Fatalf("frame %d: %d <style> elements", k, c)
		}
		if !strings.HasSuffix(got, "</style></svg>") {
			t.Fatalf("frame %d: style not immediately before </svg>", k)
		}
		css := got[strings.Index(got, "<style>"):]
		for _, want := range []string{
			".aeye-flow path, path.aeye-flow",
			"stroke-dashoffset: " + animNum(-float64(k)),
			"opacity: ",
			"filter: brightness(",
		} {
			if !strings.Contains(css, want) {
				t.Errorf("frame %d: css lacks %q: %s", k, want, css)
			}
		}
	}
	if !bytes.Equal(animFrameSVG(svg, n, n), animFrameSVG(svg, 0, n)) {
		t.Error("frame n != frame 0")
	}
	f0 := string(animFrameSVG(svg, 0, n))
	if !strings.Contains(f0, "opacity: 1.0000") || !strings.Contains(f0, "brightness(1.0000)") {
		t.Errorf("frame 0 not neutral: %s", f0)
	}
	for _, tc := range []struct {
		k                   int
		opacity, brightness string
	}{{3, "0.8000", "1.1500"}, {6, "0.6000", "1.3000"}} {
		got := string(animFrameSVG(svg, tc.k, n))
		if !strings.Contains(got, "opacity: "+tc.opacity) || !strings.Contains(got, "brightness("+tc.brightness+")") {
			t.Errorf("frame %d: want opacity %s, brightness %s: %s", tc.k, tc.opacity, tc.brightness, got)
		}
	}
	if svgAnimates([]byte(`<svg><g class="aeye-flowing"/></svg>`)) {
		t.Error("aeye-flowing must not match")
	}
}

func animateDoc(durs ...string) []byte {
	var b strings.Builder
	for _, d := range durs {
		b.WriteString(`<animate attributeName="opacity" from="0" to="1" dur="` + d + `" repeatCount="indefinite"/>`)
	}
	return smilDoc("", b.String())
}

func TestAnimLoops(t *testing.T) {
	for _, tc := range []struct {
		name, class string
		want        int
	}{
		{"once", "aeye-once", 1},
		{"three", "aeye-loops-3", 3},
		{"zero is forever", "aeye-loops-0", 0},
		{"absent", "connection", 0},
		{"clamped", "aeye-loops-5000", animLoopsMax},
		{"among other classes", "shape aeye-pulse aeye-loops-4 aeye-flow", 4},
		{"once among other classes", "shape aeye-once", 1},
		{"unparsable", "aeye-loops-x", 0},
		{"empty count", "aeye-loops-", 0},
		{"negative", "aeye-loops--2", 0},
		{"prefix of another class", "aeye-onceish", 0},
		{"first match wins", "aeye-loops-2 aeye-once", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg := []byte(`<svg><g class="` + tc.class + `"/></svg>`)
			if got := animLoops(svg); got != tc.want {
				t.Errorf("animLoops(class=%q) = %d, want %d", tc.class, got, tc.want)
			}
		})
	}
	if got := animLoops([]byte(`<svg><g class="a"/><g class="aeye-loops-2"/><g class="aeye-once"/></svg>`)); got != 2 {
		t.Errorf("first of several elements = %d, want 2", got)
	}
}

func TestSmilLoopMS(t *testing.T) {
	d2, err := compileD2SVG("a -> b: {style.animated: true}", "")
	if err != nil {
		t.Fatal(err)
	}
	css := cssDoc(cssFade+` #r { animation: fade 2s linear infinite alternate }`, "")
	cases := []struct {
		name string
		svg  []byte
		want int
	}{
		{"single", animateDoc("2s"), 2000},
		{"lcm", animateDoc("2s", "3s"), 6000},
		{"same", animateDoc("1.5s", "1500ms"), 1500},
		{"over cap uses longest", animateDoc("5s", "7s", "11s"), 11000},
		{"css alternate doubles", css, 4000},
		{"static", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0},
		{"hooks only", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path class="aeye-flow" d="M0 0L5 5"/></svg>`), 0},
		{"D2 only", d2, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := smilLoopMS(c.svg); got != c.want {
				t.Errorf("smilLoopMS = %d, want %d", got, c.want)
			}
		})
	}
}

func TestAnimFrameSVGStandardAnimation(t *testing.T) {
	svg := animateDoc("2s")
	if !svgAnimates(svg) {
		t.Fatal("svgAnimates = false for SMIL")
	}
	const n = 12
	f0 := animFrameSVG(svg, 0, n)
	if !bytes.Equal(animFrameSVG(svg, n, n), f0) {
		t.Error("frame n != frame 0")
	}
	f1 := animFrameSVG(svg, 1, n)
	if bytes.Equal(f1, f0) {
		t.Error("frame 1 == frame 0")
	}
	if got := smilAttr(t, f1, "r", "opacity"); got != "0.0833" {
		t.Errorf("frame 1 opacity = %q, want 0.0833", got)
	}
}

func TestAnimFrameSVGMixedHookAndAnimate(t *testing.T) {
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path class="aeye-flow" d="M0 0L5 5"/>` +
		`<rect id="r" width="1" height="1"><animate attributeName="opacity" from="0" to="1" dur="1200ms" repeatCount="indefinite"/></rect></svg>`)
	out := animFrameSVG(svg, 6, 12)
	if !bytes.Contains(out, []byte("stroke-dashoffset: -6.0000")) {
		t.Errorf("hook offset missing:\n%s", out)
	}
	if got := smilAttr(t, out, "r", "opacity"); got != "0.5" {
		t.Errorf("opacity = %q, want 0.5", got)
	}
}

func TestAnimFrameSVGD2EdgeWithAnimate(t *testing.T) {
	d2, err := compileD2SVG("a -> b: {style.animated: true}", "")
	if err != nil {
		t.Fatal(err)
	}
	svg := bytes.Replace(d2, []byte("</svg>"), []byte(`<rect id="r" width="1" height="1"><animate attributeName="opacity" from="0" to="1" dur="1200ms" repeatCount="indefinite"/></rect></svg>`), 1)
	f0, f3 := animFrameSVG(svg, 0, 12), animFrameSVG(svg, 3, 12)
	edge := func(s []byte) string {
		for _, tag := range animPathTagRe.FindAll(s, -1) {
			if animEdgeRe.Match(tag) {
				return string(animOffsetRe.Find(tag))
			}
		}
		return ""
	}
	if edge(f0) == edge(f3) {
		t.Errorf("D2 dashoffset did not shift: %q", edge(f3))
	}
	if got := smilAttr(t, f3, "r", "opacity"); got != "0.25" {
		t.Errorf("opacity = %q, want 0.25", got)
	}
}

func TestAnimFrameSVGStaticByteIdentical(t *testing.T) {
	svg := []byte("<svg xmlns='http://www.w3.org/2000/svg'><circle r='3'/><text>a &amp; b</text></svg>")
	for k := range 12 {
		if !bytes.Equal(animFrameSVG(svg, k, 12), svg) {
			t.Fatalf("frame %d changed a static SVG", k)
		}
	}
}
