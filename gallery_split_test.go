package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHostPane(t *testing.T) {
	cases := []struct{ env, key, want string }{
		{"%10", "12448-10", "%10"}, // launcher forwarded the host pane
		{"", "12448-10", ""},       // a server-scoped key is not a tmux target
		{"", "%10", "%10"},         // manual `aeye %10` launch
		{"", "sess-abc", ""},       // off-tmux session key
		{"%3", "%10", "%3"},        // env wins over the key
	}
	for _, c := range cases {
		t.Setenv("AEYE_HOST_PANE", c.env)
		if got := hostPane(c.key); got != c.want {
			t.Errorf("hostPane(%q) with AEYE_HOST_PANE=%q = %q; want %q", c.key, c.env, got, c.want)
		}
	}
}

func TestParseSelfPaneForTTY(t *testing.T) {
	cases := []struct {
		name         string
		out          string
		tty          string
		wantID       string
		wantFloating bool
		wantOK       bool
	}{
		{"matching floating", "/dev/pts/3 %5 1\n", "/dev/pts/3", "%5", true, true},
		{"matching non-floating", "/dev/pts/3 %5 0\n", "/dev/pts/3", "%5", false, true},
		{"old tmux trailing space", "/dev/pts/3 %5 \n", "/dev/pts/3", "%5", false, true},
		{"old tmux no trailing space", "/dev/pts/3 %5\n", "/dev/pts/3", "%5", false, true},
		{"exact tty match not prefix", "/dev/pts/30 %9 1\n/dev/pts/3 %5 0\n", "/dev/pts/3", "%5", false, true},
		{"no matching tty", "/dev/pts/30 %9 1\n/dev/pts/4 %6 0\n", "/dev/pts/3", "", false, false},
		{"empty tty", "/dev/pts/3 %5 1\n", "", "", false, false},
		{"bare percent pane id", "/dev/pts/3 % 0\n", "/dev/pts/3", "", false, false},
		{"non-percent pane id", "/dev/pts/3 5 0\n", "/dev/pts/3", "", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id, floating, ok := parseSelfPaneForTTY(c.out, c.tty)
			if id != c.wantID || floating != c.wantFloating || ok != c.wantOK {
				t.Errorf("parseSelfPaneForTTY(%q, %q) = (%q,%v,%v); want (%q,%v,%v)",
					c.out, c.tty, id, floating, ok, c.wantID, c.wantFloating, c.wantOK)
			}
		})
	}
}

func TestFlipAxis(t *testing.T) {
	cases := []struct{ cur, wantNext, wantFlag string }{
		{"side", "bottom", "-v"},
		{"bottom", "side", "-h"},
		{"", "bottom", "-v"}, // unset defaults to a side layout, so it flips to bottom
		{"garbage", "bottom", "-v"},
	}
	for _, c := range cases {
		next, flag := flipAxis(c.cur)
		if next != c.wantNext || flag != c.wantFlag {
			t.Errorf("flipAxis(%q) = (%q,%q); want (%q,%q)", c.cur, next, flag, c.wantNext, c.wantFlag)
		}
	}
}

type scratchTmux struct {
	sock string
	env  []string
}

func newScratchTmux(t *testing.T) *scratchTmux {
	t.Helper()
	tmuxTmpDir, err := os.MkdirTemp("", "aeye-tmux-*")
	if err != nil {
		t.Fatalf("os.MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmuxTmpDir) })

	var env []string
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == "TMUX" || k == "TMUX_PANE" || k == "TMUX_TMPDIR" || strings.HasPrefix(k, "AEYE_") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "TMUX_TMPDIR="+tmuxTmpDir)

	s := &scratchTmux{
		sock: fmt.Sprintf("aeye-split-%d-%d", os.Getpid(), time.Now().UnixNano()),
		env:  env,
	}
	// Registered after RemoveAll so LIFO cleanup kills the server before removing tmuxTmpDir.
	t.Cleanup(func() { _, _ = s.run("kill-server") })
	return s
}

func (s *scratchTmux) run(args ...string) (string, error) {
	fullArgs := append([]string{"-L", s.sock}, args...)
	cmd := exec.Command("tmux", fullArgs...) //nolint:gosec // test helper invokes tmux on a private scratch socket
	cmd.Env = s.env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return string(out), fmt.Errorf("tmux %v: %w: %s", args, err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func (s *scratchTmux) mustRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := s.run(args...)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return out
}

func (s *scratchTmux) display(t *testing.T, target, format string) string {
	t.Helper()
	return strings.TrimSpace(s.mustRun(t, "display-message", "-p", "-t", target, format))
}

func (s *scratchTmux) paneOption(t *testing.T, target, opt string) string {
	t.Helper()
	return strings.TrimSpace(s.mustRun(t, "show-options", "-p", "-t", target, "-qv", opt))
}

func (s *scratchTmux) waitReady(t *testing.T, pane string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if capOut, err := s.run("capture-pane", "-p", "-t", pane); err == nil && strings.Contains(capOut, "No images yet") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	capOut, _ := s.run("capture-pane", "-p", "-t", pane)
	t.Fatalf("aeye in %s did not become ready within 5s; capture:\n%s", pane, capOut)
}

func TestToggleSplitAxisIgnoresStaleTMUXPane(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}

	bin := filepath.Join(t.TempDir(), "aeye")
	buildCmd := exec.Command("go", "build", "-o", bin, ".") //nolint:gosec // builds local package into test temp dir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	t.Run("stale_tmux_pane_moves_self_not_other", func(t *testing.T) {
		tm := newScratchTmux(t)
		tm.mustRun(t, "-f", "/dev/null", "new-session", "-d", "-s", "s", "-n", "winA", "-x", "120", "-y", "40", "sleep 60")

		winAPaneA := strings.Fields(tm.display(t, "s:winA", "#{window_id} #{pane_id}"))
		if len(winAPaneA) != 2 {
			t.Fatalf("unexpected winA display output: %v", winAPaneA)
		}
		winA, paneA := winAPaneA[0], winAPaneA[1]
		tm.mustRun(t, "set-option", "-p", "-t", paneA, "@claude_img_axis", "bottom")

		winBPaneB := strings.Fields(tm.mustRun(t, "new-window", "-d", "-t", "s", "-n", "winB", "-P", "-F", "#{window_id} #{pane_id}", "sleep 60"))
		if len(winBPaneB) != 2 {
			t.Fatalf("unexpected winB output: %v", winBPaneB)
		}
		winB, paneB := winBPaneB[0], winBPaneB[1]

		aeyeDir := t.TempDir()
		paneG := strings.TrimSpace(tm.mustRun(t,
			"split-window", "-h", "-t", paneB, "-P", "-F", "#{pane_id}",
			"env", "TERM=xterm-256color", "AEYE_DIR="+aeyeDir, "AEYE_HOST_PANE="+paneB, "TMUX_PANE="+paneA, bin, paneB,
		))

		tm.waitReady(t, paneG)

		paneBTopInit := tm.display(t, paneB, "#{pane_top}")
		paneGTopInit := tm.display(t, paneG, "#{pane_top}")
		if paneBTopInit != paneGTopInit {
			t.Fatalf("expected horizontal split with equal pane_top; paneB=%s paneG=%s", paneBTopInit, paneGTopInit)
		}

		tm.mustRun(t, "send-keys", "-t", paneG, "s")

		flipped := false
		flipDeadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(flipDeadline) {
			if curWinA := tm.display(t, paneA, "#{window_id}"); curWinA != winA {
				t.Fatalf("stale TMUX_PANE bug: paneA (%s) moved from %s into %s (winB=%s)", paneA, winA, curWinA, winB)
			}
			axisG := tm.paneOption(t, paneG, "@claude_img_axis")
			topB := tm.display(t, paneB, "#{pane_top}")
			topG := tm.display(t, paneG, "#{pane_top}")
			if axisG == "bottom" && topG != topB {
				flipped = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !flipped {
			t.Fatalf("paneG (%s) did not flip to bottom within 3s: axis=%q paneG.top=%s paneB.top=%s",
				paneG, tm.paneOption(t, paneG, "@claude_img_axis"), tm.display(t, paneG, "#{pane_top}"), tm.display(t, paneB, "#{pane_top}"))
		}

		if gotWinA := tm.display(t, paneA, "#{window_id}"); gotWinA != winA {
			t.Errorf("paneA window_id = %q; want %q", gotWinA, winA)
		}
		if gotAxisA := tm.paneOption(t, paneA, "@claude_img_axis"); gotAxisA != "bottom" {
			t.Errorf("paneA @claude_img_axis = %q; want %q", gotAxisA, "bottom")
		}
		if gotWinG := tm.display(t, paneG, "#{window_id}"); gotWinG != winB {
			t.Errorf("paneG window_id = %q; want %q", gotWinG, winB)
		}
		if topG, topB := tm.display(t, paneG, "#{pane_top}"), tm.display(t, paneB, "#{pane_top}"); topG == topB {
			t.Errorf("paneG pane_top (%s) should differ from paneB pane_top (%s)", topG, topB)
		}
		if gotAxisG := tm.paneOption(t, paneG, "@claude_img_axis"); gotAxisG != "bottom" {
			t.Errorf("paneG @claude_img_axis = %q; want %q", gotAxisG, "bottom")
		}
	})

	t.Run("self_equals_host_is_noop", func(t *testing.T) {
		tm := newScratchTmux(t)
		tm.mustRun(t, "-f", "/dev/null", "new-session", "-d", "-s", "s", "-n", "winA", "-x", "120", "-y", "40", "sleep 60")
		tm.mustRun(t, "set-option", "-g", "remain-on-exit", "on")

		winAPaneA := strings.Fields(tm.display(t, "s:winA", "#{window_id} #{pane_id}"))
		if len(winAPaneA) != 2 {
			t.Fatalf("unexpected winA display output: %v", winAPaneA)
		}
		winA, paneA := winAPaneA[0], winAPaneA[1]

		winBPaneB := strings.Fields(tm.mustRun(t, "new-window", "-d", "-t", "s", "-n", "winB", "-P", "-F", "#{window_id} #{pane_id}", "sleep 60"))
		if len(winBPaneB) != 2 {
			t.Fatalf("unexpected winB output: %v", winBPaneB)
		}
		_, paneB := winBPaneB[0], winBPaneB[1]

		aeyeDir := t.TempDir()
		paneG := strings.TrimSpace(tm.mustRun(t,
			"split-window", "-h", "-t", paneB, "-P", "-F", "#{pane_id}",
			"sh", "-c", `exec env TERM=xterm-256color AEYE_DIR="$1" AEYE_HOST_PANE="$TMUX_PANE" TMUX_PANE="$2" "$3" "$4"`,
			"_", aeyeDir, paneA, bin, paneB,
		))

		tm.waitReady(t, paneG)

		tm.mustRun(t, "send-keys", "-t", paneG, "s")
		tm.mustRun(t, "send-keys", "-t", paneG, "q")

		dead := false
		exitDeadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(exitDeadline) {
			if tm.display(t, paneG, "#{pane_dead}") == "1" {
				dead = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !dead {
			t.Fatalf("paneG (%s) did not exit after 'q' within 5s", paneG)
		}

		if gotWinA := tm.display(t, paneA, "#{window_id}"); gotWinA != winA {
			t.Errorf("paneA (%s) window_id = %q; want %q (self==host moved paneA!)", paneA, gotWinA, winA)
		}
		if gotAxisG := tm.paneOption(t, paneG, "@claude_img_axis"); gotAxisG != "" {
			t.Errorf("paneG @claude_img_axis = %q; want empty", gotAxisG)
		}
	})
}

type tmuxHelperResult struct {
	SelfID      string
	Axis        string
	Width       int
	Height      int
	Visible     bool
	TickVisible bool
	TickRelayed bool
	TermName    string
	RelayTerm   string
	Relayed     bool
	CellW       int
	CellH       int
	CellOK      bool
}

func TestTmuxSelfPaneHelper(t *testing.T) {
	if os.Getenv("AEYE_TMUX_HELPER") != "1" {
		return
	}
	w, h := tmuxPaneSize()
	tickVis, tickRelayed := tmuxTickProbe()
	relayTerm, relayed := tmuxRelayTermName()
	cellW, cellH, cellOK := tmuxRelayCellPx()
	res := tmuxHelperResult{
		SelfID:      selfPaneID(),
		Axis:        tmuxPaneAxis(),
		Width:       w,
		Height:      h,
		Visible:     tmuxPaneVisible(),
		TickVisible: tickVis,
		TickRelayed: tickRelayed,
		TermName:    termName(),
		RelayTerm:   relayTerm,
		Relayed:     relayed,
		CellW:       cellW,
		CellH:       cellH,
		CellOK:      cellOK,
	}
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	outPath := os.Getenv("AEYE_TMUX_HELPER_OUT")
	if err := os.WriteFile(outPath, data, 0o600); err != nil { //nolint:gosec // test helper output path supplied via env
		t.Fatalf("os.WriteFile(%q): %v", outPath, err)
	}
}

func TestTmuxHelpersIgnoreStaleTMUXPane(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}

	tm := newScratchTmux(t)
	paneA := strings.TrimSpace(tm.mustRun(t, "-f", "/dev/null", "new-session", "-d", "-s", "A", "-x", "120", "-y", "40", "-P", "-F", "#{pane_id}", "sleep 60"))
	tm.mustRun(t, "set-option", "-p", "-t", paneA, "@claude_img_axis", "bottom")

	ctrlCmd := exec.Command("tmux", "-L", tm.sock, "-C", "attach-session", "-t", "A") //nolint:gosec // test helper attaches control client to scratch socket
	ctrlCmd.Env = tm.env
	ctrlStdin, err := ctrlCmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe: %v", err)
	}
	if err := ctrlCmd.Start(); err != nil {
		_ = ctrlStdin.Close()
		t.Fatalf("start control client: %v", err)
	}
	t.Cleanup(func() {
		_ = ctrlStdin.Close()
		if ctrlCmd.Process != nil {
			_ = ctrlCmd.Process.Kill()
		}
		_ = ctrlCmd.Wait()
	})

	attached := false
	attachDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(attachDeadline) {
		if tm.display(t, paneA, "#{session_attached}") == "1" {
			attached = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !attached {
		t.Fatalf("session A (%s) did not become attached within 5s", paneA)
	}

	paneB := strings.TrimSpace(tm.mustRun(t, "new-session", "-d", "-s", "B", "-x", "80", "-y", "24", "-P", "-F", "#{pane_id}", "sleep 60"))
	tm.mustRun(t, "split-window", "-h", "-t", paneB, "sleep 60")
	tm.mustRun(t, "set-option", "-p", "-t", paneB, "@claude_img_axis", "side")

	var paneBWidth, paneBHeight int
	if _, err := fmt.Sscanf(tm.display(t, paneB, "#{pane_width} #{pane_height}"), "%d %d", &paneBWidth, &paneBHeight); err != nil {
		t.Fatalf("parse paneB dimensions: %v", err)
	}
	if paneBWidth == 120 && paneBHeight == 40 {
		t.Fatalf("expected paneB (%dx%d) to differ from paneA (120x40)", paneBWidth, paneBHeight)
	}

	outFile := filepath.Join(t.TempDir(), "helper-out.json")
	tm.mustRun(t, "set-option", "-g", "remain-on-exit", "on")
	tm.mustRun(t,
		"respawn-pane", "-k", "-t", paneB,
		"env",
		"AEYE_TMUX_HELPER=1",
		"AEYE_TMUX_HELPER_OUT="+outFile,
		"TMUX_PANE="+paneA,
		os.Args[0], "-test.run=^TestTmuxSelfPaneHelper$",
	)

	dead := false
	deadDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadDeadline) {
		if tm.display(t, paneB, "#{pane_dead}") == "1" {
			dead = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !dead {
		t.Fatalf("paneB (%s) helper did not finish within 5s", paneB)
	}

	raw, err := os.ReadFile(outFile) //nolint:gosec // temp file created in t.TempDir()
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", outFile, err)
	}
	var got tmuxHelperResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("json.Unmarshal(%q): %v", string(raw), err)
	}

	if got.SelfID != paneB {
		t.Errorf("SelfID = %q; want %q (not stale paneA %q)", got.SelfID, paneB, paneA)
	}
	if got.Axis != "side" {
		t.Errorf("Axis = %q; want %q", got.Axis, "side")
	}
	if got.Width != paneBWidth || got.Height != paneBHeight {
		t.Errorf("WidthxHeight = %dx%d; want %dx%d", got.Width, got.Height, paneBWidth, paneBHeight)
	}
	if got.Visible || got.TickVisible {
		t.Errorf("Visible=%v TickVisible=%v; want both false for detached session B", got.Visible, got.TickVisible)
	}
	if got.Relayed || got.TickRelayed {
		t.Errorf("Relayed=%v TickRelayed=%v; want both false for detached session B", got.Relayed, got.TickRelayed)
	}
}

func TestTermNameAndRelayCellPxTargetSelfPane(t *testing.T) {
	binDir := t.TempDir()
	fakeTmux := filepath.Join(binDir, "tmux")
	script := `#!/bin/sh
case "$1" in
list-panes)
	printf '/dev/pts/42 %%7 0\n/dev/pts/99 %%99 0\n'
	;;
display-message)
	if [ "$2" = "-p" ] && [ "$3" = "-t" ] && [ "$4" = "%7" ]; then
		printf 'xterm-kitty\n'
	else
		printf 'WRONG-PANE\n'
	fi
	;;
list-clients)
	if [ "$2" = "-t" ] && [ "$3" = "%7" ]; then
		printf '10 20\n'
	else
		printf '99 99\n'
	fi
	;;
*)
	exit 1
	;;
esac
`
	if err := os.WriteFile(fakeTmux, []byte(script), 0o700); err != nil { //nolint:gosec // executable test stub in t.TempDir()
		t.Fatalf("write fake tmux: %v", err)
	}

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

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMUX", "/tmp/fake,1,0")
	t.Setenv("TMUX_PANE", "%99")

	if got := termName(); got != "xterm-kitty" {
		t.Errorf("termName() = %q; want %q", got, "xterm-kitty")
	}
	w, h, ok := tmuxRelayCellPx()
	if w != 10 || h != 20 || !ok {
		t.Errorf("tmuxRelayCellPx() = (%d, %d, %v); want (10, 20, true)", w, h, ok)
	}
}
