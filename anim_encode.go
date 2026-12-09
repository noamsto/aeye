package main

import (
	"bytes"
	"compress/zlib"
	"image"
	"io"
)

const (
	animTile        = 16
	animBudgetBytes = 96 << 20
	animMaxRects    = 256 // a dense 40-edge diagram diffs to ~85 rects over ~28% of the frame
)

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

// animFrameCount returns how many frames of a boxW×boxH frame to render for a
// loopMS-long loop (0 when unknown): animFrameBase, or more for a long loop up to
// animFrameCeil, lowered to what fits the RGBA budget. 0 when fewer than
// animFrameMin fit, meaning the frames must be rendered at a lower resolution.
func animFrameCount(boxW, boxH, loopMS int) int {
	want := animFrameBase
	if loopMS > 0 {
		want = min(max((loopMS+animTargetGapMS-1)/animTargetGapMS, animFrameBase), animFrameCeil)
	}
	n := min(want, animBudgetBytes/(boxW*boxH*4))
	if n < animFrameMin {
		return 0
	}
	return n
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

// encodeAnim diffs every frame against frames[0] and packs the changed
// rectangles' RGBA rows into one blob. A frame with too much change, or any
// frame when forceFull is set, is stored whole. With single, a partial frame's
// rects collapse into their bounding box so each frame is exactly one rect.
func encodeAnim(frames []*image.NRGBA, forceFull, single bool) (blob []byte, p animPlan) {
	b := frames[0].Bounds()
	p = animPlan{W: b.Dx(), H: b.Dy(), Frames: make([]animFrame, len(frames)-1)}
	type cut struct {
		img *image.NRGBA
		r   image.Rectangle
	}
	cuts := make([][]cut, len(frames)-1)
	size := 0
	for i, cur := range frames[1:] {
		rects := diffRects(frames[0], cur)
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
		switch {
		case forceFull || area*2 > p.W*p.H || len(rects) > animMaxRects:
			p.Frames[i].Full = true
			cuts[i] = []cut{{cur, b}}
		case len(rects) == 0:
			cuts[i] = []cut{{frames[0], image.Rect(0, 0, 1, 1)}}
		default:
			for _, r := range rects {
				cuts[i] = append(cuts[i], cut{cur, r})
			}
		}
		for _, c := range cuts[i] {
			size += c.r.Dx() * c.r.Dy() * 4
		}
	}
	blob = make([]byte, 0, size)
	for i, cs := range cuts {
		for _, c := range cs {
			off := int64(len(blob))
			for y := c.r.Min.Y; y < c.r.Max.Y; y++ {
				o := c.img.PixOffset(c.r.Min.X, y)
				blob = append(blob, c.img.Pix[o:o+c.r.Dx()*4]...)
			}
			p.Frames[i].Rects = append(p.Frames[i].Rects,
				animRect{c.r.Min.X, c.r.Min.Y, c.r.Dx(), c.r.Dy(), off, int64(len(blob)) - off})
		}
	}
	return blob, p
}

// zlibWire compresses the root pixels as one zlib stream and each rect's slice
// of blob as its own, so a frame's O/S still delimits an inflatable chunk. The
// returned plan has the compressed Off/Size; rect geometry stays the decoded one.
func zlibWire(rootPix, blob []byte, plan animPlan) (rootZ, blobZ []byte, wirePlan animPlan) {
	zw, _ := zlib.NewWriterLevel(io.Discard, zlib.BestSpeed) // level is valid, so err is nil
	rootZ, blobZ = zlibStream(zw, nil, rootPix), []byte{}
	wirePlan = plan
	wirePlan.Frames = make([]animFrame, len(plan.Frames))
	for i, f := range plan.Frames {
		wirePlan.Frames[i] = animFrame{Full: f.Full, Rects: make([]animRect, len(f.Rects))}
		for j, r := range f.Rects {
			off := int64(len(blobZ))
			blobZ = zlibStream(zw, blobZ, blob[r.Off:r.Off+r.Size])
			r.Off, r.Size = off, int64(len(blobZ))-off
			wirePlan.Frames[i].Rects[j] = r
		}
	}
	return rootZ, blobZ, wirePlan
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
