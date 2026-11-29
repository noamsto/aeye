package main

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Caps for untrusted CSS; a sheet beyond them is ignored, leaving SMIL animations intact.
const (
	cssMaxStyleBytes        = 64 << 10
	cssMaxRules             = 256
	cssMaxKeyframeSelectors = 64
	// cssMaxApplies bounds the animation declarations applied across all
	// elements, which rules and elements alone don't: each can match many.
	cssMaxApplies = 200000
	// cssMaxBezierY bounds the cubic-bezier y control points, which may
	// overshoot [0,1] but not by orders of magnitude.
	cssMaxBezierY = 1e3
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

// cssRule is one selector's animation declarations; order is its position in
// the sheet and decides the cascade within a specificity.
type cssRule struct {
	order int
	decls []cssDecl
}

// cssIndex finds the rules that can match an element by its tag, classes and id.
type cssIndex struct {
	tag, class, id map[string][]cssRule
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

// cssAnimDecls returns the animation declarations of body, the only ones that
// matter for element resolution.
func cssAnimDecls(body string) []cssDecl {
	return slices.DeleteFunc(cssDecls(body), func(dc cssDecl) bool { return !strings.HasPrefix(dc.prop, "animation") })
}

func (d *svgDoc) styleText() (string, bool) {
	var b strings.Builder
	for i, t := range d.toks {
		if t.kind != tokStart || d.local(i) != "style" {
			continue
		}
		for j := i + 1; j < t.end; j++ {
			b.WriteString(d.toks[j].text)
			if b.Len() > cssMaxStyleBytes {
				return "", false
			}
		}
		b.WriteByte('\n')
	}
	return cssCommentRe.ReplaceAllString(b.String(), ""), true
}

func cssParseSheet(css string) (map[string][]cssFrame, *cssIndex, bool) {
	keyframes := map[string][]cssFrame{}
	idx := &cssIndex{tag: map[string][]cssRule{}, class: map[string][]cssRule{}, id: map[string][]cssRule{}}
	n := 0
	for _, blk := range cssBlocks(css) {
		prelude, body := blk[0], blk[1]
		if strings.HasPrefix(prelude, "@") {
			f := strings.Fields(prelude)
			if len(f) != 2 || f[0] != "@keyframes" && f[0] != "@-webkit-keyframes" {
				continue
			}
			frames, ok := cssParseKeyframes(body)
			if !ok {
				// Browsers use the last definition, so an earlier one must not survive.
				delete(keyframes, f[1])
				continue
			}
			keyframes[f[1]] = frames
			continue
		}
		decls := cssAnimDecls(body)
		for sel := range strings.SplitSeq(prelude, ",") {
			sel = strings.TrimSpace(sel)
			var dst map[string][]cssRule
			name := sel
			switch {
			case cssTagRe.MatchString(sel):
				dst = idx.tag
			case cssClassIDRe.MatchString(sel):
				dst, name = idx.class, sel[1:]
				if sel[0] == '#' {
					dst = idx.id
				}
			default:
				continue
			}
			if len(decls) == 0 {
				continue
			}
			if n++; n > cssMaxRules {
				return nil, nil, false
			}
			dst[name] = append(dst[name], cssRule{n, decls})
		}
	}
	return keyframes, idx, true
}

// cssPropKind classifies the properties keyframes can animate.
func cssPropKind(prop string) (smilKind, bool) {
	switch {
	case prop == "transform":
		return smilTransform, true
	case smilColorAttrs[prop]:
		return smilColor, true
	}
	return smilNum, smilNumericAttrs[prop]
}

func cssParseKeyframes(body string) ([]cssFrame, bool) {
	byPos := map[float64]map[string]string{}
	for _, blk := range cssBlocks(body) {
		sels := strings.Split(blk[0], ",")
		if len(sels) > cssMaxKeyframeSelectors {
			return nil, false
		}
		var decls []cssDecl
		for _, dc := range cssDecls(blk[1]) {
			if _, ok := cssPropKind(dc.prop); ok {
				decls = append(decls, dc)
			}
		}
		for _, sel := range sels {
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
				if len(byPos) >= smilMaxValues {
					return nil, false
				}
				byPos[pos] = map[string]string{}
			}
			for _, dc := range decls {
				byPos[pos][dc.prop] = dc.value
			}
		}
	}
	frames := make([]cssFrame, 0, len(byPos))
	for pos, decls := range byPos {
		frames = append(frames, cssFrame{pos, decls})
	}
	sort.Slice(frames, func(i, j int) bool { return frames[i].pos < frames[j].pos })
	return frames, true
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
	return v, err == nil && smilBounded(v)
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
	if !ok || len(f) != 4 || f[0] < 0 || f[0] > 1 || f[2] < 0 || f[2] > 1 ||
		math.Abs(f[1]) > cssMaxBezierY || math.Abs(f[3]) > cssMaxBezierY {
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
		a.shorthand(dc.value)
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
// time is the duration, the second the delay. Keywords match case-insensitively;
// the animation name keeps its case, which keyframe lookup is sensitive to.
func (a *cssAnim) shorthand(v string) {
	*a = cssNewAnim()
	times := 0
	for _, raw := range cssSplitTop(v, func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }) {
		tok := strings.ToLower(raw)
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
			a.name = raw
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
	for name := range strings.FieldsSeq(t.sig) {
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
	for name := range strings.FieldsSeq(t.sig) {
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

// cssPropStops is one keyframes property's stops, which depend on the
// keyframes alone and so are built once per name rather than per element.
type cssPropStops struct {
	prop  string
	kind  smilKind
	stops []cssStop
	ok    bool
}

func cssValueParser(kind smilKind) func(string) (smilVal, bool) {
	switch kind {
	case smilTransform:
		return func(s string) (smilVal, bool) {
			t, ok := cssParseTfm(s)
			return smilVal{f: t.f, raw: t.sig}, ok
		}
	case smilColor:
		return smilParseColor
	case smilNum:
	}
	return smilParseNum
}

// cssKeyframeStops builds the stop list of every property the frames set,
// sorted by property. A property whose values don't parse or don't share a
// transform function sequence is marked !ok but kept, so it still counts as a
// candidate track.
func cssKeyframeStops(frames []cssFrame) []cssPropStops {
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
	out := make([]cssPropStops, 0, len(names))
	for _, prop := range names {
		kind, _ := cssPropKind(prop)
		parse := cssValueParser(kind)
		ps := cssPropStops{prop: prop, kind: kind, ok: true}
		for _, fr := range frames {
			raw, has := fr.decls[prop]
			if !has {
				continue
			}
			v, ok := parse(raw)
			if !ok || kind == smilTransform && len(ps.stops) > 0 && ps.stops[0].v.raw != v.raw {
				ps.ok = false
				break
			}
			ps.stops = append(ps.stops, cssStop{fr.pos, v})
		}
		out = append(out, ps)
	}
	return out
}

// cssPropTrack completes one property's stops with the element's base value
// and returns a value function over the eased, directed iteration progress.
func (d *svgDoc) cssPropTrack(tgt int, ps cssPropStops, timing [4]float64) (func(p float64) string, bool) {
	if !ps.ok {
		return nil, false
	}
	kind, prop := ps.kind, ps.prop
	parse := cssValueParser(kind)
	baseRaw, has := d.attr(tgt, prop)
	if !has {
		baseRaw = smilBaseDefaults[prop]
		if baseRaw == "" && kind == smilNum {
			baseRaw = "0"
		}
	}
	base, baseOK := parse(baseRaw)
	if kind == smilTransform {
		id := cssTfm{ps.stops[0].v.raw, ps.stops[0].v.f}.identity()
		base, baseOK = smilVal{f: id.f, raw: id.sig}, true
	}
	stops := make([]cssStop, 0, len(ps.stops)+2)
	if ps.stops[0].pos > 0 {
		first := ps.stops[0].v
		if baseOK {
			first = base
		}
		stops = append(stops, cssStop{0, first})
	}
	stops = append(stops, ps.stops...)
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
		case smilNum:
		}
		return smilFormat(smilNum, "", smilVal{f: f, unit: a.v.unit})
	}, true
}

// collectCSS skips the whole stylesheet, never the document, when a cap is hit,
// so SMIL animations alongside hostile CSS keep playing.
func collectCSS(d *svgDoc) ([]animTrack, []int, bool) {
	css, ok := d.styleText()
	if !ok {
		return nil, nil, true
	}
	keyframes, idx, ok := cssParseSheet(css)
	if !ok {
		return nil, nil, true
	}
	res := cssResolver{idx: idx, memo: map[string]cssAnim{}, budget: cssMaxApplies}
	stopsByName := map[string][]cssPropStops{}
	var tracks []animTrack
	candidates := 0
	for i, t := range d.toks {
		if t.kind != tokStart || d.isD2Edge(i) {
			continue
		}
		a, ok := res.resolve(d, i)
		if !ok {
			return nil, nil, true
		}
		frames := keyframes[a.name]
		if a.bad || a.name == "" || len(frames) == 0 || a.durMS < smilMinDurMS || a.durMS > smilMaxDurMS {
			continue
		}
		sets, built := stopsByName[a.name]
		if !built {
			sets = cssKeyframeStops(frames)
			stopsByName[a.name] = sets
		}
		for _, ps := range sets {
			value, ok := d.cssPropTrack(i, ps, a.timing)
			if !ok {
				continue
			}
			if candidates++; candidates > smilMaxAnims {
				return nil, nil, true
			}
			tracks = append(tracks, animTrack{target: i, attr: ps.prop, style: !cssAttrProps[ps.prop], periodMS: a.periodMS(), at: func(tMS float64) (string, bool) {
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

// cssResolver resolves each element's animation properties through the rule
// index, reusing the result for elements that match the same rules.
type cssResolver struct {
	idx    *cssIndex
	memo   map[string]cssAnim
	budget int
}

// resolve applies the matching rules by specificity (tag, class, id) in source
// order, then the inline style. ok is false once the document has cost more
// declaration applications than cssMaxApplies.
func (r *cssResolver) resolve(d *svgDoc, i int) (cssAnim, bool) {
	var byClass []cssRule
	class, _ := d.attr(i, "class")
	// A repeated token must not repeat its bucket: that is quadratic in the attribute length.
	var seen map[string]bool
	for c := range strings.FieldsSeq(class) {
		if seen[c] {
			continue
		}
		if seen == nil {
			seen = map[string]bool{}
		}
		seen[c] = true
		byClass = append(byClass, r.idx.class[c]...)
	}
	slices.SortFunc(byClass, func(a, b cssRule) int { return cmp.Compare(a.order, b.order) })
	refs := slices.Concat(r.idx.tag[d.local(i)], byClass)
	id, _ := d.attr(i, "id")
	refs = append(refs, r.idx.id[id]...)
	style, hasStyle := d.attr(i, "style")
	if len(refs) == 0 && !hasStyle {
		return cssNewAnim(), true
	}

	key := make([]byte, 0, 4*len(refs)+1+len(style))
	for _, rl := range refs {
		key = strconv.AppendInt(key, int64(rl.order), 10)
		key = append(key, ',')
	}
	key = append(append(key, '|'), style...)
	if a, ok := r.memo[string(key)]; ok {
		return a, true
	}

	a := cssNewAnim()
	for _, rl := range refs {
		if r.budget -= len(rl.decls); r.budget < 0 {
			return a, false
		}
		for _, dc := range rl.decls {
			a.apply(dc)
		}
	}
	if hasStyle {
		decls := cssAnimDecls(style)
		if r.budget -= len(decls); r.budget < 0 {
			return a, false
		}
		for _, dc := range decls {
			a.apply(dc)
		}
	}
	r.memo[string(key)] = a
	return a, true
}
