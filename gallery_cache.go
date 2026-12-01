package main

import (
	"context"
	"crypto/sha1" //nolint:gosec // sha1 only names cache files; not a security use
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"

	_ "image/gif"  // register GIF decoder for image.Decode
	_ "image/jpeg" // register JPEG decoder for image.Decode

	_ "golang.org/x/image/webp" // register WebP decoder for image.Decode
)

// cellPxW/cellPxH estimate a terminal cell's pixel size. kitty rescales the
// transmitted image to the cell box regardless, so these only set how many
// source pixels we keep — sharpness traded against decode cost — not the
// on-screen size.
const (
	cellPxW = 10
	cellPxH = 20
)

var imgCacheDir = filepath.Join(os.TempDir(), "aeye-imgcache")

// cachedPNG returns a path safe to hand to kitty's f=100 (PNG-only) transmit.
// It decodes srcPath (png/jpeg/gif/webp), downscales it to fit cols×rows cells
// (never upscaling), and writes a PNG cached by path+mtime+size+target. kitty
// then decodes a small pre-scaled PNG instead of re-reading the full-resolution
// original on every navigation. Falls back to srcPath on any failure — already
// a PNG that's small enough is returned untouched (no transcode).
func cachedPNG(srcPath string, cols, rows int) string {
	return cachedPNGCtx(context.Background(), srcPath, cols, rows)
}

// pngCacheName is the cache file cachedPNG uses for srcPath at cols×rows cells.
// ok is false when srcPath can't be stat'ed, where cachedPNG returns srcPath.
func pngCacheName(srcPath string, cols, rows int) (out string, ok bool) {
	fi, err := os.Stat(srcPath)
	if err != nil {
		return "", false
	}
	tw, th := cols*cellPxW, rows*cellPxH
	key := fmt.Sprintf("%s|%d|%d|%dx%d", srcPath, fi.ModTime().UnixNano(), fi.Size(), tw, th)
	sum := sha1.Sum([]byte(key)) //nolint:gosec // sha1 only names cache files; not a security use
	return filepath.Join(imgCacheDir, hex.EncodeToString(sum[:])+".png"), true
}

// cacheFailKind classifies why a thumbnail transcode did not yield its cache
// file. Only a decode failure is sticky: it is a fact about the source bytes at
// their stamp (they don't change until the stamp does). Every other failure is
// access or resource exhaustion (EACCES/EMFILE/EIO opening the source, ENOSPC
// writing the file), which is transient and retried after a backoff.
type cacheFailKind int

const (
	cacheOK cacheFailKind = iota
	cacheDecodeFail
	cacheTransientFail
)

// cachedPNGCtx is cachedPNG that gives up once ctx is cancelled — before the
// decode, and again before the scale and encode that follow it — returning srcPath
// like any other failure.
func cachedPNGCtx(ctx context.Context, srcPath string, cols, rows int) string {
	out, _ := cachedPNGCtxKind(ctx, srcPath, cols, rows)
	return out
}

// cachedPNGCtxKind is cachedPNGCtx with the failure classified: cacheOK when the
// returned path is the cache file, else why it fell back to srcPath. A cancelled
// ctx is cacheOK — the caller drops it instead of recording a failure.
func cachedPNGCtxKind(ctx context.Context, srcPath string, cols, rows int) (string, cacheFailKind) {
	out, ok := pngCacheName(srcPath, cols, rows)
	if !ok {
		return srcPath, cacheTransientFail
	}
	if _, err := os.Stat(out); err == nil {
		return out, cacheOK
	}
	if ctx.Err() != nil {
		return srcPath, cacheOK
	}

	f, err := os.Open(srcPath) //nolint:gosec // path is the user's own image file
	if err != nil {
		return srcPath, cacheTransientFail // access failure, not a fact about the bytes
	}
	defer f.Close() //nolint:errcheck // read-only file; close error is irrelevant
	src, _, err := image.Decode(ctxReader{ctx, f})
	if err != nil {
		return srcPath, cacheDecodeFail
	}
	if ctx.Err() != nil {
		return srcPath, cacheOK
	}

	b := src.Bounds()
	scale := min(float64(cols*cellPxW)/float64(b.Dx()), float64(rows*cellPxH)/float64(b.Dy()))
	if scale >= 1 {
		// Small enough to send as-is, but still write a viewer-owned copy rather
		// than returning srcPath: kitty fetches the transmit path asynchronously
		// (t=f), so handing it the live manifest path races a hook deleting or
		// re-rendering that file (a d2 prune, GC, or an edited diagram) before the
		// fetch lands — which paints an empty cell. The cache dir is ours; the
		// capture hooks never sweep it.
		return cachedPNGWrite(out, src, srcPath)
	}

	dst := image.NewRGBA(image.Rect(0, 0, int(float64(b.Dx())*scale), int(float64(b.Dy())*scale)))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	if ctx.Err() != nil {
		return srcPath, cacheOK
	}
	return cachedPNGWrite(out, dst, srcPath)
}

// cachedPNGWrite writes img to out and classifies a miss: a write that did not
// land is transient, not a fact about the source.
func cachedPNGWrite(out string, img image.Image, fallback string) (string, cacheFailKind) {
	if got := writePNG(out, img, fallback); got == out {
		return out, cacheOK
	}
	return fallback, cacheTransientFail
}

// fastPNG trades file size for encode speed — used for the interactive zoom
// scratch, where a new PNG is produced on every pan/zoom keystroke.
var fastPNG = png.Encoder{CompressionLevel: png.BestSpeed}

// writePNG encodes img to out atomically (temp file + rename) and returns out,
// or fallback if the cache can't be written.
func writePNG(out string, img image.Image, fallback string) string {
	return writePNGEnc(out, img, fallback, png.Encode)
}

// writePNGEnc is writePNG with a caller-chosen encoder (default vs fast).
func writePNGEnc(out string, img image.Image, fallback string, encode func(io.Writer, image.Image) error) string {
	if err := os.MkdirAll(imgCacheDir, 0o755); err != nil { //nolint:gosec // cache dir holds user-viewable images, not secrets
		return fallback
	}
	tmp, err := os.CreateTemp(imgCacheDir, "tmp-*.png")
	if err != nil {
		return fallback
	}
	if err := encode(tmp, img); err != nil {
		tmp.Close()           //nolint:errcheck,gosec // already failing; the write error wins
		os.Remove(tmp.Name()) //nolint:errcheck,gosec // best-effort temp cleanup
		return fallback
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name()) //nolint:errcheck,gosec // best-effort temp cleanup
		return fallback
	}
	if err := os.Rename(tmp.Name(), out); err != nil { //nolint:gosec // out is a cache path this package derived, the tmp sibling is ours
		os.Remove(tmp.Name()) //nolint:errcheck,gosec // best-effort temp cleanup
		return fallback
	}
	return out
}

// writeRaw dumps an RGBA image's pixels to out with no encoding, via a temp file
// renamed into place so a reader never sees a partial frame. Returns "" on any
// failure, leaving the caller to fall back to an encoded write.
//
// Skipping the PNG encode measured 2.5x faster per frame. img.Pix is premultiplied
// and dumped as is, so the bytes are valid kitty f=32 (straight alpha) only for an
// opaque frame: use writeRawStraight for frames that may be translucent.
func writeRaw(out string, img *image.RGBA) string {
	if img.Stride != img.Bounds().Dx()*4 {
		return "" // a sub-image view; not tightly packed, so not safe to dump
	}
	return writePix(out, img.Pix)
}

// writeRawStraight is writeRaw for kitty's f=32, which reads straight (non
// premultiplied) alpha while image.RGBA is premultiplied. A fully opaque frame is
// identical in both and written as is, with no allocation; otherwise it is
// un-premultiplied first.
func writeRawStraight(out string, img *image.RGBA) string {
	if img.Stride != img.Bounds().Dx()*4 {
		return "" // a sub-image view; not tightly packed, so not safe to dump
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0xff {
			return writePix(out, straightAlpha(img).Pix)
		}
	}
	return writePix(out, img.Pix)
}

// writePix writes pix to out via a temp file renamed into place, so a reader
// never sees a partial file. Returns "" on any failure.
func writePix(out string, pix []byte) string {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { //nolint:gosec // cache dir holds user-viewable images, not secrets
		return ""
	}
	// Prefix with the target's name so an orphan from a crash is matched by
	// the animation cache's eviction glob and cleaned by the next render.
	tmp, err := os.CreateTemp(filepath.Dir(out), filepath.Base(out)+".*")
	if err != nil {
		return ""
	}
	if _, err := tmp.Write(pix); err != nil {
		tmp.Close()           //nolint:errcheck,gosec // already failing; the write error wins
		os.Remove(tmp.Name()) //nolint:errcheck,gosec // best-effort temp cleanup
		return ""
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name()) //nolint:errcheck,gosec // best-effort temp cleanup
		return ""
	}
	if err := os.Rename(tmp.Name(), out); err != nil { //nolint:gosec // out is a cache path this package derived, the tmp sibling is ours
		os.Remove(tmp.Name()) //nolint:errcheck,gosec // best-effort temp cleanup
		return ""
	}
	return out
}
