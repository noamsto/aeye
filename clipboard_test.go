package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMimeForPath(t *testing.T) {
	for _, c := range []struct{ path, want string }{
		{"/x/diagram.png", "image/png"},
		{"/x/shot.PNG", "image/png"},
		{"/x/photo.jpg", "image/jpeg"},
		{"/x/photo.jpeg", "image/jpeg"},
		{"/x/anim.gif", "image/gif"},
		{"/x/pic.webp", "image/webp"},
		{"/x/vec.svg", "image/svg+xml"},
		{"/x/noext", "image/png"},
	} {
		if got := mimeForPath(c.path); got != c.want {
			t.Errorf("mimeForPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

func TestMacClipboardCmd(t *testing.T) {
	t.Run("reads raster formats as pasteboard image data", func(t *testing.T) {
		name, args := macClipboardCmd("/x/diagram.png", "image/png")
		want := `set the clipboard to (read (POSIX file "/x/diagram.png") as «class PNGf»)`
		if name != "osascript" || len(args) != 2 || args[0] != "-e" || args[1] != want {
			t.Fatalf("got (%q, %v)", name, args)
		}
	})
	t.Run("falls back to a file reference for classless formats", func(t *testing.T) {
		_, args := macClipboardCmd("/x/vec.svg", "image/svg+xml")
		want := `set the clipboard to POSIX file "/x/vec.svg"`
		if args[1] != want {
			t.Fatalf("got %q, want %q", args[1], want)
		}
	})
	t.Run("escapes quotes and backslashes in the path", func(t *testing.T) {
		_, args := macClipboardCmd(`/x/a "b"\c.png`, "image/png")
		if !strings.Contains(args[1], `"/x/a \"b\"\\c.png"`) {
			t.Fatalf("path not escaped: %q", args[1])
		}
	})
}

func TestMacPasteboardClass(t *testing.T) {
	for _, c := range []struct {
		mime, want string
		ok         bool
	}{
		{"image/png", "«class PNGf»", true},
		{"image/jpeg", "«class JPEG»", true},
		{"image/gif", "«class GIFf»", true},
		{"image/tiff", "«class TIFF»", true},
		{"image/svg+xml", "", false},
		{"image/webp", "", false},
	} {
		got, ok := macPasteboardClass(c.mime)
		if got != c.want || ok != c.ok {
			t.Errorf("macPasteboardClass(%q) = (%q, %v), want (%q, %v)", c.mime, got, ok, c.want, c.ok)
		}
	}
}

func TestClipboardToolPrefersWaylandWhenDisplaySet(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if _, ok := lookPath("wl-copy"); !ok {
		t.Skip("wl-copy not on PATH")
	}
	name, args := clipboardTool("image/png")
	if name != "wl-copy" {
		t.Fatalf("with WAYLAND_DISPLAY set and wl-copy present, want wl-copy, got %q", name)
	}
	if len(args) < 2 || args[len(args)-1] != "image/png" {
		t.Errorf("expected the mime to be passed through, got %v", args)
	}
}

func TestOSC52Text(t *testing.T) {
	t.Setenv("TMUX", "")
	want := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte("/x/a.png")) + "\x1b\\"
	if got := osc52Text("/x/a.png"); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	wantT := "\x1bPtmux;\x1b\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte("/x/a.png")) + "\x1b\x1b\\\x1b\\"
	if got := osc52Text("/x/a.png"); got != wantT {
		t.Fatalf("tmux: got %q, want %q", got, wantT)
	}
}

func TestOSC5522ImageChunks(t *testing.T) {
	t.Setenv("TMUX", "")
	data := make([]byte, kittyClipChunk+10)
	for i := range data {
		data[i] = byte(i)
	}
	m64 := base64.StdEncoding.EncodeToString([]byte("image/png"))
	want := "\x1b]5522;type=write\x1b\\" +
		"\x1b]5522;type=wdata:mime=" + m64 + ";" + base64.StdEncoding.EncodeToString(data[:kittyClipChunk]) + "\x1b\\" +
		"\x1b]5522;type=wdata:mime=" + m64 + ";" + base64.StdEncoding.EncodeToString(data[kittyClipChunk:]) + "\x1b\\" +
		"\x1b]5522;type=wdata\x1b\\"
	if got := osc5522Image("image/png", data); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
	got := osc5522Image("image/png", []byte("x"))
	if !strings.HasPrefix(got, "\x1bPtmux;\x1b\x1b]5522;type=write\x1b\x1b\\\x1b\\") || strings.Count(got, "\x1bPtmux;") != 3 {
		t.Fatalf("tmux wrapping wrong: %q", got)
	}
}

func TestCopyRemoteUsesTerminalEscapes(t *testing.T) {
	t.Setenv("TMUX", "")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.png")
	if err := os.WriteFile(path, []byte("PNGDATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := clientRemote
	clientRemote = func() bool { return true }
	t.Cleanup(func() { clientRemote = old })

	var buf bytes.Buffer
	kind, err := copyImageToClipboard(path, "xterm-kitty", &buf)
	if err != nil || kind != copyRemoteImage || kind.status() != "Copied image" {
		t.Fatalf("kitty: kind=%v err=%v", kind, err)
	}
	if want := osc5522Image("image/png", []byte("PNGDATA")); buf.String() != want {
		t.Fatalf("kitty bytes %q, want %q", buf.String(), want)
	}

	buf.Reset()
	kind, err = copyImageToClipboard(path, "xterm-256color", &buf)
	if err != nil || kind != copyRemotePath || kind.status() != "Copied path — terminal can't take images" {
		t.Fatalf("other: kind=%v err=%v", kind, err)
	}
	if buf.String() != osc52Text(path) {
		t.Fatalf("osc52 bytes %q", buf.String())
	}

	if _, err := copyImageToClipboard(path, "xterm-kitty", nil); err == nil {
		t.Fatal("nil tty should error")
	}
}

func TestCopyLocalSkipsEscapes(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("darwin drives osascript")
	}
	dir := t.TempDir()
	stub := filepath.Join(dir, "wl-copy")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil { //nolint:gosec // test stub
		t.Fatal(err)
	}
	img := filepath.Join(dir, "a.png")
	if err := os.WriteFile(img, []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	old := clientRemote
	clientRemote = func() bool { return false }
	t.Cleanup(func() { clientRemote = old })

	var buf bytes.Buffer
	kind, err := copyImageToClipboard(img, "xterm-kitty", &buf)
	if err != nil || kind != copyLocal || buf.Len() != 0 {
		t.Fatalf("local: kind=%v err=%v wrote=%q", kind, err, buf.String())
	}
}

func TestHeadlessLocalFallsBackToTerminal(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("darwin always has a pasteboard")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "xclip"), []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // test stub
		t.Fatal(err)
	}
	img := filepath.Join(dir, "a.png")
	if err := os.WriteFile(img, []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMUX", "")
	t.Setenv("PATH", dir)
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	old := clientRemote
	clientRemote = func() bool { return false }
	t.Cleanup(func() { clientRemote = old })

	var buf bytes.Buffer
	kind, err := copyImageToClipboard(img, "xterm-256color", &buf)
	if err != nil || kind != copyRemotePath {
		t.Fatalf("kind=%v err=%v", kind, err)
	}
}

func TestSupportsKittyClipboard(t *testing.T) {
	for term, want := range map[string]bool{"xterm-kitty": true, "xterm-ghostty": false, "xterm-256color": false, "": false} {
		if got := supportsKittyClipboard(term); got != want {
			t.Errorf("supportsKittyClipboard(%q) = %v, want %v", term, got, want)
		}
	}
}

func TestTmuxClientRemote(t *testing.T) {
	for _, c := range []struct {
		name, script string
		fallback     string
		want         bool
	}{
		{"ssh attach", "echo 'SSH_CONNECTION=1.2.3.4 1 5.6.7.8 22'", "", true},
		{"removed var", "echo '-SSH_CONNECTION'", "1.2.3.4 1 5.6.7.8 22", false},
		{"tmux error falls back to env", "exit 1", "1.2.3.4 1 5.6.7.8 22", true},
		{"tmux error, no env", "exit 1", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte("#!/bin/sh\n"+c.script+"\n"), 0o700); err != nil { //nolint:gosec // test stub
				t.Fatal(err)
			}
			t.Setenv("PATH", dir)
			t.Setenv("TMUX", "/tmp/tmux-1/default,1,0")
			t.Setenv("SSH_CONNECTION", c.fallback)
			if got := tmuxClientRemote(); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
	t.Run("outside tmux uses own env", func(t *testing.T) {
		t.Setenv("TMUX", "")
		t.Setenv("SSH_CONNECTION", "x")
		if !tmuxClientRemote() {
			t.Fatal("want remote")
		}
	})
}
