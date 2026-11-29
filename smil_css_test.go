package main

import (
	"bytes"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const cssFade = `@keyframes fade { from { opacity: 0 } to { opacity: 1 } }`

func cssDoc(style, rectAttrs string) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><style><![CDATA[` + style + `]]></style>` +
		`<rect id="r" ` + rectAttrs + `/></svg>`)
}

// cssStyleDecl returns the value of a style declaration on element r, "" if absent.
func cssStyleDecl(t *testing.T, svg []byte, prop string) string {
	t.Helper()
	m := regexp.MustCompile(`(?:^|;)\s*` + regexp.QuoteMeta(prop) + `:([^;]*)`).FindStringSubmatch(smilAttr(t, svg, "r", "style"))
	if m == nil {
		return ""
	}
	return m[1]
}

func cssOpacity(t *testing.T, svg []byte, tMS float64) float64 {
	t.Helper()
	got := cssStyleDecl(t, smilSample(svg, tMS), "opacity")
	v, err := strconv.ParseFloat(got, 64)
	if err != nil {
		t.Fatalf("t=%v: opacity %q is not a number", tMS, got)
	}
	return v
}

func TestCSSSampleValues(t *testing.T) {
	cases := []struct {
		name  string
		style string
		attrs string
		wants map[float64]string
	}{
		{"shorthand", cssFade + ` #r { animation: fade 2s linear infinite }`, "",
			map[float64]string{0: "0", 1000: "0.5", 1999: "0.9995", 2000: "0", 3000: "0.5"}},
		{"longhands", cssFade + ` rect { animation-name: fade; animation-duration: 2000ms; animation-timing-function: linear; animation-iteration-count: infinite }`, "",
			map[float64]string{0: "0", 1000: "0.5"}},
		{"percent keyframes", `@keyframes k { 0% { opacity: 0 } 25% { opacity: 1 } 100% { opacity: 0 } } #r { animation: k 4s linear infinite }`, "",
			map[float64]string{0: "0", 1000: "1", 2500: "0.5"}},
		{"comma percent selector", `@keyframes k { 0%, 100% { opacity: 0 } 50% { opacity: 1 } } #r { animation: k 2s linear infinite }`, "",
			map[float64]string{0: "0", 1000: "1", 2000: "0"}},
		{"missing endpoint uses base", `@keyframes k { 50% { opacity: 1 } } #r { animation: k 2s linear infinite }`, `opacity="0.2"`,
			map[float64]string{0: "0.2", 1000: "1", 500: "0.6"}},
		{"delay", cssFade + ` #r { animation: fade 2s linear 1s infinite }`, "",
			map[float64]string{500: "", 1000: "0", 2000: "0.5"}},
		{"finite count reverts", cssFade + ` #r { animation: fade 1s linear 2 }`, "",
			map[float64]string{500: "0.5", 1500: "0.5", 2500: ""}},
		{"forwards freezes", cssFade + ` #r { animation: fade 1s linear 2 forwards }`, "",
			map[float64]string{2500: "1"}},
		{"reverse", cssFade + ` #r { animation: fade 2s linear infinite reverse }`, "",
			map[float64]string{0: "1", 500: "0.75"}},
		{"alternate", cssFade + ` #r { animation: fade 2s linear infinite alternate }`, "",
			map[float64]string{500: "0.25", 2500: "0.75", 3000: "0.5", 4000: "0"}},
		{"fill color", `@keyframes k { from { fill: #ff0000 } to { fill: #0000ff } } #r { animation: k 2s linear infinite }`, "",
			map[float64]string{0: "#ff0000", 1000: "#800080"}},
		{"stroke-dashoffset", `@keyframes k { from { stroke-dashoffset: 0 } to { stroke-dashoffset: 12 } } #r { animation: k 2s linear infinite }`, "",
			map[float64]string{1000: "6"}},
		{"unit kept", `@keyframes k { from { stroke-width: 1px } to { stroke-width: 5px } } #r { animation: k 2s linear infinite }`, "",
			map[float64]string{1000: "3px"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := cssDoc(c.style, c.attrs)
			for tMS, want := range c.wants {
				out := smilSample(in, tMS)
				prop := "opacity"
				switch c.name {
				case "fill color":
					prop = "fill"
				case "stroke-dashoffset":
					prop = "stroke-dashoffset"
				case "unit kept":
					prop = "stroke-width"
				}
				if got := cssStyleDecl(t, out, prop); got != want {
					t.Errorf("t=%v: %s = %q, want %q (%s)", tMS, prop, got, want, out)
				}
			}
		})
	}
}

func TestCSSGeometryWrittenAsAttribute(t *testing.T) {
	in := cssDoc(`@keyframes k { from { r: 10 } to { r: 20 } } #r { animation: k 2s linear infinite }`, "")
	if got := smilAttr(t, smilSample(in, 1000), "r", "r"); got != "15" {
		t.Errorf("r = %q, want 15", got)
	}
}

func TestCSSTimingFunctions(t *testing.T) {
	mid := func(timing string) float64 {
		return cssOpacity(t, cssDoc(cssFade+` #r { animation: fade 2s `+timing+` infinite }`, ""), 1000)
	}
	near := func(name string, got, want float64) {
		t.Helper()
		if got < want-0.01 || got > want+0.01 {
			t.Errorf("%s midpoint = %v, want ~%v", name, got, want)
		}
	}
	near("linear", mid("linear"), 0.5)
	near("ease", mid("ease"), 0.8024)
	near("ease-in", mid("ease-in"), 0.3153)
	near("ease-out", mid("ease-out"), 0.6847)
	near("ease-in-out", mid("ease-in-out"), 0.5)
	near("cubic-bezier linear", mid("cubic-bezier(0, 0, 1, 1)"), 0.5)
	near("cubic-bezier", mid("cubic-bezier(0.42, 0, 1, 1)"), 0.3153)
	near("default is ease", cssOpacity(t, cssDoc(cssFade+` #r { animation: fade 2s infinite }`, ""), 1000), 0.8024)
}

func TestCSSTransform(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"rotate", "rotate(0)", "rotate(360deg)", "rotate(180)"},
		{"translate", "translate(0px, 0px)", "translate(10px, 20px)", "translate(5 10)"},
		{"scale", "scale(1)", "scale(2)", "scale(1.5 1.5)"},
		{"combined", "translate(0, 0) scale(1)", "translate(10, 20) scale(2)", "translate(5 10) scale(1.5 1.5)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := cssDoc(`@keyframes k { from { transform: `+c.from+` } to { transform: `+c.to+` } } #r { animation: k 2s linear infinite }`, `transform="translate(99 99)"`)
			out := smilSample(in, 1000)
			if got := smilAttr(t, out, "r", "transform"); got != c.want {
				t.Errorf("transform = %q, want %q", got, c.want)
			}
		})
	}
	t.Run("mismatched functions ignored", func(t *testing.T) {
		in := cssDoc(`@keyframes k { from { transform: rotate(0) } to { transform: scale(2) } } #r { animation: k 2s linear infinite }`, "")
		if !bytes.Equal(smilSample(in, 1000), in) {
			t.Error("mismatched transform lists must stay static")
		}
	})
}

func TestCSSSelectors(t *testing.T) {
	anim := `{ animation: fade 2s linear infinite }`
	for name, sel := range map[string]string{"tag": "rect", "class": ".c", "id": "#r", "list": ".nope, #x, .c"} {
		t.Run(name, func(t *testing.T) {
			if got := cssOpacity(t, cssDoc(cssFade+sel+anim, `class="a c"`), 1000); got != 0.5 {
				t.Errorf("opacity = %v, want 0.5", got)
			}
		})
	}
	for _, sel := range []string{"g > rect", "svg rect", "rect:hover", "rect.c", "[id=r]", "*", "rect + rect", "@media print { #r"} {
		t.Run("ignored "+sel, func(t *testing.T) {
			in := cssDoc(cssFade+sel+anim+`}`, `class="c"`)
			if !bytes.Equal(smilSample(in, 1000), in) {
				t.Error("unsupported selector must leave the SVG untouched")
			}
		})
	}
	t.Run("id beats tag", func(t *testing.T) {
		in := cssDoc(cssFade+`@keyframes slow { from { opacity: 0 } to { opacity: 1 } } #r { animation: fade 2s linear infinite } rect { animation: slow 4s linear infinite }`, "")
		if got := cssOpacity(t, in, 1000); got != 0.5 {
			t.Errorf("opacity = %v, want 0.5 from the id rule", got)
		}
	})
}

func TestCSSInlineStyle(t *testing.T) {
	in := cssDoc(cssFade, `style="fill:red; animation: fade 2s linear infinite"`)
	out := smilSample(in, 1000)
	if got := cssStyleDecl(t, out, "opacity"); got != "0.5" {
		t.Errorf("opacity = %q, want 0.5 (%s)", got, out)
	}
	if got := cssStyleDecl(t, out, "fill"); got != "red" {
		t.Errorf("fill = %q, want the inline value kept", got)
	}
}

func TestCSSUnsupportedStaysStatic(t *testing.T) {
	cases := map[string][]byte{
		"unknown property":    cssDoc(`@keyframes k { from { color: red } to { color: blue } } #r { animation: k 2s infinite }`, ""),
		"no keyframes":        cssDoc(`#r { animation: missing 2s infinite }`, ""),
		"zero duration":       cssDoc(cssFade+` #r { animation: fade 0s infinite }`, ""),
		"multiple animations": cssDoc(cssFade+` #r { animation: fade 2s infinite, fade 3s infinite }`, ""),
		"animation none":      cssDoc(cssFade+` #r { animation: none }`, ""),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if svgAnimates(in) {
				t.Error("svgAnimates = true")
			}
			if !bytes.Equal(smilSample(in, 1000), in) {
				t.Error("smilSample changed the input")
			}
		})
	}
}

func TestCSSAnimates(t *testing.T) {
	if !smilAnimates(cssDoc(cssFade+` #r { animation: fade 2s infinite }`, "")) {
		t.Error("smilAnimates = false for CSS keyframes")
	}
}

func TestCSSSeamlessLoop(t *testing.T) {
	for name, style := range map[string]string{
		"infinite":  cssFade + ` #r { animation: fade 2s ease infinite }`,
		"alternate": cssFade + ` #r { animation: fade 2s ease infinite alternate }`,
		"delay":     cssFade + ` #r { animation: fade 1.5s ease-in-out 0s infinite reverse }`,
	} {
		t.Run(name, func(t *testing.T) {
			in := cssDoc(style, "")
			period := 2000.0
			if name == "alternate" {
				period = 4000
			}
			if name == "delay" {
				period = 1500
			}
			for _, tMS := range []float64{0, 250, 777, 1333} {
				if a, b := smilSample(in, tMS), smilSample(in, tMS+period); !bytes.Equal(a, b) {
					t.Errorf("t=%v and t+period differ:\n%s\n%s", tMS, a, b)
				}
			}
		})
	}
}

func TestCSSExcludesD2Dashdraw(t *testing.T) {
	d2, err := compileD2SVG("a -> b: {style.animated: true}", "")
	if err != nil {
		t.Fatal(err)
	}
	synthetic := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><style>@keyframes dashdraw { from { stroke-dashoffset: 0 } to { stroke-dashoffset: 10 } }</style>` +
		`<path id="e" class="animated-connection" style="animation: dashdraw 0.5s linear infinite" d="M0 0L5 5"/></svg>`)
	for name, in := range map[string][]byte{"compiled": d2, "synthetic": synthetic} {
		t.Run(name, func(t *testing.T) {
			if !bytes.Equal(smilSample(in, 200), in) {
				t.Error("D2 animated edge must stay untouched")
			}
			if svgAnimates(in) && name == "synthetic" && smilAnimates(in) {
				t.Error("smilAnimates counted a D2 edge")
			}
		})
	}
}

func cssDocBody(style, body string) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><style><![CDATA[` + style + `]]></style>` + body + `</svg>`)
}

func cssHostileDocs() map[string][]byte {
	positions := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "%g%%,", float64(i)/float64(n)*100)
		}
		return strings.TrimSuffix(b.String(), ",")
	}
	decls := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "p%d:0;", i)
		}
		return b.String()
	}
	rules := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, ".c%d { animation: fade 2s linear infinite }", i)
		}
		return b.String()
	}
	var stops strings.Builder
	for i := range 100000 {
		fmt.Fprintf(&stops, "%g%% { opacity: 0 }", float64(i)/1000)
	}
	return map[string][]byte{
		"selector list x declarations": cssDocBody(`@keyframes k { `+positions(3000)+` { `+decls(3000)+` } } .a { animation: k 2s }`,
			strings.Repeat(`<g class="a"/>`, 5000)),
		"300k selector list": cssDocBody(cssFade+strings.Repeat(".a,", 300000)+` .a { animation: fade 2s }`,
			strings.Repeat(`<g class="a"/>`, 5000)),
		"100k keyframe stops": cssDocBody(`@keyframes k { `+stops.String()+` } .a { animation: k 2s }`,
			strings.Repeat(`<rect class="a"/>`, 5000)),
		"65 selectors in a block": cssDocBody(`@keyframes k { `+positions(65)+` { opacity: 0 } } .a { animation: k 2s }`, `<rect class="a"/>`),
		"65 distinct positions": cssDocBody(`@keyframes k { `+strings.ReplaceAll(positions(65), ",", " { opacity: 0 } ")+` { opacity: 1 } } .a { animation: k 2s }`,
			`<rect class="a"/>`),
		"257 rules": cssDocBody(cssFade+rules(257), `<rect class="c0"/>`),
		"oversized style": cssDocBody(cssFade+` .a { animation: fade 2s }`+"/*"+strings.Repeat("x", 70<<10)+"*/",
			`<rect class="a"/>`),
	}
}

func TestCSSHostileSheetsStayStaticAndFast(t *testing.T) {
	for name, in := range cssHostileDocs() {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			animates := svgAnimates(in)
			out := smilSample(in, 500)
			if d := time.Since(start); d > time.Second {
				t.Errorf("took %v", d)
			}
			if animates {
				t.Error("svgAnimates = true")
			}
			if !bytes.Equal(out, in) {
				t.Error("smilSample changed the input")
			}
		})
	}
}

func TestCSSMixedCaseAnimationName(t *testing.T) {
	const style = `@keyframes fadeIn { from { opacity: 0 } to { opacity: 1 } }`
	for name, rule := range map[string]string{
		"shorthand": `#r { animation: fadeIn 2s LINEAR Infinite }`,
		"longhand":  `#r { animation-name: fadeIn; animation-duration: 2s; animation-timing-function: linear }`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := cssOpacity(t, cssDoc(style+rule, ""), 1000); got != 0.5 {
				t.Errorf("opacity = %v, want 0.5", got)
			}
		})
	}
}

func TestCSSClassRulesApplyInSourceOrder(t *testing.T) {
	const style = `@keyframes slow { from { opacity: 0 } to { opacity: 1 } }` + cssFade +
		`.a { animation: fade 2s linear infinite } .b { animation: slow 4s linear infinite }`
	for _, class := range []string{"a b", "b a", "b a b"} {
		if got := cssOpacity(t, cssDoc(style, `class="`+class+`"`), 1000); got != 0.25 {
			t.Errorf("class %q: opacity = %v, want 0.25 from the later .b rule", class, got)
		}
	}
}

func TestCSSBadTimingValuesStayStatic(t *testing.T) {
	for name, anim := range map[string]string{
		"huge bezier y": `fade 2s cubic-bezier(0, 1e308, 1, 1) infinite`,
		"huge delay":    `fade 2s 1e400s infinite`,
		"huge duration": `fade 99999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999999s infinite`,
	} {
		t.Run(name, func(t *testing.T) {
			in := cssDoc(cssFade+` #r { animation: `+anim+` }`, "")
			if !bytes.Equal(smilSample(in, 1000), in) {
				t.Error("must stay static")
			}
		})
	}
}

const smilFadeIn = `<rect id="s" width="5" height="5"><animate attributeName="opacity" from="0" to="1" dur="2s" repeatCount="indefinite"/></rect>`

func TestCSSHostileSheetKeepsSMIL(t *testing.T) {
	for name, hostile := range cssHostileDocs() {
		t.Run(name, func(t *testing.T) {
			in := bytes.Replace(hostile, []byte("</svg>"), []byte(smilFadeIn+"</svg>"), 1)
			start := time.Now()
			out := smilSample(in, 500)
			if d := time.Since(start); d > time.Second {
				t.Errorf("took %v", d)
			}
			if got := smilAttr(t, out, "s", "opacity"); got != "0.25" {
				t.Errorf("SMIL opacity = %q, want 0.25", got)
			}
		})
	}
}

func TestCSSCapsKeepSMILAndValidCSS(t *testing.T) {
	var steps strings.Builder
	for i := range 101 {
		fmt.Fprintf(&steps, "%d%% { opacity: 0 }", i)
	}
	t.Run("oversized font-face style", func(t *testing.T) {
		in := cssDocBody(`@font-face { src: url(data:font/woff2;base64,`+strings.Repeat("A", 70<<10)+`) }`, smilFadeIn)
		if got := smilAttr(t, smilSample(in, 500), "s", "opacity"); got != "0.25" {
			t.Errorf("SMIL opacity = %q, want 0.25", got)
		}
	})
	t.Run("unused 101-step keyframes", func(t *testing.T) {
		in := cssDocBody(`@keyframes big { `+steps.String()+` }`, smilFadeIn)
		if got := smilAttr(t, smilSample(in, 500), "s", "opacity"); got != "0.25" {
			t.Errorf("SMIL opacity = %q, want 0.25", got)
		}
	})
	t.Run("over-limit keyframes keep the others", func(t *testing.T) {
		in := cssDocBody(`@keyframes big { `+steps.String()+` } `+cssFade+` #r { animation: fade 2s linear infinite }`, `<rect id="r"/>`)
		if got := cssOpacity(t, in, 1000); got != 0.5 {
			t.Errorf("opacity = %v, want 0.5", got)
		}
	})
	t.Run("over-limit keyframes drop an earlier same-name sheet", func(t *testing.T) {
		in := cssDocBody(cssFade+` @keyframes fade { `+steps.String()+` } #r { animation: fade 2s linear infinite }`, `<rect id="r"/>`)
		if svgAnimates(in) {
			t.Error("svgAnimates = true, want the later over-limit definition to win and drop the name")
		}
	})
}

func TestCSSRepeatedClassTokensStayBounded(t *testing.T) {
	var rules strings.Builder
	for range 256 {
		rules.WriteString(`.a { animation: fade 2s linear infinite }`)
	}
	in := cssDocBody(cssFade+rules.String(), `<rect id="r" class="`+strings.Repeat("a ", 100000)+`"/>`)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	plan := smilBuildPlan(in)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if elapsed > time.Second {
		t.Errorf("took %v", elapsed)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 64<<20 {
		t.Errorf("allocated %d MiB", alloc>>20)
	}
	if plan.doc == nil {
		t.Error("the repeated class must still animate")
	}
}

func TestCSSUnanimatablePropsDontCountAsCandidates(t *testing.T) {
	// The unparseable properties fail cssPropTrack on every element; only the
	// opacity tracks (100 < smilMaxAnims) are real.
	const keyframes = `@keyframes k { from { opacity: 0; x: a; y: a; cx: a; cy: a; r: a; width: a; height: a } to { opacity: 1; x: b; y: b; cx: b; cy: b; r: b; width: b; height: b } }`
	in := cssDocBody(keyframes+` .a { animation: k 2s linear infinite }`, strings.Repeat(`<rect class="a"/>`, 100))
	if !svgAnimates(in) {
		t.Error("document went static")
	}
}
