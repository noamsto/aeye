package main

import (
	"math"
	"testing"
)

// tallRegionClickModel is a tall 600x900 diagram in a wide box whose container
// "C" and its child "C.leaf" are both too tall to fill the box when framed, so a
// mouse click lands on a narrow, letterboxed crop.
func tallRegionClickModel() *galleryModel {
	m := diagramModel(600, 900, fullCrop(), nil, -1)
	m.regions = newRegionTree([]region{
		{path: "C", x0: 0.3, y0: 0.05, x1: 0.7, y1: 0.95},
		{path: "C.leaf", x0: 0.35, y0: 0.08, x1: 0.65, y1: 0.92},
	})
	return m
}

func clickTallContainer(t *testing.T, m *galleryModel) {
	t.Helper()
	pr := m.previewRect()
	if !m.regionClick(pr.x+pr.w/2, pr.y+pr.h/2) {
		t.Fatal("click on the tall container reported no change")
	}
	if _, framed := m.focusedFrame(); !framed {
		t.Fatal("click did not leave a focused frame")
	}
	if m.cropFillsBox() {
		t.Fatal("fixture frame already fills the box; it must be a letterboxed strip")
	}
}

func TestZoomAfterMouseRegionClickFillsBox(t *testing.T) {
	m := tallRegionClickModel()
	clickTallContainer(t, m)
	for range 12 {
		m.zoomBy(1 / zoomStep)
	}
	if !m.crop.isFull() {
		t.Fatalf("zooming out did not return to the full view: %+v", m.crop)
	}
	for range 4 {
		m.zoomBy(zoomStep)
	}
	if !m.cropFillsBox() {
		t.Errorf("zoom-in after zoom-out left a letterboxed crop %+v", m.crop)
	}
	if m.crop.h() > 0.5 {
		t.Errorf("zoom-in did not tighten the crop: %+v", m.crop)
	}
}

func TestWheelZoomAfterMouseRegionClick(t *testing.T) {
	for _, tc := range []struct {
		name   string
		factor float64
	}{{"in", zoomStep}, {"out", 1 / zoomStep}} {
		t.Run(tc.name, func(t *testing.T) {
			m := tallRegionClickModel()
			clickTallContainer(t, m)
			before := m.crop
			pr := m.previewRect()
			m.zoomAt(pr.x+pr.w/2, pr.y+pr.h/2, tc.factor)
			if m.crop == before {
				t.Errorf("zoomAt(%.2f) left the crop unchanged at %+v", tc.factor, before)
			}
			if (tc.factor > 1) != (m.crop.w()*m.crop.h() < before.w()*before.h()) {
				t.Errorf("zoomAt(%.2f) moved the wrong way: %+v -> %+v", tc.factor, before, m.crop)
			}
		})
	}
}

func TestZoomInAfterPanPastFrameKeepsModel(t *testing.T) {
	m := tallRegionClickModel()
	clickTallContainer(t, m)
	frac := boxAspectFrac(m.curSize.X, m.curSize.Y, m.l.previewW*m.cellWpx(), m.l.previewH*m.cellHpx())
	for range 6 {
		m.zoomBy(zoomStep)
	}
	for range 40 {
		m.panBy(0.5, 0)
	}
	before := zoomMagnification(m.crop, frac)
	aspect := m.crop.w() / m.crop.h()
	m.zoomBy(zoomStep)
	if got := m.crop.w() / m.crop.h(); math.Abs(got/aspect-1) > 1e-6 {
		t.Errorf("pan flipped the zoom model: aspect %.4f -> %.4f", aspect, got)
	}
	if after := zoomMagnification(m.crop, frac); after < before {
		t.Errorf("zoom-in after panning reduced magnification %.3f -> %.3f", before, after)
	}
}

// A container spanning the canvas width frames to full width, so the packed crop
// zoom-out leaves behind is smaller than the frame yet not its shape.
func TestZoomAfterFullWidthRegionClickFillsBox(t *testing.T) {
	m := diagramModel(600, 900, fullCrop(), nil, -1)
	m.regions = newRegionTree([]region{
		{path: "C", x0: 0.02, y0: 0.05, x1: 0.98, y1: 0.95},
		{path: "C.leaf", x0: 0.03, y0: 0.08, x1: 0.97, y1: 0.92},
	})
	clickTallContainer(t, m)
	for range 12 {
		m.zoomBy(1 / zoomStep)
	}
	for range 10 {
		m.zoomBy(zoomStep)
	}
	if !m.cropFillsBox() {
		t.Errorf("zoom-in left a letterboxed crop %+v", m.crop)
	}
}

// A container wrapping the whole diagram frames to fullCrop: that is the rest
// view, so zoom-in must follow the rest-view model rather than scale uniformly.
func TestZoomAfterWholeDiagramRegionClickFillsBox(t *testing.T) {
	m := diagramModel(600, 900, fullCrop(), nil, -1)
	m.regions = newRegionTree([]region{
		{path: "C", x0: 0.01, y0: 0.01, x1: 0.99, y1: 0.99},
		{path: "C.leaf", x0: 0.02, y0: 0.02, x1: 0.98, y1: 0.98},
	})
	pr := m.previewRect()
	m.regionClick(pr.x+pr.w/2, pr.y+pr.h/2)
	for range 10 {
		m.zoomBy(zoomStep)
	}
	if !m.cropFillsBox() {
		t.Errorf("zoom-in left a letterboxed crop %+v", m.crop)
	}
}
