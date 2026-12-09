package main

import (
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // sha1 only names cache files; not a security use
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

var animNow = time.Now

type animMode int

const (
	animOff animMode = iota
	animPartial
	animFull
)

// animModeFor picks the playback mode from the terminal name and AEYE_ANIMATE. Only kitty
// plays kitty animation frames: Ghostty speaks the graphics protocol but drops
// frames, so it stays static.
func animModeFor(termname, env string) animMode {
	if !strings.HasPrefix(termname, "xterm-kitty") {
		return animOff
	}
	switch env {
	case "0":
		return animOff
	case "full":
		return animFull
	}
	return animPartial
}

// animatesCache memoizes vectorAnimates by (path, mtime, size) so the reload
// poll doesn't re-scan an unchanged SVG.
var animatesCache = struct {
	sync.Mutex
	m map[string]animatesResult
}{m: map[string]animatesResult{}}

type animatesResult struct {
	mtime, size int64
	animates    bool
}

// vectorAnimates reports whether the SVG at path has anything to animate; false
// when it can't be read.
func vectorAnimates(path string) bool {
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	mtime, size := fi.ModTime().UnixNano(), fi.Size()
	animatesCache.Lock()
	if r, ok := animatesCache.m[path]; ok && r.mtime == mtime && r.size == size {
		animatesCache.Unlock()
		return r.animates
	}
	animatesCache.Unlock()
	data, err := os.ReadFile(path) //nolint:gosec // path is the user's own image/manifest file
	if err != nil {
		return false
	}
	animates := svgAnimates(data)
	animatesCache.Lock()
	animatesCache.m[path] = animatesResult{mtime, size, animates}
	animatesCache.Unlock()
	return animates
}

// animKey identifies the framing an animation was rendered for, so Update can
// drop a set that arrives after the selection, crop or box moved on.
type animKey struct {
	id     int
	vector string
	crop   cropFrac
	boxW   int
	boxH   int
	wire   bool // frames are zlib-compressed for a relay that fetches the files
}

// animReadyMsg carries a rendered frame set back to Update.
type animReadyMsg struct {
	gen uint64
	key animKey
	set *animSet
}

// animState tracks the preview's animation: gen supersedes earlier renders,
// cancel aborts the running one and inflight is the framing it renders, and
// attached is the framing kitty is looping (zero when the preview holds a
// static image) and failed the framing whose last render failed.
type animState struct {
	gen         uint64
	cancel      context.CancelFunc
	inflight    animKey
	attached    animKey
	failed      animKey
	startedAt   time.Time
	phaseName   string
	phasePeriod time.Duration
	phaseLoops  int
}

func (s *animState) clearPhase() {
	s.startedAt = time.Time{}
	s.phaseName = ""
	s.phasePeriod = 0
	s.phaseLoops = 0
}

type animSetKey struct {
	mtime      int64
	crop       cropFrac
	boxW, boxH int
	n          int
	mode       animMode
	wire       bool
}

type animSetEntry struct {
	key animSetKey
	set *animSet
}

// animSetCache holds one rendered framing per vector path; a new framing
// replaces it, matching the one-framing-per-diagram eviction on disk.
var animSetCache = struct {
	sync.Mutex
	m map[string]animSetEntry
}{m: map[string]animSetEntry{}}

// animRenderMu serializes frame renders: renders of one diagram share file
// names and evict each other's, and concurrent requests for the same framing
// then render it once.
var animRenderMu sync.Mutex

func cachedAnimSet(vector string, key animSetKey) *animSet {
	animSetCache.Lock()
	e, ok := animSetCache.m[vector]
	animSetCache.Unlock()
	if !ok || e.key != key {
		return nil
	}
	if _, err := os.Stat(e.set.Root); err != nil {
		return nil
	}
	if _, err := os.Stat(e.set.Blob); err != nil {
		return nil
	}
	return e.set
}

// animWireMaxBytes mirrors the relay bridge's default per-file fetch cap; a
// compressed file over it would be dropped mid-sequence, so the preview stays static.
var animWireMaxBytes int64 = 8 << 20

// renderAnimFrames rasterizes every loop frame of the vector's crop window,
// fits each to the box, and encodes them into a root + rect blob pair under
// os.TempDir(). A box over the RGBA budget is rendered at reduced resolution.
// Returns nil on any failure or when ctx is cancelled.
func renderAnimFrames(ctx context.Context, vector string, crop cropFrac, boxW, boxH int, mode animMode, wire bool) *animSet {
	if mode == animOff || boxW <= 0 || boxH <= 0 {
		return nil
	}
	fi, err := os.Stat(vector)
	if err != nil {
		tracef("anim render %s: %v", vector, err)
		return nil
	}
	data, err := os.ReadFile(vector) //nolint:gosec // path is the user's own image/manifest file
	if err != nil {
		tracef("anim render %s: %v", vector, err)
		return nil
	}
	fitW, fitH := animFitSize(data, crop, boxW, boxH)
	loop := smilLoopMS(data)
	n := animFrameCount(fitW, fitH, loop)
	if n == 0 {
		// Over the budget even fitted (a zoomed crop fills its box): render
		// animFrameMin frames at a lower resolution that kitty scales to the
		// preview's cells, rather than leave the diagram static.
		scale := math.Sqrt(float64(animBudgetBytes) / float64(animFrameMin*fitW*fitH*4))
		boxW, boxH = max(1, int(float64(boxW)*scale)), max(1, int(float64(boxH)*scale))
		n = animFrameMin
		tracef("anim render %s: %dx%d frames are over the frame budget, rendering in a %dx%d box", vector, fitW, fitH, boxW, boxH)
	}
	key := animSetKey{fi.ModTime().UnixNano(), crop, boxW, boxH, n, mode, wire}
	if s := cachedAnimSet(vector, key); s != nil {
		return s
	}
	animRenderMu.Lock()
	defer animRenderMu.Unlock()
	if s := cachedAnimSet(vector, key); s != nil {
		return s
	}
	if ctx.Err() != nil {
		tracef("anim render %s: cancelled", vector)
		return nil
	}
	// Own prefix so eviction never touches renderVector's aeye-vec- scratch. The
	// mtime stays out of the stem so a republished diagram evicts its older sets.
	stem := fmt.Sprintf("aeye-anim-%x", sha1.Sum([]byte(vector))) //nolint:gosec // sha1 only names cache files; not a security use
	olds, _ := filepath.Glob(filepath.Join(os.TempDir(), stem+"-*"))
	for _, o := range olds {
		os.Remove(o) //nolint:errcheck,gosec // best-effort temp cleanup
	}
	set, overCap := buildAnimSet(ctx, vector, data, stem, fi.ModTime().UnixNano(), crop, boxW, boxH, n, loop, mode, wire)
	if set == nil && overCap && n > animFrameBase {
		// The longer loop's compressed blob misses the relay cap; the
		// animFrameBase loop is the old, smaller output.
		set, _ = buildAnimSet(ctx, vector, data, stem, fi.ModTime().UnixNano(), crop, boxW, boxH, animFrameBase, loop, mode, wire)
	}
	if set == nil {
		return nil
	}
	animSetCache.Lock()
	animSetCache.m[vector] = animSetEntry{key, set}
	animSetCache.Unlock()
	return set
}

// buildAnimSet rasterizes, encodes and writes n frames. overCap reports a nil
// set whose compressed blob alone is over animWireMaxBytes, which a smaller n
// may cure.
func buildAnimSet(ctx context.Context, vector string, data []byte, stem string, mtime int64, crop cropFrac, boxW, boxH, n, loop int, mode animMode, wire bool) (set *animSet, overCap bool) {
	frames := rasterizeAnimFrames(ctx, data, crop, boxW, boxH, n)
	if frames == nil {
		if ctx.Err() != nil {
			tracef("anim render %s: cancelled", vector)
		} else {
			tracef("anim render %s: rasterizing a frame failed", vector)
		}
		return nil, false
	}
	// fitToBox rounds a sliver-shaped crop down to zero rows; nothing to encode.
	if frames[0].Bounds().Empty() {
		tracef("anim render %s: crop fits the box at zero size", vector)
		return nil, false
	}
	blob, plan := encodeAnim(frames, mode == animFull, wire)
	plan.GapMS = animGapMS
	plan.Loops = animLoops(data)
	if loop > 0 {
		plan.GapMS = min(max(int(math.Round(float64(loop)/float64(n))), 20), 1500)
	}
	base := filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d-%.4f_%.4f_%.4f_%.4f-%dx%d-%d-%d",
		stem, mtime, crop.x0, crop.y0, crop.x1, crop.y1, boxW, boxH, n, mode))
	rootPix, rootExt, blobExt := frames[0].Pix, "-root.rgba", "-blob.rgba"
	if wire {
		rootPix, blob, plan = zlibWire(rootPix, blob, plan)
		rootExt, blobExt = "-root.rgba.z", "-blob.rgba.z"
		rootOver, blobOver := int64(len(rootPix)) > animWireMaxBytes, int64(len(blob)) > animWireMaxBytes
		if rootOver || blobOver {
			tracef("anim render %s: compressed frames (%d + %d bytes) are over the %d byte relay fetch cap", vector, len(rootPix), len(blob), animWireMaxBytes)
			return nil, blobOver && !rootOver
		}
	}
	root := writePix(base+rootExt, rootPix)
	if root == "" {
		tracef("anim render %s: writing the root frame failed", vector)
		return nil, false
	}
	blobPath := writePix(base+blobExt, blob)
	if blobPath == "" {
		tracef("anim render %s: writing the frame blob failed", vector)
		return nil, false
	}
	return &animSet{Root: root, Blob: blobPath, Plan: plan, Wire: wire}, false
}

// animFitSize is the size of a frame once resvg fits the crop window within the
// box keeping its aspect, which is what the RGBA budget has to cover: a wide
// diagram in a tall box fills only a slice of it. An unreadable size falls back
// to the whole box.
func animFitSize(svg []byte, crop cropFrac, boxW, boxH int) (w, h int) {
	if !crop.isFull() {
		var ok bool
		if svg, ok = cropViewBox(svg, crop); !ok {
			return boxW, boxH
		}
	}
	sw, sh, err := svgSize(svg)
	if err != nil {
		return boxW, boxH
	}
	scale := min(float64(boxW)/sw, float64(boxH)/sh)
	return max(1, int(math.Ceil(sw*scale))), max(1, int(math.Ceil(sh*scale)))
}

// rasterizeAnimFrames runs resvg for all n frames, at most min(4, NumCPU) at
// once, and returns them fitted to the box; nil if any frame fails.
func rasterizeAnimFrames(ctx context.Context, svg []byte, crop cropFrac, boxW, boxH, n int) []*image.NRGBA {
	work, err := os.MkdirTemp("", "aeye-animwork-")
	if err != nil {
		return nil
	}
	defer os.Remove(work) //nolint:errcheck // best-effort temp cleanup
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames := make([]*image.NRGBA, n)
	sem := make(chan struct{}, min(4, runtime.NumCPU()))
	var wg sync.WaitGroup
	for k := range n {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			frames[k] = rasterizeAnimFrame(ctx, work, svg, k, n, crop, boxW, boxH)
			if frames[k] == nil {
				cancel()
			}
		})
	}
	wg.Wait()
	for _, f := range frames {
		if f == nil {
			return nil
		}
	}
	return frames
}

func rasterizeAnimFrame(ctx context.Context, work string, svg []byte, k, n int, crop cropFrac, boxW, boxH int) *image.NRGBA {
	frame := animFrameSVG(svg, k, n)
	if !crop.isFull() {
		var ok bool
		// With no viewBox to crop, the frames would play the whole diagram in
		// the crop window's place.
		if frame, ok = cropViewBox(frame, crop); !ok {
			if ctx.Err() == nil {
				tracef("anim frame %d: no viewBox to crop", k)
			}
			return nil
		}
	}
	in := filepath.Join(work, strconv.Itoa(k)+".svg")
	out := filepath.Join(work, strconv.Itoa(k)+".png")
	defer os.Remove(in)  //nolint:errcheck // best-effort temp cleanup
	defer os.Remove(out) //nolint:errcheck // best-effort temp cleanup

	if err := os.WriteFile(in, frame, 0o600); err != nil { //nolint:gosec // scratch SVG in our own temp dir for the local rasterizer
		return nil
	}
	// resvg fits within both bounds keeping aspect, so a tall diagram is never
	// rasterized at full box width only to be shrunk.
	if _, err := runResvg(ctx, nil, "--width", strconv.Itoa(boxW), "--height", strconv.Itoa(boxH), in, out); err != nil {
		if ctx.Err() == nil {
			tracef("anim frame %d: resvg: %v", k, err)
		}
		return nil
	}
	f, err := os.Open(out) //nolint:gosec // scratch PNG this function just rendered
	if err != nil {
		return nil
	}
	defer f.Close() //nolint:errcheck // read-only file; close error is not actionable
	img, err := png.Decode(f)
	if err != nil {
		return nil
	}
	return straightAlpha(fitToBox(img, boxW, boxH).(*image.RGBA))
}

// straightAlpha un-premultiplies img, which must be tightly packed: kitty
// reads f=32 pixels as straight RGBA.
func straightAlpha(img *image.RGBA) *image.NRGBA {
	dst := image.NewNRGBA(img.Bounds())
	for i := 0; i < len(img.Pix); i += 4 {
		switch a := img.Pix[i+3]; a {
		case 0:
		case 0xff:
			copy(dst.Pix[i:i+4], img.Pix[i:i+4])
		default:
			for c := range 3 {
				// Premultiplied c <= a keeps v <= 0xff; min only proves it to gosec.
				v := (uint32(img.Pix[i+c])*0xff + uint32(a)/2) / uint32(a)
				dst.Pix[i+c] = uint8(min(v, 0xff))
			}
			dst.Pix[i+3] = a
		}
	}
	return dst
}

// renderAnimCmd renders the frames for key off the event loop. A failed render
// yields an animReadyMsg with a nil set; a cancelled one yields a nil msg.
func renderAnimCmd(ctx context.Context, gen uint64, key animKey, mode animMode) tea.Cmd {
	return func() tea.Msg {
		set := renderAnimFrames(ctx, key.vector, key.crop, key.boxW, key.boxH, mode, key.wire)
		if set == nil {
			if ctx.Err() != nil {
				return nil
			}
			return animReadyMsg{gen: gen, key: key}
		}
		return animReadyMsg{gen: gen, key: key, set: set}
	}
}

// previewAnimKey is the framing the preview shows for vector at crop.
func (m *galleryModel) previewAnimKey(vector string, crop cropFrac) animKey {
	return animKey{id: m.previewID(), vector: vector, crop: crop,
		boxW: m.l.previewW * m.cellWpx(), boxH: m.l.previewH * m.cellHpx(), wire: m.bridged}
}

// kickAnim supersedes any running frame render with one for key, or returns nil
// when the preview stays static: nothing animates, the terminal can't play
// frames, or the pane is hidden. It also returns nil while key is already
// rendering; a render that failed stays in flight, so the same framing isn't
// retried until something cancels it.
func (m *galleryModel) kickAnim(key animKey, animates bool) tea.Cmd {
	if !animates || m.animMode == animOff || !m.visible || key == m.anim.inflight {
		return nil
	}
	m.cancelAnim()
	m.anim.gen++
	ctx, cancel := context.WithCancel(context.Background())
	m.anim.cancel = cancel
	m.anim.inflight = key
	m.anim.failed = animKey{}
	return renderAnimCmd(ctx, m.anim.gen, key, m.animMode)
}

func (m *galleryModel) cancelAnim() {
	if m.anim.cancel != nil {
		m.anim.cancel()
		m.anim.cancel = nil
	}
	m.anim.inflight = animKey{}
}

// attachAnim plays msg's frames on the preview if they still match what it
// shows; the static image stays up otherwise.
func (m *galleryModel) attachAnim(msg animReadyMsg) {
	if msg.gen != m.anim.gen {
		return
	}
	m.cancelAnim()
	if msg.set == nil || !m.visible || m.backend != backendKitty || m.tty == nil ||
		msg.key != m.previewAnimKey(m.curVector(), m.crop) {
		return
	}
	now := animNow()
	var curName string
	if m.cursor >= 0 && m.cursor < len(m.images) {
		curName = cropKey(m.images[m.cursor])
	}
	newFrames := 1 + len(msg.set.Plan.Frames)
	newGap := cmp.Or(msg.set.Plan.GapMS, animGapMS)
	newPeriod := time.Duration(newFrames) * time.Duration(newGap) * time.Millisecond
	startFrame := 1
	if m.anim.attached != (animKey{}) &&
		m.anim.phaseLoops <= 0 && msg.set.Plan.Loops <= 0 &&
		curName != "" && m.anim.phaseName == curName &&
		m.anim.phasePeriod > 0 && !m.anim.startedAt.IsZero() &&
		newFrames > 1 {
		elapsed := max(now.Sub(m.anim.startedAt), 0)
		phase := float64(elapsed%m.anim.phasePeriod) / float64(m.anim.phasePeriod)
		startIdx := int(math.Floor(phase*float64(newFrames))) % newFrames
		startFrame = startIdx + 1
		m.anim.startedAt = now.Add(-time.Duration(phase * float64(newPeriod)))
	} else {
		m.anim.startedAt = now
	}
	m.anim.phaseName = curName
	m.anim.phasePeriod = newPeriod
	m.anim.phaseLoops = msg.set.Plan.Loops
	// One write per escape: a large write can go out in pieces, and bubbletea's
	// frame output landing between two pieces would split an escape.
	for _, apc := range animationStoreAt(m.previewID(), msg.set, m.l.previewW, m.l.previewH, startFrame) {
		fmt.Fprint(m.tty, apc) //nolint:errcheck // best-effort tty escape-sequence write
	}
	m.anim.attached = msg.key
}

// stopAnim forgets the looping framing ahead of a preview re-store. The store
// may land under the idle id, leaving the looping one up until the next
// transmit reaps it, so its loop is stopped first.
func (m *galleryModel) stopAnim() {
	if m.anim.attached != (animKey{}) {
		fmt.Fprint(m.tty, animStop(m.anim.attached.id)) //nolint:errcheck // best-effort tty escape-sequence write
	}
	m.anim.attached = animKey{}
	m.anim.clearPhase()
}
