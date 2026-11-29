package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	smilNumberRe = regexp.MustCompile(`^([+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)(px|%|em|ex|pt|pc|mm|cm|in)?$`)
	smilClockRe  = regexp.MustCompile(`^([+-]?(?:\d+\.?\d*|\.\d+))(ms|s|min|h)?$`)
	smilSplitRe  = regexp.MustCompile(`[\s,]+`)
)

var smilNumericAttrs = map[string]bool{
	"opacity": true, "fill-opacity": true, "stroke-opacity": true, "stroke-dashoffset": true,
	"stroke-width": true, "r": true, "x": true, "y": true, "cx": true, "cy": true,
	"width": true, "height": true,
}

var smilColorAttrs = map[string]bool{"fill": true, "stroke": true}

// smilBaseDefaults stand in for the static value when from is absent and the
// element does not set the attribute; everything else defaults to 0.
var smilBaseDefaults = map[string]string{
	"opacity": "1", "fill-opacity": "1", "stroke-opacity": "1", "stroke-width": "1", "fill": "black",
}

var smilNamedColors = map[string][3]float64{
	"black": {0, 0, 0}, "white": {255, 255, 255}, "red": {255, 0, 0}, "green": {0, 128, 0},
	"blue": {0, 0, 255}, "yellow": {255, 255, 0}, "orange": {255, 165, 0}, "purple": {128, 0, 128},
	"gray": {128, 128, 128}, "grey": {128, 128, 128}, "cyan": {0, 255, 255}, "magenta": {255, 0, 255},
}

type smilKind uint8

const (
	smilNum smilKind = iota
	smilColor
	smilTransform
)

// smilVal is a parsed animation value; interpolation works on f.
type smilVal struct {
	f    []float64
	unit string
	raw  string
}

func smilFmtNum(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	return strconv.FormatFloat(math.Round(v*1e4)/1e4+0, 'f', -1, 64)
}

func smilParseNum(s string) (smilVal, bool) {
	m := smilNumberRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return smilVal{}, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	return smilVal{f: []float64{f}, unit: m[2], raw: s}, err == nil && smilBounded(f)
}

// smilBounded reports whether v is a usable animation number; NaN is not.
func smilBounded(v float64) bool {
	return math.Abs(v) <= smilMaxNum
}

func smilParseColor(s string) (smilVal, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if c, ok := smilNamedColors[s]; ok {
		return smilVal{f: c[:], raw: s}, true
	}
	if h, ok := strings.CutPrefix(s, "#"); ok {
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		n, err := strconv.ParseUint(h, 16, 32)
		if len(h) != 6 || err != nil {
			return smilVal{}, false
		}
		return smilVal{f: []float64{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255)}, raw: s}, true
	}
	if in, ok := strings.CutPrefix(s, "rgb("); ok {
		in, ok = strings.CutSuffix(in, ")")
		parts := strings.Split(in, ",")
		if !ok || len(parts) != 3 {
			return smilVal{}, false
		}
		f := make([]float64, 3)
		for i, p := range parts {
			v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
			if err != nil || !smilBounded(v) {
				return smilVal{}, false
			}
			f[i] = v
		}
		return smilVal{f: f, raw: s}, true
	}
	return smilVal{}, false
}

func smilParseComponents(s string) ([]float64, bool) {
	parts := smilSplitRe.Split(strings.TrimSpace(s), -1)
	f := make([]float64, len(parts))
	for i, p := range parts {
		v, ok := smilParseNum(p)
		if !ok || v.unit != "" {
			return nil, false
		}
		f[i] = v.f[0]
	}
	return f, true
}

// smilParseTransform normalizes translate/scale/rotate arguments to 2, 2 and
// 1 or 3 components.
func smilParseTransform(typ, s string) (smilVal, bool) {
	f, ok := smilParseComponents(s)
	if !ok {
		return smilVal{}, false
	}
	switch typ {
	case "translate":
		if len(f) == 1 {
			f = append(f, 0)
		}
		ok = len(f) == 2
	case "scale":
		if len(f) == 1 {
			f = append(f, f[0])
		}
		ok = len(f) == 2
	case "rotate":
		ok = len(f) == 1 || len(f) == 3
	default:
		ok = false
	}
	return smilVal{f: f, raw: s}, ok
}

func smilFormat(kind smilKind, typ string, v smilVal) string {
	switch kind {
	case smilColor:
		var b strings.Builder
		b.WriteByte('#')
		for _, c := range v.f {
			fmt.Fprintf(&b, "%02x", int(math.Min(255, math.Max(0, math.Round(c)))))
		}
		return b.String()
	case smilTransform:
		parts := make([]string, len(v.f))
		for i, c := range v.f {
			parts[i] = smilFmtNum(c)
		}
		return typ + "(" + strings.Join(parts, " ") + ")"
	default:
		return smilFmtNum(v.f[0]) + v.unit
	}
}

// smilKeyed is a keyTimes-indexed value list shared by animate and
// animateTransform.
type smilKeyed struct {
	kind     smilKind
	typ      string
	times    []float64
	vals     []smilVal
	discrete bool
}

func (k *smilKeyed) valueAt(p float64) string {
	last := len(k.vals) - 1
	const eps = 1e-9
	if k.discrete {
		i := last
		for i > 0 && k.times[i] > p+eps {
			i--
		}
		if k.kind == smilTransform {
			return smilFormat(k.kind, k.typ, k.vals[i])
		}
		return strings.TrimSpace(k.vals[i].raw)
	}
	i := 0
	for i < last-1 && k.times[i+1] <= p+eps {
		i++
	}
	if last == 0 || p >= k.times[last] {
		return smilFormat(k.kind, k.typ, k.vals[last])
	}
	a, b := k.vals[i], k.vals[i+1]
	span := k.times[i+1] - k.times[i]
	u := 0.0
	if span > 0 {
		u = math.Min(1, math.Max(0, (p-k.times[i])/span))
	}
	f := make([]float64, len(a.f))
	for j := range f {
		f[j] = a.f[j] + (b.f[j]-a.f[j])*u
	}
	return smilFormat(k.kind, k.typ, smilVal{f: f, unit: a.unit})
}

// smilParseClock parses a plain clock value (seconds unless suffixed) to ms.
func smilParseClock(s string) (float64, bool) {
	m := smilClockRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	switch m[2] {
	case "ms":
	case "min":
		v *= 60000
	case "h":
		v *= 3600000
	default:
		v *= 1000
	}
	return v, smilBounded(v)
}

type smilTiming struct {
	begin, dur, repeat float64
	freeze             bool
}

// progress returns the position within the current cycle in [0,1]; ok is
// false while the animation is inactive and not frozen.
func (tm smilTiming) progress(t float64) (float64, bool) {
	if t < tm.begin {
		return 0, false
	}
	local := t - tm.begin
	if local >= tm.dur*tm.repeat {
		return 1, tm.freeze
	}
	return math.Mod(local, tm.dur) / tm.dur, true
}

func collectSMIL(d *svgDoc) ([]animTrack, []int, bool) {
	var tracks []animTrack
	var drop []int
	count := 0
	for i, t := range d.toks {
		if t.kind != tokStart {
			continue
		}
		switch d.local(i) {
		case "animate", "animateTransform", "set":
		default:
			continue
		}
		if count++; count > smilMaxAnims {
			return nil, nil, false
		}
		if tr, ok := d.smilTrack(i); ok {
			tracks = append(tracks, tr)
			drop = append(drop, i)
		}
	}
	return tracks, drop, true
}

func (d *svgDoc) smilTrack(i int) (animTrack, bool) {
	var zero animTrack
	tgt, ok := d.target(i)
	if !ok || d.isD2Edge(tgt) {
		return zero, false
	}
	elem := d.local(i)
	attrName, _ := d.attr(i, "attributeName")
	switch {
	case elem == "animateTransform":
		if attrName != "transform" {
			return zero, false
		}
	case elem == "set" && (attrName == "visibility" || attrName == "display"):
	case !smilNumericAttrs[attrName] && !smilColorAttrs[attrName]:
		return zero, false
	}
	for _, unsupported := range []string{"end", "min", "max", "restart", "accumulate"} {
		if v, has := d.attr(i, unsupported); has && (unsupported != "accumulate" || v != "none") {
			return zero, false
		}
	}
	additive, _ := d.attr(i, "additive")
	if additive == "sum" && elem != "animateTransform" || additive != "" && additive != "sum" && additive != "replace" {
		return zero, false
	}

	tm := smilTiming{repeat: 1}
	if b, has := d.attr(i, "begin"); has {
		if tm.begin, ok = smilParseClock(b); !ok {
			return zero, false
		}
	}
	fill, _ := d.attr(i, "fill")
	tm.freeze = fill == "freeze"
	durStr, hasDur := d.attr(i, "dur")
	dur, durOK := smilParseClock(durStr)
	if elem == "set" {
		to, hasTo := d.attr(i, "to")
		if !hasTo {
			return zero, false
		}
		forever := !hasDur || durStr == "indefinite"
		if !forever && (!durOK || dur < smilMinDurMS || dur > smilMaxDurMS) {
			return zero, false
		}
		period := 0.0
		if !forever {
			period = dur
		}
		return animTrack{target: tgt, attr: attrName, periodMS: period, at: func(t float64) (string, bool) {
			if t < tm.begin || !forever && !tm.freeze && t >= tm.begin+dur {
				return "", false
			}
			return to, true
		}}, true
	}
	if !hasDur || !durOK || dur < smilMinDurMS || dur > smilMaxDurMS {
		return zero, false
	}
	tm.dur = dur
	if rd, has := d.attr(i, "repeatDur"); has {
		if rd != "indefinite" {
			return zero, false
		}
		tm.repeat = math.Inf(1)
	}
	if rc, has := d.attr(i, "repeatCount"); has {
		if rc == "indefinite" {
			tm.repeat = math.Inf(1)
		} else if n, err := strconv.ParseFloat(rc, 64); err == nil && n > 0 && n <= 1e6 {
			tm.repeat = n
		}
	}

	k, ok := d.smilKeyed(i, tgt, elem, attrName)
	if !ok {
		return zero, false
	}
	base, _ := d.attr(tgt, "transform")
	return animTrack{target: tgt, attr: attrName, periodMS: dur, at: func(t float64) (string, bool) {
		p, active := tm.progress(t)
		if !active {
			return "", false
		}
		v := k.valueAt(p)
		if additive == "sum" && base != "" {
			v = base + " " + v
		}
		return v, true
	}}, true
}

func (d *svgDoc) smilKeyed(i, tgt int, elem, attrName string) (*smilKeyed, bool) {
	k := &smilKeyed{kind: smilNum}
	switch {
	case elem == "animateTransform":
		k.kind = smilTransform
		k.typ, _ = d.attr(i, "type")
	case smilColorAttrs[attrName]:
		k.kind = smilColor
	}
	switch cm, _ := d.attr(i, "calcMode"); cm {
	case "", "linear":
	case "discrete":
		k.discrete = true
	default:
		return nil, false
	}

	parse := func(s string) (smilVal, bool) {
		switch k.kind {
		case smilColor:
			return smilParseColor(s)
		case smilTransform:
			return smilParseTransform(k.typ, s)
		default:
			return smilParseNum(s)
		}
	}
	raws, ok := d.smilRawValues(i, tgt, k, attrName, parse)
	if !ok || len(raws) == 0 || len(raws) > smilMaxValues {
		return nil, false
	}
	for _, r := range raws {
		v, ok := parse(r)
		if !ok && (!k.discrete || k.kind == smilTransform || strings.TrimSpace(r) == "") {
			return nil, false
		}
		k.vals = append(k.vals, v)
		if !ok {
			k.vals[len(k.vals)-1].raw = r
		}
	}
	if k.kind == smilTransform && k.typ == "rotate" {
		smilPadRotate(k.vals)
	}
	if !k.discrete {
		for _, v := range k.vals {
			if len(v.f) != len(k.vals[0].f) || v.unit != k.vals[0].unit {
				return nil, false
			}
		}
	}

	n := len(k.vals)
	if kt, has := d.attr(i, "keyTimes"); has {
		for s := range strings.SplitSeq(strings.TrimRight(strings.TrimSpace(kt), ";"), ";") {
			v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil || v < 0 || v > 1 || math.IsNaN(v) {
				return nil, false
			}
			k.times = append(k.times, v)
		}
		if len(k.times) != n || k.times[0] != 0 || !k.discrete && n > 1 && k.times[n-1] != 1 {
			return nil, false
		}
		for j := 1; j < n; j++ {
			if k.times[j] < k.times[j-1] {
				return nil, false
			}
		}
		return k, true
	}
	k.times = make([]float64, n)
	for j := range k.times {
		switch {
		case k.discrete:
			k.times[j] = float64(j) / float64(n)
		case n > 1:
			k.times[j] = float64(j) / float64(n-1)
		}
	}
	return k, true
}

// smilRawValues expands values or from/to/by into the value strings.
func (d *svgDoc) smilRawValues(i, tgt int, k *smilKeyed, attrName string, parse func(string) (smilVal, bool)) ([]string, bool) {
	if vs, has := d.attr(i, "values"); has {
		parts := strings.Split(strings.TrimRight(strings.TrimSpace(vs), ";"), ";")
		for j := range parts {
			parts[j] = strings.TrimSpace(parts[j])
		}
		return parts, true
	}
	from, hasFrom := d.attr(i, "from")
	to, hasTo := d.attr(i, "to")
	by, hasBy := d.attr(i, "by")
	if !hasFrom {
		if k.kind == smilTransform {
			if !hasTo {
				return nil, false
			}
			from = zeroTransform(k.typ)
		} else {
			from, _ = d.attr(tgt, attrName)
			if from == "" {
				from = smilBaseDefaults[attrName]
			}
			if from == "" {
				from = "0"
			}
		}
	}
	if hasTo {
		return []string{from, to}, true
	}
	if !hasBy || k.kind == smilColor {
		return nil, false
	}
	a, ok1 := parse(from)
	b, ok2 := parse(by)
	if !ok1 || !ok2 || len(a.f) != len(b.f) {
		return nil, false
	}
	sum := make([]string, len(a.f))
	for j := range sum {
		sum[j] = smilFmtNum(a.f[j] + b.f[j])
	}
	return []string{from, strings.Join(sum, " ") + a.unit}, true
}

func zeroTransform(typ string) string {
	switch typ {
	case "scale":
		return "1"
	case "rotate":
		return "0"
	}
	return "0 0"
}

// smilPadRotate gives every rotate value the cx cy components when any has
// them, so mixed "a" and "a cx cy" values interpolate.
func smilPadRotate(vals []smilVal) {
	three := false
	for _, v := range vals {
		three = three || len(v.f) == 3
	}
	if !three {
		return
	}
	for j, v := range vals {
		if len(v.f) == 1 {
			vals[j].f = []float64{v.f[0], 0, 0}
		}
	}
}
