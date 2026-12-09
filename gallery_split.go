package main

import (
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/charmbracelet/x/term"
)

var selfPaneCache struct {
	mu   sync.Mutex
	tmux string
	tty  string
	id   string
}

func isDevTTYPath(p string) bool {
	return strings.HasPrefix(p, "/dev/") && !strings.ContainsAny(p, " \t\r\n")
}

var selfTTYFn = selfTTY

// selfTTY returns the controlling /dev/ terminal path for stdin, or "" when
// stdin is not a terminal or its tty path cannot be determined.
func selfTTY() string {
	if !term.IsTerminal(os.Stdin.Fd()) {
		return ""
	}
	if p, err := os.Readlink("/proc/self/fd/0"); err == nil && isDevTTYPath(p) {
		return p
	}
	cmd := exec.Command("tty")
	cmd.Stdin = os.Stdin
	if out, err := cmd.Output(); err == nil {
		if p := strings.TrimSpace(string(out)); isDevTTYPath(p) {
			return p
		}
	}
	return ""
}

// flipAxis returns the opposite split axis and the tmux split-window flag that
// produces it via move-pane. Anything other than "bottom" is treated as a side
// layout, so the first press always lands on "bottom".
func flipAxis(cur string) (next, tmuxFlag string) {
	if cur == "bottom" {
		return "side", "-h"
	}
	return "bottom", "-v"
}

// tmuxPaneAxis reads the @claude_img_axis pane option the launcher recorded, or
// "side" when unset or off-tmux (the historical default).
func tmuxPaneAxis() string {
	self := selfPaneID()
	if self == "" {
		return "side"
	}
	out, err := exec.Command("tmux", "show-options", "-p", "-t", self, "-qv", "@claude_img_axis").Output() //nolint:gosec // fixed tmux binary; args built by the tool, not shell-interpreted
	if err != nil {
		return "side"
	}
	if strings.TrimSpace(string(out)) == "bottom" {
		return "bottom"
	}
	return "side"
}

// hostPane is the tmux pane the carousel was split off — a tmux *target*, which
// the manifest key is not: inside tmux the key carries the server pid
// ("<server pid>-<pane>") so two tmux servers can't share a manifest. The
// launcher forwards the pane as AEYE_HOST_PANE; key is the fallback for a manual
// `aeye %N` launch, where the key is itself a pane id. Empty when neither is.
func hostPane(key string) string {
	if p := os.Getenv("AEYE_HOST_PANE"); p != "" {
		return p
	}
	if strings.HasPrefix(key, "%") {
		return key
	}
	return ""
}

// parseSelfPaneForTTY finds the pane matching tty in `tmux list-panes -a -F
// "#{pane_tty} #{pane_id} #{pane_floating_flag}"` output. A server too old to
// know about floats expands the flag to empty, which parses as not floating.
func parseSelfPaneForTTY(out, tty string) (id string, floating, ok bool) {
	if tty == "" {
		return "", false, false
	}
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != tty {
			continue
		}
		if len(fields[1]) <= 1 || !strings.HasPrefix(fields[1], "%") {
			continue
		}
		return fields[1], len(fields) > 2 && fields[2] == "1", true
	}
	return "", false, false
}

func listSelfPaneForTTY(tty string) (id string, floating, ok bool) {
	out, err := exec.Command("tmux", "list-panes", "-a", "-F", "#{pane_tty} #{pane_id} #{pane_floating_flag}").Output()
	if err != nil {
		return "", false, false
	}
	return parseSelfPaneForTTY(string(out), tty)
}

// resolveSelfPane queries tmux by stdin's tty for the current pane id and
// floating state. Uncached because pane_floating_flag can change at runtime.
func resolveSelfPane() (id string, floating, ok bool) {
	if os.Getenv("TMUX") == "" {
		return "", false, false
	}
	tty := selfTTYFn()
	if tty == "" {
		return "", false, false
	}
	return listSelfPaneForTTY(tty)
}

// selfPaneID returns the current tmux pane id resolved by stdin's tty, caching
// successful lookups keyed by (TMUX, tty).
func selfPaneID() string {
	tmuxEnv := os.Getenv("TMUX")
	if tmuxEnv == "" {
		return ""
	}
	tty := selfTTYFn()
	if tty == "" {
		return ""
	}
	selfPaneCache.mu.Lock()
	if selfPaneCache.tmux == tmuxEnv && selfPaneCache.tty == tty && selfPaneCache.id != "" {
		id := selfPaneCache.id
		selfPaneCache.mu.Unlock()
		return id
	}
	selfPaneCache.mu.Unlock()

	id, _, ok := listSelfPaneForTTY(tty)
	if !ok {
		return ""
	}
	selfPaneCache.mu.Lock()
	selfPaneCache.tmux = tmuxEnv
	selfPaneCache.tty = tty
	selfPaneCache.id = id
	selfPaneCache.mu.Unlock()
	return id
}

// toggleSplitAxis flips the carousel between a side (left|right) and bottom
// (top/bottom) split of its tmux host. tmux-only: move-pane re-splits the host
// in place, so the viewer process survives and repaints on the resize it
// receives. A no-op off-tmux — there is no host pane there, and the other
// backends have no in-place axis flip in v1. Also a no-op when the viewer's
// own pane is floating: move-pane would re-tile it into the host's layout
// (e.g. a tmux-og crew grid window), which is exactly what the float avoided.
func (m *galleryModel) toggleSplitAxis() {
	if os.Getenv("TMUX") == "" {
		return
	}
	host := hostPane(m.pane)
	if host == "" {
		return
	}
	self, floating, ok := resolveSelfPane()
	if !ok || floating || self == host {
		return
	}
	next, flag := flipAxis(m.splitAxis)
	if err := exec.Command("tmux", "move-pane", flag, "-s", self, "-t", host).Run(); err != nil { //nolint:gosec // args built by the tool, not shell-interpreted
		return
	}
	m.splitAxis = next
	if err := exec.Command("tmux", "set-option", "-p", "-t", self, "@claude_img_axis", next).Run(); err != nil { //nolint:gosec // args built by the tool, not shell-interpreted
		tracef("set-option @claude_img_axis=%s failed: %v", next, err)
	}
}
