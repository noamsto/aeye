package main

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	cssCommentRe   = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssTimeRe      = regexp.MustCompile(`^([+-]?(?:\d+\.?\d*|\.\d+))(ms|s)$`)
	cssFuncRe      = regexp.MustCompile(`([a-zA-Z]+)\(([^)]*)\)`)
	cssBezierRe    = regexp.MustCompile(`^cubic-bezier\(([^)]*)\)$`)
	cssTagRe       = regexp.MustCompile(`^[A-Za-z][\w-]*$`)
	cssClassIDRe   = regexp.MustCompile(`^[.#][\w-]+$`)
	cssPercentRe   = regexp.MustCompile(`^([\d.]+)%$`)
	cssDirections  = map[string]bool{"normal": true, "reverse": true, "alternate": true, "alternate-reverse": true}
	cssFillModes   = map[string]bool{"none": true, "forwards": true, "backwards": true, "both": true}
	cssTimingWords = map[string][4]float64{
		"linear":      {0, 0, 1, 1},
		"ease":        {0.25, 0.1, 0.25, 1},
		"ease-in":     {0.42, 0, 1, 1},
		"ease-out":    {0, 0, 0.58, 1},
		"ease-in-out": {0.42, 0, 0.58, 1},
	}
	// cssAttrProps are written as attributes; resvg only reads these from
	// presentation attributes, not CSS.
	cssAttrProps = map[string]bool{"r": true, "x": true, "y": true, "cx": true, "cy": true, "width": true, "height": true, "transform": true}
)

type cssFrame struct {
	pos   float64
	decls map[string]string
}

type cssDecl struct{ prop, value string }

type cssRule struct {
	kind  byte // 't' tag, '.' class, '#' id
	name  string
	decls []cssDecl
}

// cssAnim is one element's resolved animation properties.
type cssAnim struct {
	name           string
	durMS, delayMS float64
	timing         [4]float64
	iter           float64
	dir            string
	freeze         bool
	bad            bool
}

func cssNewAnim() cssAnim {
	return cssAnim{timing: cssTimingWords["ease"], iter: 1, dir: "normal"}
}

func cssSplitTop(s string, isSep func(byte) bool) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '(':
			depth++
		case s[i] == ')':
			depth--
		case depth == 0 && isSep(s[i]):
			if p := strings.TrimSpace(s[start:i]); p != "" {
				parts = append(parts, p)
			}
			start = i + 1
		}
	}
	if p := strings.TrimSpace(s[start:]); p != "" {
		parts = append(parts, p)
	}
	return parts
}

func cssDecls(body string) []cssDecl {
	var out []cssDecl
	for _, part := range cssSplitTop(body, func(c byte) bool { return c == ';' }) {
		prop, val, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(val), "!important"))
		out = append(out, cssDecl{strings.ToLower(strings.TrimSpace(prop)), val})
	}
	return out
}

// cssBlocks returns the top-level "prelude { body }" pairs of s.
func cssBlocks(s string) [][2]string {
	var out [][2]string
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			return out
		}
		depth, j := 1, i+1
		for ; j < len(s) && depth > 0; j++ {
			switch s[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if depth != 0 {
			return out
		}
		prelude := s[:i]
		if k := strings.LastIndexByte(prelude, ';'); k >= 0 {
			prelude = prelude[k+1:]
		}
		out = append(out, [2]string{strings.TrimSpace(prelude), s[i+1 : j-1]})
		s = s[j:]
	}
}

func (d *svgDoc) styleText() string {
	var b strings.Builder
	for i, t := range d.toks {
		if t.kind != tokStart || d.local(i) != "style" {
			continue
		}
		for j := i + 1; j < t.end; j++ {
			b.WriteString(d.toks[j].text)
		}
		b.WriteByte('\n')
	}
	return cssCommentRe.ReplaceAllString(b.String(), "")
}

func cssParseSheet(css string) (map[string][]cssFrame, []cssRule) {
	keyframes := map[string][]cssFrame{}
	var rules []cssRule
	for _, blk := range cssBlocks(css) {
		prelude, body := blk[0], blk[1]
		switch {
		case strings.HasPrefix(prelude, "@"):
			f := strings.Fields(prelude)
			if len(f) == 2 && (f[0] == "@keyframes" || f[0] == "@-webkit-keyframes") {
				keyframes[f[1]] = cssParseKeyframes(body)
			}
		default:
			decls := cssDecls(body)
			for _, sel := range strings.Split(prelude, ",") {
				sel = strings.TrimSpace(sel)
				switch {
				case cssTagRe.MatchString(sel):
					rules = append(rules, cssRule{'t', sel, decls})
				case cssClassIDRe.MatchString(sel):
					rules = append(rules, cssRule{sel[0], sel[1:], decls})
				}
			}
		}
	}
	return keyframes, rules
}

func cssParseKeyframes(body string) []cssFrame {
	byPos := map[float64]map[string]string{}
	for _, blk := range cssBlocks(body) {
		for _, sel := range strings.Split(blk[0], ",") {
			var pos float64
			switch sel = strings.ToLower(strings.TrimSpace(sel)); sel {
			case "from":
			case "to":
				pos = 1
			default:
				m := cssPercentRe.FindStringSubmatch(sel)
				if m == nil {
					continue
				}
				v, err := strconv.ParseFloat(m[1], 64)
				if err != nil || v < 0 || v > 100 {
					continue
				}
				pos = v / 100
			}
			if byPos[pos] == nil {
				byPos[pos] = map[string]string{}
			}
			for _, dc := range cssDecls(blk[1]) {
				byPos[pos][dc.prop] = dc.value
			}
		}
	}
	frames := make([]cssFrame, 0, len(byPos))
	for pos, decls := range byPos {
		frames = append(frames, cssFrame{pos, decls})
	}
	sort.Slice(frames, func(i, j int) bool { return frames[i].pos < frames[j].pos })
	return frames
}

func cssParseTime(s string) (float64, bool) {
	m := cssTimeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if m[2] == "s" {
		v *= 1000
	}
	return v, err == nil
}

func cssParseTiming(s string) ([4]float64, bool) {
	if p, ok := cssTimingWords[s]; ok {
		return p, true
	}
	m := cssBezierRe.FindStringSubmatch(s)
	if m == nil {
		return [4]float64{}, false
	}
	f, ok := smilParseComponents(m[1])
	if !ok || len(f) != 4 || f[0] < 0 || f[0] > 1 || f[2] < 0 || f[2] > 1 {
		return [4]float64{}, false
	}
	return [4]float64{f[0], f[1], f[2], f[3]}, true
}

func (a *cssAnim) setIter(s string) {
	if s == "infinite" {
		a.iter = math.Inf(1)
		return
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n <= 0 || math.IsNaN(n) {
		a.bad = true
		return
	}
	a.iter = n
}

func (a *cssAnim) setTime(dst *float64, s string) {
	v, ok := cssParseTime(s)
	if !ok {
		a.bad = true
	}
	*dst = v
}

func (a *cssAnim) setTiming(s string) {
	p, ok := cssParseTiming(s)
	if !ok {
		a.bad = true
	}
	a.timing = p
}

func (a *cssAnim) setFill(s string) {
	if !cssFillModes[s] {
		a.bad = true
	}
	a.freeze = s == "forwards" || s == "both"
}

func (a *cssAnim) setDir(s string) {
	if !cssDirections[s] {
		a.bad = true
	}
	a.dir = s
}

func (a *cssAnim) apply(dc cssDecl) {
	if !strings.HasPrefix(dc.prop, "animation") {
		return
	}
	if len(cssSplitTop(dc.value, func(c byte) bool { return c == ',' })) > 1 {
		a.bad = true
		return
	}
	v := strings.ToLower(dc.value)
	switch dc.prop {
	case "animation":
		a.shorthand(v)
	case "animation-name":
		a.name = dc.value
	case "animation-duration":
		a.setTime(&a.durMS, v)
	case "animation-delay":
		a.setTime(&a.delayMS, v)
	case "animation-timing-function":
		a.setTiming(v)
	case "animation-iteration-count":
		a.setIter(v)
	case "animation-direction":
		a.setDir(v)
	case "animation-fill-mode":
		a.setFill(v)
	case "animation-play-state":
	default:
		a.bad = true
	}
}

// shorthand resets every longhand, then assigns each token by kind: the first
// time is the duration, the second the delay.
func (a *cssAnim) shorthand(v string) {
	*a = cssNewAnim()
	times := 0
	for _, tok := range cssSplitTop(v, func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }) {
		switch _, isTiming := cssParseTiming(tok); {
		case cssTimeRe.MatchString(tok):
			if times++; times == 1 {
				a.setTime(&a.durMS, tok)
			} else {
				a.setTime(&a.delayMS, tok)
			}
		case isTiming:
			a.setTiming(tok)
		case strings.Contains(tok, "("):
			a.bad = true
		case tok == "infinite" || tok[0] >= '0' && tok[0] <= '9' || tok[0] == '.':
			a.setIter(tok)
		case cssDirections[tok]:
			a.dir = tok
		case cssFillModes[tok]:
			a.setFill(tok)
		case tok == "paused" || tok == "running":
		case a.name == "":
			a.name = tok
		default:
			a.bad = true
		}
	}
}

// progress maps animation time to the directed position within the current
// iteration; ok is false while the animation has no effect.
func (a *cssAnim) progress(t float64) (float64, bool) {
	local := t - a.delayMS
	if local < 0 {
		return 0, false
	}
	const eps = 1e-9
	total := local / a.durMS
	idx := math.Floor(total + eps)
	p := math.Max(0, total-idx)
	if total >= a.iter-eps {
		if !a.freeze {
			return 0, false
		}
		idx = math.Ceil(a.iter) - 1
		p = a.iter - idx
	}
	odd := int64(idx)%2 == 1
	if a.dir == "reverse" || a.dir == "alternate" && odd || a.dir == "alternate-reverse" && !odd {
		p = 1 - p
	}
	return p, true
}

func (a *cssAnim) periodMS() float64 {
	if strings.HasPrefix(a.dir, "alternate") {
		return 2 * a.durMS
	}
	return a.durMS
}

func cssEase(p [4]float64, x float64) float64 {
	if p == cssTimingWords["linear"] {
		return x
	}
	bez := func(a, b, t float64) float64 {
		u := 1 - t
		return 3*u*u*t*a + 3*u*t*t*b + t*t*t
	}
	lo, hi := 0.0, 1.0
	for range 40 {
		mid := (lo + hi) / 2
		if bez(p[0], p[2], mid) < x {
			lo = mid
		} else {
			hi = mid
		}
	}
	return bez(p[1], p[3], (lo+hi)/2)
}

// cssTfm is a transform list reduced to translate/scale/rotate functions with
// flattened components; sig identifies the function sequence.
type cssTfm struct {
	sig string
	f   []float64
}

func cssParseTfm(s string) (cssTfm, bool) {
	var names []string
	var f []float64
	for _, m := range cssFuncRe.FindAllStringSubmatch(s, -1) {
		name, args := strings.ToLower(m[1]), strings.ToLower(m[2])
		switch name {
		case "translate":
			args = strings.ReplaceAll(args, "px", "")
		case "rotate":
			args = strings.TrimSuffix(strings.TrimSpace(args), "deg")
		case "scale":
		default:
			return cssTfm{}, false
		}
		v, ok := smilParseTransform(name, args)
		if !ok || len(v.f) > 2 {
			return cssTfm{}, false
		}
		names = append(names, name)
		f = append(f, v.f...)
	}
	if len(names) == 0 || strings.TrimSpace(cssFuncRe.ReplaceAllString(s, "")) != "" {
		return cssTfm{}, false
	}
	return cssTfm{strings.Join(names, " "), f}, true
}

func (t cssTfm) format(f []float64) string {
	var parts []string
	for _, name := range strings.Fields(t.sig) {
		n := 2
		if name == "rotate" {
			n = 1
		}
		args := make([]string, n)
		for i := range args {
			args[i] = smilFmtNum(f[i])
		}
		f = f[n:]
		parts = append(parts, name+"("+strings.Join(args, " ")+")")
	}
	return strings.Join(parts, " ")
}

func (t cssTfm) identity() cssTfm {
	f := make([]float64, 0, len(t.f))
	for _, name := range strings.Fields(t.sig) {
		switch name {
		case "scale":
			f = append(f, 1, 1)
		case "rotate":
			f = append(f, 0)
		default:
			f = append(f, 0, 0)
		}
	}
	return cssTfm{t.sig, f}
}

type cssStop struct {
	pos float64
	v   smilVal
}

// cssPropTrack builds the keyframe stops of one property and returns a value
// function over the eased, directed iteration progress.
func (d *svgDoc) cssPropTrack(tgt int, prop string, frames []cssFrame, timing [4]float64) (func(p float64) string, bool) {
	kind := smilNum
	switch {
	case prop == "transform":
		kind = smilTransform
	case smilColorAttrs[prop]:
		kind = smilColor
	case !smilNumericAttrs[prop]:
		return nil, false
	}
	parse := func(s string) (smilVal, bool) {
		switch kind {
		case smilTransform:
			t, ok := cssParseTfm(s)
			return smilVal{f: t.f, raw: t.sig}, ok
		case smilColor:
			return smilParseColor(s)
		}
		return smilParseNum(s)
	}
	var stops []cssStop
	for _, fr := range frames {
		raw, has := fr.decls[prop]
		if !has {
			continue
		}
		v, ok := parse(raw)
		if !ok || kind == smilTransform && len(stops) > 0 && stops[0].v.raw != v.raw {
			return nil, false
		}
		stops = append(stops, cssStop{fr.pos, v})
	}
	if len(stops) == 0 || len(stops) > smilMaxValues {
		return nil, false
	}
	baseRaw, has := d.attr(tgt, prop)
	if !has {
		baseRaw = smilBaseDefaults[prop]
		if baseRaw == "" && kind == smilNum {
			baseRaw = "0"
		}
	}
	base, baseOK := parse(baseRaw)
	if kind == smilTransform {
		id := cssTfm{stops[0].v.raw, stops[0].v.f}.identity()
		base, baseOK = smilVal{f: id.f, raw: id.sig}, true
	}
	if stops[0].pos > 0 {
		first := stops[0].v
		if baseOK {
			first = base
		}
		stops = append([]cssStop{{0, first}}, stops...)
	}
	if last := stops[len(stops)-1]; last.pos < 1 {
		end := last.v
		if baseOK {
			end = base
		}
		stops = append(stops, cssStop{1, end})
	}
	sig := stops[0].v.raw
	return func(p float64) string {
		i := 0
		for i < len(stops)-2 && stops[i+1].pos <= p {
			i++
		}
		a, b := stops[i], stops[i+1]
		u := 0.0
		if span := b.pos - a.pos; span > 0 {
			u = cssEase(timing, math.Min(1, math.Max(0, (p-a.pos)/span)))
		}
		f := make([]float64, len(a.v.f))
		for j := range f {
			f[j] = a.v.f[j] + (b.v.f[j]-a.v.f[j])*u
		}
		switch kind {
		case smilTransform:
			return cssTfm{sig: sig}.format(f)
		case smilColor:
			return smilFormat(smilColor, "", smilVal{f: f})
		}
		return smilFormat(smilNum, "", smilVal{f: f, unit: a.v.unit})
	}, true
}

func collectCSS(d *svgDoc) ([]animTrack, []int, bool) {
	keyframes, rules := cssParseSheet(d.styleText())
	var tracks []animTrack
	for i, t := range d.toks {
		if t.kind != tokStart || d.isD2Edge(i) {
			continue
		}
		a := d.cssAnimFor(i, rules)
		frames := keyframes[a.name]
		if a.bad || a.name == "" || len(frames) == 0 || a.durMS <= 0 || a.durMS > smilMaxDurMS {
			continue
		}
		props := map[string]bool{}
		for _, fr := range frames {
			for p := range fr.decls {
				props[p] = true
			}
		}
		names := make([]string, 0, len(props))
		for p := range props {
			names = append(names, p)
		}
		sort.Strings(names)
		for _, prop := range names {
			value, ok := d.cssPropTrack(i, prop, frames, a.timing)
			if !ok {
				continue
			}
			if len(tracks) >= smilMaxAnims {
				return nil, nil, false
			}
			tracks = append(tracks, animTrack{target: i, attr: prop, style: !cssAttrProps[prop], periodMS: a.periodMS(), at: func(tMS float64) (string, bool) {
				p, active := a.progress(tMS)
				if !active {
					return "", false
				}
				return value(p), true
			}})
		}
	}
	return tracks, nil, true
}

// cssAnimFor resolves element i's animation properties: rules by specificity
// (tag, class, id) in source order, then the inline style.
func (d *svgDoc) cssAnimFor(i int, rules []cssRule) cssAnim {
	a := cssNewAnim()
	class, _ := d.attr(i, "class")
	classes := strings.Fields(class)
	id, _ := d.attr(i, "id")
	for _, kind := range []byte{'t', '.', '#'} {
		for _, r := range rules {
			if r.kind != kind || !d.cssMatches(i, r, classes, id) {
				continue
			}
			for _, dc := range r.decls {
				a.apply(dc)
			}
		}
	}
	if style, ok := d.attr(i, "style"); ok {
		for _, dc := range cssDecls(style) {
			a.apply(dc)
		}
	}
	return a
}

func (d *svgDoc) cssMatches(i int, r cssRule, classes []string, id string) bool {
	switch r.kind {
	case 't':
		return d.local(i) == r.name
	case '.':
		for _, c := range classes {
			if c == r.name {
				return true
			}
		}
		return false
	}
	return id == r.name
}
