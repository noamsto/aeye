package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

const hashC = "00112233445566aa"

// newRepublishModel is a visible, sized kitty carousel with an empty manifest,
// writing graphics to a file recorder. Call animStub first: it installs the
// rasterizer the vector and frame renders run through.
func newRepublishModel(t *testing.T) (*galleryModel, *transmitRecorder) {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("AEYE_BRIDGED", "")
	t.Setenv("XDG_STATE_HOME", t.TempDir()) // no theme-state.json: Detect() == "dark"
	dir := t.TempDir()
	t.Setenv("AEYE_DIR", dir)
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o755); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	rec := newTransmitRecorder(t)
	m := &galleryModel{
		pane:     "7",
		backend:  backendKitty,
		tty:      rec.f,
		theme:    "dark",
		ready:    true,
		visible:  true,
		width:    100,
		height:   40,
		crop:     fullCrop(),
		animMode: animPartial,
	}
	m.l = computeLayout(m.width, m.height)
	return m, rec
}

// diagramLine writes a d2 render pair (<hash>-dark/light.png and .svg, the svgs
// holding svg) and returns its manifest line. Each hash has its own paths, so a
// republish changes the preview path and the frames' animKey. The PNGs are
// pre-warmed so an un-zoomed store of them would land, not miss.
func diagramLine(t *testing.T, m *galleryModel, dir, name, hash, svg string) string {
	t.Helper()
	for _, mode := range []string{"dark", "light"} {
		png := filepath.Join(dir, hash+"-"+mode+".png")
		writeAnimPNG(t, png, false)
		if err := os.WriteFile(filepath.Join(dir, hash+"-"+mode+".svg"), []byte(svg), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
			t.Fatal(err)
		}
		cachedPNG(png, m.l.previewW, m.l.previewH)
		cachedPNG(png, m.l.stripW, m.l.stripH)
	}
	return fmt.Sprintf(`{"type":"image","path":%q,"source":"d2","name":%q,"vector":%q,"mtime":1}`,
		filepath.Join(dir, hash+"-dark.png"), name, filepath.Join(dir, hash+"-dark.svg"))
}

// publishLines replaces the manifest with lines, moves its mtime forward and
// reloads, as the tick does when the hook rewrites it.
func publishLines(t *testing.T, m *galleryModel, lines ...string) {
	t.Helper()
	p := manifestPath(m.pane)
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	later := time.Unix(0, max(m.mtime, time.Now().UnixNano())).Add(time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	m.reload()
}

// republishAnimated publishes the animated diagram name rendered under hash.
func republishAnimated(t *testing.T, dir string, m *galleryModel, name, hash string) {
	t.Helper()
	publishLines(t, m, diagramLine(t, m, dir, name, hash, animFixtureSVG))
}

// zoomTo publishes svg as diagram "flow" under hashA, lands its decode, zooms
// in when zoom is set, and puts its sharp frame (and loop, when animated) up.
// Returns the preview path.
func zoomTo(t *testing.T, m *galleryModel, dir, svg string, zoom bool) string {
	t.Helper()
	publishLines(t, m, diagramLine(t, m, dir, "flow", hashA, svg))
	if len(m.images) != 1 || m.images[m.cursor].Vector == "" {
		t.Fatalf("fixture manifest loaded %+v, want one entry with a vector", m.images)
	}
	m.ensureDecoded()
	*m = land(t, *m)
	if m.curImg == nil {
		t.Fatal("first publish did not decode")
	}
	if zoom {
		handleMsg(m, keyZoom)
		handleMsg(m, keyZoom)
		if m.crop.isFull() {
			t.Fatal("setup: diagram is not zoomed")
		}
	}
	if vectorAnimates(m.curVector()) {
		startLoop(t, m)
	} else {
		handleMsg(m, vectorReady(t, m))
	}
	return m.images[m.cursor].Path
}

// previewStored reports whether out places an image on either of the preview
// slot's ids.
func previewStored(m *galleryModel, out []byte) bool {
	for bit := range 2 {
		if bytes.Contains(out, fmt.Appendf(nil, "\x1b_Gi=%d,a=T", m.slotIDFor(0, bit))) {
			return true
		}
	}
	return false
}

// requireHeld checks the state right after a same-name republish of a preview
// that has a zoom to keep or a loop to keep running.
func requireHeld(t *testing.T, m *galleryModel, zoomed bool, oldPath string) {
	t.Helper()
	if zoomed && m.crop.isFull() {
		t.Fatal("precondition: the republish lost the recalled zoom")
	}
	if m.curImg != nil {
		t.Fatal("precondition: the republished image decoded synchronously")
	}
	if m.slots[0].path != oldPath {
		t.Errorf("republish replaced the preview: slot 0 shows %q, want the held %q", m.slots[0].path, oldPath)
	}
}

func TestRepublishHoldsThenSwaps(t *testing.T) {
	for _, tc := range []struct {
		name      string
		zoom      bool
		bridged   bool
		republish func(t *testing.T, dir string, m *galleryModel)
	}{
		{"zoomed", true, false, func(t *testing.T, dir string, m *galleryModel) {
			republishAnimated(t, dir, m, "flow", hashB)
		}},
		{"full crop", false, false, func(t *testing.T, dir string, m *galleryModel) {
			republishAnimated(t, dir, m, "flow", hashB)
		}},
		{"bridged", true, true, func(t *testing.T, dir string, m *galleryModel) {
			republishAnimated(t, dir, m, "flow", hashB)
		}},
		{"theme switch", true, false, func(_ *testing.T, _ string, m *galleryModel) {
			m.theme = "light"
			m.mtime = 0
			m.reload()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			animStub(t)
			stubAnimNow(t, time.Unix(1_700_000_000, 0))
			m, rec := newRepublishModel(t)
			m.bridged = tc.bridged
			dir := t.TempDir()
			oldPath := zoomTo(t, m, dir, animFixtureSVG, tc.zoom)
			oldID, oldKey := m.previewID(), m.anim.attached

			holdFrom := rec.Len()
			from := holdFrom
			tc.republish(t, dir, m)
			if m.images[m.cursor].Path == oldPath {
				t.Fatal("setup: the republish kept the preview path")
			}
			requireHeld(t, m, tc.zoom, oldPath)
			out := written(rec, from)
			if bytes.Contains(out, []byte(animStop(oldID))) {
				t.Error("republish stopped the running loop before its replacement was ready")
			}
			if previewStored(m, out) {
				t.Errorf("republish stored the preview before its replacement was ready: %q", out)
			}
			if m.anim.attached != oldKey {
				t.Errorf("attached = %+v, want the old loop %+v", m.anim.attached, oldKey)
			}

			from = rec.Len()
			cmd := handleMsg(m, vectorReady(t, m))
			out = written(rec, from)
			if previewStored(m, out) {
				t.Errorf("vectorReadyMsg stored a static frame over the held loop: %q", out)
			}
			if bytes.Contains(out, []byte(animStop(oldID))) {
				t.Error("vectorReadyMsg stopped the held loop before its replacement was ready")
			}
			if m.anim.attached != oldKey {
				t.Errorf("attached = %+v after vectorReadyMsg, want the old loop %+v", m.anim.attached, oldKey)
			}
			if bytes.Contains(written(rec, holdFrom), []byte(deleteImage(oldID))) {
				t.Error("the held preview's id was deleted during the hold")
			}
			if cmd == nil {
				t.Fatal("vectorReadyMsg kicked no frame render")
			}
			amsg, ok := cmd().(animReadyMsg)
			if !ok || amsg.set == nil {
				t.Fatalf("frame render msg = %#v, want animReadyMsg with a set", amsg)
			}

			from = rec.Len()
			handleMsg(m, amsg)
			if got, want := string(written(rec, from)), strings.Join(animationStore(m.previewID(), amsg.set, m.l.previewW, m.l.previewH), ""); got != want {
				t.Errorf("animReadyMsg bytes:\n got %q\nwant %q", got, want)
			}
			if m.anim.attached != amsg.key {
				t.Errorf("attached = %+v, want the replacement %+v", m.anim.attached, amsg.key)
			}
			if p := m.images[m.cursor].Path; m.slots[0].path != p {
				t.Errorf("after the swap slot 0 shows %q, want %q", m.slots[0].path, p)
			}
		})
	}
}

// TestRepublishZoomedStaticNeverUnzoomed: a static diagram has no loop to keep,
// but its zoom must not flash the un-zoomed render while the sharp one renders.
func TestRepublishZoomedStaticNeverUnzoomed(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	oldPath := zoomTo(t, m, dir, staticFixtureSVG, true)

	start := rec.Len()
	publishLines(t, m, diagramLine(t, m, dir, "flow", hashB, staticFixtureSVG))
	requireHeld(t, m, true, oldPath)
	if out := written(rec, start); previewStored(m, out) {
		t.Errorf("republish stored the preview before the sharp frame was ready: %q", out)
	}

	from := rec.Len()
	if cmd := handleMsg(m, vectorReady(t, m)); cmd != nil {
		t.Error("static vectorReadyMsg returned a cmd")
	}
	if got, want := string(written(rec, from)), staticStore(m); got != want {
		t.Errorf("vectorReadyMsg store:\n got %q\nwant %q", got, want)
	}
	unzoomed := base64.StdEncoding.EncodeToString([]byte(cachedPNG(m.images[m.cursor].Path, m.l.previewW, m.l.previewH)))
	if bytes.Contains(written(rec, start), []byte(unzoomed)) {
		t.Error("the republished diagram's un-zoomed render was transmitted")
	}
	if p := m.images[m.cursor].Path; m.slots[0].path != p {
		t.Errorf("after the swap slot 0 shows %q, want %q", m.slots[0].path, p)
	}
}

// TestRepublishFrameFailureStoresHeldRaster: when the replacement's frames fail
// to render (over the relay's fetch cap), its static raster replaces the loop.
func TestRepublishFrameFailureStoresHeldRaster(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	m.bridged = true
	dir := t.TempDir()
	oldPath := zoomTo(t, m, dir, animFixtureSVG, true)
	old := animWireMaxBytes
	animWireMaxBytes = 8
	t.Cleanup(func() { animWireMaxBytes = old })

	republishAnimated(t, dir, m, "flow", hashB)
	requireHeld(t, m, true, oldPath)
	from := rec.Len()
	cmd := handleMsg(m, vectorReady(t, m))
	if out := written(rec, from); previewStored(m, out) {
		t.Errorf("vectorReadyMsg stored a static frame over the held loop: %q", out)
	}
	if cmd == nil {
		t.Fatal("vectorReadyMsg kicked no frame render")
	}
	msg := cmd()
	if msg == nil {
		t.Fatal("the failed frame render delivered no message: the held raster is never stored")
	}

	from = rec.Len()
	handleMsg(m, msg)
	if got, want := string(written(rec, from)), staticStore(m); got != want {
		t.Errorf("failed frame render store:\n got %q\nwant %q", got, want)
	}
	if m.anim.attached != (animKey{}) {
		t.Errorf("attached = %+v after the static store, want none", m.anim.attached)
	}
	if p := m.images[m.cursor].Path; m.slots[0].path != p {
		t.Errorf("after the fallback slot 0 shows %q, want %q", m.slots[0].path, p)
	}
}

// TestRepublishVectorFailureReleases: a replacement with no viewBox can't be
// rendered zoomed; the hold ends with the zoomed bitmap crop once the decode
// has landed, never with the un-zoomed render.
func TestRepublishVectorFailureReleases(t *testing.T) {
	noVB := strings.Replace(animFixtureSVG, `viewBox="0 0 40 30"`, `width="40" height="30"`, 1)
	for _, decodeFirst := range []bool{false, true} {
		t.Run(fmt.Sprint("decode first=", decodeFirst), func(t *testing.T) {
			animStub(t)
			m, rec := newRepublishModel(t)
			dir := t.TempDir()
			oldPath := zoomTo(t, m, dir, animFixtureSVG, true)
			oldKey := m.anim.attached

			publishLines(t, m, diagramLine(t, m, dir, "flow", hashB, noVB))
			requireHeld(t, m, true, oldPath)
			cmd := m.kickVector()
			if cmd == nil {
				t.Fatal("no vector render kicked")
			}
			failed := cmd()

			from := rec.Len()
			if decodeFirst {
				*m = land(t, *m)
			} else if failed != nil {
				handleMsg(m, failed)
			}
			if out := written(rec, from); len(out) != 0 {
				t.Errorf("hold ended before both the failure and the decode were in: %q", out)
			}
			if m.slots[0].path != oldPath || m.anim.attached != oldKey {
				t.Errorf("hold ended early: slot 0 %q attached %+v", m.slots[0].path, m.anim.attached)
			}

			from = rec.Len()
			if decodeFirst {
				if failed == nil {
					t.Fatal("the failed vector render delivered no message")
				}
				handleMsg(m, failed)
			} else {
				*m = land(t, *m)
			}
			if m.curImg == nil {
				t.Fatal("the republished image did not decode")
			}
			want := transmitVirtual(m.previewID(), m.zoomScratchPath(), m.l.previewW, m.l.previewH)
			if out := string(written(rec, from)); !strings.Contains(out, want) {
				t.Errorf("release did not store the zoomed bitmap crop %q; wrote %q", want, out)
			}
			if p := m.images[m.cursor].Path; m.slots[0].path != p {
				t.Errorf("after the release slot 0 shows %q, want %q", m.slots[0].path, p)
			}
			if m.anim.attached != (animKey{}) {
				t.Errorf("release left the old loop attached: %+v", m.anim.attached)
			}
		})
	}
}

// TestRepublishOldFrameFailureIgnored: a frame render of the old version that
// fails at the current generation has no held raster to fall back to.
func TestRepublishOldFrameFailureIgnored(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	zoomTo(t, m, dir, animFixtureSVG, true)
	oldKey := m.anim.attached

	republishAnimated(t, dir, m, "flow", hashB)
	slot, attached, since := m.slots[0], m.anim.attached, m.holdSince
	from := rec.Len()
	handleMsg(m, animReadyMsg{gen: m.anim.gen, key: oldKey})
	if out := written(rec, from); len(out) != 0 {
		t.Errorf("old version's failed frame render wrote %q", out)
	}
	if since.IsZero() || m.holdSince != since {
		t.Errorf("hold since %v -> %v, want it kept", since, m.holdSince)
	}
	if m.slots[0] != slot || m.anim.attached != attached {
		t.Errorf("old version's failed frame render changed slot 0 %+v -> %+v, attached %+v -> %+v",
			slot, m.slots[0], attached, m.anim.attached)
	}
}

// TestRepublishUnheldFrameFailureNotRetried: outside a hold a failed framing
// stays in flight, so a repeat sharp render of it doesn't re-render the frames.
func TestRepublishUnheldFrameFailureNotRetried(t *testing.T) {
	animStub(t)
	m, _ := newRepublishModel(t)
	m.bridged = true
	old := animWireMaxBytes
	animWireMaxBytes = 8
	t.Cleanup(func() { animWireMaxBytes = old })
	republishAnimated(t, t.TempDir(), m, "flow", hashA)

	msg := vectorReady(t, m)
	cmd := handleMsg(m, msg)
	if cmd == nil {
		t.Fatal("vectorReadyMsg kicked no frame render")
	}
	if failed := cmd(); failed != nil {
		handleMsg(m, failed)
	}
	if again := handleMsg(m, msg); again != nil {
		t.Error("repeat vectorReadyMsg retried the failed framing")
	}
}

// TestRepublishDifferentNameStoresAtOnce: following a new diagram is a
// selection change, not a republish; it replaces the preview immediately.
func TestRepublishDifferentNameStoresAtOnce(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	first := diagramLine(t, m, dir, "flow", hashA, animFixtureSVG)
	publishLines(t, m, first)
	*m = land(t, *m)
	handleMsg(m, keyZoom)
	handleMsg(m, keyZoom)
	startLoop(t, m)
	m.pinned = true
	oldID := m.previewID()

	from := rec.Len()
	publishLines(t, m, first, diagramLine(t, m, dir, "roster", hashC, animFixtureSVG))
	if m.images[m.cursor].Name != "roster" {
		t.Fatalf("pinned carousel did not follow the new diagram: selected %+v", m.images[m.cursor])
	}
	out := written(rec, from)
	if !bytes.Contains(out, []byte(animStop(oldID))) {
		t.Error("the other diagram's loop was not stopped")
	}
	if !previewStored(m, out) {
		t.Errorf("the new diagram was not stored at once: %q", out)
	}
	if m.anim.attached != (animKey{}) {
		t.Errorf("attached = %+v, want none", m.anim.attached)
	}
	if p := m.images[m.cursor].Path; m.slots[0].path != p {
		t.Errorf("slot 0 shows %q, want %q", m.slots[0].path, p)
	}
}

// TestRepublishHoldExpires: a hold whose replacement never renders wakes the
// quiet poller and is dropped; a manifest change seen on the same tick waits
// for the next one.
func TestRepublishHoldExpires(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	zoomTo(t, m, dir, animFixtureSVG, true)
	republishAnimated(t, dir, m, "flow", hashB)
	if m.holdSince.IsZero() {
		t.Fatal("setup: the republish did not hold")
	}
	stubPaneVisible(t, true)
	stubRelayTermName(t, "", false)
	prev := tickProbe
	tickProbe = func() (bool, bool) { return true, false }
	t.Cleanup(func() { tickProbe = prev })

	s := &tickSnapshot{}
	s.publish(*m)
	if s.stale(m.pane) {
		t.Fatal("a fresh hold woke the poller")
	}
	m.holdSince = time.Now().Add(-previewHoldMax - time.Second)
	s.publish(*m)
	if !s.stale(m.pane) {
		t.Fatal("an expired hold did not wake the poller")
	}

	later := time.Unix(0, m.mtime).Add(time.Second)
	if err := os.Chtimes(manifestPath(m.pane), later, later); err != nil {
		t.Fatal(err)
	}
	mtime := m.mtime
	from := rec.Len()
	if cmd := handleMsg(m, galleryTickMsg{}); cmd == nil {
		t.Fatal("expired-hold tick dropped the manifest poller")
	}
	if !m.holdSince.IsZero() {
		t.Error("tick kept the expired hold")
	}
	if m.mtime != mtime {
		t.Error("tick reloaded in the same pass as the release")
	}
	if out := written(rec, from); !previewStored(m, out) {
		t.Errorf("release stored nothing over the held preview: %q", out)
	}
	if p := m.images[m.cursor].Path; m.slots[0].path != p {
		t.Errorf("after the release slot 0 shows %q, want %q", m.slots[0].path, p)
	}
	if m.anim.attached != (animKey{}) {
		t.Errorf("release left the old loop attached: %+v", m.anim.attached)
	}

	handleMsg(m, galleryTickMsg{})
	if m.mtime != manifestMtime(m.pane) {
		t.Error("the next tick did not reload the changed manifest")
	}
}

// TestRepublishPanPendingKeepsHold: a pan before the decode lands has no pixels
// to show, so the held preview stays up.
func TestRepublishPanPendingKeepsHold(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	oldPath := zoomTo(t, m, dir, animFixtureSVG, true)
	oldKey := m.anim.attached
	republishAnimated(t, dir, m, "flow", hashB)
	if !m.crop.pansY() {
		t.Fatalf("setup: crop %+v does not pan vertically", m.crop)
	}

	crop := m.crop
	from := rec.Len()
	handleMsg(m, keyJ)
	if m.crop == crop {
		t.Fatal("setup: j did not pan")
	}
	if out := written(rec, from); previewStored(m, out) {
		t.Errorf("pending pan stored the preview: %q", out)
	}
	if m.holdSince.IsZero() || m.slots[0].path != oldPath || m.anim.attached != oldKey {
		t.Errorf("pending pan ended the hold: since %v slot 0 %q attached %+v", m.holdSince, m.slots[0].path, m.anim.attached)
	}
}

// TestRepublishPanAfterDecodeEndsHold: a pan once the decode landed stores the
// current entry, so a later transmit must not hold the preview again.
func TestRepublishPanAfterDecodeEndsHold(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	zoomTo(t, m, dir, animFixtureSVG, true)
	republishAnimated(t, dir, m, "flow", hashB)
	from := rec.Len()
	*m = land(t, *m)
	if out := written(rec, from); len(out) != 0 || m.holdSince.IsZero() {
		t.Fatalf("decode ended the hold: wrote %q, since %v", out, m.holdSince)
	}

	from = rec.Len()
	handleMsg(m, keyJ)
	if out := written(rec, from); !previewStored(m, out) {
		t.Fatalf("pan with pixels stored nothing: %q", out)
	}
	if !m.holdSince.IsZero() {
		t.Error("pan with pixels kept the hold")
	}
	startLoop(t, m)
	m.lastTransmitSig = nil
	m.transmitView()
	if !m.holdSince.IsZero() {
		t.Error("transmitView held the preview again after the pan replaced it")
	}
}

// TestRepublishLateDecodeSettledKeepsLoop: the slot key is taken when the hold
// settles, so a decode that landed during the hold doesn't make the next
// transmit re-store over the new loop.
func TestRepublishLateDecodeSettledKeepsLoop(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	zoomTo(t, m, dir, animFixtureSVG, true)
	republishAnimated(t, dir, m, "flow", hashB)
	*m = land(t, *m)
	if m.curImg == nil {
		t.Fatal("the republished image did not decode")
	}
	cmd := handleMsg(m, vectorReady(t, m))
	if cmd == nil {
		t.Fatal("vectorReadyMsg kicked no frame render")
	}
	amsg, ok := cmd().(animReadyMsg)
	if !ok || amsg.set == nil {
		t.Fatalf("frame render msg = %#v, want animReadyMsg with a set", amsg)
	}
	handleMsg(m, amsg)
	if m.anim.attached != amsg.key || !m.holdSince.IsZero() {
		t.Fatalf("swap did not settle: attached %+v since %v", m.anim.attached, m.holdSince)
	}

	m.lastTransmitSig = nil
	from := rec.Len()
	m.transmitView()
	out := written(rec, from)
	if bytes.Contains(out, []byte(animStop(m.previewID()))) || previewStored(m, out) {
		t.Errorf("transmit after the settle re-stored over the loop: %q", out)
	}
	if m.anim.attached != amsg.key {
		t.Errorf("attached = %+v, want %+v", m.anim.attached, amsg.key)
	}
}

// TestRepublishSuccessSupersedesVectorFailure: a vector render that failed while
// the decode was pending is superseded by a later successful one, so the decode
// landing doesn't drop the hold and cancel the replacement's frames.
func TestRepublishSuccessSupersedesVectorFailure(t *testing.T) {
	animStub(t)
	m, _ := newRepublishModel(t)
	dir := t.TempDir()
	zoomTo(t, m, dir, animFixtureSVG, true)
	republishAnimated(t, dir, m, "flow", hashB)
	if cmd := handleMsg(m, vectorFailedMsg{vector: m.curVector(), crop: m.crop}); cmd != nil {
		t.Fatal("a failure with the decode pending released the hold")
	}
	if !m.holdFailed {
		t.Fatal("setup: the failure did not mark the hold failed")
	}

	cmd := handleMsg(m, vectorReady(t, m))
	if cmd == nil {
		t.Fatal("vectorReadyMsg kicked no frame render")
	}
	*m = land(t, *m)
	if m.holdSince.IsZero() {
		t.Fatal("the decode landing released a hold whose replacement rendered")
	}
	amsg, ok := cmd().(animReadyMsg)
	if !ok || amsg.set == nil {
		t.Fatalf("frame render msg = %#v, want animReadyMsg with a set", amsg)
	}
	handleMsg(m, amsg)
	if m.anim.attached != amsg.key || !m.holdSince.IsZero() {
		t.Errorf("frames did not attach: attached %+v since %v, want %+v", m.anim.attached, m.holdSince, amsg.key)
	}
}

// TestRepublishFailedFramingRequestedAgain: a framing whose frame render failed
// is requested again after a pan away and back; kickAnim stays quiet for it, so
// the held preview shows the static raster instead of waiting for the hold to
// expire.
func TestRepublishFailedFramingRequestedAgain(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	m.bridged = true
	dir := t.TempDir()
	oldPath := zoomTo(t, m, dir, animFixtureSVG, true)
	old := animWireMaxBytes
	animWireMaxBytes = 8
	t.Cleanup(func() { animWireMaxBytes = old })

	republishAnimated(t, dir, m, "flow", hashB)
	requireHeld(t, m, true, oldPath)
	if !m.crop.pansY() {
		t.Fatalf("setup: crop %+v does not pan vertically", m.crop)
	}
	crop := m.crop
	ready := vectorReady(t, m)
	cmd := handleMsg(m, ready)
	if cmd == nil {
		t.Fatal("vectorReadyMsg kicked no frame render")
	}
	failed := cmd()
	if failed == nil {
		t.Fatal("the failed frame render delivered no message")
	}

	handleMsg(m, keyJ)
	if m.crop == crop {
		t.Fatal("setup: j did not pan")
	}
	handleMsg(m, failed)
	if m.holdSince.IsZero() {
		t.Fatal("the failed render of a framing no longer shown ended the hold")
	}
	handleMsg(m, tea.KeyPressMsg{Text: "k", Code: 'k'})
	if m.crop != crop {
		t.Fatalf("setup: k did not pan back, crop %+v want %+v", m.crop, crop)
	}

	from := rec.Len()
	cmd = handleMsg(m, vectorReady(t, m))
	if cmd != nil {
		t.Error("vectorReadyMsg for the failed framing kicked another render")
	}
	if got, want := string(written(rec, from)), staticStore(m); got != want {
		t.Errorf("vectorReadyMsg store:\n got %q\nwant %q", got, want)
	}
	if !m.holdSince.IsZero() {
		t.Error("the hold stayed up after the static raster was stored")
	}
	if p := m.images[m.cursor].Path; m.slots[0].path != p {
		t.Errorf("slot 0 shows %q, want %q", m.slots[0].path, p)
	}
}

// TestRepublishResizeEndsHold: the held image is at the old cell size, so a
// resize stores the current entry at the new one at once.
func TestRepublishResizeEndsHold(t *testing.T) {
	animStub(t)
	m, rec := newRepublishModel(t)
	dir := t.TempDir()
	oldPath := zoomTo(t, m, dir, animFixtureSVG, true)
	republishAnimated(t, dir, m, "flow", hashB)
	requireHeld(t, m, true, oldPath)
	if m.holdSince.IsZero() {
		t.Fatal("setup: the republish did not hold")
	}

	l := computeLayout(m.width+20, m.height+6)
	if l.previewW == m.l.previewW && l.previewH == m.l.previewH {
		t.Fatal("setup: the resize keeps the preview size")
	}
	e := m.images[m.cursor]
	cachedPNG(e.Path, l.previewW, l.previewH)
	from := rec.Len()
	handleMsg(m, tea.WindowSizeMsg{Width: m.width + 20, Height: m.height + 6})
	if m.l.previewW != l.previewW || m.l.previewH != l.previewH {
		t.Fatalf("layout %dx%d, want %dx%d", m.l.previewW, m.l.previewH, l.previewW, l.previewH)
	}
	out := written(rec, from)
	if !previewStored(m, out) || !bytes.Contains(out, fmt.Appendf(nil, "c=%d,r=%d,", l.previewW, l.previewH)) {
		t.Errorf("resize did not store the preview at %dx%d: %q", l.previewW, l.previewH, out)
	}
	if !m.holdSince.IsZero() {
		t.Error("the hold survived the resize")
	}
	if m.slots[0].path != e.Path || m.slots[0].w != l.previewW || m.slots[0].h != l.previewH {
		t.Errorf("slot 0 = %+v, want %q at %dx%d", m.slots[0], e.Path, l.previewW, l.previewH)
	}
}

// uncacheStrip removes the cached strip thumbnail for pngPath so the next
// transmit misses on its filmstrip slot.
func uncacheStrip(t *testing.T, m *galleryModel, pngPath string) {
	t.Helper()
	cachePath, ok := pngCacheName(pngPath, m.l.stripW, m.l.stripH)
	if !ok {
		t.Fatalf("pngCacheName(%q) failed", pngPath)
	}
	if err := os.Remove(cachePath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestRepublishKeepsThumbUntilReady(t *testing.T) {
	assertKeepAndSwap := func(t *testing.T, m *galleryModel, rec *transmitRecorder, republish func() string) {
		t.Helper()
		oldID := m.stripID(0)
		oldPath := m.images[0].Path
		if m.slots[1].path != oldPath {
			t.Fatalf("setup: slot 1 path = %q, want %q", m.slots[1].path, oldPath)
		}

		m.cacheMiss = false
		from := rec.Len()
		newPath := republish()
		out := written(rec, from)

		if !m.cacheMiss {
			t.Error("expected cacheMiss = true on uncached strip thumb")
		}
		if bytes.Contains(out, []byte(deleteImage(oldID))) {
			t.Errorf("republish deleted old strip thumb id %d before replacement was ready: %q", oldID, out)
		}
		if m.slots[1].path != oldPath {
			t.Errorf("slot 1 path = %q, want held %q", m.slots[1].path, oldPath)
		}

		cachedPNG(newPath, m.l.stripW, m.l.stripH)
		from = rec.Len()
		m.transmitView()
		out = written(rec, from)

		newID := m.stripID(0)
		if newID == oldID {
			t.Errorf("stripID(0) stayed %d, want swap to alternate id", oldID)
		}
		if m.slots[1].path != newPath {
			t.Errorf("slot 1 path = %q, want %q", m.slots[1].path, newPath)
		}
		if !bytes.Contains(out, fmt.Appendf(nil, "\x1b_Gi=%d,a=T", newID)) {
			t.Errorf("expected store for new strip id %d, got %q", newID, out)
		}
	}

	t.Run("selected_slot", func(t *testing.T) {
		coldCache(t)
		m, rec := newRepublishModel(t)
		dir := t.TempDir()
		publishLines(t, m, diagramLine(t, m, dir, "flow", hashA, staticFixtureSVG))

		assertKeepAndSwap(t, m, rec, func() string {
			lineB := diagramLine(t, m, dir, "flow", hashB, staticFixtureSVG)
			newPath := filepath.Join(dir, hashB+"-dark.png")
			uncacheStrip(t, m, newPath)
			publishLines(t, m, lineB)
			return newPath
		})
	})

	t.Run("non_selected_slot", func(t *testing.T) {
		coldCache(t)
		m, rec := newRepublishModel(t)
		dir := t.TempDir()
		lineFlowA := diagramLine(t, m, dir, "flow", hashA, staticFixtureSVG)
		lineOther := diagramLine(t, m, dir, "other", hashC, staticFixtureSVG)
		publishLines(t, m, lineFlowA, lineOther)
		m.cursor = 1
		m.transmitView()

		assertKeepAndSwap(t, m, rec, func() string {
			lineFlowB := diagramLine(t, m, dir, "flow", hashB, staticFixtureSVG)
			newPath := filepath.Join(dir, hashB+"-dark.png")
			uncacheStrip(t, m, newPath)
			publishLines(t, m, lineFlowB, lineOther)
			if m.cursor != 1 {
				t.Fatalf("cursor moved to %d, want 1", m.cursor)
			}
			return newPath
		})
	})

	t.Run("different_name_deletes", func(t *testing.T) {
		coldCache(t)
		m, rec := newRepublishModel(t)
		dir := t.TempDir()
		publishLines(t, m, diagramLine(t, m, dir, "flow", hashA, staticFixtureSVG))
		oldID := m.stripID(0)
		oldPath := m.images[0].Path
		if m.slots[1].path != oldPath {
			t.Fatalf("setup: slot 1 path = %q, want %q", m.slots[1].path, oldPath)
		}

		lineOther := diagramLine(t, m, dir, "other", hashB, staticFixtureSVG)
		otherPath := filepath.Join(dir, hashB+"-dark.png")
		uncacheStrip(t, m, otherPath)
		m.cacheMiss = false
		from := rec.Len()
		publishLines(t, m, lineOther)
		out := written(rec, from)

		if !m.cacheMiss {
			t.Error("expected cacheMiss = true on uncached replacement thumb")
		}
		if !bytes.Contains(out, []byte(deleteImage(oldID))) {
			t.Errorf("expected deleteImage(%d) when replacing with a different diagram, got %q", oldID, out)
		}
		if m.slots[1].path != "" {
			t.Errorf("slot 1 path = %q, want empty after replacing with a different diagram", m.slots[1].path)
		}
	})
}

func stubAnimNow(t *testing.T, start time.Time) *time.Time {
	t.Helper()
	now := start
	prev := animNow
	animNow = func() time.Time { return now }
	t.Cleanup(func() { animNow = prev })
	return &now
}

func animStartFrame(t *testing.T, out []byte) int {
	t.Helper()
	var frame int
	for _, body := range apcBodies(out) {
		kv, _ := apcKeys(body)
		if kv["a"] == "a" && kv["c"] != "" {
			c, err := strconv.Atoi(kv["c"])
			if err != nil {
				t.Fatalf("invalid c=%q in %q: %v", kv["c"], body, err)
			}
			frame = c
		}
	}
	return frame
}

func TestRepublishCarriesAnimPhase(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0)

	t.Run("same_name_steady_loop", func(t *testing.T) {
		animStub(t)
		now := stubAnimNow(t, t0)
		m, rec := newRepublishModel(t)
		dir := t.TempDir()
		zoomTo(t, m, dir, animFixtureSVG, false)
		if m.anim.phasePeriod <= 0 {
			t.Fatal("setup: phasePeriod not recorded")
		}

		*now = now.Add(m.anim.phasePeriod / 2)
		republishAnimated(t, dir, m, "flow", hashB)
		cmd := handleMsg(m, vectorReady(t, m))
		if cmd == nil {
			t.Fatal("vectorReadyMsg kicked no frame render")
		}
		amsg, ok := cmd().(animReadyMsg)
		if !ok || amsg.set == nil {
			t.Fatalf("frame render msg = %#v, want animReadyMsg with a set", amsg)
		}
		frames1 := 1 + len(amsg.set.Plan.Frames)
		expectedMidFrame := int(math.Floor(0.5*float64(frames1)))%frames1 + 1

		from := rec.Len()
		handleMsg(m, amsg)
		got := animStartFrame(t, written(rec, from))
		if got != expectedMidFrame || got <= 1 {
			t.Fatalf("first swap start frame = %d, want %d (> 1)", got, expectedMidFrame)
		}

		*now = now.Add(m.anim.phasePeriod / 4)
		republishAnimated(t, dir, m, "flow", hashC)
		cmd = handleMsg(m, vectorReady(t, m))
		if cmd == nil {
			t.Fatal("second vectorReadyMsg kicked no frame render")
		}
		amsg2, ok := cmd().(animReadyMsg)
		if !ok || amsg2.set == nil {
			t.Fatalf("second frame render msg = %#v, want animReadyMsg with a set", amsg2)
		}
		frames2 := 1 + len(amsg2.set.Plan.Frames)
		expectedNextFrame := int(math.Floor(0.75*float64(frames2)))%frames2 + 1

		from = rec.Len()
		handleMsg(m, amsg2)
		got2 := animStartFrame(t, written(rec, from))
		if got2 != expectedNextFrame {
			t.Errorf("second swap start frame = %d, want %d", got2, expectedNextFrame)
		}
	})

	t.Run("finite_loop_resets", func(t *testing.T) {
		animStub(t)
		now := stubAnimNow(t, t0)
		m, rec := newRepublishModel(t)
		dir := t.TempDir()
		zoomTo(t, m, dir, animFixtureSVG, false)

		*now = now.Add(m.anim.phasePeriod / 2)
		republishAnimated(t, dir, m, "flow", hashB)
		cmd := handleMsg(m, vectorReady(t, m))
		if cmd == nil {
			t.Fatal("vectorReadyMsg kicked no frame render")
		}
		amsg, ok := cmd().(animReadyMsg)
		if !ok || amsg.set == nil {
			t.Fatalf("frame render msg = %#v, want animReadyMsg with a set", amsg)
		}
		s := *amsg.set
		s.Plan.Loops = 1
		amsg.set = &s

		from := rec.Len()
		handleMsg(m, amsg)
		if got := animStartFrame(t, written(rec, from)); got != 0 {
			t.Errorf("finite loop emitted c=%d, want 0 (omitted)", got)
		}
	})

	t.Run("different_name_resets", func(t *testing.T) {
		animStub(t)
		now := stubAnimNow(t, t0)
		m, rec := newRepublishModel(t)
		dir := t.TempDir()
		zoomTo(t, m, dir, animFixtureSVG, false)

		*now = now.Add(m.anim.phasePeriod / 2)
		publishLines(t, m, diagramLine(t, m, dir, "roster", hashB, animFixtureSVG))
		cmd := handleMsg(m, vectorReady(t, m))
		if cmd == nil {
			t.Fatal("vectorReadyMsg kicked no frame render")
		}
		amsg, ok := cmd().(animReadyMsg)
		if !ok || amsg.set == nil {
			t.Fatalf("frame render msg = %#v, want animReadyMsg with a set", amsg)
		}

		from := rec.Len()
		handleMsg(m, amsg)
		if got := animStartFrame(t, written(rec, from)); got != 0 {
			t.Errorf("different diagram emitted c=%d, want 0 (omitted)", got)
		}
	})

	t.Run("after_stop_anim_resets", func(t *testing.T) {
		animStub(t)
		now := stubAnimNow(t, t0)
		m, rec := newRepublishModel(t)
		dir := t.TempDir()
		zoomTo(t, m, dir, animFixtureSVG, false)

		*now = now.Add(m.anim.phasePeriod / 2)
		m.stopAnim()

		republishAnimated(t, dir, m, "flow", hashB)
		cmd := handleMsg(m, vectorReady(t, m))
		if cmd == nil {
			t.Fatal("vectorReadyMsg kicked no frame render")
		}
		amsg, ok := cmd().(animReadyMsg)
		if !ok || amsg.set == nil {
			t.Fatalf("frame render msg = %#v, want animReadyMsg with a set", amsg)
		}

		from := rec.Len()
		handleMsg(m, amsg)
		if got := animStartFrame(t, written(rec, from)); got != 0 {
			t.Errorf("after stopAnim emitted c=%d, want 0 (omitted)", got)
		}
	})
}
