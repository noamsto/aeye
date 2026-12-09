package main

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// imageEntry is one line of the images/<pane>.jsonl manifest (shared format
// with the v1 viewer; only the fields the grid needs are decoded).
type imageEntry struct {
	Path   string `json:"path"`
	Source string `json:"source"`
	Vector string `json:"vector,omitempty"`
	Name   string `json:"name,omitempty"`
	Mtime  int64  `json:"mtime"`
}

// caption is the label shown for an entry in the carousel: its name when set —
// diagrams carry their .d2 source name, which beats the content-hash png
// basename — otherwise the file's basename.
func (e imageEntry) caption() string {
	if e.Name != "" {
		return e.Name
	}
	return filepath.Base(e.Path)
}

// parseManifest decodes JSONL bytes into entries, skipping blank/unparseable
// lines and entries with no path. Duplicate (path, mtime) lines — which the
// append-only capture hook can emit under concurrent firings — collapse to the
// first occurrence; a file re-captured with a new mtime stays a distinct entry.
func parseManifest(data []byte) []imageEntry {
	type key struct {
		path  string
		mtime int64
	}
	var out []imageEntry
	seen := map[key]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e imageEntry
		if json.Unmarshal([]byte(line), &e) != nil || e.Path == "" {
			continue
		}
		k := key{e.Path, e.Mtime}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, e)
	}
	return out
}

// manifestPath is images/<pane>.jsonl (leading % stripped) under the carousel
// status dir (AEYE_DIR, then CLAUDE_STATUS_DIR, then /tmp/claude-status).
func manifestPath(pane string) string {
	dir := os.Getenv("AEYE_DIR")
	if dir == "" {
		dir = os.Getenv("CLAUDE_STATUS_DIR")
	}
	if dir == "" {
		dir = "/tmp/claude-status"
	}
	return dir + "/images/" + strings.TrimPrefix(pane, "%") + ".jsonl"
}

// ownerCheck reports this viewer's identity (self), the manifest's stamped
// owner, and whether they disagree (foreign) — the signal that a reused tmux
// pane id is serving a prior session's manifest, which loadManifest then refuses
// rather than bleed in. The capture hooks stamp <pane>.owner with the writing
// session's id; self comes from AEYE_OWNER, else the Claude session id (or the
// agent-neutral AEYE_SESSION_ID a non-Claude adapter forwards). self and owner
// are returned (not just the bool) so the trace
// can record why a load was accepted or rejected — the only way to attribute an
// intermittent bleed after the fact. Absent identity or sidecar the check is
// inert (foreign=false), so a manual/standalone launch behaves as before.
func ownerCheck(pane string) (self, owner string, foreign bool) {
	self = os.Getenv("AEYE_OWNER")
	if self == "" {
		self = os.Getenv("CLAUDE_CODE_SESSION_ID")
	}
	if self == "" {
		self = os.Getenv("AEYE_SESSION_ID")
	}
	if self == "" {
		return self, "", false
	}
	b, err := os.ReadFile(strings.TrimSuffix(manifestPath(pane), ".jsonl") + ".owner")
	if err != nil {
		return self, "", false
	}
	owner = strings.TrimSpace(string(b))
	return self, owner, owner != self
}

// loadManifest reads and parses the pane's image manifest, resolves each d2
// entry to the live theme's variant, then drops entries that don't decode as an
// image so neither a deleted file nor a truncated stub (e.g. a failed diagram
// render that left a few bytes on disk) renders as a blank cell. Resolution runs
// before the decode check so validation covers the variant actually shown — a
// dark render whose light sibling is missing is dropped, not painted blank. A
// path that becomes valid later is picked up on the next reload.
func loadManifest(pane, theme string) []imageEntry {
	self, owner, foreign := ownerCheck(pane)
	tracef("manifest key=%s self=%q owner=%q foreign=%v", pane, self, owner, foreign)
	if foreign {
		return nil
	}
	data, err := os.ReadFile(manifestPath(pane))
	if err != nil {
		tracef("manifest read err: %v", err)
		return nil
	}
	entries := parseManifest(data)
	rawCount := len(entries)
	diagramsDir := filepath.Join(filepath.Dir(manifestPath(pane)), "diagrams")
	filtered := entries[:0]
	for _, e := range entries {
		// Older hooks recorded an agent's inspection of a generated light/dark
		// PNG as a plain image beside the canonical d2 entry. Suppress those
		// stale records on read as well as preventing new ones at capture time.
		if e.Source != "d2" && isD2RenderArtifact(e.Path, diagramsDir) {
			continue
		}
		filtered = append(filtered, e)
	}
	entries = resolveThemeVariants(filtered, theme)
	out := entries[:0]
	for _, e := range entries {
		if err := decodeErr(e.Path); err != nil {
			logDropped(pane, e.Path, err)
			continue
		}
		out = append(out, e)
	}
	tracef("manifest loaded raw=%d kept=%d", rawCount, len(out))
	return out
}

// isD2RenderArtifact reports whether path is one of aeye's direct,
// content-hashed light/dark render outputs under diagramsDir.
func isD2RenderArtifact(path, diagramsDir string) bool {
	rel, err := filepath.Rel(diagramsDir, path)
	if err != nil || rel == "." || filepath.Dir(rel) != "." {
		return false
	}
	ext := filepath.Ext(rel)
	if ext != ".png" && ext != ".svg" {
		return false
	}
	stem := strings.TrimSuffix(rel, ext)
	var hash string
	for _, suffix := range []string{"-light", "-dark"} {
		if before, ok := strings.CutSuffix(stem, suffix); ok {
			hash = before
			break
		}
	}
	if len(hash) != 16 {
		return false
	}
	for _, r := range hash {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

// resolveThemeVariants rewrites each d2 entry's Path/Vector to the variant for
// the given mode ("light"/"dark"). The hook renders both, so switching the theme
// is a path swap, not a re-render. Non-d2 entries and pre-#81 caches (no theme
// suffix) pass through unchanged.
func resolveThemeVariants(entries []imageEntry, mode string) []imageEntry {
	for i := range entries {
		if entries[i].Source != "d2" {
			continue
		}
		entries[i].Path = withTheme(entries[i].Path, mode)
		entries[i].Vector = withTheme(entries[i].Vector, mode)
	}
	return entries
}

// withTheme rewrites a `…-light`/`…-dark` variant path to mode, returning a path
// without that suffix unchanged.
func withTheme(path, mode string) string {
	if path == "" {
		return path
	}
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)
	for _, t := range []string{"light", "dark"} {
		if before, ok := strings.CutSuffix(stem, "-"+t); ok {
			return before + "-" + mode + ext
		}
	}
	return path
}

// filesToDelete returns the on-disk files removed when this entry is deleted
// from the carousel. A plain capture is a single file; a d2 diagram is the
// whole rendered cluster — both theme PNG files and both theme SVGs — so a later
// theme switch can't resurrect a half-deleted diagram. The .d2 source lives in
// the adapter-owned src dir and is deliberately left untouched (the viewer
// stays decoupled from the hook's layout).
func (e imageEntry) filesToDelete() []string {
	if e.Source != "d2" {
		return []string{e.Path}
	}
	var out []string
	seen := map[string]bool{}
	add := func(v string) {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, p := range []string{e.Path, e.Vector} {
		if p == "" {
			continue
		}
		for _, mode := range []string{"light", "dark"} {
			add(withTheme(p, mode))
		}
	}
	// A published diagram's legend sidecars sit beside its renders.
	if e.Path != "" {
		for _, mode := range []string{"light", "dark"} {
			v := withTheme(e.Path, mode)
			add(strings.TrimSuffix(v, filepath.Ext(v)) + legendSuffix)
		}
	}
	return out
}

// decodeCache memoizes decodeErr by (path, mtime, size) so an unchanged file is
// fully decoded only once across the 1.5s reload poll; a re-captured file (new
// mtime/size) is re-decoded and can flip from failing to valid.
var decodeCache = struct {
	sync.Mutex
	m map[string]decodeResult
}{m: map[string]decodeResult{}}

type decodeResult struct {
	mtime int64
	size  int64
	err   error
}

// decodeErr returns nil if path decodes fully as a registered image format. It
// does a whole-image Decode, not just DecodeConfig: a capture still being
// flushed (e.g. a screenshot mid-write) can carry a valid header yet truncated
// pixel data, which DecodeConfig accepts and the carousel then paints as a blank
// cell. Dropping it on the failed full decode keeps the truncated frame out
// until a later reload sees the completed file. Results are memoized per file
// version so the extra cost is paid once, not every poll.
func decodeErr(path string) error {
	f, err := os.Open(path) //nolint:gosec // path is the user's own image/manifest file
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read-only file or already-failing path; close error is not actionable
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	mtime, size := fi.ModTime().UnixNano(), fi.Size()

	decodeCache.Lock()
	if r, ok := decodeCache.m[path]; ok && r.mtime == mtime && r.size == size {
		decodeCache.Unlock()
		return r.err
	}
	decodeCache.Unlock()

	_, _, derr := image.Decode(f)
	decodeCache.Lock()
	decodeCache.m[path] = decodeResult{mtime, size, derr}
	decodeCache.Unlock()
	return derr
}

// dropped tracks paths already logged this process so a stale entry isn't
// re-logged on every reload — each new image bumps the manifest mtime, which
// re-checks the whole list.
var dropped = struct {
	sync.Mutex
	seen map[string]bool
}{seen: map[string]bool{}}

// logDropped records, once per path per process, why a manifest entry was
// skipped — observability for "where did my image go?" without cluttering the
// carousel. Best-effort: a log we can't write isn't worth failing a reload.
func logDropped(pane, path string, reason error) {
	dropped.Lock()
	defer dropped.Unlock()
	if dropped.seen[path] {
		return
	}
	dropped.seen[path] = true
	logPath := filepath.Join(filepath.Dir(manifestPath(pane)), "dropped.log")
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644) //nolint:gosec // diagnostic log, user-readable is fine
	if err != nil {
		return
	}
	defer f.Close()                                                               //nolint:errcheck // best-effort diagnostic log
	fmt.Fprintf(f, "%s\t%s\t%s\n", time.Now().Format(time.RFC3339), path, reason) //nolint:errcheck // best-effort diagnostic log write
}

type gridBackend int

const (
	backendKitty gridBackend = iota
	backendSymbols
	backendRaster
)

// chafa output formats for backendRaster. iterm = OSC 1337 inline image (true
// color, iTerm2/wezterm); sixels = palette-indexed sixel (foot, tmux passthrough).
const (
	formatSixel = "sixels"
	formatITerm = "iterm"
)

// chooseGridBackend picks the grid renderer and, for backendRaster, the chafa
// format. kitty needs unicode PLACEHOLDERS (not just kitty graphics), which has no
// capability query and which wezterm lacks despite speaking graphics — so kitty
// stays a termname allowlist, never a probe. Standalone hosts identified by env get
// a real-pixel raster: OSC 1337 for iTerm2/wezterm (true color), sixel for foot.
// Everything else (notably in-tmux, where the only reliable signal is whether THIS
// tmux passes sixel) falls to the DA1 probe. probeSixel is injected so this stays a
// pure, testable function and is invoked lazily — only on the probe branch.
func chooseGridBackend(termname string, inTmux bool, termProgram, lcTerminal, weztermPane, term string, probeSixel func() bool) (gridBackend, string) {
	if strings.HasPrefix(termname, "xterm-kitty") || strings.HasPrefix(termname, "xterm-ghostty") {
		return backendKitty, ""
	}
	// OSC 1337 / sixel hosts are only identifiable standalone: inside tmux,
	// TERM_PROGRAM becomes "tmux" and WEZTERM_PANE isn't forwarded, so fall to the
	// DA1 probe (which reflects tmux's own sixel capability).
	if !inTmux {
		if termProgram == "iTerm.app" || lcTerminal == "iTerm2" {
			return backendRaster, formatITerm
		}
		if termProgram == "WezTerm" || weztermPane != "" {
			return backendRaster, formatITerm
		}
		if strings.HasPrefix(term, "foot") {
			return backendRaster, formatSixel
		}
	}
	if probeSixel() {
		return backendRaster, formatSixel
	}
	return backendSymbols, ""
}

// chooseRelayBackend picks a grid renderer when output cannot reach a real
// terminal directly (control-mode relay or AEYE_BRIDGED). Kitty-class
// termnames get real graphics. Otherwise, relayGraphics is the bridge's own
// verdict on what it can relay — sourced from OG_RELAY_GRAPHICS, computed
// once local-side and shared by the relay gate and the remote publish — so
// this trusts it rather than re-deriving it: DA1/probeSixel would only
// reflect tmux's own compile-time sixel support, not the displaying
// terminal's. "sixel" means a bare sixel will be relayed and painted;
// anything else falls to block-art symbols.
func chooseRelayBackend(termname, relayGraphics string) (gridBackend, string) {
	if strings.HasPrefix(termname, "xterm-kitty") || strings.HasPrefix(termname, "xterm-ghostty") {
		return backendKitty, ""
	}
	if relayGraphics == "sixel" {
		return backendRaster, formatSixel
	}
	return backendSymbols, ""
}

// tmuxPassthrough wraps an escape sequence so tmux forwards it to the outer
// terminal verbatim: \ePtmux;<seq with every ESC doubled>\e\\
func tmuxPassthrough(seq string) string {
	if os.Getenv("TMUX") == "" {
		return seq
	}
	return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// transmitVirtual stores a PNG (by file path) as a virtual placement (U=1) under
// a known id, sized to cols x rows cells, emitting NO visible cells. Placeholder
// cells in the View reference it. q=2 suppresses kitty's responses — without it
// the "OK"/error replies land on our stdin and get misparsed as keystrokes.
func transmitVirtual(id int, path string, cols, rows int) string {
	enc := base64.StdEncoding.EncodeToString([]byte(path))
	return tmuxPassthrough(fmt.Sprintf("\x1b_Gi=%d,a=T,U=1,q=2,f=100,c=%d,r=%d,t=f;%s\x1b\\",
		id, cols, rows, enc))
}

// deleteImage removes one stored image and its placements by id (a=d,d=I). Scoped
// by id so a viewer clears only its own images, never a sibling carousel's on the
// shared kitty store reached through tmux passthrough. q=2 suppresses the response
// (see transmitVirtual).
func deleteImage(id int) string {
	return tmuxPassthrough(fmt.Sprintf("\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id))
}

// placeholderRune is kitty's Unicode image placeholder (U+10EEEE).
const placeholderRune = "\U0010EEEE"

// rowColDiacritics are kitty's full rowcolumn-diacritics list (combining class
// 230, 297 entries). The Nth entry encodes row/column index N. Source: kitty
// share/doc/kitty/.../rowcolumn-diacritics.txt. Block dims are clamped to
// len(rowColDiacritics), so this caps the largest image at 297 cells/dimension.
var rowColDiacritics = []rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
	0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
	0x0598, 0x0599, 0x059C, 0x059D, 0x059E, 0x059F, 0x05A0, 0x05A1,
	0x05A8, 0x05A9, 0x05AB, 0x05AC, 0x05AF, 0x05C4, 0x0610, 0x0611,
	0x0612, 0x0613, 0x0614, 0x0615, 0x0616, 0x0617, 0x0657, 0x0658,
	0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6, 0x06D7, 0x06D8,
	0x06D9, 0x06DA, 0x06DB, 0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2,
	0x06E4, 0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733,
	0x0735, 0x0736, 0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743,
	0x0745, 0x0747, 0x0749, 0x074A, 0x07EB, 0x07EC, 0x07ED, 0x07EE,
	0x07EF, 0x07F0, 0x07F1, 0x07F3, 0x0816, 0x0817, 0x0818, 0x0819,
	0x081B, 0x081C, 0x081D, 0x081E, 0x081F, 0x0820, 0x0821, 0x0822,
	0x0823, 0x0825, 0x0826, 0x0827, 0x0829, 0x082A, 0x082B, 0x082C,
	0x082D, 0x0951, 0x0953, 0x0954, 0x0F82, 0x0F83, 0x0F86, 0x0F87,
	0x135D, 0x135E, 0x135F, 0x17DD, 0x193A, 0x1A17, 0x1A75, 0x1A76,
	0x1A77, 0x1A78, 0x1A79, 0x1A7A, 0x1A7B, 0x1A7C, 0x1B6B, 0x1B6D,
	0x1B6E, 0x1B6F, 0x1B70, 0x1B71, 0x1B72, 0x1B73, 0x1CD0, 0x1CD1,
	0x1CD2, 0x1CDA, 0x1CDB, 0x1CE0, 0x1DC0, 0x1DC1, 0x1DC3, 0x1DC4,
	0x1DC5, 0x1DC6, 0x1DC7, 0x1DC8, 0x1DC9, 0x1DCB, 0x1DCC, 0x1DD1,
	0x1DD2, 0x1DD3, 0x1DD4, 0x1DD5, 0x1DD6, 0x1DD7, 0x1DD8, 0x1DD9,
	0x1DDA, 0x1DDB, 0x1DDC, 0x1DDD, 0x1DDE, 0x1DDF, 0x1DE0, 0x1DE1,
	0x1DE2, 0x1DE3, 0x1DE4, 0x1DE5, 0x1DE6, 0x1DFE, 0x20D0, 0x20D1,
	0x20D4, 0x20D5, 0x20D6, 0x20D7, 0x20DB, 0x20DC, 0x20E1, 0x20E7,
	0x20E9, 0x20F0, 0x2CEF, 0x2CF0, 0x2CF1, 0x2DE0, 0x2DE1, 0x2DE2,
	0x2DE3, 0x2DE4, 0x2DE5, 0x2DE6, 0x2DE7, 0x2DE8, 0x2DE9, 0x2DEA,
	0x2DEB, 0x2DEC, 0x2DED, 0x2DEE, 0x2DEF, 0x2DF0, 0x2DF1, 0x2DF2,
	0x2DF3, 0x2DF4, 0x2DF5, 0x2DF6, 0x2DF7, 0x2DF8, 0x2DF9, 0x2DFA,
	0x2DFB, 0x2DFC, 0x2DFD, 0x2DFE, 0x2DFF, 0xA66F, 0xA67C, 0xA67D,
	0xA6F0, 0xA6F1, 0xA8E0, 0xA8E1, 0xA8E2, 0xA8E3, 0xA8E4, 0xA8E5,
	0xA8E6, 0xA8E7, 0xA8E8, 0xA8E9, 0xA8EA, 0xA8EB, 0xA8EC, 0xA8ED,
	0xA8EE, 0xA8EF, 0xA8F0, 0xA8F1, 0xAAB0, 0xAAB2, 0xAAB3, 0xAAB7,
	0xAAB8, 0xAABE, 0xAABF, 0xAAC1, 0xFE20, 0xFE21, 0xFE22, 0xFE23,
	0xFE24, 0xFE25, 0xFE26, 0x10A0F, 0x10A38, 0x1D185, 0x1D186, 0x1D187,
	0x1D188, 0x1D189, 0x1D1AA, 0x1D1AB, 0x1D1AC, 0x1D1AD, 0x1D242, 0x1D243,
	0x1D244,
}

// placeholderBlock builds h lines of w placeholder cells referencing image id.
// The image id is encoded as the 24-bit cell foreground color, set once per row.
// w and h are clamped to len(rowColDiacritics) by the caller (geometry).
func placeholderBlock(id, w, h int) string {
	var b strings.Builder
	for r := range h {
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", (id>>16)&0xff, (id>>8)&0xff, id&0xff)
		for c := range w {
			b.WriteString(placeholderRune)
			b.WriteRune(rowColDiacritics[r])
			b.WriteRune(rowColDiacritics[c])
		}
		b.WriteString("\x1b[39m")
		if r < h-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// maxCellDim is the largest thumbnail cell extent placeholderBlock supports.
var maxCellDim = len(rowColDiacritics)

// symbolsArgs builds the chafa arg list for a block-art thumbnail of the given
// cell size. No --clear (that would clear the whole screen per file).
func symbolsArgs(path string, w, h int) []string {
	return []string{"-f", "symbols", "--size", fmt.Sprintf("%dx%d", w, h), path}
}

var runChafa = func(args []string) ([]byte, error) {
	return exec.Command("chafa", args...).Output() //nolint:gosec // args built by the tool, not shell-interpreted
}

var (
	symbolsCacheMu sync.Mutex
	symbolsCache   = map[string]string{}
)

// cachedSymbols keys on path (the original image), so a cropped render shares
// its cache identity with the unzoomed one. src resolves the path to actually
// hand chafa (original or cropped scratch) and must stay unevaluated on a
// cache hit — resolving a crop means an uncached renderZoom encode.
func cachedSymbols(path string, w, h int, crop cropFrac, src func() string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return symbolsBlock(src(), w, h)
	}
	key := fmt.Sprintf("%s|%d|%d|%dx%d|%.6f,%.6f,%.6f,%.6f",
		path, fi.ModTime().UnixNano(), fi.Size(), w, h, crop.x0, crop.y0, crop.x1, crop.y1)
	symbolsCacheMu.Lock()
	if s, ok := symbolsCache[key]; ok {
		symbolsCacheMu.Unlock()
		return s
	}
	symbolsCacheMu.Unlock()

	s := symbolsBlock(src(), w, h)
	if s != "[img]" {
		symbolsCacheMu.Lock()
		symbolsCache[key] = s
		symbolsCacheMu.Unlock()
	}
	return s
}

// symbolsBlock renders a path to chafa symbols text sized to w x h cells, or a
// textual placeholder on failure. chafa wraps output in cursor hide/show
// (\e[?25l … \e[?25h); strip them so they don't leak into the TUI's frame.
func symbolsBlock(path string, w, h int) string {
	out, err := runChafa(symbolsArgs(path, w, h))
	if err != nil {
		return "[img]"
	}
	s := string(out)
	s = strings.ReplaceAll(s, "\x1b[?25l", "")
	s = strings.ReplaceAll(s, "\x1b[?25h", "")
	return strings.TrimRight(s, "\n")
}

// blankBlock is h lines of w spaces — the hole the raster backend paints a sixel
// image into out-of-band. It is to backendRaster what placeholderBlock is to
// backendKitty: the View()-side placeholder occupying the image's cells.
func blankBlock(w, h int) string {
	row := strings.Repeat(" ", w)
	rows := make([]string, h)
	for i := range rows {
		rows[i] = row
	}
	return strings.Join(rows, "\n")
}

// transmitVirtualRaw is transmitVirtual for raw RGBA pixels (f=32) rather than an
// encoded file: kitty cannot infer the dimensions, so s/v declare them. Used on the
// pan/zoom path, where skipping the PNG encode is the win.
func transmitVirtualRaw(id int, path string, pxW, pxH, cols, rows int) string {
	return transmitVirtualRawKeys(id, path, pxW, pxH, cols, rows, "")
}

// transmitVirtualRawKeys is transmitVirtualRaw with extra appended after the
// existing keys (e.g. ",o=z" for a zlib-compressed file).
func transmitVirtualRawKeys(id int, path string, pxW, pxH, cols, rows int, extra string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(path))
	return tmuxPassthrough(fmt.Sprintf("\x1b_Gi=%d,a=T,U=1,q=2,f=32,s=%d,v=%d,c=%d,r=%d,t=f%s;%s\x1b\\",
		id, pxW, pxH, cols, rows, extra, enc))
}

// animNewFrame adds a loop frame to image id from one rect of the blob. A partial frame
// composes onto the root (c=1) at X,Y and replaces pixels (X=1) rather than
// blending them; a full frame is the whole image and needs neither.
func animNewFrame(id int, r animRect, blob string, full bool, gapMS int) string {
	return animNewFrameKeys(id, r, blob, full, gapMS, "")
}

// animNewFrameKeys is animNewFrame with extra appended after the existing keys.
func animNewFrameKeys(id int, r animRect, blob string, full bool, gapMS int, extra string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(blob))
	if full {
		return tmuxPassthrough(fmt.Sprintf("\x1b_Ga=f,i=%d,q=2,s=%d,v=%d,f=32,t=f,O=%d,S=%d,z=%d%s;%s\x1b\\",
			id, r.W, r.H, r.Off, r.Size, gapMS, extra, enc))
	}
	return tmuxPassthrough(fmt.Sprintf("\x1b_Ga=f,i=%d,q=2,c=1,X=1,x=%d,y=%d,s=%d,v=%d,f=32,t=f,O=%d,S=%d,z=%d%s;%s\x1b\\",
		id, r.X, r.Y, r.W, r.H, r.Off, r.Size, gapMS, extra, enc))
}

// animEditFrame adds one more rect to an existing loop frame; r= names the frame
// to edit, so the rect lands on it instead of creating a new frame.
func animEditFrame(id, frame int, r animRect, blob string) string {
	return animEditFrameKeys(id, frame, r, blob, "")
}

// animEditFrameKeys is animEditFrame with extra appended after the existing keys.
func animEditFrameKeys(id, frame int, r animRect, blob, extra string) string {
	enc := base64.StdEncoding.EncodeToString([]byte(blob))
	return tmuxPassthrough(fmt.Sprintf("\x1b_Ga=f,i=%d,q=2,r=%d,X=1,x=%d,y=%d,s=%d,v=%d,f=32,t=f,O=%d,S=%d%s;%s\x1b\\",
		id, frame, r.X, r.Y, r.W, r.H, r.Off, r.Size, extra, enc))
}

// animStartLoop sets the gap of the root frame (r=1) and runs the animation
// (s=3 starts it). Kitty's v is the loop count plus one: v=1 loops forever and
// v=N+1 plays N times, then holds the last frame. loops <= 0 means forever.
func animStartLoop(id, gapMS, loops int) string {
	return animStartLoopAt(id, gapMS, loops, 1)
}

// animStartLoopAt is animStartLoop starting from 1-based startFrame; when
// startFrame > 1 it emits a=a,c=<startFrame> before s=3 so a swapped loop
// continues at the same phase instead of snapping back to frame 1.
func animStartLoopAt(id, gapMS, loops, startFrame int) string {
	v := 1
	if loops > 0 {
		v = loops + 1
	}
	out := tmuxPassthrough(fmt.Sprintf("\x1b_Ga=a,i=%d,q=2,r=1,z=%d\x1b\\", id, gapMS))
	if startFrame > 1 {
		out += tmuxPassthrough(fmt.Sprintf("\x1b_Ga=a,i=%d,q=2,c=%d\x1b\\", id, startFrame))
	}
	return out + tmuxPassthrough(fmt.Sprintf("\x1b_Ga=a,i=%d,q=2,s=3,v=%d\x1b\\", id, v))
}

// animStop halts the loop of image id.
func animStop(id int) string {
	return tmuxPassthrough(fmt.Sprintf("\x1b_Ga=a,i=%d,q=2,s=1\x1b\\", id))
}

// animationStore returns the escapes that upload the root frame, then every
// loop frame in order, and start the loop. Kitty numbers loop frames from 2,
// since the root is frame 1.
func animationStore(id int, s *animSet, cols, rows int) []string {
	return animationStoreAt(id, s, cols, rows, 1)
}

// animationStoreAt is animationStore starting playback from 1-based startFrame.
func animationStoreAt(id int, s *animSet, cols, rows, startFrame int) []string {
	extra := ""
	if s.Wire {
		extra = ",o=z"
	}
	apcs := []string{transmitVirtualRawKeys(id, s.Root, s.Plan.W, s.Plan.H, cols, rows, extra)}
	gap := cmp.Or(s.Plan.GapMS, animGapMS)
	for i, f := range s.Plan.Frames {
		for j, r := range f.Rects {
			if j == 0 {
				apcs = append(apcs, animNewFrameKeys(id, r, s.Blob, f.Full, gap, extra))
			} else {
				apcs = append(apcs, animEditFrameKeys(id, i+2, r, s.Blob, extra))
			}
		}
	}
	return append(apcs, animStartLoopAt(id, gap, s.Plan.Loops, startFrame))
}
