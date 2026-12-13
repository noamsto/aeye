package main

import (
	"bytes"
	"compress/zlib"
	"image"
	"io"
)

const (
	animTile     = 16
	animMaxRects = 256 // a dense 40-edge diagram diffs to ~85 rects over ~28% of the frame
)

// animBudgetBytes bounds the raw RGBA a framing may accumulate while it is
// encoded; a variable so tests can lower it.
var animBudgetBytes = 96 << 20

type animRect struct {
	X, Y, W, H int
	Off, Size  int64
}

// animFrame is one loop frame; Full means Rects holds the single whole-frame rect.
type animFrame struct {
	Full  bool
	Rects []animRect
}

// animPlan.Frames[i] is loop frame i+1; frame 0 is the root and not listed.
type animPlan struct {
	W, H   int
	GapMS  int // per-frame gap in ms; 0 means animGapMS
	Loops  int // plays before holding the last frame; 0 means forever
	Frames []animFrame
}

// animSet names the root raw RGBA file and the rect blob file of one framing.
// Wire means both files are zlib-compressed (see zlibWire) and Plan's offsets
// address the compressed blob.
type animSet struct {
	Root, Blob string
	Plan       animPlan
	Wire       bool
}

// animFrameCount returns how many frames of a boxW×boxH frame to try first for
// a loopMS-long loop (0 when unknown): enough for a gap of animTargetGapMS,
// within animFrameBase..animFrameCeil. Whether they fit is decided while they
// are encoded (animStepDown retries with fewer); it returns 0 when even
// animFrameMin whole frames overrun the RGBA budget, meaning the frames must be
// rendered at a lower resolution.
func animFrameCount(boxW, boxH, loopMS int) int {
	if animBudgetBytes/(boxW*boxH*4) < animFrameMin {
		return 0
	}
	if loopMS <= 0 {
		return animFrameBase
	}
	return min(max((loopMS+animTargetGapMS-1)/animTargetGapMS, animFrameBase), animFrameCeil)
}

// animStepDown returns the frame count to retry with after a try of n frames
// overran limit: used bytes were accumulated by the done frames when it was
// abandoned. It scales to what fits with a 10% margin, always at least one
// frame fewer than n and never below animFrameMin, so the count falls
// gradually instead of dropping to the floor.
func animStepDown(n, done int, used, limit int64) int {
	next := n - 1
	if done > 0 && used > 0 {
		next = min(next, int(float64(limit)*0.9*float64(done)/float64(used))+1)
	}
	return max(next, animFrameMin)
}

// diffRects compares base and cur on an animTile grid and returns the changed
// area as rectangles in top-to-bottom, left-to-right order.
func diffRects(base, cur *image.NRGBA) []image.Rectangle {
	b := base.Bounds()
	rects := []image.Rectangle{}
	for ty := b.Min.Y; ty < b.Max.Y; ty += animTile {
		y1 := min(ty+animTile, b.Max.Y)
		rowStart := len(rects)
		runStart := -1
		for tx := b.Min.X; tx < b.Max.X+animTile; tx += animTile {
			changed := tx < b.Max.X && tileDiffers(base, cur, tx, ty, min(tx+animTile, b.Max.X), y1)
			if changed && runStart < 0 {
				runStart = tx
			}
			if !changed && runStart >= 0 {
				run := image.Rect(runStart, ty, min(tx, b.Max.X), y1)
				runStart = -1
				if i := mergeAbove(rects[:rowStart], run); i >= 0 {
					rects[i].Max.Y = y1
					continue
				}
				rects = append(rects, run)
			}
		}
	}
	return rects
}

// mergeAbove returns the index in above of the rect that run extends
// vertically, or -1.
func mergeAbove(above []image.Rectangle, run image.Rectangle) int {
	for i, r := range above {
		if r.Min.X == run.Min.X && r.Max.X == run.Max.X && r.Max.Y == run.Min.Y {
			return i
		}
	}
	return -1
}

func tileDiffers(base, cur *image.NRGBA, x0, y0, x1, y1 int) bool {
	for y := y0; y < y1; y++ {
		o := base.PixOffset(x0, y)
		p := cur.PixOffset(x0, y)
		n := (x1 - x0) * 4
		if !bytes.Equal(base.Pix[o:o+n], cur.Pix[p:p+n]) {
			return true
		}
	}
	return false
}

// animEncodeFrame diffs cur against base and packs the changed rectangles' RGBA
// rows into one part, with the returned frame's offsets relative to it. Too
// much change, or forceFull, stores the frame whole. With single, a partial
// frame's rects collapse into their bounding box so the frame is exactly one rect.
func animEncodeFrame(base, cur *image.NRGBA, forceFull, single bool) (animFrame, []byte) {
	b := base.Bounds()
	rects := diffRects(base, cur)
	if single && len(rects) > 1 {
		bound := rects[0]
		for _, r := range rects[1:] {
			bound = bound.Union(r)
		}
		rects = []image.Rectangle{bound}
	}
	area := 0
	for _, r := range rects {
		area += r.Dx() * r.Dy()
	}
	var f animFrame
	src := cur
	switch {
	case forceFull || area*2 > b.Dx()*b.Dy() || len(rects) > animMaxRects:
		f.Full = true
		rects = []image.Rectangle{b}
	case len(rects) == 0:
		src = base
		rects = []image.Rectangle{image.Rect(0, 0, 1, 1)}
	}
	size := 0
	for _, r := range rects {
		size += r.Dx() * r.Dy() * 4
	}
	part := make([]byte, 0, size)
	for _, r := range rects {
		off := int64(len(part))
		for y := r.Min.Y; y < r.Max.Y; y++ {
			o := src.PixOffset(r.Min.X, y)
			part = append(part, src.Pix[o:o+r.Dx()*4]...)
		}
		f.Rects = append(f.Rects, animRect{r.Min.X, r.Min.Y, r.Dx(), r.Dy(), off, int64(len(part)) - off})
	}
	return f, part
}

// animJoin concatenates per-frame parts, each with offsets relative to its own
// start, into one blob and the plan that addresses it.
func animJoin(w, h int, frames []animFrame, parts [][]byte) ([]byte, animPlan) {
	size := 0
	for _, part := range parts {
		size += len(part)
	}
	blob := make([]byte, 0, size)
	p := animPlan{W: w, H: h, Frames: make([]animFrame, len(frames))}
	for i, f := range frames {
		base := int64(len(blob))
		for j := range f.Rects {
			f.Rects[j].Off += base
		}
		p.Frames[i] = f
		blob = append(blob, parts[i]...)
		parts[i] = []byte{}
	}
	return blob, p
}

// encodeAnim diffs every frame against frames[0]; see animEncodeFrame.
func encodeAnim(frames []*image.NRGBA, forceFull, single bool) (blob []byte, p animPlan) {
	b := frames[0].Bounds()
	fs := make([]animFrame, len(frames)-1)
	parts := make([][]byte, len(frames)-1)
	for i, cur := range frames[1:] {
		fs[i], parts[i] = animEncodeFrame(frames[0], cur, forceFull, single)
	}
	return animJoin(b.Dx(), b.Dy(), fs, parts)
}

// zlibWire compresses the root pixels as one zlib stream and each rect's slice
// of blob as its own, so a frame's O/S still delimits an inflatable chunk. The
// returned plan has the compressed Off/Size; rect geometry stays the decoded one.
func zlibWire(rootPix, blob []byte, plan animPlan) (rootZ, blobZ []byte, wirePlan animPlan) {
	zw := newZlibWriter()
	rootZ, blobZ = zlibStream(zw, nil, rootPix), []byte{}
	wirePlan = plan
	wirePlan.Frames = make([]animFrame, len(plan.Frames))
	for i, f := range plan.Frames {
		var part []byte
		wirePlan.Frames[i], part = zlibFrame(zw, f, blob)
		for j := range wirePlan.Frames[i].Rects {
			wirePlan.Frames[i].Rects[j].Off += int64(len(blobZ))
		}
		blobZ = append(blobZ, part...)
	}
	return rootZ, blobZ, wirePlan
}

func newZlibWriter() *zlib.Writer {
	zw, _ := zlib.NewWriterLevel(io.Discard, zlib.BestSpeed) // level is valid, so err is nil
	return zw
}

// zlibFrame compresses each rect of f, whose raw bytes sit at its Off/Size in
// raw, as an independent zlib stream. The returned frame's offsets are relative
// to the returned part.
func zlibFrame(zw *zlib.Writer, f animFrame, raw []byte) (animFrame, []byte) {
	out := animFrame{Full: f.Full, Rects: make([]animRect, len(f.Rects))}
	part := []byte{}
	for j, r := range f.Rects {
		off := int64(len(part))
		part = zlibStream(zw, part, raw[r.Off:r.Off+r.Size])
		r.Off, r.Size = off, int64(len(part))-off
		out.Rects[j] = r
	}
	return out, part
}

// zlibStream appends src as one independent zlib stream to dst, reusing zw so
// each rect doesn't allocate a fresh compressor.
func zlibStream(zw *zlib.Writer, dst, src []byte) []byte {
	buf := bytes.NewBuffer(dst)
	zw.Reset(buf)
	zw.Write(src) //nolint:errcheck,gosec // bytes.Buffer writes cannot fail
	zw.Close()    //nolint:errcheck,gosec // bytes.Buffer writes cannot fail
	return buf.Bytes()
}
