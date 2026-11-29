package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
)

// Caps for untrusted SVG; anything beyond them leaves the document static.
const (
	smilMaxInput  = 4 << 20
	smilMaxTokens = 20000
	smilMaxDepth  = 64
	smilMaxAnims  = 256
	smilMaxValues = 64
	smilMinDurMS  = 1
	smilMaxDurMS  = 3600 * 1000
	smilMaxLoopMS = 12000
	smilMaxNum    = 1e9 // bound on parsed numbers, so interpolation can't overflow
)

type svgTokKind uint8

const (
	tokOther svgTokKind = iota
	tokStart
	tokEnd
)

// svgTok is one RawToken with its verbatim source bytes, so unmodified tokens
// re-serialize byte-identically. A self-closing element is a start token with
// selfClose set followed by an end token with empty raw.
type svgTok struct {
	kind      svgTokKind
	raw       []byte
	name      string // qualified name as written (start/end)
	attrs     []xml.Attr
	selfClose bool
	parent    int // start: index of the enclosing start token, -1 at the root
	end       int // start: index of the matching end token
	text      string
}

type svgDoc struct {
	src  []byte
	toks []svgTok
	ids  map[string]int
}

// animTrack is one animated attribute (or style property) of one element.
// Collectors (SMIL, CSS) produce tracks from the shared token tree.
type animTrack struct {
	target   int
	attr     string
	style    bool    // write as a style declaration instead of an attribute
	periodMS float64 // cycle duration for loop-length calculation, 0 if none
	at       func(tMS float64) (value string, ok bool)
}

// animCollector extracts tracks from the tree and the start-token indices of
// the animation elements to remove. ok=false means a cap was exceeded and the
// whole document must stay static.
type animCollector func(d *svgDoc) (tracks []animTrack, drop []int, ok bool)

var animCollectors = []animCollector{collectSMIL, collectCSS}

func qname(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

func parseSVGDoc(src []byte) (*svgDoc, bool) {
	if len(src) > smilMaxInput {
		return nil, false
	}
	dec := xml.NewDecoder(bytes.NewReader(src))
	dec.Strict = false
	d := &svgDoc{src: src, ids: map[string]int{}}
	var stack []int
	var prev int64
	for {
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || len(d.toks) >= smilMaxTokens {
			return nil, false
		}
		off := dec.InputOffset()
		t := svgTok{raw: src[prev:off], parent: -1}
		prev = off
		switch v := tok.(type) {
		case xml.StartElement:
			if len(stack) >= smilMaxDepth {
				return nil, false
			}
			t.kind, t.name, t.attrs = tokStart, qname(v.Name), v.Attr
			if len(stack) > 0 {
				t.parent = stack[len(stack)-1]
			}
			for _, a := range v.Attr {
				if a.Name.Space == "" && a.Name.Local == "id" {
					if _, dup := d.ids[a.Value]; !dup {
						d.ids[a.Value] = len(d.toks)
					}
				}
			}
			stack = append(stack, len(d.toks))
		case xml.EndElement:
			if len(stack) == 0 || d.toks[stack[len(stack)-1]].name != qname(v.Name) {
				return nil, false
			}
			start := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			t.kind, t.name = tokEnd, qname(v.Name)
			d.toks[start].end = len(d.toks)
			d.toks[start].selfClose = len(t.raw) == 0
		case xml.CharData:
			t.text = string(v)
		}
		d.toks = append(d.toks, t)
	}
	if len(stack) != 0 {
		return nil, false
	}
	return d, true
}

func (d *svgDoc) local(i int) string {
	n := d.toks[i].name
	if _, after, ok := strings.Cut(n, ":"); ok {
		return after
	}
	return n
}

func (d *svgDoc) attr(i int, name string) (string, bool) {
	for _, a := range d.toks[i].attrs {
		if qname(a.Name) == name {
			return a.Value, true
		}
	}
	return "", false
}

// target resolves an animation element's explicit target, or its parent.
func (d *svgDoc) target(i int) (int, bool) {
	for _, a := range d.toks[i].attrs {
		if a.Name.Local != "href" {
			continue
		}
		id, ok := strings.CutPrefix(a.Value, "#")
		j, found := d.ids[id]
		return j, ok && found
	}
	p := d.toks[i].parent
	return p, p >= 0
}

// isD2Edge reports whether element i is a D2 animated edge, which
// animShiftEdge owns exclusively.
func (d *svgDoc) isD2Edge(i int) bool {
	c, _ := d.attr(i, "class")
	return strings.Contains(" "+c+" ", " animated-connection ")
}

// smilPlanned is the parsed form of one SVG. doc is nil when nothing applies,
// so callers keep the input bytes. Tracks are read-only after construction:
// frames render from several goroutines.
type smilPlanned struct {
	doc    *svgDoc
	tracks []animTrack
	drop   []int
	loop   int // smilLoopOf(tracks)
}

const smilPlanCacheSize = 4

type smilPlanEntry struct {
	key  [sha256.Size]byte
	plan *smilPlanned
}

// smilPlans keeps the last few plans, newest first, so the checks, the loop
// length and every frame of one SVG share a single parse. The lock is held
// across a parse so concurrent frames wait for it instead of repeating it.
var smilPlans struct {
	sync.Mutex
	entries []smilPlanEntry
}

// smilPlanFor returns svg's plan from the cache, building it on a miss.
func smilPlanFor(svg []byte) *smilPlanned {
	if !bytes.Contains(svg, []byte("animate")) && !bytes.Contains(svg, []byte("<set")) &&
		!bytes.Contains(svg, []byte("animation")) {
		return &smilPlanned{}
	}
	key := sha256.Sum256(svg)
	smilPlans.Lock()
	defer smilPlans.Unlock()
	for _, e := range smilPlans.entries {
		if e.key == key {
			return e.plan
		}
	}
	plan := smilBuildPlan(svg)
	smilPlans.entries = slices.Insert(smilPlans.entries, 0, smilPlanEntry{key, plan})
	if len(smilPlans.entries) > smilPlanCacheSize {
		smilPlans.entries = smilPlans.entries[:smilPlanCacheSize]
	}
	return plan
}

// smilBuildPlan parses svg and collects its usable animations.
func smilBuildPlan(svg []byte) *smilPlanned {
	// The document keeps slices of its source, and the cache outlives the caller's buffer.
	d, ok := parseSVGDoc(bytes.Clone(svg))
	if !ok {
		return &smilPlanned{}
	}
	var tracks []animTrack
	var drop []int
	for _, collect := range animCollectors {
		ts, dr, ok := collect(d)
		if !ok {
			return &smilPlanned{}
		}
		tracks = append(tracks, ts...)
		drop = append(drop, dr...)
	}
	if len(tracks) == 0 || len(tracks) > smilMaxAnims {
		return &smilPlanned{}
	}
	return &smilPlanned{d, tracks, drop, smilLoopOf(tracks)}
}

// smilAnimates reports whether svg carries at least one standard animation
// that smilSample can evaluate.
func smilAnimates(svg []byte) bool {
	return smilPlanFor(svg).doc != nil
}

// smilSample evaluates every supported SMIL animation at tMS, writes the
// results as static attributes and drops the animation elements. It returns
// svg itself when nothing applies.
func smilSample(svg []byte, tMS float64) []byte {
	p := smilPlanFor(svg)
	if p.doc == nil {
		return svg
	}
	return p.doc.render(p.tracks, p.drop, tMS)
}

// smilLoopOf is the LCM of the distinct cycle durations, or the longest one
// when the LCM exceeds smilMaxLoopMS (shorter cycles then jump at the wrap).
// It is 0 when no track has a duration.
func smilLoopOf(tracks []animTrack) int {
	seen := map[int]bool{}
	lcm, longest := 1, 0
	for _, tr := range tracks {
		p := int(math.Round(tr.periodMS))
		if p <= 0 || seen[p] {
			continue
		}
		seen[p] = true
		longest = max(longest, p)
		if lcm <= smilMaxLoopMS {
			lcm = lcm / gcd(lcm, p) * p
		}
	}
	if lcm > smilMaxLoopMS {
		return longest
	}
	if longest == 0 {
		return 0
	}
	return lcm
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// smilLoopMS is the loop length in ms of svg's standard animations, 0 when it
// has none with a duration.
func smilLoopMS(svg []byte) int {
	return smilPlanFor(svg).loop
}

// smilFrame samples loop frame k of n, defaulting the loop length to
// animLoopDefaultMS when no animation has a duration. It returns svg itself
// when nothing applies.
func smilFrame(svg []byte, k, n int) []byte {
	p := smilPlanFor(svg)
	if p.doc == nil {
		return svg
	}
	loop := cmp.Or(p.loop, animLoopDefaultMS)
	return p.doc.render(p.tracks, p.drop, float64(k)/float64(n)*float64(loop))
}

type animWrite struct {
	attr, value string
	style       bool
}

func (d *svgDoc) render(tracks []animTrack, drop []int, tMS float64) []byte {
	writes := map[int][]animWrite{}
	for _, tr := range tracks {
		if v, ok := tr.at(tMS); ok {
			writes[tr.target] = append(writes[tr.target], animWrite{tr.attr, v, tr.style})
		}
	}
	dropped := make([]bool, len(d.toks))
	for _, i := range drop {
		for j := i; j <= d.toks[i].end; j++ {
			dropped[j] = true
		}
	}
	var out bytes.Buffer
	out.Grow(len(d.src))
	for i, t := range d.toks {
		switch {
		case dropped[i]:
		case writes[i] != nil:
			writeStartTag(&out, t, writes[i])
		default:
			out.Write(t.raw)
		}
	}
	return out.Bytes()
}

func writeStartTag(out *bytes.Buffer, t svgTok, ws []animWrite) {
	attrs := make([]xml.Attr, len(t.attrs))
	copy(attrs, t.attrs)
	set := func(name, value string) {
		for i := range attrs {
			if qname(attrs[i].Name) == name {
				attrs[i].Value = value
				return
			}
		}
		attrs = append(attrs, xml.Attr{Name: xml.Name{Local: name}, Value: value})
	}
	get := func(name string) string {
		for _, a := range attrs {
			if qname(a.Name) == name {
				return a.Value
			}
		}
		return ""
	}
	for _, w := range ws {
		if !w.style {
			set(w.attr, w.value)
			continue
		}
		s := strings.TrimRight(strings.TrimSpace(get("style")), ";")
		if s != "" {
			s += ";"
		}
		set("style", s+w.attr+":"+w.value)
	}
	out.WriteByte('<')
	out.WriteString(t.name)
	for _, a := range attrs {
		out.WriteByte(' ')
		out.WriteString(qname(a.Name))
		out.WriteString(`="`)
		_ = xml.EscapeText(out, []byte(a.Value))
		out.WriteByte('"')
	}
	if t.selfClose {
		out.WriteString("/>")
		return
	}
	out.WriteByte('>')
}
