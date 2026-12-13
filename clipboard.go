package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// copyKind says where a copy landed, so the footer can tell the user.
type copyKind int

const (
	copyLocal       copyKind = iota // host clipboard tool / pasteboard
	copyRemoteImage                 // image sent to the viewer's terminal (OSC 5522)
	copyRemotePath                  // path text sent to the viewer's terminal (OSC 52)
)

// status is the footer text for a successful copy.
func (k copyKind) status() string {
	switch k {
	case copyRemoteImage:
		return "Copied image"
	case copyRemotePath:
		return "Copied path — terminal can't take images"
	case copyLocal:
	}
	return "Copied image to clipboard"
}

// copyImageToClipboard puts the image on the clipboard of whoever is looking at
// it. A viewer attached over ssh (or a host with no display to reach) gets it
// through terminal escapes written to tty; otherwise macOS drives the pasteboard
// through osascript, and elsewhere wl-copy on Wayland / xclip on X11 hold the
// selection (both daemonize, so Run returns once the bytes are handed off).
func copyImageToClipboard(path, termname string, tty io.Writer) (copyKind, error) {
	if clientRemote() || !localClipboardReachable() {
		return copyViaTerminal(path, termname, tty)
	}
	if runtime.GOOS == "darwin" {
		name, args := macClipboardCmd(path, mimeForPath(path))
		return copyLocal, exec.Command(name, args...).Run() //nolint:gosec // args are built by the tool, not shell-interpreted
	}
	name, args := clipboardTool(mimeForPath(path))
	if name == "" {
		return copyLocal, errors.New("no clipboard tool found (install wl-clipboard or xclip)")
	}
	f, err := os.Open(path) //nolint:gosec // path is the user's own image file
	if err != nil {
		return copyLocal, err
	}
	defer f.Close()                    //nolint:errcheck // read-only file; close error is irrelevant
	cmd := exec.Command(name, args...) //nolint:gosec // args are built by the tool, not shell-interpreted
	cmd.Stdin = f
	return copyLocal, cmd.Run()
}

// localClipboardReachable reports whether a host clipboard tool can reach a
// clipboard at all: macOS always, elsewhere only with a tool on PATH and a
// display to talk to.
func localClipboardReachable() bool {
	if runtime.GOOS == "darwin" {
		return true
	}
	name, _ := clipboardTool("image/png")
	return name != "" && (os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "")
}

// clientRemote reports whether the viewer sits on another machine. A package var
// so tests can pick a side without a tmux server.
var clientRemote = tmuxClientRemote

// tmuxClientRemote reads the attaching client's locality. tmux-og records
// @og_local_DISPLAY / @og_local_WAYLAND_DISPLAY only for non-ssh clients, so
// either being set means local. Otherwise the session environment's
// SSH_CONNECTION (refreshed by tmux on attach) says remote. With several
// clients attached the last attach wins: a best-effort guess.
func tmuxClientRemote() bool {
	if os.Getenv("TMUX") == "" {
		return os.Getenv("SSH_CONNECTION") != ""
	}
	for _, opt := range []string{"@og_local_DISPLAY", "@og_local_WAYLAND_DISPLAY"} {
		out, err := exec.Command("tmux", "show-option", "-gqv", opt).Output() //nolint:gosec // fixed tmux binary; args are constants
		if err == nil && strings.TrimSpace(string(out)) != "" {
			return false
		}
	}
	out, err := exec.Command("tmux", "show-environment", "SSH_CONNECTION").Output()
	if err != nil {
		return os.Getenv("SSH_CONNECTION") != ""
	}
	return strings.HasPrefix(string(out), "SSH_CONNECTION=") && strings.TrimSpace(string(out)) != "SSH_CONNECTION="
}

// copyViaTerminal hands the image to the viewer's terminal: the kitty clipboard
// protocol (OSC 5522) carries the image itself where the terminal supports it;
// anywhere else OSC 52 carries the file's path as text.
func copyViaTerminal(path, termname string, tty io.Writer) (copyKind, error) {
	if tty == nil {
		return copyLocal, errors.New("no terminal to copy through")
	}
	if supportsKittyClipboard(termname) {
		data, err := os.ReadFile(path) //nolint:gosec // path is the user's own image file
		if err != nil {
			return copyRemoteImage, err
		}
		_, err = io.WriteString(tty, osc5522Image(mimeForPath(path), data))
		return copyRemoteImage, err
	}
	_, err := io.WriteString(tty, osc52Text(path))
	return copyRemotePath, err
}

// supportsKittyClipboard reports whether the outer terminal speaks OSC 5522.
// Only kitty is known to; termname is the client's own (tmux client_termname).
func supportsKittyClipboard(termname string) bool {
	return strings.HasPrefix(termname, "xterm-kitty")
}

// kittyClipChunk is the raw bytes per OSC 5522 data chunk (4096 base64 bytes).
const kittyClipChunk = 3072

// osc5522Image builds the kitty clipboard write: open, one wdata per chunk
// (mime and payload base64), then an empty wdata to commit. Each sequence is
// wrapped for tmux passthrough.
func osc5522Image(mime string, data []byte) string {
	var b strings.Builder
	b.WriteString(tmuxPassthrough("\x1b]5522;type=write\x1b\\"))
	mime64 := base64.StdEncoding.EncodeToString([]byte(mime))
	for len(data) > 0 {
		n := min(len(data), kittyClipChunk)
		b.WriteString(tmuxPassthrough("\x1b]5522;type=wdata:mime=" + mime64 + ";" +
			base64.StdEncoding.EncodeToString(data[:n]) + "\x1b\\"))
		data = data[n:]
	}
	b.WriteString(tmuxPassthrough("\x1b]5522;type=wdata\x1b\\"))
	return b.String()
}

// osc52Text builds the OSC 52 clipboard write for text, wrapped for tmux.
func osc52Text(text string) string {
	return tmuxPassthrough("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x1b\\")
}

// macClipboardCmd builds the osascript invocation that copies the image at path
// onto the macOS pasteboard. Raster formats with a pasteboard class are read as
// image data (so they paste into chats and docs); formats without one (svg,
// webp) fall back to a file reference, which pastes as an attachment.
func macClipboardCmd(path, mime string) (string, []string) {
	var script string
	if class, ok := macPasteboardClass(mime); ok {
		script = fmt.Sprintf("set the clipboard to (read (POSIX file %s) as %s)", asQuote(path), class)
	} else {
		script = fmt.Sprintf("set the clipboard to POSIX file %s", asQuote(path))
	}
	return "osascript", []string{"-e", script}
}

// macPasteboardClass maps an image MIME type to its AppleScript four-char
// pasteboard class, or reports false when the pasteboard has no image type for
// it (svg, webp).
func macPasteboardClass(mime string) (string, bool) {
	switch mime {
	case "image/png":
		return "«class PNGf»", true
	case "image/jpeg":
		return "«class JPEG»", true
	case "image/gif":
		return "«class GIFf»", true
	case "image/tiff":
		return "«class TIFF»", true
	}
	return "", false
}

// asQuote wraps s in an AppleScript string literal, escaping backslashes and
// quotes. AppleScript literals are byte-preserving, so UTF-8 paths pass through
// unharmed (unlike Go's %q, which would emit \u escapes AppleScript can't read).
func asQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// clipboardTool picks the clipboard command and its args for the given image
// MIME type, or returns an empty name when none is on PATH.
func clipboardTool(mime string) (string, []string) {
	wayland := os.Getenv("WAYLAND_DISPLAY") != ""
	_, hasWlCopy := lookPath("wl-copy")
	if wayland && hasWlCopy {
		return "wl-copy", []string{"--type", mime}
	}
	if _, ok := lookPath("xclip"); ok {
		return "xclip", []string{"-selection", "clipboard", "-t", mime}
	}
	if hasWlCopy {
		return "wl-copy", []string{"--type", mime}
	}
	return "", nil
}

func lookPath(name string) (string, bool) {
	p, err := exec.LookPath(name)
	return p, err == nil
}

// mimeForPath maps an image file extension to its clipboard MIME type, defaulting
// to image/png (the format of every diagram and most screenshots aeye shows).
func mimeForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return "image/png"
	}
}
