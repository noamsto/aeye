package main

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// seenPath is the sidecar listing the images the carousel has displayed for a
// key: one cropKey per line, appended as the cursor lands on them. It lives
// beside the manifest so a manifest reset (new session) is paired with it.
func seenPath(pane string) string {
	return strings.TrimSuffix(manifestPath(pane), ".jsonl") + ".seen"
}

func readSeen(pane string) map[string]bool {
	seen := map[string]bool{}
	b, err := os.ReadFile(seenPath(pane))
	if err != nil {
		return seen
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if line != "" {
			seen[line] = true
		}
	}
	return seen
}

func appendSeen(pane, key string) {
	f, err := os.OpenFile(seenPath(pane), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // state file beside the manifest
	if err != nil {
		return
	}
	_, _ = f.WriteString(key + "\n")
	_ = f.Close()
}

// markSeen records the selected image as displayed, once per carousel run.
// Only a ready, visible carousel counts: a hidden pane isn't showing anything.
// A nil seen map (a model not built by runGallery) disables recording.
func (m *galleryModel) markSeen() {
	if m.seen == nil || !m.ready || !m.visible || m.cursor < 0 || m.cursor >= len(m.images) {
		return
	}
	key := cropKey(m.images[m.cursor])
	if m.seen[key] {
		return
	}
	m.seen[key] = true
	appendSeen(m.pane, key)
}

// unseenCount counts distinct images in the key's manifest the carousel has not
// displayed. It reads two small files and decodes nothing, so a tmux format can
// poll it; an entry whose file later fails to decode still counts until seen.
func unseenCount(pane string) int {
	if _, _, foreign := ownerCheck(pane); foreign {
		return 0
	}
	data, err := os.ReadFile(manifestPath(pane))
	if err != nil {
		return 0
	}
	seen := readSeen(pane)
	counted := map[string]bool{}
	for _, e := range parseManifest(data) {
		if k := cropKey(e); !seen[k] {
			counted[k] = true
		}
	}
	return len(counted)
}

func runUnseen(pane string, w io.Writer) {
	_, _ = fmt.Fprintln(w, unseenCount(pane))
}

// startIndex resolves --start: an image key (cropKey) wins, else a 0-based
// index. ok is false for an unknown key or out-of-range index, which the
// caller treats as "no start position".
func startIndex(images []imageEntry, start string) (idx int, ok bool) {
	if start == "" {
		return 0, false
	}
	for i, e := range images {
		if cropKey(e) == start {
			return i, true
		}
	}
	if n, err := strconv.Atoi(start); err == nil && n >= 0 && n < len(images) {
		return n, true
	}
	return 0, false
}

// positionKey is the key --print-position reports for the selection.
func (m galleryModel) positionKey() string {
	if m.cursor < 0 || m.cursor >= len(m.images) {
		return ""
	}
	return cropKey(m.images[m.cursor])
}

// writePosition prints the selection's key for --print-position; an empty
// carousel prints nothing.
func writePosition(w io.Writer, m galleryModel) {
	if k := m.positionKey(); k != "" {
		_, _ = fmt.Fprintln(w, k)
	}
}
