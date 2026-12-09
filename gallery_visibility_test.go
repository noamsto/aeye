package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/noamsto/themestate"
)

// TestParsePaneVisible pins the gate tmux actually applies to DCS passthrough:
// tty_write skips clients whose current window isn't the pane's, and
// window_pane_visible hides every non-active pane of a zoomed window. Pane
// focus is not part of it — #133 first blamed focus, scoping the bug too narrowly.
func TestParsePaneVisible(t *testing.T) {
	tests := []struct {
		name          string
		out           string
		controlClient bool
		want          bool
	}{
		{"active pane, attached current window", "1 1 0 1", false, true},
		{"inactive pane, attached current window", "1 1 0 0", false, true},
		{"ordinary client on another window", "0 1 0 1", false, false},
		{"relayed/control-mode client on another window", "0 1 0 1", true, true},
		{"current window of a detached session", "1 0 0 1", false, false},
		{"detached session even with controlClient", "0 0 0 1", true, false},
		{"zoomed window, another pane holds the zoom", "1 1 1 0", false, false},
		{"zoomed other pane with controlClient", "0 1 1 0", true, false},
		{"zoomed window, we hold the zoom", "1 1 1 1", false, true},
		{"zoomed self pane with controlClient", "0 1 1 1", true, true},
		{"unparseable output falls back to visible", "no tmux here", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parsePaneVisible(tt.out, tt.controlClient); got != tt.want {
				t.Fatalf("parsePaneVisible(%q, %v) = %v, want %v", tt.out, tt.controlClient, got, tt.want)
			}
		})
	}
}

func TestParseTickProbe(t *testing.T) {
	tests := []struct {
		name        string
		out         string
		wantVisible bool
		wantRelayed bool
	}{
		{
			name:        "relay-only on another window",
			out:         "0 1 0 1\n1 xterm-kitty\n",
			wantVisible: true,
			wantRelayed: true,
		},
		{
			name:        "mixed interactive and control on another window",
			out:         "0 1 0 1\n0 xterm-kitty\n1 xterm-kitty\n",
			wantVisible: true,
			wantRelayed: false,
		},
		{
			name:        "ordinary-only on another window",
			out:         "0 1 0 1\n0 xterm-kitty\n",
			wantVisible: false,
			wantRelayed: false,
		},
		{
			name:        "detached session",
			out:         "1 0 0 1\n",
			wantVisible: false,
			wantRelayed: false,
		},
		{
			name:        "detached session even with control client",
			out:         "0 0 0 1\n1 xterm-kitty\n",
			wantVisible: false,
			wantRelayed: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotVisible, gotRelayed := parseTickProbe(tt.out)
			if gotVisible != tt.wantVisible || gotRelayed != tt.wantRelayed {
				t.Fatalf("parseTickProbe(%q) = (%v, %v), want (%v, %v)", tt.out, gotVisible, gotRelayed, tt.wantVisible, tt.wantRelayed)
			}
		})
	}
}

func TestTmuxPaneVisibleAndTickProbe(t *testing.T) {
	resetCache := func() {
		selfPaneCache.mu.Lock()
		selfPaneCache.tmux = ""
		selfPaneCache.tty = ""
		selfPaneCache.id = ""
		selfPaneCache.mu.Unlock()
	}

	origTTYFn := selfTTYFn
	selfTTYFn = func() string { return "/dev/pts/42" }
	resetCache()
	t.Cleanup(func() {
		selfTTYFn = origTTYFn
		resetCache()
	})

	t.Setenv("TMUX", "/tmp/fake,1,0")

	tests := []struct {
		name        string
		displayOut  string
		clientsOut  string
		wantVisible bool
		wantRelayed bool
	}{
		{
			name:        "control-mode client on another window",
			displayOut:  "0 1 0 1",
			clientsOut:  "1 xterm-kitty",
			wantVisible: true,
			wantRelayed: true,
		},
		{
			name:        "mixed interactive and control-mode clients on another window",
			displayOut:  "0 1 0 1",
			clientsOut:  "0 xterm-kitty\n1 xterm-kitty",
			wantVisible: true,
			wantRelayed: false,
		},
		{
			name:        "ordinary client on another window",
			displayOut:  "0 1 0 1",
			clientsOut:  "0 xterm-kitty",
			wantVisible: false,
			wantRelayed: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			binDir := t.TempDir()
			fakeTmux := filepath.Join(binDir, "tmux")
			script := fmt.Sprintf(`#!/bin/sh
case "$1" in
list-panes)
	printf '%%s\n' '/dev/pts/42 %%7 0'
	;;
display-message)
	[ "$2" = "-p" ] && [ "$3" = "-t" ] && [ "$4" = "%%7" ] || exit 1
	cat <<'EOF'
%s
EOF
	for a in "$@"; do
		if [ "$a" = ";" ]; then
			cat <<'EOF'
%s
EOF
			break
		fi
	done
	;;
*)
	exit 1
	;;
esac
`, tt.displayOut, tt.clientsOut)
			if err := os.WriteFile(fakeTmux, []byte(script), 0o755); err != nil { //nolint:gosec // executable test stub in t.TempDir()
				t.Fatalf("write fake tmux: %v", err)
			}
			t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

			if got := tmuxPaneVisible(); got != tt.wantVisible {
				t.Errorf("tmuxPaneVisible() = %v, want %v", got, tt.wantVisible)
			}
			gotVisible, gotRelayed := tmuxTickProbe()
			if gotVisible != tt.wantVisible || gotRelayed != tt.wantRelayed {
				t.Errorf("tmuxTickProbe() = (%v, %v), want (%v, %v)", gotVisible, gotRelayed, tt.wantVisible, tt.wantRelayed)
			}
		})
	}
}

// TestTickRestoresStoreWhenWindowBecomesVisible is the #133 regression: every
// store issued while the pane's window was hidden was dropped by tmux, and a
// window switch replays the pane from tmux's screen buffer without waking
// bubbletea. Unless the tick notices the edge, the placeholder cells reference
// image ids that never landed and the carousel stays blank.
func TestTickRestoresStoreWhenWindowBecomesVisible(t *testing.T) {
	m, collect := newVisibilityModel(t)
	m.visible = false
	stubPaneVisible(t, true)

	m.Update(galleryTickMsg{})
	out := collect()

	// Both layers must come back: the preview alone is what a keypress already
	// recovers (vectorReadyMsg re-stores only previewID), and that partial
	// recovery is the exact symptom — preview fills, filmstrip stays blank.
	for _, want := range [][]byte{
		[]byte(fmt.Sprintf("\x1b_Gi=%d,a=T", m.previewID())),
		[]byte(fmt.Sprintf("\x1b_Gi=%d,a=T", m.stripID(0))),
	} {
		if !bytes.Contains(out, want) {
			t.Fatalf("no re-store of %q on the hidden->visible edge; got %q", want, out)
		}
	}
}

// TestTickRestoresStoreAfterPriorTransmit guards the #218 interaction: the
// no-op transmit guard must not swallow the hidden→visible re-store. tmux
// dropped those stores while the window was off screen, so the edge forces a
// re-transmit even though the model state (and signature) is unchanged.
func TestTickRestoresStoreAfterPriorTransmit(t *testing.T) {
	m, collect := newVisibilityModel(t)
	m.transmitView() // arm the signature guard with a successful store
	m.visible = false
	stubPaneVisible(t, true)

	m.Update(galleryTickMsg{})
	out := collect()

	// The arming transmit wrote the preview store once; the edge must write it
	// again despite the unchanged signature.
	want := []byte(fmt.Sprintf("\x1b_Gi=%d,a=T", m.previewID()))
	if n := bytes.Count(out, want); n != 2 {
		t.Fatalf("preview store written %d times (arming transmit + edge re-store), want 2; got %q", n, out)
	}
}

// TestTickDoesNotRestoreWhileVisible guards the polling cost: the edge fires
// once, not on every 1.5s tick.
func TestTickDoesNotRestoreWhileVisible(t *testing.T) {
	m, collect := newVisibilityModel(t)
	m.visible = true
	stubPaneVisible(t, true)

	m.Update(galleryTickMsg{})

	if out := collect(); bytes.Contains(out, []byte("a=T")) {
		t.Fatalf("steady-state tick re-stored images; got %q", out)
	}
}

// TestTickArmsEdgeWhenWindowGoesHidden: without recording the way out, there is
// no edge to detect on the way back in.
func TestTickArmsEdgeWhenWindowGoesHidden(t *testing.T) {
	m, collect := newVisibilityModel(t)
	m.visible = true
	stubPaneVisible(t, false)

	next, _ := m.Update(galleryTickMsg{})

	if next.(galleryModel).visible {
		t.Fatal("tick did not record the window going hidden; the way back can't re-store")
	}
	if out := collect(); bytes.Contains(out, []byte("a=T")) {
		t.Fatalf("stored into a hidden window; got %q", out)
	}
}

// TestFocusMsgRestoresStore covers the fast path: waiting up to a full tick to
// repaint a window the user just switched to is visible lag.
func TestFocusMsgRestoresStore(t *testing.T) {
	m, collect := newVisibilityModel(t)
	m.visible = false

	m.Update(tea.FocusMsg{})

	want := []byte(fmt.Sprintf("\x1b_Gi=%d,a=T", m.previewID()))
	if out := collect(); !bytes.Contains(out, want) {
		t.Fatalf("FocusMsg did not re-store the image store; got %q", out)
	}
}

// TestViewEnablesFocusReporting: bubbletea v2 carries this on the View, not as
// a NewProgram option. Off, tmux never sends FocusMsg and the fast path is dead.
func TestViewEnablesFocusReporting(t *testing.T) {
	var m galleryModel
	if !m.View().ReportFocus {
		t.Fatal("View.ReportFocus is false; FocusMsg will never arrive")
	}
}

// newVisibilityModel returns a kitty-backed model wired to a pipe tty and a
// hermetic one-image manifest, plus a collector that closes the write end and
// returns every byte the model emitted. theme/mtime are pre-seeded so the
// tick's own theme and manifest checks stay no-ops and can't transmit.
func newVisibilityModel(t *testing.T) (galleryModel, func() []byte) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AEYE_DIR", dir)
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o755); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}
	const pane = "7"
	entry := fmt.Sprintf("{\"type\":\"image\",\"path\":%q}\n", writeTestPNG(t))
	if err := os.WriteFile(manifestPath(pane), []byte(entry), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
		t.Fatal(err)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() }) //nolint:errcheck,gosec // test cleanup
	got := make(chan []byte, 1)
	go func() { b, _ := io.ReadAll(r); got <- b }()

	theme := themestate.Detect()
	m := galleryModel{
		pane:    pane,
		backend: backendKitty,
		tty:     w,
		images:  loadManifest(pane, theme),
		theme:   theme,
		mtime:   manifestMtime(pane),
		ready:   true,
		width:   100,
		height:  40,
	}
	m.l = computeLayout(m.width, m.height)
	warmThumbs(&m)
	if len(m.images) != 1 {
		t.Fatalf("fixture manifest did not load: %d images", len(m.images))
	}
	return m, func() []byte { w.Close(); return <-got } //nolint:errcheck,gosec // test: closes the pipe writer to signal EOF
}

func stubPaneVisible(t *testing.T, visible bool) {
	t.Helper()
	prev := paneVisible
	paneVisible = func() bool { return visible }
	t.Cleanup(func() { paneVisible = prev })
}

// collectMsgs runs cmd and any batched children, returning every message.
func collectMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, collectMsgs(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// TestRestoreRoutesKeepSharpD2 is the #325 regression: restoreView re-stores the
// bitmap over any sharp resvg frame, so every route that calls it on a d2 entry
// must also re-kick the vector render or the frame stays soft until the next key.
func TestRestoreRoutesKeepSharpD2(t *testing.T) {
	for _, tt := range []struct {
		name string
		msg  tea.Msg
	}{
		{"FocusMsg", tea.FocusMsg{}},
		{"settleMsg", settleMsg{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			script := filepath.Join(dir, "resvg")
			// Stand-in rasterizer: copies a fixture PNG to the output path (last arg).
			body := fmt.Sprintf("#!/bin/sh\nfor a; do out=$a; done\ncp %q \"$out\"\n", writeTestPNG(t))
			if err := os.WriteFile(script, []byte(body), 0o755); err != nil { //nolint:gosec // test fixture in a temp dir
				t.Fatal(err)
			}
			t.Setenv("AEYE_RESVG", script)
			svg := filepath.Join(dir, "d.svg")
			if err := os.WriteFile(svg, []byte(`<svg viewBox="0 0 10 10"/>`), 0o644); err != nil { //nolint:gosec // test fixture in a temp dir
				t.Fatal(err)
			}

			m, _ := newVisibilityModel(t)
			m.images[0].Vector = svg

			_, cmd := m.Update(tt.msg)

			for _, got := range collectMsgs(cmd) {
				if _, ok := got.(vectorReadyMsg); ok {
					return
				}
			}
			t.Fatalf("%s on a d2 entry issued no vector render cmd; sharp frame stays replaced by the bitmap", tt.name)
		})
	}
}
