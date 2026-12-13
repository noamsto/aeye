package main

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"io"
	"testing"
)

func animTestImage(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 7, 255})
		}
	}
	return img
}

func animClone(img *image.NRGBA) *image.NRGBA {
	c := *img
	c.Pix = bytes.Clone(img.Pix)
	return &c
}

func animPoke(img *image.NRGBA, pts ...image.Point) {
	for _, p := range pts {
		img.SetNRGBA(p.X, p.Y, color.NRGBA{250, 250, 250, 255})
	}
}

func TestDiffRects(t *testing.T) {
	tests := []struct {
		name string
		w, h int
		pts  []image.Point
		want []image.Rectangle
	}{
		{"identical", 64, 48, nil, nil},
		{"one pixel", 64, 48, []image.Point{{20, 5}}, []image.Rectangle{image.Rect(16, 0, 32, 16)}},
		{"two separated", 64, 48, []image.Point{{1, 1}, {50, 40}},
			[]image.Rectangle{image.Rect(0, 0, 16, 16), image.Rect(48, 32, 64, 48)}},
		{"horizontal run", 64, 48, []image.Point{{1, 1}, {17, 1}, {33, 1}},
			[]image.Rectangle{image.Rect(0, 0, 48, 16)}},
		{"stacked identical runs", 64, 48, []image.Point{{1, 1}, {17, 1}, {1, 17}, {17, 17}},
			[]image.Rectangle{image.Rect(0, 0, 32, 32)}},
		{"stacked different runs", 64, 48, []image.Point{{1, 1}, {17, 1}, {1, 17}},
			[]image.Rectangle{image.Rect(0, 0, 32, 16), image.Rect(0, 16, 16, 32)}},
		{"clamped edge", 40, 20, []image.Point{{39, 19}},
			[]image.Rectangle{image.Rect(32, 16, 40, 20)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := animTestImage(tc.w, tc.h)
			c := animClone(b)
			animPoke(c, tc.pts...)
			got := diffRects(b, c)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestEncodeAnimPartial(t *testing.T) {
	f0 := animTestImage(64, 48)
	f1 := animClone(f0)
	animPoke(f1, image.Pt(20, 5))
	f2 := animClone(f0)

	blob, p := encodeAnim([]*image.NRGBA{f0, f1, f2}, false, false)
	if p.W != 64 || p.H != 48 || len(p.Frames) != 2 {
		t.Fatalf("plan = %+v", p)
	}
	if cap(blob) != len(blob) {
		t.Errorf("blob cap %d != len %d: not allocated once at its final size", cap(blob), len(blob))
	}
	fr := p.Frames[0]
	if fr.Full || len(fr.Rects) != 1 {
		t.Fatalf("frame 1 = %+v", fr)
	}
	r := fr.Rects[0]
	if r.X != 16 || r.Y != 0 || r.W != 16 || r.H != 16 || r.Size != 16*16*4 {
		t.Fatalf("rect = %+v", r)
	}
	for y := range r.H {
		got := blob[r.Off+int64(y*r.W*4) : r.Off+int64((y+1)*r.W*4)]
		o := f1.PixOffset(r.X, r.Y+y)
		if !bytes.Equal(got, f1.Pix[o:o+r.W*4]) {
			t.Fatalf("row %d mismatch", y)
		}
	}

	fr = p.Frames[1]
	if fr.Full || len(fr.Rects) != 1 {
		t.Fatalf("identical frame = %+v", fr)
	}
	r = fr.Rects[0]
	if r.X != 0 || r.Y != 0 || r.W != 1 || r.H != 1 || r.Size != 4 {
		t.Fatalf("identical rect = %+v", r)
	}
	if !bytes.Equal(blob[r.Off:r.Off+4], f0.Pix[:4]) {
		t.Fatal("identical frame pixel not copied from frame 0")
	}
}

func TestEncodeAnimSingleRect(t *testing.T) {
	f0 := animTestImage(64, 48)
	f1 := animClone(f0)
	animPoke(f1, image.Pt(2, 2), image.Pt(20, 20))

	blob, p := encodeAnim([]*image.NRGBA{f0, f1}, false, true)
	fr := p.Frames[0]
	if fr.Full || len(fr.Rects) != 1 {
		t.Fatalf("frame = %+v, want one partial rect", fr)
	}
	r := fr.Rects[0]
	if r.X != 0 || r.Y != 0 || r.W != 32 || r.H != 32 || r.Size != int64(32*32*4) {
		t.Fatalf("rect = %+v, want bounding box 0,0 32x32", r)
	}
	got := animClone(f0)
	for y := range r.H {
		o := got.PixOffset(r.X, r.Y+y)
		copy(got.Pix[o:o+r.W*4], blob[r.Off+int64(y*r.W*4):r.Off+int64((y+1)*r.W*4)])
	}
	if !bytes.Equal(got.Pix, f1.Pix) {
		t.Fatal("composing the rect onto the root does not reproduce the frame")
	}

	// A bounding box over half the frame falls back to a full frame.
	f2 := animClone(f0)
	animPoke(f2, image.Pt(2, 2), image.Pt(60, 44))
	_, p = encodeAnim([]*image.NRGBA{f0, f2}, false, true)
	assertFullFrame(t, p.Frames[0], 64, 48)
}

func TestEncodeAnimFullFallback(t *testing.T) {
	f0 := animTestImage(64, 48)

	// 7 of 12 tiles is over half the area.
	big := animClone(f0)
	var pts []image.Point
	for i := range 7 {
		pts = append(pts, image.Pt(i%4*16+1, i/4*16+1))
	}
	animPoke(big, pts...)
	_, p := encodeAnim([]*image.NRGBA{f0, big}, false, false)
	assertFullFrame(t, p.Frames[0], 64, 48)

	// More than animMaxRects disjoint tiles, well under half the area.
	w, h := 16*40, 16*40
	g0 := animTestImage(w, h)
	many := animClone(g0)
	pts = nil
	for ty := 0; ty < 40 && len(pts) <= animMaxRects; ty += 2 {
		for tx := 0; tx < 40 && len(pts) <= animMaxRects; tx += 2 {
			pts = append(pts, image.Pt(tx*16+1, ty*16+1))
		}
	}
	animPoke(many, pts...)
	_, p = encodeAnim([]*image.NRGBA{g0, many}, false, false)
	assertFullFrame(t, p.Frames[0], w, h)

	small := animClone(f0)
	animPoke(small, image.Pt(1, 1))
	_, p = encodeAnim([]*image.NRGBA{f0, small, small}, true, false)
	for _, fr := range p.Frames {
		assertFullFrame(t, fr, 64, 48)
	}
}

func assertFullFrame(t *testing.T, fr animFrame, w, h int) {
	t.Helper()
	if !fr.Full || len(fr.Rects) != 1 {
		t.Fatalf("frame = %+v, want full", fr)
	}
	r := fr.Rects[0]
	if r.X != 0 || r.Y != 0 || r.W != w || r.H != h || r.Size != int64(w*h*4) {
		t.Fatalf("rect = %+v", r)
	}
}

func TestAnimFrameCount(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h, loopMS int
		want         int
	}{
		{"hooks-only", 1000, 1000, 0, 12},
		{"3.6s", 800, 800, 3600, 72},
		{"1.2s", 1000, 1000, 1200, 24},
		{"2s", 800, 800, 2000, 40},
		{"short loop floors at base", 800, 800, 300, 12},
		{"60s ceils", 800, 800, 60000, 80},
		{"big box is not lowered by the budget", 1600, 1400, 12000, 80},
		{"hooks-only big box", 1700, 1600, 0, 12},
		{"over budget", 2000, 2000, 3600, 0},
	} {
		if got := animFrameCount(tc.w, tc.h, tc.loopMS); got != tc.want {
			t.Errorf("%s: animFrameCount(%d,%d,%d) = %d, want %d", tc.name, tc.w, tc.h, tc.loopMS, got, tc.want)
		}
	}
	// A 3.6 s loop that fits plays at 20 fps or better.
	if n := animFrameCount(800, 800, 3600); 3600/n > 50 {
		t.Errorf("3.6 s loop gets a %d ms gap with %d frames, want <= 50", 3600/n, n)
	}
}

func TestAnimStepDown(t *testing.T) {
	const limit = 1000
	for _, tc := range []struct {
		name        string
		n, done     int
		used, limit int64
		want        int
	}{
		{"twice the limit halves it, not the floor", 80, 79, 2 * limit, limit, 36},
		{"just over the limit gives up a few frames", 72, 71, limit + 1, limit, 64},
		{"aborted part-way scales by the frames done", 80, 40, 2 * limit, limit, 19},
		{"never below animFrameMin", 12, 11, 50 * limit, limit, animFrameMin},
		{"always at least one fewer", 20, 19, limit * 95 / 100, limit, 19},
		{"nothing done yet", 30, 0, 0, limit, 29},
	} {
		got := animStepDown(tc.n, tc.done, tc.used, tc.limit)
		if got != tc.want {
			t.Errorf("%s: animStepDown(%d,%d,%d,%d) = %d, want %d", tc.name, tc.n, tc.done, tc.used, tc.limit, got, tc.want)
		}
		if got >= tc.n && tc.n > animFrameMin {
			t.Errorf("%s: %d is not below n=%d", tc.name, got, tc.n)
		}
	}
}

func inflate(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestZlibWire(t *testing.T) {
	f0 := animTestImage(64, 48)
	f1 := animClone(f0)
	animPoke(f1, image.Pt(20, 5), image.Pt(50, 40))
	f2 := animClone(f0)
	blob, plan := encodeAnim([]*image.NRGBA{f0, f1, f2}, false, false)
	orig := animPlan{W: plan.W, H: plan.H, Frames: make([]animFrame, len(plan.Frames))}
	for i, f := range plan.Frames {
		orig.Frames[i] = animFrame{Full: f.Full, Rects: append([]animRect(nil), f.Rects...)}
	}

	rootZ, blobZ, wp := zlibWire(f0.Pix, blob, plan)

	if !bytes.Equal(inflate(t, rootZ), f0.Pix) {
		t.Error("root does not inflate to the raw pixels")
	}
	if wp.W != plan.W || wp.H != plan.H || len(wp.Frames) != len(plan.Frames) {
		t.Fatalf("wire plan = %+v, plan = %+v", wp, plan)
	}
	var next int64
	for i, f := range wp.Frames {
		if f.Full != plan.Frames[i].Full || len(f.Rects) != len(plan.Frames[i].Rects) {
			t.Fatalf("frame %d = %+v, want %+v", i, f, plan.Frames[i])
		}
		for j, r := range f.Rects {
			raw := plan.Frames[i].Rects[j]
			if r.X != raw.X || r.Y != raw.Y || r.W != raw.W || r.H != raw.H {
				t.Errorf("frame %d rect %d geometry = %+v, want %+v", i, j, r, raw)
			}
			if r.Off != next {
				t.Errorf("frame %d rect %d Off = %d, want contiguous %d", i, j, r.Off, next)
			}
			next = r.Off + r.Size
			if got := inflate(t, blobZ[r.Off:r.Off+r.Size]); !bytes.Equal(got, blob[raw.Off:raw.Off+raw.Size]) {
				t.Errorf("frame %d rect %d slice does not inflate to the raw rect", i, j)
			}
		}
	}
	if next != int64(len(blobZ)) {
		t.Errorf("rects cover %d of %d compressed bytes", next, len(blobZ))
	}
	if !equalPlans(plan, orig) {
		t.Error("zlibWire mutated the input plan")
	}
}

func equalPlans(a, b animPlan) bool {
	if a.W != b.W || a.H != b.H || len(a.Frames) != len(b.Frames) {
		return false
	}
	for i := range a.Frames {
		if a.Frames[i].Full != b.Frames[i].Full || len(a.Frames[i].Rects) != len(b.Frames[i].Rects) {
			return false
		}
		for j := range a.Frames[i].Rects {
			if a.Frames[i].Rects[j] != b.Frames[i].Rects[j] {
				return false
			}
		}
	}
	return true
}

// The reference encoders the streaming path is checked against.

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
