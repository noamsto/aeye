package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/image/draw"
)

// cropFrac is the visible sub-rectangle of the source image, in source
// fractions (0..1). Full image = {0,0,1,1}. Invariant kept by the methods that
// mutate it: 0 <= x0 < x1 <= 1 and 0 <= y0 < y1 <= 1.
type cropFrac struct{ x0, y0, x1, y1 float64 }

func fullCrop() cropFrac { return cropFrac{0, 0, 1, 1} }

func (c cropFrac) w() float64  { return c.x1 - c.x0 }
func (c cropFrac) h() float64  { return c.y1 - c.y0 }
func (c cropFrac) cx() float64 { return (c.x0 + c.x1) / 2 }
func (c cropFrac) cy() float64 { return (c.y0 + c.y1) / 2 }

// pansX reports whether the crop has horizontal slack — the source image is
// wider than the visible crop, so the horizontal pan keys have somewhere to go.
// A full-width crop has none, and its keys switch images instead.
func (c cropFrac) pansX() bool { return c.w() < 0.999 }

// pansY is the vertical counterpart of pansX.
func (c cropFrac) pansY() bool { return c.h() < 0.999 }

// isFull reports whether the crop covers (essentially) the whole image, i.e.
// nothing is zoomed on either axis. The epsilon absorbs float drift from
// repeated zoom-out.
func (c cropFrac) isFull() bool { return !c.pansX() && !c.pansY() }

// clampF clamps a float64 to [lo, hi].
func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

const zoomMax = 8.0

// zoomStep is the per-press and per-notch zoom factor.
const zoomStep = 1.25

func (m *galleryModel) resetZoom() { m.crop = fullCrop() }

// recenterScaled returns a crop of the given width/height centered at (cx,cy),
// shifted to stay inside [0,1] (size preserved). w/h are pre-clamped to (0,1].
func recenterScaled(cx, cy, w, h float64) cropFrac {
	x0 := clampF(cx-w/2, 0, 1-w)
	y0 := clampF(cy-h/2, 0, 1-h)
	return cropFrac{x0, y0, x0 + w, y0 + h}
}

// baseFillCrop is the largest crop — centered on the current view — whose pixel
// aspect matches the preview box, so it fills the box with no letterbox. For a
// wide image that's a full-height vertical slice; for a tall image, a full-width
// horizontal band. Returns fullCrop when the image size is unknown.
func (m *galleryModel) baseFillCrop() cropFrac {
	if m.curSize == (image.Point{}) {
		return fullCrop()
	}
	frac := boxAspectFrac(m.curSize.X, m.curSize.Y, m.l.previewW*m.cellWpx(), m.l.previewH*m.cellHpx())
	w, h := 1.0, 1.0
	if frac <= 1 {
		w = frac
	} else {
		h = 1 / frac
	}
	return recenterScaled(m.crop.cx(), m.crop.cy(), w, h)
}

// scaleCropAbout scales the crop's size by s about its center, preserving aspect.
// s < 1 zooms in, s > 1 zooms out. The longer side is floored at minSide: it's
// the box-binding axis, so it sets on-screen magnification, and flooring on it
// lets a thin letterboxed strip still magnify instead of stalling. Both axes
// scale by the same factor, so a non-square crop never distorts.
func scaleCropAbout(c cropFrac, s, minSide float64) cropFrac {
	if hi := max(c.w(), c.h()); hi*s < minSide {
		s = minSide / hi
	}
	return recenterScaled(c.cx(), c.cy(), c.w()*s, c.h()*s)
}

// zoomFloor is the smallest longer-side the crop may shrink to — zoomMax× deeper
// than the framing this zoom sequence started from. It can't be an absolute
// fraction of the image: a Tab-framed d2 block is routinely tighter than
// 1/zoomMax of the canvas, so a fixed floor is already breached on entry.
func (m *galleryModel) zoomFloor() float64 {
	floor := 1.0 / zoomMax
	if base, ok := m.focusedFrame(); ok {
		floor = min(floor, max(base.w(), base.h())/zoomMax)
	}
	return floor
}

// cropFillsBox reports whether the crop already fills the preview box — its pixel
// aspect matches the box's. False for the letterboxed rest view of a non-square
// image; toggleFill uses this to decide whether to switch to fullCrop or baseFillCrop.
func (m *galleryModel) cropFillsBox() bool {
	if m.curSize == (image.Point{}) {
		return true
	}
	want := boxAspectFrac(m.curSize.X, m.curSize.Y, m.l.previewW*m.cellWpx(), m.l.previewH*m.cellHpx())
	return math.Abs(m.crop.w()/m.crop.h()-want) < want*1e-3
}

// zoomMagnification is the on-screen magnification of crop in a box of aspect
// frac, relative to the rest (fit-to-box) view of the whole image: M=1 at rest.
// It is the scale the crop renders at over the scale the whole image renders at,
// so it reflects what the current box actually shows, not the box the crop was
// shaped for. A crop from cropAtMagnification(mag, ..., frac) yields exactly mag;
// a crop left over from a different box yields its true on-screen value.
func zoomMagnification(crop cropFrac, frac float64) float64 {
	return min(frac/crop.w(), 1/crop.h()) / min(frac, 1)
}

// cropAtMagnification is the crop (centered at cx,cy) for magnification mag
// under the box-fit zoom model: the box-bound axis (width when frac<=1, height
// otherwise) is 1/mag; the other axis stays at the full image extent — growing
// the rendered image into its letterbox — until its own rendered size reaches
// the box, at which point it too shrinks (in lockstep, via frac), pinning the
// crop's aspect to the box's from then on.
func cropAtMagnification(mag, cx, cy, frac float64) cropFrac {
	var w, h float64
	if frac <= 1 {
		w, h = 1/mag, min(1, 1/(frac*mag))
	} else {
		h, w = 1/mag, min(1, frac/mag)
	}
	return recenterScaled(cx, cy, w, h)
}

// usesBoxFitZoom reports whether zoomBy should use the box-fit magnification
// model rather than scale the crop uniformly: whenever the image size is known
// and the crop is not within a focused region frame's size (judged by size and shape, never position, so panning can't flip the model). Inside a frame the
// zoom is relative to its own framing (see zoomFloor), so a too-tall frame's
// letterboxed strip keeps its shape. Once zoom-out grows the crop past the
// frame, the strip would otherwise keep scaling uniformly and never refill the
// box, so the box-fit model takes over. zoomMagnification reads any such crop
// correctly provided its magnification never exceeds zoomBy's maxMag, else the
// first zoom-in would zoom out; zoomBy's maxMag never drops below the current magnification,
// and exitRegions resets the crop and rememberCrop never stores it.
func (m *galleryModel) usesBoxFitZoom() bool {
	if m.curSize == (image.Point{}) {
		return false
	}
	frame, framed := m.focusedFrame()
	const eps = 1e-9
	if !framed || m.crop.isFull() {
		return true // a full frame is the rest view
	}
	// Shape matters as well as size: a frame clamped to full width is larger than
	// the packed crops a zoom-out then produces, yet they are not its shape.
	sameShape := math.Abs(m.crop.w()*frame.h()-frame.w()*m.crop.h()) < eps
	inFrame := m.crop.w() <= frame.w()+eps && m.crop.h() <= frame.h()+eps && sameShape
	return !inFrame
}

// zoomBy moves the crop one zoom step (factor > 1 zooms in). Beyond a focused
// region frame's size (usesBoxFitZoom) it models on-screen magnification of the rest
// view: the box-bound axis shrinks by 1/factor each step while the other stays
// at the full image extent and grows into its own letterbox, until its rendered
// size reaches the box — only then do both axes shrink together, aspect pinned to
// the box's (packed). That avoids both past regressions: scaling a same-aspect
// crop never grows past the rest band's height (#242), and adopting a box-aspect
// crop on the first step jumps too far on an extreme aspect ratio (#176: 5.6x on
// a 7.2:1 image). Zooming in stops at zoomMax, or at the fill point when an
// extreme aspect ratio needs more to fill the box, so zoom always reaches a
// filled view. Zooming out mirrors the same model and snaps back to fullCrop once
// it retraces to rest.
//
// Magnification is derived lazily from the current box on every step, so a
// resize (or split-axis flip) leaves the crop alone and the next step re-packs
// it for the new box. Zoom-out from a stale crop can therefore never magnify.
//
// While the crop is within a focused region frame's size it instead scales
// uniformly about its center with aspect preserved.
func (m *galleryModel) zoomBy(factor float64) {
	if m.usesBoxFitZoom() {
		frac := boxAspectFrac(m.curSize.X, m.curSize.Y, m.l.previewW*m.cellWpx(), m.l.previewH*m.cellHpx())
		maxMag := max(1/m.zoomFloor(), frac, 1/frac, zoomMagnification(m.crop, frac))
		mag := min(zoomMagnification(m.crop, frac)*factor, maxMag)
		if mag <= 1 {
			m.crop = fullCrop()
			return
		}
		m.crop = cropAtMagnification(mag, m.crop.cx(), m.crop.cy(), frac)
		return
	}
	if factor > 1 {
		m.crop = scaleCropAbout(m.crop, 1/factor, m.zoomFloor())
		return
	}
	if m.crop.isFull() {
		return
	}
	w, h := m.crop.w()/factor, m.crop.h()/factor
	if w >= 1 || h >= 1 {
		m.crop = fullCrop()
		return
	}
	m.crop = recenterScaled(m.crop.cx(), m.crop.cy(), w, h)
}

// toggleFill switches between letterboxed full-image framing and a box-aspect
// fill crop centered on the current view. Magnification is not preserved — this
// is a framing rewrite. When the image already matches the preview box,
// baseFillCrop equals fullCrop, so the call is a no-op.
func (m *galleryModel) toggleFill() {
	if m.curSize == (image.Point{}) {
		return
	}
	if m.cropFillsBox() && !m.crop.isFull() {
		m.crop = fullCrop()
		return
	}
	m.crop = m.baseFillCrop()
}

// panBy shifts the crop by a fraction of its own size, so a keypress feels like
// a constant on-screen distance regardless of zoom. The shift is clamped so the
// crop stays inside [0,1] without resizing.
func (m *galleryModel) panBy(dx, dy float64) {
	w, h := m.crop.w(), m.crop.h()
	x0 := clampF(m.crop.x0+dx*w, 0, 1-w)
	y0 := clampF(m.crop.y0+dy*h, 0, 1-h)
	m.crop = cropFrac{x0, y0, x0 + w, y0 + h}
}

// imageStamp identifies the file behind a path at selection time: a remembered
// crop is only valid for the same bytes' mtime and header size.
type imageStamp struct {
	mtime int64
	size  image.Point
}

type savedCrop struct {
	crop  cropFrac
	stamp imageStamp
}

func stampOf(path string, size image.Point) imageStamp {
	var mtime int64
	if fi, err := os.Stat(path); err == nil {
		mtime = fi.ModTime().UnixNano()
	}
	return imageStamp{mtime: mtime, size: size}
}

// cropKey is what an entry's remembered crop is filed under. A d2 diagram is
// keyed by its source name, which the hook keeps across edits (every edit renders
// to a new content-hashed path), so a theme switch or a re-render keeps its crop;
// a nameless d2 entry falls back to its canonical dark render. Any other entry is
// keyed by its exact path, so a raster named x-dark.png is never conflated with
// x-light.png.
func cropKey(e imageEntry) string {
	if e.Source != "d2" {
		return e.Path
	}
	if e.Name != "" {
		return "d2:" + e.Name
	}
	return withTheme(e.Path, "dark")
}

// editSurvives reports whether e's crop outlives a re-render: only a diagram
// keyed by its source name has an identity that an edit leaves intact.
func editSurvives(e imageEntry) bool { return e.Source == "d2" && e.Name != "" }

// sanitizeCrop makes a crop recalled for a re-rendered image valid for the new
// one: finite, inside [0,1], with its longer side no tighter than the zoom floor.
// The fractions are kept rather than re-anchored in pixels — the same share of
// the diagram stays framed, which for a diagram that grows is the part the user
// was looking at — so only an unusable crop falls back to fit. (recalledCrop then
// re-packs them if the new aspect leaves the box unfilled; see refitCrop.)
func sanitizeCrop(c cropFrac) cropFrac {
	for _, v := range []float64{c.x0, c.y0, c.x1, c.y1} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fullCrop()
		}
	}
	w, h := clampF(c.w(), 0, 1), clampF(c.h(), 0, 1)
	if w <= 0 || h <= 0 {
		return fullCrop()
	}
	if c.x0 >= 0 && c.y0 >= 0 && c.x1 <= 1 && c.y1 <= 1 && max(w, h) >= 1/zoomMax {
		return c
	}
	return scaleCropAbout(recenterScaled(c.cx(), c.cy(), w, h), 1, 1/zoomMax)
}

// refitCrop re-packs a crop recalled for a re-rendered image when its fractions,
// shaped for the old pixels, no longer fill the box's binding axis: it keeps the
// crop's on-screen magnification and center, so the view stays on the same spot
// instead of showing bars until the next zoom step. A crop that already fills
// the axis is returned untouched.
func (m *galleryModel) refitCrop(c cropFrac) cropFrac {
	boxW, boxH := m.previewBoxPx()
	if m.curSize == (image.Point{}) || boxW <= 0 || boxH <= 0 {
		return c
	}
	frac := boxAspectFrac(m.curSize.X, m.curSize.Y, boxW, boxH)
	if aspect := c.w() / c.h(); (frac <= 1 && aspect >= frac*(1-1e-3)) || (frac > 1 && aspect <= frac*(1+1e-3)) {
		return c
	}
	mag := min(zoomMagnification(c, frac), max(1/m.zoomFloor(), frac, 1/frac))
	return cropAtMagnification(mag, c.cx(), c.cy(), frac)
}

// cropStamp is the staleness stamp for e's remembered crop. A diagram is stamped
// from its canonical render, the same file whatever the live theme, so a theme
// switch keeps the stamp while a re-render of that diagram changes it. liveSize
// is the header size of e.Path.
func cropStamp(e imageEntry, liveSize image.Point) imageStamp {
	canon := withTheme(e.Path, "dark")
	if e.Source == "d2" && canon != e.Path {
		liveSize = imageSize(canon)
	}
	if e.Source != "d2" {
		canon = e.Path
	}
	return stampOf(canon, liveSize)
}

// rememberCrop saves the leaving image's crop under curCropKey. A fit crop is the
// default, so it is deleted rather than stored; a Tab region framing is never
// remembered because regions reset on switch and a region-tight crop would
// misbehave under zoomFloor without its focus.
func (m *galleryModel) rememberCrop() {
	if m.curImgPath == "" {
		return
	}
	if m.crop.isFull() || m.regionIdx >= 0 {
		delete(m.crops, m.curCropKey)
		return
	}
	if m.crops == nil {
		m.crops = map[string]savedCrop{}
	}
	m.crops[m.curCropKey] = savedCrop{m.crop, m.curStamp}
}

// recalledCrop is the crop remembered under key if its image is unchanged since
// it was saved (curStamp matches), else fit (dropping the stale entry). With
// survivesEdit a changed stamp keeps the crop, sanitized and re-packed for the new
// image.
func (m *galleryModel) recalledCrop(key string, survivesEdit bool) cropFrac {
	sc, ok := m.crops[key]
	if !ok {
		return fullCrop()
	}
	if sc.stamp != m.curStamp {
		if survivesEdit {
			return m.refitCrop(sanitizeCrop(sc.crop))
		}
		delete(m.crops, key)
		return fullCrop()
	}
	return sc.crop
}

// pruneCrops forgets crops of images no longer in the carousel.
func (m *galleryModel) pruneCrops() {
	for key := range m.crops {
		if !slices.ContainsFunc(m.images, func(e imageEntry) bool { return cropKey(e) == key }) {
			delete(m.crops, key)
		}
	}
}

// ensureDecoded records the currently-selected image — its path and source size
// — and requests its decode, but only when the selection changed or its last
// header read or decode failed; the pixels arrive later as a decodedMsg. A changed selection saves
// the leaving image's crop and restores the entering image's (or fit), and drops
// the previous working copy before the new decode allocates. The identity key is
// cropKey (the path, except that a diagram is keyed by its source name), validated
// by the mtime and header size captured at selection (cropStamp); a changed stamp
// drops the crop except for a named diagram, whose re-render keeps it; a content hash was rejected
// because it reads the whole file on every switch. A restored crop set while
// pixels are pending lands with the decode, like any zoom pressed in the decode
// window. An unchanged selection (e.g. an auto-refresh tick that appended a
// different image elsewhere) preserves the crop and the pixels. curImgPath stays
// empty while the header is unreadable, so the next call retries a file that was
// caught mid-write.
func (m *galleryModel) ensureDecoded() {
	if len(m.images) == 0 {
		m.curImg, m.curImgPath, m.curSize, m.curStamp = nil, "", image.Point{}, imageStamp{}
		m.regions, m.regionPath, m.regionIdx = nil, nil, -1
		m.requestDecode()
		return
	}
	e := m.images[m.cursor]
	p := e.Path
	if p == m.curImgPath {
		return
	}
	m.rememberCrop()
	m.regions, m.regionPath, m.regionIdx = nil, nil, -1
	m.curImg = nil
	m.curImgPath = ""
	m.curCropKey = cropKey(e)
	m.curSize = imageSize(p)
	if m.curSize != (image.Point{}) {
		m.curImgPath = p
	}
	m.curStamp = cropStamp(e, m.curSize)
	m.crop = m.recalledCrop(m.curCropKey, editSurvives(e))
	m.requestDecode()
}

// cropPixels maps a normalized crop to a pixel rectangle inside b, offset by
// b.Min so callers can sample the source directly.
func cropPixels(b image.Rectangle, c cropFrac) image.Rectangle {
	w, h := float64(b.Dx()), float64(b.Dy())
	// Round the origin and the SIZE separately. Truncating both edges independently
	// lets a constant-size crop yield rects that differ by a pixel as it pans, so the
	// downscale target changes every frame and the image visibly shimmers — measured
	// as the raster oscillating between 1179 and 1180 px wide during a drag.
	cw := clamp(int(math.Round(c.w()*w)), 1, b.Dx())
	ch := clamp(int(math.Round(c.h()*h)), 1, b.Dy())
	x0 := clamp(int(math.Round(c.x0*w)), 0, b.Dx()-cw)
	y0 := clamp(int(math.Round(c.y0*h)), 0, b.Dy()-ch)
	return image.Rect(b.Min.X+x0, b.Min.Y+y0, b.Min.X+x0+cw, b.Min.Y+y0+ch)
}

// zoomScratchPath is a per-pane scratch file so concurrently-zoomed panes don't
// overwrite each other's preview render.
func (m *galleryModel) zoomScratchPath() string {
	return filepath.Join(os.TempDir(), "aeye-zoom-"+strings.TrimPrefix(m.pane, "%")+".png")
}

// zoomRawPath is the raw-RGBA sibling of zoomScratchPath. A distinct extension so a
// stale file of one kind is never handed to kitty as the other.
func (m *galleryModel) zoomRawPath() string {
	return filepath.Join(os.TempDir(), "aeye-zoom-"+strings.TrimPrefix(m.pane, "%")+".raw")
}

// renderCropOf crops src to m.crop, downscales to the cols×rows cell box, writes
// the scratch PNG, and returns its path. raw is the fallback path on any miss.
func (m *galleryModel) renderCropOf(src image.Image, cols, rows int, raw string) string {
	dst := m.cropRaster(src, cols, rows)
	if dst == nil {
		return raw
	}
	return writePNGEnc(m.zoomScratchPath(), dst, raw, fastPNG.Encode)
}

// cropRaster crops src to m.crop and downscales it into the cols x rows cell box,
// returning nil when there is nothing to render (no source, or an unzoomed view —
// where the original file is served as-is). Shared by the PNG path the raster
// backend needs and the raw-RGBA path kitty prefers.
func (m *galleryModel) cropRaster(src image.Image, cols, rows int) *image.RGBA {
	if src == nil || m.crop.isFull() {
		return nil
	}
	r := cropPixels(src.Bounds(), m.crop)
	tw, th := cols*m.cellWpx(), rows*m.cellHpx()
	scale := min(float64(tw)/float64(r.Dx()), float64(th)/float64(r.Dy()))
	if scale > 1 {
		scale = 1 // never upscale past source resolution (bitmap layer; Layer 2 lifts this for d2)
	}
	dst := image.NewRGBA(image.Rect(0, 0, int(float64(r.Dx())*scale), int(float64(r.Dy())*scale)))
	// ApproxBiLinear: this runs on every pan/zoom keystroke, so speed matters more
	// than the last bit of quality.
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, r, draw.Src, nil)
	return dst
}

// renderZoom crops m.curImg to m.crop, downscales the crop to the cols×rows cell
// box, writes it to a fixed scratch PNG, and returns that path. Returns the raw
// selected path when nothing is decoded or the crop is full (so the unzoomed
// path is byte-for-byte the pre-zoom behavior).
func (m *galleryModel) renderZoom(cols, rows int) string {
	if len(m.images) == 0 {
		return ""
	}
	return m.renderCropOf(m.curImg, cols, rows, m.images[m.cursor].Path)
}

// storePreviewCrop emits the store for the preview at the current crop, skipping
// the PNG encode: kitty reads raw RGBA straight from the file, which measured 2.5x
// faster per frame than a fast PNG encode (6.7ms -> 2.6ms on a 1220x814 box) and is
// the dominant per-pan cost. Unzoomed, it stores the rest frame; a failed raw write
// falls back to the PNG encode.
func (m *galleryModel) storePreviewCrop() string {
	if len(m.images) == 0 {
		return ""
	}
	orig := m.images[m.cursor].Path
	dst := m.cropRaster(m.curImg, m.l.previewW, m.l.previewH)
	if dst == nil {
		// The rest frame transmitView stores: the preview-sized cache PNG, not the
		// original file (transmitVirtual sends f=100, which kitty rejects for a
		// JPEG/WebP original). A miss stores nothing: the flagged fill re-stores
		// the view.
		src, ok := m.cachedPNGOrMiss(orig, m.l.previewW, m.l.previewH)
		if !ok {
			return ""
		}
		return transmitVirtual(m.previewID(), src, m.l.previewW, m.l.previewH)
	}
	b := dst.Bounds()
	if !preferEncodedFrame(m.bridged) {
		if out := writeRawStraight(m.zoomRawPath(), dst); out != "" {
			return transmitVirtualRaw(m.previewID(), out, b.Dx(), b.Dy(), m.l.previewW, m.l.previewH)
		}
	}
	return transmitVirtual(m.previewID(),
		writePNGEnc(m.zoomScratchPath(), dst, orig, fastPNG.Encode), m.l.previewW, m.l.previewH)
}

// transmitPreviewOnly re-renders the preview at the current crop and re-places
// it under the same id (a=T) WITHOUT deleting first. Re-placing in place keeps
// the image visible (a data-only a=t update leaves the unicode placeholder
// blank); skipping the delete avoids the blank-frame flicker on zoom/pan.
func (m *galleryModel) transmitPreviewOnly() {
	if m.backend != backendKitty || m.tty == nil || len(m.images) == 0 {
		return
	}
	m.syncMinimap()
	m.syncLegend()
	// Pixels pending: the only frame this could produce is the rest frame, which
	// transmitView already stored. A full crop still re-stores: on a d2 entry a sharp
	// zoomed vector frame may be up and must be replaced on zoom-out.
	if m.curImg == nil && !m.crop.isFull() {
		return
	}
	// This store replaces a held preview with the current entry. The slot key
	// stays stale, as after any pan, but the path and name keep transmitView
	// from holding again.
	if !m.holdSince.IsZero() {
		m.clearHold()
		e := m.images[m.cursor]
		m.slots[0].path, m.slots[0].name = e.Path, cropKey(e)
		m.slots[0].w, m.slots[0].h = m.l.previewW, m.l.previewH
	}
	// The a=T replaces the image under the same id, frames and all.
	m.cancelAnim()
	m.anim.attached = animKey{}
	fmt.Fprint(m.tty, m.storePreviewCrop()) //nolint:errcheck // best-effort tty escape-sequence write
}

// panFrameGap is the minimum spacing between preview re-stores while dragging. A
// drag delivers motion faster than a frame costs, so without this the work queues
// up: the image trails the cursor and keeps moving after it stops. Throttling makes
// each frame render the CURRENT position instead of a stale backlogged one.
const panFrameGap = 8 * time.Millisecond

// bridgedPanFrameGap replaces it when the viewer renders onto a foreign host's
// terminal (lazytmux's remote bridge, AEYE_BRIDGED): there every frame is a file
// the bridge must fetch over ssh before the terminal can read it, so the cost per
// frame is a network round trip rather than a 2.6ms encode.
//
// Sized against the reachable worst case rather than a measured RTT: the bridge
// forwards no mouse events, so a bridged viewer can only pan by key-repeat
// (~30/s, one every ~33ms). 60ms throttles that to ~16/s, leaving room for a
// fetch of a few-hundred-KB PNG over a LAN or tailnet hop without the queue
// growing. It's a starting point, not a measurement — if pan lags on a real
// link, this is the number to re-measure; a per-link override (the bridge knows
// the actual host) would belong there, not here.
const bridgedPanFrameGap = 60 * time.Millisecond

// bridged reports whether this viewer's output is being relayed to another host's
// terminal. Set by lazytmux's bridge when it launches the carousel remotely.
func bridged() bool { return os.Getenv("AEYE_BRIDGED") != "" }

func panFrameGapFor(isBridged bool) time.Duration {
	if isBridged {
		return bridgedPanFrameGap
	}
	return panFrameGap
}

// preferEncodedFrame reports whether to spend a PNG encode to shrink the frame.
// Locally the raw RGBA write wins (2.5x faster per frame, and the terminal reads
// it straight off local disk); across a bridge the same frame is ~10-20x more
// bytes on the wire, which inverts the trade.
func preferEncodedFrame(isBridged bool) bool { return isBridged }

// panFlushMsg re-stores the final framing of a throttled drag burst. Generation
// gated, so only the newest arms a paint (mirroring vectorKickMsg).
type panFlushMsg struct{ gen uint64 }

// transmitPanFrame re-stores at most once per the pacing gap. When it throttles, it
// returns a trailing flush so the last position of a burst is never dropped.
func (m *galleryModel) transmitPanFrame() tea.Cmd {
	gap := panFrameGapFor(m.bridged)
	if time.Since(m.lastPanAt) >= gap {
		m.transmitPreviewOnly()
		m.lastPanAt = time.Now()
		return nil
	}
	m.panGen++
	g := m.panGen
	return tea.Tick(gap, func(time.Time) tea.Msg { return panFlushMsg{gen: g} })
}
