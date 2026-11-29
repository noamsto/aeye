package main

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func smilDoc(rectAttrs, body string) []byte {
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="100" height="100">` +
		`<rect id="r" ` + rectAttrs + `>` + body + `</rect></svg>`)
}

// smilAttr returns attribute name of the element with the given id, "" if absent.
func smilAttr(t *testing.T, svg []byte, id, name string) string {
	t.Helper()
	tag := regexp.MustCompile(`<[a-zA-Z]+\s[^>]*\bid="` + id + `"[^>]*>`).Find(svg)
	if tag == nil {
		t.Fatalf("element %q not found in %s", id, svg)
	}
	m := regexp.MustCompile(`\s` + regexp.QuoteMeta(name) + `="([^"]*)"`).FindSubmatch(tag)
	if m == nil {
		return ""
	}
	return string(m[1])
}

func TestSmilAnimates(t *testing.T) {
	cases := []struct {
		name string
		svg  []byte
		want bool
	}{
		{"animate opacity", smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="2s" repeatCount="indefinite"/>`), true},
		{"set", smilDoc("", `<set attributeName="fill" to="red" begin="1s"/>`), true},
		{"animateTransform", smilDoc("", `<animateTransform attributeName="transform" type="rotate" from="0" to="90" dur="1s"/>`), true},
		{"animateMotion only", smilDoc("", `<animateMotion path="M0 0 L10 10" dur="1s"/>`), false},
		{"unsupported attribute", smilDoc("", `<animate attributeName="d" from="M0 0" to="M1 1" dur="1s"/>`), false},
		{"paced", smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="1s" calcMode="paced"/>`), false},
		{"static", smilDoc("", ""), false},
		{"malformed", []byte(`<svg><animate attributeName="opacity" from="0" to="1" dur="1s"`), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := smilAnimates(c.svg); got != c.want {
				t.Errorf("smilAnimates = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSmilPathologicalStaysStatic(t *testing.T) {
	good := `<animate attributeName="opacity" from="0" to="1" dur="2s" repeatCount="indefinite"/>`
	values := make([]string, 100)
	for i := range values {
		values[i] = fmt.Sprint(float64(i) / 100)
	}
	deep := strings.Repeat("<g>", 65) + strings.Repeat("</g>", 65)
	cases := map[string][]byte{
		"300 animations":  smilDoc("", strings.Repeat(good, 300)),
		"100 values":      smilDoc("", `<animate attributeName="opacity" values="`+strings.Join(values, ";")+`" dur="2s"/>`),
		"dur 0":           smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="0s"/>`),
		"dur negative":    smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="-1s"/>`),
		"dur too long":    smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="3601s"/>`),
		"5 MiB":           smilDoc("", good+"<!--"+strings.Repeat("x", 5<<20)+"-->"),
		"malformed":       []byte(`<svg><rect id="r"><animate attributeName="opacity" from="0" to="1" dur="1s"/></svg>`),
		"too deep":        smilDoc("", good+deep),
		"too many tokens": smilDoc("", good+strings.Repeat("<g/>", 10001)),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if smilAnimates(in) {
				t.Error("smilAnimates = true, want false")
			}
			if out := smilSample(in, 500); !bytes.Equal(out, in) {
				t.Errorf("smilSample changed the input (len %d -> %d)", len(in), len(out))
			}
		})
	}
}

func TestSmilByteIdentity(t *testing.T) {
	d2, err := compileD2SVG("a -> b: {style.animated: true}", "")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"static":     []byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r='3'/><text>a &amp; b &#169;</text></svg>`),
		"hooks only": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path class="aeye-flow" d="M0 0L5 5"/><rect class="aeye-pulse"/></svg>`),
		"D2 only":    d2,
		"D2 edge with animate": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path class="animated-connection" d="M0 0L5 5">` +
			`<animate attributeName="stroke-dashoffset" from="0" to="10" dur="1s" repeatCount="indefinite"/></path></svg>`),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if smilAnimates(in) {
				t.Error("smilAnimates = true")
			}
			if out := smilSample(in, 300); !bytes.Equal(out, in) {
				t.Error("smilSample changed the input")
			}
		})
	}
}

func TestSmilPreservesUntouchedBytes(t *testing.T) {
	in := []byte("<?xml version=\"1.0\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\">\n  <circle r='3'/>\n  <text>a &amp; b</text>\n" +
		`<rect id="r" opacity="1"><animate attributeName="opacity" from="0" to="1" dur="2s"/></rect></svg>`)
	out := string(smilSample(in, 1000))
	for _, want := range []string{"<?xml version=\"1.0\"?>\n", "\n  <circle r='3'/>\n  <text>a &amp; b</text>\n", `opacity="0.5"`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "<animate") {
		t.Errorf("animation element not removed:\n%s", out)
	}
}

func TestSmilSampleValues(t *testing.T) {
	const loop = `dur="2s" repeatCount="indefinite"`
	type at map[float64]string
	cases := []struct {
		name  string
		rect  string
		body  string
		attr  string
		wants at
	}{
		{"opacity", "", `<animate attributeName="opacity" from="0" to="1" ` + loop + `/>`, "opacity", at{0: "0", 1000: "0.5", 1999: "0.9995", 2000: "0"}},
		{"fill-opacity", "", `<animate attributeName="fill-opacity" from="1" to="0" ` + loop + `/>`, "fill-opacity", at{0: "1", 1000: "0.5"}},
		{"stroke-opacity", "", `<animate attributeName="stroke-opacity" from="0.2" to="0.6" ` + loop + `/>`, "stroke-opacity", at{0: "0.2", 1000: "0.4"}},
		{"fill color", "", `<animate attributeName="fill" from="#ff0000" to="#0000ff" ` + loop + `/>`, "fill", at{0: "#ff0000", 1000: "#800080"}},
		{"stroke rgb()", "", `<animate attributeName="stroke" from="rgb(0,0,0)" to="white" ` + loop + `/>`, "stroke", at{0: "#000000", 1000: "#808080"}},
		{"stroke-dashoffset", "", `<animate attributeName="stroke-dashoffset" from="0" to="12" ` + loop + `/>`, "stroke-dashoffset", at{0: "0", 500: "3", 1000: "6"}},
		{"stroke-width", "", `<animate attributeName="stroke-width" from="1" to="5" ` + loop + `/>`, "stroke-width", at{0: "1", 1000: "3"}},
		{"r", "", `<animate attributeName="r" from="10" to="20" ` + loop + `/>`, "r", at{0: "10", 1000: "15"}},
		{"x", "", `<animate attributeName="x" from="10" to="20" ` + loop + `/>`, "x", at{0: "10", 1000: "15"}},
		{"y", "", `<animate attributeName="y" from="10" to="20" ` + loop + `/>`, "y", at{0: "10", 1000: "15"}},
		{"cx", "", `<animate attributeName="cx" from="10" to="20" ` + loop + `/>`, "cx", at{0: "10", 1000: "15"}},
		{"cy", "", `<animate attributeName="cy" from="10" to="20" ` + loop + `/>`, "cy", at{0: "10", 1000: "15"}},
		{"width", "", `<animate attributeName="width" from="10" to="20" ` + loop + `/>`, "width", at{0: "10", 1000: "15"}},
		{"height with unit", "", `<animate attributeName="height" from="10px" to="20px" ` + loop + `/>`, "height", at{0: "10px", 1000: "15px"}},
		{"by with from", "", `<animate attributeName="x" from="10" by="10" ` + loop + `/>`, "x", at{1000: "15"}},
		{"by from base", `x="4"`, `<animate attributeName="x" by="10" ` + loop + `/>`, "x", at{0: "4", 1000: "9"}},
		{"to from base", `x="4"`, `<animate attributeName="x" to="14" ` + loop + `/>`, "x", at{1000: "9"}},
		{"values keyTimes", "", `<animate attributeName="opacity" values="0;1;0" keyTimes="0;0.25;1" dur="4s" repeatCount="indefinite"/>`, "opacity",
			at{0: "0", 1000: "1", 2500: "0.5"}},
		{"values even spacing", "", `<animate attributeName="opacity" values="0;1;0" dur="4s" repeatCount="indefinite"/>`, "opacity", at{1000: "0.5", 2000: "1", 3000: "0.5"}},
		{"discrete", "", `<animate attributeName="fill" values="red;green;blue" calcMode="discrete" dur="3s" repeatCount="indefinite"/>`, "fill",
			at{0: "red", 999: "red", 1000: "green", 2000: "blue"}},
		{"translate", "", `<animateTransform attributeName="transform" type="translate" from="0 0" to="10 20" ` + loop + `/>`, "transform", at{0: "translate(0 0)", 1000: "translate(5 10)"}},
		{"scale", "", `<animateTransform attributeName="transform" type="scale" from="1" to="2" ` + loop + `/>`, "transform", at{1000: "scale(1.5 1.5)"}},
		{"rotate", "", `<animateTransform attributeName="transform" type="rotate" from="0" to="360" ` + loop + `/>`, "transform", at{1000: "rotate(180)"}},
		{"rotate about point", "", `<animateTransform attributeName="transform" type="rotate" from="0 50 50" to="90 50 50" ` + loop + `/>`, "transform", at{1000: "rotate(45 50 50)"}},
		{"transform additive sum", `transform="translate(1 2)"`, `<animateTransform attributeName="transform" type="rotate" from="0" to="90" additive="sum" ` + loop + `/>`, "transform", at{1000: "translate(1 2) rotate(45)"}},
		{"set window", `fill="blue"`, `<set attributeName="fill" to="red" begin="500ms" dur="1s"/>`, "fill", at{0: "blue", 600: "red", 1600: "blue"}},
		{"set forever", `fill="blue"`, `<set attributeName="fill" to="red" begin="1"/>`, "fill", at{500: "blue", 5000: "red"}},
		{"begin offset", `opacity="0.3"`, `<animate attributeName="opacity" from="0" to="1" begin="1s" ` + loop + `/>`, "opacity", at{500: "0.3", 2000: "0.5"}},
		{"finite repeat reverts", `opacity="0.3"`, `<animate attributeName="opacity" from="0" to="1" dur="1s" repeatCount="2"/>`, "opacity", at{1500: "0.5", 2500: "0.3"}},
		{"finite repeat freeze", "", `<animate attributeName="opacity" from="0" to="1" dur="1s" repeatCount="2" fill="freeze"/>`, "opacity", at{2500: "1"}},
		{"single play default reverts", `opacity="0.3"`, `<animate attributeName="opacity" from="0" to="1" dur="1s"/>`, "opacity", at{500: "0.5", 1500: "0.3"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := smilDoc(c.rect, c.body)
			for tMS, want := range c.wants {
				out := smilSample(in, tMS)
				if strings.Contains(string(out), "<animate") || strings.Contains(string(out), "<set") {
					t.Fatalf("t=%v: animation element left in output: %s", tMS, out)
				}
				if got := smilAttr(t, out, "r", c.attr); got != want {
					t.Errorf("t=%v: %s = %q, want %q", tMS, c.attr, got, want)
				}
			}
		})
	}
}

func TestSmilHrefTargetsAndDegradation(t *testing.T) {
	in := []byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` +
		`<circle id="c" r="1"/><animate xlink:href="#c" attributeName="r" from="1" to="3" dur="2s" repeatCount="indefinite"/>` +
		`<rect id="u" opacity="0.3"><animate attributeName="opacity" from="0" to="1" dur="1s" calcMode="paced"/>` +
		`<animate attributeName="d" from="0" to="1" dur="1s"/></rect>` +
		`<g id="m"><animateMotion path="M0 0L1 1" dur="1s"/></g></svg>`)
	out := smilSample(in, 1000)
	if got := smilAttr(t, out, "c", "r"); got != "2" {
		t.Errorf("href-targeted r = %q, want 2", got)
	}
	if got := smilAttr(t, out, "u", "opacity"); got != "0.3" {
		t.Errorf("unsupported animation changed opacity to %q", got)
	}
	if !strings.Contains(string(out), "<animateMotion") {
		t.Error("unsupported animateMotion should be left alone")
	}
}

func TestSmilExcludesD2Edges(t *testing.T) {
	in := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><path id="e" class="x animated-connection" stroke-dashoffset="0" d="M0 0L5 5">` +
		`<animate attributeName="stroke-dashoffset" from="0" to="10" dur="1s" repeatCount="indefinite"/></path></svg>`)
	if !bytes.Equal(smilSample(in, 500), in) {
		t.Error("D2 animated connection must stay untouched")
	}
}

func TestSmilToOnlyTransformStartsAtIdentity(t *testing.T) {
	for typ, want := range map[string]string{"translate": "translate(5 10)", "scale": "scale(1.5 1.5)", "rotate": "rotate(45)"} {
		to := map[string]string{"translate": "10 20", "scale": "2", "rotate": "90"}[typ]
		in := smilDoc("", `<animateTransform attributeName="transform" type="`+typ+`" to="`+to+`" dur="2s"/>`)
		if got := smilAttr(t, smilSample(in, 1000), "r", "transform"); got != want {
			t.Errorf("%s: transform = %q, want %q", typ, got, want)
		}
	}
}

func TestSmilUnparseableBeginStaysStatic(t *testing.T) {
	for _, begin := range []string{"click", "indefinite", "a.end", "mouseover", "0s;2s", "", "a.begin+1s"} {
		for name, body := range map[string]string{
			"animate": `<animate attributeName="opacity" from="0" to="1" dur="2s" repeatCount="indefinite" begin="` + begin + `"/>`,
			"set":     `<set attributeName="fill" to="red" begin="` + begin + `"/>`,
		} {
			t.Run(name+" "+begin, func(t *testing.T) {
				in := smilDoc("", body)
				if smilAnimates(in) {
					t.Error("smilAnimates = true")
				}
				if !bytes.Equal(smilSample(in, 1000), in) {
					t.Error("smilSample changed the input")
				}
			})
		}
	}
}

func TestSmilNonFiniteStaysStatic(t *testing.T) {
	cases := map[string][]byte{
		"values":          smilDoc("", `<animate attributeName="opacity" values="-1e308;1e308" dur="2s" repeatCount="indefinite"/>`),
		"by":              smilDoc("", `<animate attributeName="x" from="1e308" by="1e308" dur="2s" repeatCount="indefinite"/>`),
		"transform":       smilDoc("", `<animateTransform attributeName="transform" type="translate" from="-1e308 0" to="1e308 0" dur="2s" repeatCount="indefinite"/>`),
		"rgb":             smilDoc("", `<animate attributeName="fill" from="rgb(-1e308,0,0)" to="rgb(1e308,0,0)" dur="2s" repeatCount="indefinite"/>`),
		"css value":       cssDoc(`@keyframes k { from { opacity: -1e308 } to { opacity: 1e308 } } #r { animation: k 2s infinite }`, ""),
		"css transform":   cssDoc(`@keyframes k { from { transform: translate(-1e308px, 0) } to { transform: translate(1e308px, 0) } } #r { animation: k 2s infinite }`, ""),
		"css huge bezier": cssDoc(`@keyframes k { from { opacity: 0 } to { opacity: 1 } } #r { animation: k 2s cubic-bezier(0, -1e308, 1, 1e308) infinite }`, ""),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			for _, tMS := range []float64{0, 500, 1000, 1999} {
				out := smilSample(in, tMS)
				if s := string(out); strings.Contains(s, "NaN") || strings.Contains(s, "Inf") {
					t.Fatalf("t=%v: non-finite number in output: %s", tMS, s)
				}
				if !bytes.Equal(out, in) {
					t.Fatalf("t=%v: want static input back, got %s", tMS, out)
				}
			}
		})
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := smilFmtNum(v); got != "0" {
			t.Errorf("smilFmtNum(%v) = %q, want 0", v, got)
		}
	}
}

func TestSmilPlanIsParsedOncePerSVG(t *testing.T) {
	in := smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="2s" repeatCount="indefinite"/>`)
	first := smilPlanFor(in)
	if first.doc == nil {
		t.Fatal("plan has no doc")
	}
	if again := smilPlanFor(bytes.Clone(in)); again != first {
		t.Error("an identical SVG re-parsed instead of reusing the cached plan")
	}
	smilAnimates(in)
	smilLoopMS(in)
	smilFrame(in, 3, 12)
	if again := smilPlanFor(in); again != first {
		t.Error("smilAnimates/smilLoopMS/smilFrame re-parsed")
	}
	if other := smilPlanFor(smilDoc("", `<animate attributeName="opacity" from="1" to="0" dur="3s"/>`)); other == first {
		t.Error("a different SVG shared a plan")
	}
	if first.loop != 2000 {
		t.Errorf("plan loop = %d, want 2000", first.loop)
	}
}

func TestSmilPlanCacheIsBounded(t *testing.T) {
	first := smilPlanFor(smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="1s"/>`))
	for i := 2; i < 2+4*smilPlanCacheSize; i++ {
		smilPlanFor(smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="`+strconv.Itoa(i)+`s"/>`))
	}
	smilPlans.Lock()
	n := len(smilPlans.entries)
	smilPlans.Unlock()
	if n > smilPlanCacheSize {
		t.Errorf("cache holds %d plans, want at most %d", n, smilPlanCacheSize)
	}
	if again := smilPlanFor(smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="1s"/>`)); again == first {
		t.Error("oldest plan was not evicted")
	}
}

func TestSmilFramesConcurrent(t *testing.T) {
	in := smilDoc("", `<animate attributeName="opacity" from="0" to="1" dur="2s" repeatCount="indefinite"/>`+
		`<animateTransform attributeName="transform" type="rotate" from="0" to="360" dur="3s" repeatCount="indefinite"/>`)
	want := make([][]byte, 12)
	for k := range want {
		want[k] = smilFrame(in, k, 12)
	}
	var wg sync.WaitGroup
	for k := range 48 {
		wg.Go(func() {
			if got := smilFrame(bytes.Clone(in), k%12, 12); !bytes.Equal(got, want[k%12]) {
				t.Errorf("frame %d differs under concurrency", k%12)
			}
		})
	}
	wg.Wait()
}
