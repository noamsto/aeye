package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1" //nolint:gosec // mirrors the cache-file naming; not a security use
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/noamsto/themestate"
)

func TestAnimModeFor(t *testing.T) {
	for _, tc := range []struct {
		term, env string
		want      animMode
	}{
		{"xterm-kitty", "", animPartial},
		{"xterm-kitty", "full", animFull},
		{"xterm-kitty", "0", animOff},
		{"xterm-ghostty", "", animOff},
		{"tmux-256color", "", animOff},
	} {
		if got := animModeFor(tc.term, tc.env); got != tc.want {
			t.Errorf("animModeFor(%q, %q) = %d, want %d", tc.term, tc.env, got, tc.want)
		}
	}
}

const animFixtureSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 30">` +
	`<path class="connection animated-connection" d="M0 15 L40 15" ` +
	`style="stroke-width:2;stroke-dasharray:6,4;stroke-dashoffset:-100;"/></svg>`

// resetAnimCaches clears the package caches so each test starts cold.
func resetAnimCaches(t *testing.T) {
	t.Helper()
	animatesCache.Lock()
	animatesCache.m = map[string]animatesResult{}
	animatesCache.Unlock()
	animSetCache.Lock()
	animSetCache.m = map[string]animSetEntry{}
	animSetCache.Unlock()
}

// writeAnimPNG writes a 40×30 white PNG; block paints an 8×8 black square so the
// two fixtures differ in one small region.
func writeAnimPNG(t *testing.T, path string, block bool) {
	t.Helper()
	var blocks []image.Rectangle
	if block {
		blocks = []image.Rectangle{image.Rect(8, 8, 16, 16)}
	}
	writeAnimBlocks(t, path, blocks)
}

// writeAnimBlocks writes the 40x30 white fixture with black blocks.
func writeAnimBlocks(t *testing.T, path string, blocks []image.Rectangle) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for y := range 30 {
		for x := range 40 {
			c := color.RGBA{255, 255, 255, 255}
			for _, b := range blocks {
				if image.Pt(x, y).In(b) {
					c = color.RGBA{0, 0, 0, 255}
				}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
}

// animStub installs an AEYE_RESVG stand-in that copies fixture A for frame 0
// (the only frame whose dashoffset is zero) and fixture B otherwise, logging one
// line per call. Returns the animated SVG path and the log path.
func animStub(t *testing.T) (svg, log string) {
	t.Helper()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	writeAnimPNG(t, a, false)
	writeAnimPNG(t, b, true)
	log = filepath.Join(dir, "calls.log")
	script := filepath.Join(dir, "resvg")
	body := fmt.Sprintf("#!/bin/sh\nfor a; do in=$out; out=$a; done\necho \"$*\" >> %q\n"+
		"if grep -q 'stroke-dashoffset:0.0000' \"$in\"; then cp %q \"$out\"; else cp %q \"$out\"; fi\n", log, a, b)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	t.Setenv("AEYE_RESVG", script)
	t.Setenv("AEYE_D2_FONT_DIR", "")
	t.Setenv("TMPDIR", t.TempDir())
	svg = filepath.Join(dir, "d.svg")
	if err := os.WriteFile(svg, []byte(animFixtureSVG), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	resetAnimCaches(t)
	return svg, log
}

func logLines(t *testing.T, log string) int {
	t.Helper()
	data, err := os.ReadFile(log) //nolint:gosec // test fixture path
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(completeLines(data))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestRenderAnimFrames(t *testing.T) {
	svg, log := animStub(t)
	ctx := context.Background()
	const boxW, boxH = 40, 30
	n := animFrameCount(boxW, boxH, 0)

	set := renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animPartial, false)
	if set == nil {
		t.Fatal("renderAnimFrames = nil")
	}
	if !exists(set.Root) || !exists(set.Blob) {
		t.Fatalf("root %q / blob %q missing", set.Root, set.Blob)
	}
	for _, f := range []string{set.Root, set.Blob} {
		if !strings.HasPrefix(filepath.Base(f), "aeye-anim-") {
			t.Errorf("%s lacks the aeye-anim- prefix", f)
		}
	}
	if len(set.Plan.Frames) != n-1 {
		t.Fatalf("len(Plan.Frames) = %d, want %d", len(set.Plan.Frames), n-1)
	}
	if set.Plan.Frames[0].Full {
		t.Error("an 8×8 change should encode as a partial frame")
	}
	if got := logLines(t, log); got != n {
		t.Fatalf("resvg calls = %d, want %d", got, n)
	}
	calls, err := os.ReadFile(log) //nolint:gosec // test fixture path
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("--width %d --height %d ", boxW, boxH); !strings.Contains(string(calls), want) {
		t.Errorf("resvg not fitted to the box (%q):\n%s", want, calls)
	}

	if again := renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animPartial, false); again != set {
		t.Error("second call missed the cache")
	}
	if got := logLines(t, log); got != n {
		t.Errorf("cache hit ran resvg: calls = %d, want %d", got, n)
	}

	fi, err := os.Stat(svg)
	if err != nil {
		t.Fatal(err)
	}
	sha := sha1.Sum([]byte(fmt.Sprintf("%s|%d", svg, fi.ModTime().UnixNano()))) //nolint:gosec // mirrors the cache-file naming
	vec := filepath.Join(os.TempDir(), fmt.Sprintf("aeye-vec-%x-0.0000_0.0000_1.0000_1.0000-40.png", sha))
	if err := os.WriteFile(vec, nil, 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	half := cropFrac{0, 0, 0.5, 0.5}
	cropped := renderAnimFrames(ctx, svg, half, boxW, boxH, animPartial, false)
	if cropped == nil {
		t.Fatal("cropped render = nil")
	}
	if exists(set.Root) || exists(set.Blob) {
		t.Error("new framing did not evict the previous framing's files")
	}
	if !exists(vec) {
		t.Error("eviction removed an aeye-vec- file")
	}
	if !exists(cropped.Root) || !exists(cropped.Blob) {
		t.Error("cropped root/blob missing")
	}

	full := renderAnimFrames(ctx, svg, half, boxW, boxH, animFull, false)
	if full == nil {
		t.Fatal("full-mode render = nil")
	}
	for i, f := range full.Plan.Frames {
		if !f.Full {
			t.Errorf("animFull frame %d is partial", i)
		}
	}

	if got := renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animOff, false); got != nil {
		t.Error("animOff rendered frames")
	}

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	other := cropFrac{0.25, 0.25, 0.75, 0.75}
	if got := renderAnimFrames(cctx, svg, other, boxW, boxH, animPartial, false); got != nil {
		t.Error("cancelled ctx returned a set")
	}
	key := animKey{id: 1, vector: svg, crop: other, boxW: boxW, boxH: boxH}
	if msg := renderAnimCmd(cctx, 1, key, animPartial)(); msg != nil {
		t.Errorf("cancelled renderAnimCmd msg = %#v, want nil", msg)
	}
	if msg, ok := renderAnimCmd(ctx, 7, key, animPartial)().(animReadyMsg); !ok || msg.gen != 7 || msg.key != key || msg.set == nil {
		t.Errorf("renderAnimCmd msg = %#v, want animReadyMsg for gen 7", msg)
	}

	if !vectorAnimates(svg) {
		t.Error("vectorAnimates = false for an animated edge")
	}
	static := filepath.Join(t.TempDir(), "s.svg")
	if err := os.WriteFile(static, []byte(`<svg viewBox="0 0 10 10"><path d="M0 0 L10 10"/></svg>`), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	before := logLines(t, log)
	if vectorAnimates(static) {
		t.Error("vectorAnimates = true for a static svg")
	}
	if vectorAnimates(filepath.Join(t.TempDir(), "missing.svg")) {
		t.Error("vectorAnimates = true for a missing file")
	}
	if got := logLines(t, log); got != before {
		t.Error("vectorAnimates invoked resvg")
	}
}

func TestAnimFinite(t *testing.T) {
	for _, tc := range []struct {
		name, class string
		wire        bool
		want        string
	}{
		{"default is infinite", "", false, ",s=3,v=1\x1b"},
		{"once", " aeye-once", false, ",s=3,v=2\x1b"},
		{"three plays", " aeye-loops-3", false, ",s=3,v=4\x1b"},
		{"zero is infinite", " aeye-loops-0", false, ",s=3,v=1\x1b"},
		{"once over the wire", " aeye-once", true, ",s=3,v=2\x1b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, _ := animStub(t)
			data := strings.Replace(animFixtureSVG, `class="connection animated-connection`, `class="connection animated-connection`+tc.class, 1)
			if err := os.WriteFile(svg, []byte(data), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
				t.Fatal(err)
			}
			set := renderAnimFrames(context.Background(), svg, fullCrop(), 40, 30, animPartial, tc.wire)
			if set == nil {
				t.Fatal("renderAnimFrames = nil")
			}
			apcs := animationStore(7, set, 10, 5)
			if last := apcs[len(apcs)-1]; !strings.Contains(last, tc.want) {
				t.Errorf("last APC = %q, want it to contain %q", last, tc.want)
			}
		})
	}
}

func TestAnimCachesConcurrent(t *testing.T) {
	svg, _ := animStub(t)
	var wg sync.WaitGroup
	sets := make([]*animSet, 8)
	animates := make([]bool, 8)
	for i := range 8 {
		wg.Go(func() {
			animates[i] = vectorAnimates(svg)
			sets[i] = renderAnimFrames(context.Background(), svg, fullCrop(), 40, 30, animPartial, false)
		})
	}
	wg.Wait()
	for i := range 8 {
		if !animates[i] || sets[i] == nil {
			t.Errorf("goroutine %d: animates=%v set=%v", i, animates[i], sets[i])
		}
	}
}

const staticFixtureSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><path d="M0 0 L10 10"/></svg>`

// newAnimModel is a visible kitty carousel over n real images, every manifest
// entry carrying vector (so it survives a reload), writing graphics to a file
// recorder, already transmitted once.
func newAnimModel(t *testing.T, n int, vector string, mode animMode) (*galleryModel, *transmitRecorder) {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("AEYE_BRIDGED", "")
	dir := t.TempDir()
	t.Setenv("AEYE_DIR", dir)
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o755); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	const pane = "7"
	var manifest string
	for range n {
		manifest += fmt.Sprintf("{\"type\":\"image\",\"path\":%q,\"vector\":%q}\n", writeTestPNG(t), vector)
	}
	if err := os.WriteFile(manifestPath(pane), []byte(manifest), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	rec := newTransmitRecorder(t)
	theme := themestate.Detect()
	m := &galleryModel{
		pane:     pane,
		backend:  backendKitty,
		tty:      rec.f,
		images:   loadManifest(pane, theme),
		theme:    theme,
		mtime:    manifestMtime(pane),
		ready:    true,
		visible:  true,
		width:    100,
		height:   40,
		crop:     fullCrop(),
		animMode: mode,
	}
	m.l = computeLayout(m.width, m.height)
	warmThumbs(m)
	if len(m.images) != n {
		t.Fatalf("fixture manifest loaded %d images, want %d", len(m.images), n)
	}
	m.transmitView()
	return m, rec
}

// written returns every byte the model wrote after offset from.
func written(rec *transmitRecorder, from int) []byte {
	rec.Len()
	return bytes.Clone(rec.buf.Bytes()[from:])
}

// handleMsg runs one message through the model's handler in place.
func handleMsg(m *galleryModel, msg tea.Msg) tea.Cmd {
	next, cmd := m.handle(msg)
	*m = next.(galleryModel)
	return cmd
}

// vectorReady renders the current framing through the stub rasterizer, as
// kickVector would.
func vectorReady(t *testing.T, m *galleryModel) vectorReadyMsg {
	t.Helper()
	msg, ok := renderVectorCmd(context.Background(), m.curVector(), m.crop, m.l.previewW*m.cellWpx())().(vectorReadyMsg)
	if !ok {
		t.Fatal("renderVectorCmd produced no vectorReadyMsg")
	}
	return msg
}

// staticStore is what the vectorReadyMsg handler writes for a static frame.
func staticStore(m *galleryModel) string {
	return transmitVirtual(m.previewID(), m.zoomScratchPath(), m.l.previewW, m.l.previewH)
}

func currentAnimKey(m *galleryModel) animKey {
	return animKey{id: m.previewID(), vector: m.curVector(), crop: m.crop,
		boxW: m.l.previewW * m.cellWpx(), boxH: m.l.previewH * m.cellHpx(), wire: m.bridged}
}

// startLoop drives a vectorReadyMsg and the animation it kicks into place.
func startLoop(t *testing.T, m *galleryModel) {
	t.Helper()
	cmd := handleMsg(m, vectorReady(t, m))
	if cmd == nil {
		t.Fatal("animated vectorReadyMsg kicked no animation render")
	}
	amsg, ok := cmd().(animReadyMsg)
	if !ok {
		t.Fatal("animation render produced no animReadyMsg")
	}
	handleMsg(m, amsg)
	if m.anim.attached != amsg.key {
		t.Fatalf("attached = %+v, want %+v", m.anim.attached, amsg.key)
	}
}

func TestVectorReadyStaticUnchanged(t *testing.T) {
	for _, mode := range []animMode{animOff, animPartial} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			animStub(t)
			svg := filepath.Join(t.TempDir(), "s.svg")
			if err := os.WriteFile(svg, []byte(staticFixtureSVG), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
				t.Fatal(err)
			}
			m, rec := newAnimModel(t, 1, svg, mode)
			msg := vectorReady(t, m)
			if msg.animates {
				t.Fatal("static svg reported as animating")
			}

			from := rec.Len()
			if cmd := handleMsg(m, msg); cmd != nil {
				t.Error("static vectorReadyMsg returned a cmd")
			}
			if got, want := string(written(rec, from)), staticStore(m); got != want {
				t.Errorf("static store bytes changed:\n got %q\nwant %q", got, want)
			}
			if m.anim.attached != (animKey{}) {
				t.Errorf("static frame left attached = %+v", m.anim.attached)
			}
		})
	}
}

func TestVectorReadyKicksAnim(t *testing.T) {
	svg, _ := animStub(t)
	m, rec := newAnimModel(t, 1, svg, animPartial)
	msg := vectorReady(t, m)
	if !msg.animates {
		t.Fatal("renderVectorCmd did not flag the animated svg")
	}

	from := rec.Len()
	cmd := handleMsg(m, msg)
	if got, want := string(written(rec, from)), staticStore(m); got != want {
		t.Errorf("animated vectorReadyMsg static store:\n got %q\nwant %q", got, want)
	}
	if cmd == nil {
		t.Fatal("animated vectorReadyMsg returned no cmd")
	}
	amsg, ok := cmd().(animReadyMsg)
	if !ok || amsg.set == nil {
		t.Fatalf("anim cmd msg = %#v, want animReadyMsg with a set", amsg)
	}
	if want := currentAnimKey(m); amsg.key != want {
		t.Errorf("animReadyMsg key = %+v, want %+v", amsg.key, want)
	}

	from = rec.Len()
	if cmd := handleMsg(m, amsg); cmd != nil {
		t.Error("animReadyMsg returned a cmd")
	}
	if got, want := string(written(rec, from)), strings.Join(animationStore(m.previewID(), amsg.set, m.l.previewW, m.l.previewH), ""); got != want {
		t.Errorf("animReadyMsg bytes:\n got %q\nwant %q", got, want)
	}
	if m.anim.attached != amsg.key {
		t.Errorf("attached = %+v, want %+v", m.anim.attached, amsg.key)
	}

	from = rec.Len()
	if cmd := handleMsg(m, msg); cmd != nil {
		t.Error("repeat vectorReadyMsg for the looping framing returned a cmd")
	}
	if got := written(rec, from); len(got) != 0 {
		t.Errorf("repeat vectorReadyMsg re-stored over the animation: %q", got)
	}
}

func TestAnimHiddenSchedulesNothing(t *testing.T) {
	svg, _ := animStub(t)
	m, rec := newAnimModel(t, 1, svg, animPartial)
	m.visible = false
	stubPaneVisible(t, false)

	if cmd := handleMsg(m, vectorReady(t, m)); cmd != nil {
		t.Error("hidden vectorReadyMsg scheduled an animation render")
	}

	boxW, boxH := m.l.previewW*m.cellWpx(), m.l.previewH*m.cellHpx()
	set := renderAnimFrames(context.Background(), svg, m.crop, boxW, boxH, animPartial, false)
	if set == nil {
		t.Fatal("fixture frame render failed")
	}
	from := rec.Len()
	handleMsg(m, animReadyMsg{gen: m.anim.gen, key: currentAnimKey(m), set: set})
	if got := written(rec, from); len(got) != 0 {
		t.Errorf("hidden animReadyMsg wrote %q", got)
	}
	if m.anim.attached != (animKey{}) {
		t.Errorf("hidden animReadyMsg attached %+v", m.anim.attached)
	}

	gen := m.anim.gen
	from = rec.Len()
	cmd := handleMsg(m, galleryTickMsg{})
	// Running the poller would block until something changes, so name the
	// returned cmd instead: a render batched in makes it a tea.Batch closure.
	// Inlining gives each call site its own copy, hence the substring match.
	if cmd == nil {
		t.Fatal("hidden tick dropped the manifest poller")
	}
	if name := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name(); !strings.Contains(name, ".galleryTickCmd.func") {
		t.Errorf("hidden tick returned %s, want the manifest poller alone", name)
	}
	if m.visible {
		t.Fatal("tick flipped visibility")
	}
	if m.anim.gen != gen || m.anim.cancel != nil {
		t.Error("hidden tick started animation work")
	}
	if got := written(rec, from); len(got) != 0 {
		t.Errorf("hidden tick wrote %q", got)
	}
}

func TestAnimStaleDropped(t *testing.T) {
	svg, _ := animStub(t)
	m, rec := newAnimModel(t, 1, svg, animPartial)
	cmd := handleMsg(m, vectorReady(t, m))
	if cmd == nil {
		t.Fatal("animated vectorReadyMsg returned no cmd")
	}
	amsg, ok := cmd().(animReadyMsg)
	if !ok {
		t.Fatal("animation render produced no animReadyMsg")
	}

	oldGen := amsg
	oldGen.gen--
	otherCrop := amsg
	otherCrop.key.crop = cropFrac{0, 0, 0.5, 0.5}
	noSet := amsg
	noSet.set = nil
	for _, tc := range []struct {
		name string
		msg  animReadyMsg
	}{{"old gen", oldGen}, {"other crop", otherCrop}, {"nil set", noSet}} {
		from := rec.Len()
		handleMsg(m, tc.msg)
		if got := written(rec, from); len(got) != 0 {
			t.Errorf("%s: wrote %q", tc.name, got)
		}
		if m.anim.attached != (animKey{}) {
			t.Errorf("%s: attached %+v", tc.name, m.anim.attached)
		}
	}
}

func TestAnimFallbackStatic(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode animMode
	}{
		{"ghostty", animModeFor("xterm-ghostty", "")},
		{"AEYE_ANIMATE=0", animModeFor("xterm-kitty", "0")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, _ := animStub(t)
			m, rec := newAnimModel(t, 1, svg, tc.mode)

			from := rec.Len()
			if cmd := handleMsg(m, vectorReady(t, m)); cmd != nil {
				t.Error("ineligible viewer scheduled an animation render")
			}
			if got, want := string(written(rec, from)), staticStore(m); got != want {
				t.Errorf("static store bytes:\n got %q\nwant %q", got, want)
			}
		})
	}
}

// splitAPCs splits every kitty APC in out into its key map and decoded payload.
func splitAPCs(t *testing.T, out []byte) (keys []map[string]string, payloads []string) {
	t.Helper()
	keys, payloads = []map[string]string{}, []string{}
	for _, apc := range strings.Split(string(out), "\x1b_G")[1:] {
		body, _, ok := strings.Cut(apc, "\x1b\\")
		if !ok {
			t.Fatalf("unterminated APC %q", apc)
		}
		ctl, payload, _ := strings.Cut(body, ";")
		kv := map[string]string{}
		for f := range strings.SplitSeq(ctl, ",") {
			k, v, _ := strings.Cut(f, "=")
			kv[k] = v
		}
		dec, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			t.Fatalf("APC payload %q: %v", payload, err)
		}
		keys = append(keys, kv)
		payloads = append(payloads, string(dec))
	}
	return keys, payloads
}

// apcInt parses the integer APC control key k.
func apcInt(t *testing.T, kv map[string]string, k string) int {
	t.Helper()
	n, err := strconv.Atoi(kv[k])
	if err != nil {
		t.Fatalf("APC key %s=%q: %v", k, kv[k], err)
	}
	return n
}

// inflatedLen is the decoded size of the zlib stream in data.
func inflatedLen(t *testing.T, data []byte) int {
	t.Helper()
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return len(out)
}

func TestAnimBridgedPlays(t *testing.T) {
	svg, _ := animStub(t)
	// Two separated changed blocks: wire mode must still send one rect per frame.
	writeAnimBlocks(t, filepath.Join(filepath.Dir(svg), "b.png"),
		[]image.Rectangle{image.Rect(8, 8, 16, 16), image.Rect(32, 20, 40, 28)})
	m, rec := newAnimModel(t, 1, svg, animPartial)
	m.bridged = true

	cmd := handleMsg(m, vectorReady(t, m))
	if cmd == nil {
		t.Fatal("animated vectorReadyMsg kicked no animation render")
	}
	amsg, ok := cmd().(animReadyMsg)
	if !ok || amsg.set == nil {
		t.Fatalf("anim cmd msg = %#v, want animReadyMsg with a set", amsg)
	}

	from := rec.Len()
	handleMsg(m, amsg)
	if m.anim.attached != amsg.key {
		t.Errorf("attached = %+v, want %+v", m.anim.attached, amsg.key)
	}
	got := written(rec, from)
	if len(got) == 0 {
		t.Fatal("animReadyMsg wrote no bytes")
	}
	set := amsg.set
	if !set.Wire {
		t.Fatal("bridged set is not Wire")
	}
	rootData, err := os.ReadFile(set.Root) //nolint:gosec // scratch file this test rendered
	if err != nil {
		t.Fatal(err)
	}
	blobData, err := os.ReadFile(set.Blob) //nolint:gosec // scratch file this test rendered
	if err != nil {
		t.Fatal(err)
	}
	keys, payloads := splitAPCs(t, got)
	frames := 0
	for i, kv := range keys {
		switch kv["a"] {
		case "T":
			if kv["o"] != "z" {
				t.Errorf("root APC lacks o=z: %v", kv)
			}
			if payloads[i] != set.Root {
				t.Errorf("root path = %q, want %q", payloads[i], set.Root)
			}
			if n := inflatedLen(t, rootData); n != set.Plan.W*set.Plan.H*4 {
				t.Errorf("root inflates to %d bytes, want %d", n, set.Plan.W*set.Plan.H*4)
			}
		case "f":
			frames++
			if kv["o"] != "z" {
				t.Errorf("frame APC lacks o=z: %v", kv)
			}
			if payloads[i] != set.Blob {
				t.Errorf("frame path = %q, want %q", payloads[i], set.Blob)
			}
			off, size := apcInt(t, kv, "O"), apcInt(t, kv, "S")
			w, h := apcInt(t, kv, "s"), apcInt(t, kv, "v")
			if size == 0 || off+size > len(blobData) {
				t.Fatalf("frame APC slice O=%d S=%d outside the %d byte blob", off, size, len(blobData))
			}
			if n := inflatedLen(t, blobData[off:off+size]); n != w*h*4 {
				t.Errorf("slice O=%d S=%d inflates to %d bytes, want %d", off, size, n, w*h*4)
			}
		}
	}
	if frames == 0 {
		t.Errorf("animReadyMsg bytes carry no a=f frame APC: %q", got)
	}
	if frames != len(set.Plan.Frames) {
		t.Errorf("%d a=f APCs for %d plan frames", frames, len(set.Plan.Frames))
	}
	for i, f := range set.Plan.Frames {
		if len(f.Rects) != 1 {
			t.Errorf("plan frame %d has %d rects, want 1", i, len(f.Rects))
		}
	}
}

// TestAnimBridgeFlipRestartsLoop: a loop attached in the local form is replaced
// by the wire form once the tick sees the relay flip.
func TestAnimBridgeFlipRestartsLoop(t *testing.T) {
	t.Setenv("AEYE_BRIDGED", "")
	svg, _ := animStub(t)
	m, _ := newAnimModel(t, 1, svg, animPartial)
	stubPaneVisible(t, true)
	m.tick = &tickSnapshot{}
	startLoop(t, m)
	if m.anim.attached.wire {
		t.Fatal("local loop attached as wire")
	}

	stubRelayTermName(t, "", true)
	cmd := handleMsg(m, galleryTickMsg{})
	if cmd == nil {
		t.Fatal("tick after the flip returned no cmds")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("flip tick did not batch the tick and the vector render")
	}
	// The tick cmd may poll or return a tick; run every child concurrently and
	// take the vector render.
	msgs := make(chan tea.Msg, len(batch))
	for _, c := range batch {
		go func() { msgs <- c() }()
	}
	var ready vectorReadyMsg
	timeout := time.After(10 * time.Second)
	for !ok || ready.vector == "" {
		select {
		case msg := <-msgs:
			ready, ok = msg.(vectorReadyMsg)
		case <-timeout:
			t.Fatal("flip tick kicked no vector render")
		}
	}
	acmd := handleMsg(m, ready)
	if acmd == nil {
		t.Fatal("vectorReadyMsg after the flip kicked no animation render")
	}
	amsg, ok := acmd().(animReadyMsg)
	if !ok || amsg.set == nil || !amsg.set.Wire {
		t.Fatalf("anim cmd msg = %#v, want a Wire set", amsg)
	}
	handleMsg(m, amsg)
	if !m.anim.attached.wire {
		t.Errorf("attached = %+v, want the wire form", m.anim.attached)
	}
}

func TestAnimBridgedOverCapStaysStatic(t *testing.T) {
	svg, _ := animStub(t)
	m, rec := newAnimModel(t, 1, svg, animPartial)
	m.bridged = true
	old := animWireMaxBytes
	animWireMaxBytes = 8
	t.Cleanup(func() { animWireMaxBytes = old })

	cmd := handleMsg(m, vectorReady(t, m))
	if cmd == nil {
		t.Fatal("animated vectorReadyMsg kicked no animation render")
	}
	from := rec.Len()
	msg, ok := cmd().(animReadyMsg)
	if !ok || msg.set != nil {
		t.Fatalf("over-cap render produced %#v, want an animReadyMsg with no set", msg)
	}
	inflight := m.anim.inflight
	handleMsg(m, msg)
	if m.anim.inflight != inflight {
		t.Errorf("inflight = %+v, want the failed framing %+v kept so it isn't retried", m.anim.inflight, inflight)
	}
	if m.anim.attached != (animKey{}) {
		t.Errorf("attached = %+v, want none", m.anim.attached)
	}
	if got := written(rec, from); len(got) != 0 {
		t.Errorf("over-cap render wrote %q", got)
	}
}

func TestAnimBridgeFlipDropsStaleForm(t *testing.T) {
	for _, bridged := range []bool{false, true} {
		t.Run(fmt.Sprint("rendered bridged=", bridged), func(t *testing.T) {
			svg, _ := animStub(t)
			m, rec := newAnimModel(t, 1, svg, animPartial)
			m.bridged = bridged
			cmd := handleMsg(m, vectorReady(t, m))
			if cmd == nil {
				t.Fatal("animated vectorReadyMsg kicked no animation render")
			}
			amsg, ok := cmd().(animReadyMsg)
			if !ok || amsg.set == nil {
				t.Fatalf("anim cmd msg = %#v, want animReadyMsg with a set", amsg)
			}

			m.bridged = !bridged
			from := rec.Len()
			handleMsg(m, amsg)
			if m.anim.attached != (animKey{}) {
				t.Errorf("stale form attached = %+v", m.anim.attached)
			}
			if got := written(rec, from); len(got) != 0 {
				t.Errorf("stale form wrote %q", got)
			}
		})
	}
}

func TestPreviewStoreClearsAttached(t *testing.T) {
	svg, _ := animStub(t)
	m, _ := newAnimModel(t, 1, svg, animPartial)

	startLoop(t, m)
	m.transmitPreviewOnly()
	if m.anim.attached != (animKey{}) {
		t.Errorf("transmitPreviewOnly left attached = %+v", m.anim.attached)
	}

	startLoop(t, m)
	m.dropStore()
	if m.anim.attached != (animKey{}) {
		t.Errorf("dropStore left attached = %+v", m.anim.attached)
	}
}

// TestSelectionStopsOldAnimation: the selection change stores the new preview
// under the idle id and leaves the looping id for the next transmit to reap, so
// its loop must be stopped first.
func TestSelectionStopsOldAnimation(t *testing.T) {
	svg, _ := animStub(t)
	m, rec := newAnimModel(t, 2, svg, animPartial)
	startLoop(t, m)
	oldID := m.previewID()

	from := rec.Len()
	m.selectIndex(m.cursor + 1)
	out := string(written(rec, from))
	newID := m.previewID()
	if newID == oldID {
		t.Fatalf("selection change kept preview id %d; expected a double-buffer flip", oldID)
	}
	stop := strings.Index(out, animStop(oldID))
	store := strings.Index(out, fmt.Sprintf("\x1b_Gi=%d,a=T", newID))
	if stop < 0 || store < 0 || stop > store {
		t.Errorf("want animStop(%d) before the store of %d; stop at %d, store at %d in %q", oldID, newID, stop, store, out)
	}
	if m.anim.attached != (animKey{}) {
		t.Errorf("selection change left attached = %+v", m.anim.attached)
	}
}

// TestAnimRootStraightAlpha: kitty's f=32 is straight RGBA, so a translucent
// pixel must reach the root file un-premultiplied.
func TestAnimRootStraightAlpha(t *testing.T) {
	svg, _ := animStub(t)
	dir := filepath.Dir(svg)
	for _, name := range []string{"a.png", "b.png"} {
		img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
		for i := 0; i < len(img.Pix); i += 4 {
			copy(img.Pix[i:i+4], []byte{200, 100, 50, 128})
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
			t.Fatal(err)
		}
	}
	set := renderAnimFrames(context.Background(), svg, fullCrop(), 40, 30, animPartial, false)
	if set == nil {
		t.Fatal("renderAnimFrames = nil")
	}
	root, err := os.ReadFile(set.Root)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []byte{200, 100, 50, 128} {
		if d := int(root[i]) - int(want); d < -2 || d > 2 {
			t.Fatalf("root pixel = %v, want straight %v", root[:4], []byte{200, 100, 50, 128})
		}
	}
}

// TestAnimRepublishEvicts: a republished diagram (same path, new mtime) must
// evict the older render's files, not leave them behind under another stem.
func TestAnimRepublishEvicts(t *testing.T) {
	svg, _ := animStub(t)
	ctx := context.Background()
	old := renderAnimFrames(ctx, svg, fullCrop(), 40, 30, animPartial, false)
	if old == nil {
		t.Fatal("renderAnimFrames = nil")
	}
	fi, err := os.Stat(svg)
	if err != nil {
		t.Fatal(err)
	}
	later := fi.ModTime().Add(time.Second)
	if err := os.Chtimes(svg, later, later); err != nil {
		t.Fatal(err)
	}
	cur := renderAnimFrames(ctx, svg, fullCrop(), 40, 30, animPartial, false)
	if cur == nil {
		t.Fatal("republished render = nil")
	}
	if exists(old.Root) || exists(old.Blob) {
		t.Error("republish left the older mtime's root/blob on disk")
	}
	if !exists(cur.Root) || !exists(cur.Blob) {
		t.Error("republished root/blob missing")
	}
}

// TestAnimUncroppableZoomStaysStatic: zoomed into an SVG with no viewBox to
// crop, the frames would show the whole diagram in the crop's slot.
func TestAnimUncroppableZoomStaysStatic(t *testing.T) {
	svg, _ := animStub(t)
	noVB := strings.Replace(animFixtureSVG, `viewBox="0 0 40 30"`, `width="40" height="30"`, 1)
	if err := os.WriteFile(svg, []byte(noVB), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	ctx := context.Background()
	if got := renderAnimFrames(ctx, svg, cropFrac{0, 0, 0.5, 0.5}, 40, 30, animPartial, false); got != nil {
		t.Error("zoomed render of an un-croppable svg animated the whole diagram")
	}
	if got := renderAnimFrames(ctx, svg, fullCrop(), 40, 30, animPartial, false); got == nil {
		t.Error("full-crop render of an svg without a viewBox = nil")
	}
}

// TestAnimCropRealResvg: the crop window reaches resvg, and the frames land at
// the size the static sharp frame is fitted to.
func TestAnimCropRealResvg(t *testing.T) {
	if _, err := exec.LookPath(resvgBin()); err != nil {
		t.Skip("resvg not on PATH")
	}
	t.Setenv("AEYE_D2_FONT_DIR", "")
	t.Setenv("TMPDIR", t.TempDir())
	resetAnimCaches(t)
	svg := filepath.Join(t.TempDir(), "d.svg")
	stroked := strings.Replace(animFixtureSVG, "style=", `stroke="#000" style=`, 1)
	if err := os.WriteFile(svg, []byte(stroked), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	const boxW, boxH = 300, 150
	ctx := context.Background()
	root := func(crop cropFrac) (image.Point, []byte) {
		t.Helper()
		set := renderAnimFrames(ctx, svg, crop, boxW, boxH, animPartial, false)
		if set == nil {
			t.Fatalf("renderAnimFrames(%v) = nil", crop)
		}
		pix, err := os.ReadFile(set.Root)
		if err != nil {
			t.Fatal(err)
		}
		return image.Pt(set.Plan.W, set.Plan.H), pix
	}
	crop := cropFrac{0, 0, 0.6, 0.6}
	size, cropped := root(crop)

	f, err := os.Open(renderVector(svg, crop, boxW))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // read-only test file
	ref, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if want := fitToBox(ref, boxW, boxH).Bounds().Size(); size != want {
		t.Errorf("cropped frame 0 is %v, static sharp frame is %v", size, want)
	}
	if _, full := root(fullCrop()); bytes.Equal(cropped, full) {
		t.Error("cropped frame 0 equals the uncropped one: crop not applied")
	}
}

// TestStaticSelectionNoAnimStop: moving between static entries never touches
// kitty's animation state.
func TestStaticSelectionNoAnimStop(t *testing.T) {
	animStub(t)
	svg := filepath.Join(t.TempDir(), "s.svg")
	if err := os.WriteFile(svg, []byte(staticFixtureSVG), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	m, rec := newAnimModel(t, 2, svg, animPartial)
	handleMsg(m, vectorReady(t, m))
	from := rec.Len()
	m.selectIndex(m.cursor + 1)
	out := written(rec, from)
	if len(out) == 0 {
		t.Fatal("selection change stored nothing")
	}
	if bytes.Contains(out, []byte("a=a,")) {
		t.Errorf("static selection change wrote animation control: %q", out)
	}
}

// kickPending drives a vectorReadyMsg for the current framing and returns the
// animation render it kicks, unrun.
func kickPending(t *testing.T, m *galleryModel) tea.Cmd {
	t.Helper()
	cmd := handleMsg(m, vectorReady(t, m))
	if cmd == nil {
		t.Fatal("animated vectorReadyMsg kicked no animation render")
	}
	return cmd
}

// TestAnimUnwantedRenderCancelled: once the preview moves on, the pending render
// is cancelled rather than left to finish frames nobody will attach.
func TestAnimUnwantedRenderCancelled(t *testing.T) {
	for _, tc := range []struct {
		name string
		move func(t *testing.T, m *galleryModel)
	}{
		{"selection change", func(_ *testing.T, m *galleryModel) { m.selectIndex(m.cursor + 1) }},
		{"preview re-store", func(_ *testing.T, m *galleryModel) { m.transmitPreviewOnly() }},
		{"pane hidden", func(t *testing.T, m *galleryModel) {
			stubPaneVisible(t, false)
			handleMsg(m, galleryTickMsg{})
			if m.visible {
				t.Fatal("tick did not hide the pane")
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg, _ := animStub(t)
			m, _ := newAnimModel(t, 2, svg, animPartial)
			cmd := kickPending(t, m)
			tc.move(t, m)
			if msg := cmd(); msg != nil {
				t.Errorf("render still ran after the preview moved on: %#v", msg)
			}
		})
	}
}

// TestAnimSameFramingNotRestarted: a repeat sharp render of the framing whose
// animation is already rendering keeps that render rather than restarting it.
func TestAnimSameFramingNotRestarted(t *testing.T) {
	svg, _ := animStub(t)
	m, _ := newAnimModel(t, 1, svg, animPartial)
	cmd := kickPending(t, m)
	gen := m.anim.gen

	m.kickVector()
	if again := handleMsg(m, vectorReady(t, m)); again != nil {
		t.Error("repeat vectorReadyMsg restarted the render")
	}
	if m.anim.gen != gen {
		t.Errorf("gen = %d, want %d", m.anim.gen, gen)
	}
	msg, ok := cmd().(animReadyMsg)
	if !ok {
		t.Fatal("the pending render was cancelled")
	}
	handleMsg(m, msg)
	if m.anim.attached != msg.key {
		t.Errorf("attached = %+v, want %+v", m.anim.attached, msg.key)
	}
}

// yieldsVectorReady runs cmd's leaves concurrently and reports whether one
// yields a vectorReadyMsg within timeout; a long tick in the batch (the undo
// window) can't hold it up.
func yieldsVectorReady(cmd tea.Cmd, timeout time.Duration) bool {
	found := make(chan struct{}, 1)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		go func() {
			switch msg := c().(type) {
			case tea.BatchMsg:
				for _, sub := range msg {
					run(sub)
				}
			case vectorReadyMsg:
				select {
				case found <- struct{}{}:
				default:
				}
			}
		}()
	}
	run(cmd)
	select {
	case <-found:
		return true
	case <-time.After(timeout):
		return false
	}
}

// TestDeleteCommitKeepsSharpD2: committing a deletion reloads, and the reload's
// re-store can cancel the selection's in-flight animation render, so both
// routes that commit must re-kick the sharp vector render.
func TestDeleteCommitKeepsSharpD2(t *testing.T) {
	t.Run("deleteCommitMsg", func(t *testing.T) {
		svg, _ := animStub(t)
		m, _ := newAnimModel(t, 2, svg, animPartial)
		m.markPending()
		cmd := handleMsg(m, deleteCommitMsg{gen: m.delGen})
		if m.pending != nil || len(m.images) != 1 {
			t.Fatalf("deletion not committed: pending=%v images=%d", m.pending, len(m.images))
		}
		if !yieldsVectorReady(cmd, 3*time.Second) {
			t.Fatal("committing the deletion issued no vector render; the preview stays a bitmap")
		}
	})
	t.Run("x commits the earlier pending deletion", func(t *testing.T) {
		svg, _ := animStub(t)
		m, _ := newAnimModel(t, 3, svg, animPartial)
		m.markPending()
		m.selectIndex(1)
		cmd := handleMsg(m, tea.KeyPressMsg{Text: "x", Code: 'x'})
		if len(m.images) != 2 || m.pending == nil {
			t.Fatalf("x did not commit the earlier deletion and mark the next: images=%d pending=%v", len(m.images), m.pending)
		}
		if !yieldsVectorReady(cmd, 3*time.Second) {
			t.Fatal("x committing an earlier deletion issued no vector render; the preview stays a bitmap")
		}
	})
}

// frameDiffStub installs an AEYE_RESVG stand-in that renders fixture A when the
// SVG it is given equals frame 0 of svgData and fixture B otherwise, so frames
// differ exactly when the sampled SVGs do.
func frameDiffStub(t *testing.T, svgData []byte, n int) {
	t.Helper()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	writeAnimPNG(t, a, false)
	writeAnimPNG(t, b, true)
	first := filepath.Join(dir, "frame0.svg")
	if err := os.WriteFile(first, animFrameSVG(svgData, 0, n), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	script := filepath.Join(dir, "resvg")
	body := fmt.Sprintf("#!/bin/sh\nfor a; do in=$out; out=$a; done\nif cmp -s \"$in\" %q; then cp %q \"$out\"; else cp %q \"$out\"; fi\n", first, a, b)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	t.Setenv("AEYE_RESVG", script)
	t.Setenv("AEYE_D2_FONT_DIR", "")
	t.Setenv("TMPDIR", t.TempDir())
	resetAnimCaches(t)
}

func TestAnimSMILFixture(t *testing.T) {
	data, err := os.ReadFile("tests/fixtures/animated-smil.svg")
	if err != nil {
		t.Fatal(err)
	}
	const boxW, boxH = 40, 30
	n := animFrameCount(boxW, boxH, smilLoopMS(data))
	frameDiffStub(t, data, n)
	svg := filepath.Join(t.TempDir(), "smil.svg")
	if err := os.WriteFile(svg, data, 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	if !vectorAnimates(svg) {
		t.Fatal("vectorAnimates = false for the SMIL fixture")
	}
	set := renderAnimFrames(context.Background(), svg, fullCrop(), boxW, boxH, animPartial, false)
	if set == nil {
		t.Fatal("renderAnimFrames = nil")
	}
	if len(set.Plan.Frames) != n-1 || len(set.Plan.Frames[0].Rects) == 0 {
		t.Fatalf("plan has %d frames, first rects %v; want %d frames with a changed rect", len(set.Plan.Frames), set.Plan.Frames, n-1)
	}
	if want := int(float64(smilLoopMS(data))/float64(n) + 0.5); set.Plan.GapMS != want {
		t.Errorf("GapMS = %d, want %d", set.Plan.GapMS, want)
	}
	if smilLoopMS(data) != 4000 {
		t.Errorf("smilLoopMS = %d, want 4000", smilLoopMS(data))
	}
}

func TestAnimGapFollowsLoop(t *testing.T) {
	// animFramesFor renders svgData through the stub rasterizer and returns the
	// frames' count and per-frame gap.
	animFramesFor := func(t *testing.T, svgData string, mode animMode) (n, gap int) {
		t.Helper()
		const boxW, boxH = 40, 30
		frameDiffStub(t, []byte(svgData), animFrameCount(boxW, boxH, smilLoopMS([]byte(svgData))))
		svg := filepath.Join(t.TempDir(), "g.svg")
		if err := os.WriteFile(svg, []byte(svgData), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
			t.Fatal(err)
		}
		got := renderAnimFrames(context.Background(), svg, fullCrop(), boxW, boxH, mode, false)
		if got == nil {
			t.Fatal("renderAnimFrames = nil")
		}
		return len(got.Plan.Frames) + 1, got.Plan.GapMS
	}
	smil := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 30"><rect width="10" height="10">` +
		`<animate attributeName="width" from="10" to="30" dur="2s" repeatCount="indefinite"/></rect></svg>`
	pulse := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 30"><rect class="aeye-pulse" width="10" height="10"/></svg>`

	if n, gap := animFramesFor(t, smil, animPartial); n != 40 || gap != 50 {
		t.Errorf("SMIL 2s: %d frames, gap %d ms, want 40 frames and 50 ms", n, gap)
	}
	if _, gap := animFramesFor(t, pulse, animPartial); gap != animGapMS {
		t.Errorf("hooks-only gap = %d, want %d", gap, animGapMS)
	}

	// Whole-frame changes overrun this budget at animFrameBase frames, so both
	// diagrams step down to animFrameMin: hooks keep their gap, only standard
	// animations stretch theirs (here above the old 1000 ms clamp).
	old := animBudgetBytes
	t.Cleanup(func() { animBudgetBytes = old })
	animBudgetBytes = 8 * 40 * 30 * 4
	if animFrameCount(40, 30, 12000) == 0 {
		t.Fatal("budget no longer fits animFrameMin frames")
	}
	if n, gap := animFramesFor(t, pulse, animFull); n >= animFrameBase || gap != animGapMS {
		t.Errorf("hooks-only: %d frames, gap %d ms, want fewer than %d frames and %d ms", n, gap, animFrameBase, animGapMS)
	}
	slow := strings.Replace(smil, `dur="2s"`, `dur="12s"`, 1)
	n, gap := animFramesFor(t, slow, animFull)
	if want := min(int(math.Round(12000/float64(n))), 1500); n >= animFrameBase || gap != want || gap <= 1000 {
		t.Errorf("SMIL 12s: %d frames, gap %d ms, want fewer than %d frames and %d ms (above the old 1000 clamp)", n, gap, animFrameBase, want)
	}
}

func TestAnimMotionOnlyStaysStatic(t *testing.T) {
	const motion = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 30"><circle r="3">` +
		`<animateMotion path="M0 0 L30 0" dur="2s" repeatCount="indefinite"/></circle></svg>`
	if svgAnimates([]byte(motion)) {
		t.Error("svgAnimates = true for an animateMotion-only SVG")
	}
	svg := filepath.Join(t.TempDir(), "m.svg")
	if err := os.WriteFile(svg, []byte(motion), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	resetAnimCaches(t)
	if vectorAnimates(svg) {
		t.Error("vectorAnimates = true for an animateMotion-only SVG")
	}
}

// A wide diagram in a tall pane fits a slice of the box: the live crew roster
// (SMIL dashoffset + opacity, 1450x480) in a side pane must animate even though
// box area alone is over the RGBA budget.
func TestAnimWideDiagramInTallBox(t *testing.T) {
	if _, err := exec.LookPath(resvgBin()); err != nil {
		t.Skip("resvg not on PATH")
	}
	t.Setenv("AEYE_D2_FONT_DIR", "")
	t.Setenv("TMPDIR", t.TempDir())
	resetAnimCaches(t)
	const roster = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1450 480">` +
		`<path d="M155,178 V200" fill="none" stroke="#a6e3a1" stroke-width="3" stroke-dasharray="0.01 12" stroke-linecap="round">` +
		`<animate attributeName="stroke-dashoffset" values="0;-12" dur="0.9s" repeatCount="indefinite"/></path>` +
		`<rect x="790" y="194" width="242" height="102" rx="15" fill="none" stroke="#a6e3a1" stroke-width="2" opacity="0.85">` +
		`<animate attributeName="opacity" values="0.85;0.15;0.85" dur="1.8s" repeatCount="indefinite"/></rect></svg>`
	svg := filepath.Join(t.TempDir(), "roster.svg")
	if err := os.WriteFile(svg, []byte(roster), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	const boxW, boxH = 1600, 2000
	if animFrameCount(boxW, boxH, 0) != 0 {
		t.Fatalf("fixture box %dx%d no longer exceeds the frame budget", boxW, boxH)
	}
	set := renderAnimFrames(context.Background(), svg, fullCrop(), boxW, boxH, animPartial, false)
	if set == nil {
		t.Fatalf("renderAnimFrames(%dx%d box) = nil: roster stays static", boxW, boxH)
	}
	// The roster fits 1600x530 of the box: full width, and the budget allows
	// every frame rather than the reduced fallback.
	if want := animFrameCount(boxW, 530, smilLoopMS([]byte(roster))); set.Plan.W != boxW || len(set.Plan.Frames)+1 != want {
		t.Errorf("plan %dx%d with %d frames, want width %d and %d frames", set.Plan.W, set.Plan.H, len(set.Plan.Frames)+1, boxW, want)
	}
}

func TestAnimFitSize(t *testing.T) {
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 500"></svg>`
	for _, tc := range []struct {
		name         string
		svg          string
		crop         cropFrac
		boxW, boxH   int
		wantW, wantH int
	}{
		{"wide in tall box", svg, fullCrop(), 1600, 2000, 1600, 800},
		{"wide in wide box", svg, fullCrop(), 3000, 1000, 2000, 1000},
		{"cropped window", svg, cropFrac{0, 0, 0.5, 0.5}, 1000, 1000, 1000, 500},
		{"unreadable size falls back to box", `<svg/>`, fullCrop(), 300, 200, 300, 200},
	} {
		if w, h := animFitSize([]byte(tc.svg), tc.crop, tc.boxW, tc.boxH); w != tc.wantW || h != tc.wantH {
			t.Errorf("%s: animFitSize = %dx%d, want %dx%d", tc.name, w, h, tc.wantW, tc.wantH)
		}
	}
}

// A zoomed crop takes the box's aspect, so its frames fill a box that is over
// the budget: it renders smaller instead of staying static.
func TestAnimOverBudgetCropRendersReduced(t *testing.T) {
	if _, err := exec.LookPath(resvgBin()); err != nil {
		t.Skip("resvg not on PATH")
	}
	t.Setenv("AEYE_D2_FONT_DIR", "")
	t.Setenv("TMPDIR", t.TempDir())
	resetAnimCaches(t)
	svg := filepath.Join(t.TempDir(), "d.svg")
	if err := os.WriteFile(svg, []byte(strings.Replace(animFixtureSVG, "style=", `stroke="#000" style=`, 1)), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	const boxW, boxH = 3000, 2000
	set := renderAnimFrames(context.Background(), svg, cropFrac{0, 0, 0.8, 0.8}, boxW, boxH, animPartial, false)
	if set == nil {
		t.Fatalf("renderAnimFrames(%dx%d box) = nil: over-budget diagram stays static", boxW, boxH)
	}
	if got := animSetBytes(set); got > int64(animBudgetBytes) {
		t.Errorf("frames take %d bytes, over the %d budget", got, animBudgetBytes)
	}
	if n := len(set.Plan.Frames) + 1; n != animFrameBase {
		t.Errorf("frames = %d, want the loop's %d rather than animFrameMin", n, animFrameBase)
	}
}

// animSetBytes is what a built set's plan addresses: the sum of its rect sizes.
func animSetBytes(a *animSet) (total int64) {
	for _, f := range a.Plan.Frames {
		for _, r := range f.Rects {
			total += r.Size
		}
	}
	return total
}

const animSlowSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 30"><rect width="10" height="10">` +
	`<animate attributeName="width" from="10" to="30" dur="4s" repeatCount="indefinite"/></rect></svg>`

func writeAnimSlowSVG(t *testing.T, n int) string {
	t.Helper()
	frameDiffStub(t, []byte(animSlowSVG), n)
	svg := filepath.Join(t.TempDir(), "long.svg")
	if err := os.WriteFile(svg, []byte(animSlowSVG), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	return svg
}

func TestAnimWireCapStepsDownGradually(t *testing.T) {
	const boxW, boxH = 40, 30
	loop := smilLoopMS([]byte(animSlowSVG))
	first := animFrameCount(boxW, boxH, loop)
	if first != animFrameCeil {
		t.Fatalf("fixture n = %d, want %d", first, animFrameCeil)
	}
	svg := writeAnimSlowSVG(t, first)
	old := animWireMaxBytes
	t.Cleanup(func() { animWireMaxBytes = old })
	animWireMaxBytes = 1 << 30
	ctx := context.Background()
	built, _ := buildAnimSet(ctx, svg, []byte(animSlowSVG), "aeye-anim-probe", 1, fullCrop(), boxW, boxH, 40, loop, animPartial, true)
	if built == nil {
		t.Fatal("buildAnimSet(n=40) = nil")
	}
	rootInfo, err := os.Stat(built.Root)
	if err != nil {
		t.Fatal(err)
	}

	// A cap that 40 frames just fit: the first try (80 frames) overruns it and
	// the retry lands between the two, not on animFrameBase.
	animWireMaxBytes = animSetBytes(built)
	if animWireMaxBytes < rootInfo.Size() {
		t.Fatalf("cap %d under the root frame %d", animWireMaxBytes, rootInfo.Size())
	}
	resetAnimCaches(t)
	got := renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animPartial, true)
	if got == nil {
		t.Fatal("renderAnimFrames = nil, want a stepped-down set")
	}
	n := len(got.Plan.Frames) + 1
	if !got.Wire || n <= animFrameBase || n >= first {
		t.Errorf("Wire=%v frames=%d, want a wire set between %d and %d frames", got.Wire, n, animFrameBase, first)
	}
	if size := animSetBytes(got); size > animWireMaxBytes {
		t.Errorf("blob %d bytes, over the %d cap", size, animWireMaxBytes)
	}
	if want := int(math.Round(float64(loop) / float64(n))); got.Plan.GapMS != want {
		t.Errorf("GapMS = %d, want %d", got.Plan.GapMS, want)
	}
	if again := renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animPartial, true); again != got {
		t.Error("second call missed the cache")
	}

	// A root frame alone over the cap is not curable by fewer frames.
	animWireMaxBytes = rootInfo.Size() - 1
	resetAnimCaches(t)
	if again := renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animPartial, true); again != nil {
		t.Error("root over cap: got a set, want nil")
	}
}

// Raw frames are only held for the diff: a budget well under what the whole
// frames would take still gets the first-try count when their changed rects are
// small, and a smaller one steps down gradually rather than to animFrameBase.
func TestAnimBudgetStreams(t *testing.T) {
	const boxW, boxH = 40, 30
	first := animFrameCount(boxW, boxH, smilLoopMS([]byte(animSlowSVG)))
	svg := writeAnimSlowSVG(t, first)
	old := animBudgetBytes
	t.Cleanup(func() { animBudgetBytes = old })
	ctx := context.Background()

	// 80 whole 4800-byte frames are 384000 bytes; their 1024-byte rects (79 of them) fit 90000.
	animBudgetBytes = 90000
	got := renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animPartial, false)
	if got == nil || len(got.Plan.Frames)+1 != first {
		t.Fatalf("set = %v, want all %d frames", got != nil, first)
	}

	animBudgetBytes = 60000
	resetAnimCaches(t)
	got = renderAnimFrames(ctx, svg, fullCrop(), boxW, boxH, animPartial, false)
	if got == nil {
		t.Fatal("renderAnimFrames = nil, want a stepped-down set")
	}
	if n := len(got.Plan.Frames) + 1; n <= animFrameBase || n >= first {
		t.Errorf("frames = %d, want between %d and %d", n, animFrameBase, first)
	}
	if size := animSetBytes(got); size > int64(animBudgetBytes) {
		t.Errorf("frames took %d bytes, over the %d budget", size, animBudgetBytes)
	}
}

// Over the wire only the compressed bytes are held and counted, so whole
// frames whose raw size is far over the budget still keep the first-try count.
func TestAnimWireCountsCompressedBytes(t *testing.T) {
	const boxW, boxH = 40, 30
	first := animFrameCount(boxW, boxH, smilLoopMS([]byte(animSlowSVG)))
	svg := writeAnimSlowSVG(t, first)
	old := animBudgetBytes
	t.Cleanup(func() { animBudgetBytes = old })
	animBudgetBytes = 8 * boxW * boxH * 4
	got := renderAnimFrames(context.Background(), svg, fullCrop(), boxW, boxH, animFull, true)
	if got == nil || len(got.Plan.Frames)+1 != first {
		t.Fatalf("set = %v, want all %d whole frames", got != nil, first)
	}
	if raw := int64(first-1) * boxW * boxH * 4; raw <= int64(animBudgetBytes) {
		t.Fatalf("raw frames %d bytes fit the %d budget: nothing was proved", raw, animBudgetBytes)
	}
}

// Whole-frame changes with only 9-11 frames of budget still animate, at
// animFrameMin frames, instead of staying static.
func TestAnimFullFramesStepDownToMin(t *testing.T) {
	const boxW, boxH = 40, 30
	pulse := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 30"><rect class="aeye-pulse" width="10" height="10"/></svg>`
	frameDiffStub(t, []byte(pulse), animFrameBase)
	svg := filepath.Join(t.TempDir(), "p.svg")
	if err := os.WriteFile(svg, []byte(pulse), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	old := animBudgetBytes
	t.Cleanup(func() { animBudgetBytes = old })
	animBudgetBytes = 10 * boxW * boxH * 4
	got := renderAnimFrames(context.Background(), svg, fullCrop(), boxW, boxH, animFull, false)
	if got == nil {
		t.Fatal("renderAnimFrames = nil: whole-frame diagram stays static")
	}
	if n := len(got.Plan.Frames) + 1; n < animFrameMin || n >= animFrameBase {
		t.Errorf("frames = %d, want %d..%d", n, animFrameMin, animFrameBase-1)
	}
	if size := animSetBytes(got); size > int64(animBudgetBytes) {
		t.Errorf("frames took %d bytes, over the %d budget", size, animBudgetBytes)
	}
}

// The streaming encoder produces the bytes encodeAnim and zlibWire do for the
// same frames.
func TestEncodeAnimFramesMatchesEncodeAnim(t *testing.T) {
	const boxW, boxH, n = 40, 30, 6
	data := []byte(animSlowSVG)
	frameDiffStub(t, data, n)
	ctx := context.Background()
	work := t.TempDir()
	frames := make([]*image.NRGBA, n)
	for k := range frames {
		img := rasterizeAnimFrame(ctx, work, data, k, n, fullCrop(), boxW, boxH)
		if img == nil {
			t.Fatalf("frame %d did not render", k)
		}
		frames[k] = img
	}
	for _, tc := range []struct{ forceFull, wire bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		enc, retry := encodeAnimFrames(ctx, data, fullCrop(), boxW, boxH, n, tc.forceFull, tc.wire)
		if enc == nil {
			t.Fatalf("%+v: encodeAnimFrames = nil, retry %d", tc, retry)
		}
		root := frames[0].Pix
		blob, plan := encodeAnim(frames, tc.forceFull, tc.wire)
		if tc.wire {
			root, blob, plan = zlibWire(root, blob, plan)
		}
		if !bytes.Equal(enc.root, root) || !bytes.Equal(enc.blob, blob) || !reflect.DeepEqual(enc.plan, plan) {
			t.Errorf("%+v: streamed encoding differs from encodeAnim", tc)
		}
	}
}
