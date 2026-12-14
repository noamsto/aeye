package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"image"
	imgcolor "image/color"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/noamsto/themestate"
)

const (
	stripThumbW = 18 // filmstrip thumbnail width in cells
	stripGutter = 1  // blank columns between filmstrip thumbs (borders add separation)

	galleryTitleIcon = "󰋩" // nerd: nf-md-image_multiple
	galleryTitle     = "aeye"
)

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// layout is the carousel geometry for a given pane size.
type layout struct {
	previewW, previewH int
	stripW, stripH     int
	stripCols          int // visible filmstrip thumbnails
}

// computeLayout splits the pane into a big preview on top and a filmstrip row
// above a one-line status bar. The preview fills the whole area left over after
// the filmstrip and status lines. Images are letterboxed to fit, so a larger
// box never shrinks an image — there's no aspect to preserve. (The old fixed
// ~16:9 cap did preserve one, which left tall images — portrait screenshots,
// `direction: down` diagrams — using a third of the frame.)
func computeLayout(paneW, paneH int) layout {
	stripH := clamp(paneH/4, 5, 12)
	stripW := stripThumbW
	// +2 per thumb for its border frame. The cap leaves id base+altOffset-1 to the
	// legend overlay (legendID).
	stripCols := clamp((paneW+stripGutter)/(stripW+2+stripGutter), 1, altOffset-2)

	// Rows the preview can't have: title(1) + subtitle(1) + legend(2) +
	// filmstrip(stripH+2 border) + preview border(2). Cols: preview border(2).
	previewW := clamp(paneW-2, 1, maxCellDim)
	previewH := clamp(paneH-stripH-8, 1, maxCellDim)
	return layout{previewW: previewW, previewH: previewH, stripW: stripW, stripH: stripH, stripCols: stripCols}
}

// stripStart is the first filmstrip index for a window centered on cursor.
func stripStart(cursor, stripCols, n int) int {
	if n <= stripCols {
		return 0
	}
	return clamp(cursor-stripCols/2, 0, n-stripCols)
}

// idBlocks bounds the hashed block index so the largest id stays inside the
// 24 bits a unicode placeholder's fg colour can carry.
var idBlocks = 0xFFFFFF / (maxCellDim + 1)

// paneImageIDBase maps a tmux pane id to the base of a kitty image-id block.
// Every carousel forwards its graphics to the one kitty store the terminal owns,
// so a fixed id would collide and one viewer's image would bleed into another's
// unicode placeholders. The hostname rides in the hash because pane ids are
// unique per tmux SERVER: a carousel rendered on a foreign host (lazytmux's
// remote bridge) reaches the same store through a second server, where %5 means
// something else entirely.
//
// Blocks are hashed rather than sequential, so separation is probabilistic:
// with ~56k buckets (idBlocks), ten concurrent carousels collide with
// probability well under 0.1%.
func paneImageIDBase(pane string) int {
	host, err := os.Hostname()
	if err != nil {
		host = ""
	}
	return paneImageIDBaseOn(host, pane)
}

func paneImageIDBaseOn(host, pane string) int {
	h := fnv.New32a()
	h.Write([]byte(host))                                     //nolint:gosec // hash.Hash.Write never returns an error
	h.Write([]byte{0})                                        //nolint:gosec // hash.Hash.Write never returns an error
	h.Write([]byte(pane))                                     //nolint:gosec // hash.Hash.Write never returns an error
	return int(h.Sum32()%uint32(idBlocks)) * (maxCellDim + 1) //nolint:gosec // idBlocks is a small positive constant; no overflow
}

// altOffset separates a slot's two buffer ids inside the pane's reserved block:
// slot s is stored under base+s or base+s+altOffset. The viewer stores a changed
// image under the idle one and only then abandons the other, so a placeholder
// cell never points at a deleted image. computeLayout bounds the strip so every
// slot index stays below altOffset-1: base+altOffset-1 is the legend overlay's id
// (legendID).
var altOffset = (maxCellDim + 1) / 2

// slotState is one stored image slot (0 = preview, 1+s = filmstrip cell s).
type slotState struct {
	bit  int    // which of the slot's two ids is live
	key  string // content the live id holds; empty when unknown, which forces a store
	path string // image path the live id shows; empty when it holds nothing usable
	name string // cropKey of the entry the slot shows
	w, h int    // preview cell size the live id was stored at (slot 0 only)
}

// slotIDFor is the image id of slot under buffer bit.
func (m *galleryModel) slotIDFor(slot, bit int) int {
	return paneImageIDBase(m.pane) + slot + bit*altOffset
}

// slotID is the live id of slot.
func (m *galleryModel) slotID(slot int) int {
	if slot < len(m.slots) {
		return m.slotIDFor(slot, m.slots[slot].bit)
	}
	return m.slotIDFor(slot, 0)
}

func (m *galleryModel) previewID() int    { return m.slotID(0) }
func (m *galleryModel) stripID(s int) int { return m.slotID(1 + s) }

// reapStale deletes the ids earlier transmits abandoned, sparing any in keep
// (about to be stored again). They were replaced a full render ago, so no
// placeholder still shows them. Scoped to this viewer's own ids: a sibling
// carousel's images on the shared store are never touched.
func (m *galleryModel) reapStale(keep map[int]bool) (spared []int) {
	for _, id := range m.staleIDs {
		if keep[id] {
			spared = append(spared, id)
		} else {
			if traceEnabled {
				tracef("delete id=%d (replaced earlier)", id)
			}
			fmt.Fprint(m.tty, deleteImage(id)) //nolint:errcheck // best-effort tty escape-sequence write
		}
	}
	m.staleIDs = m.staleIDs[:0]
	return spared
}

// clearPaneImages deletes a pane's whole reserved id block on teardown, where the
// value-copied model's live storedIDs is out of reach. Scoped to this pane's block
// so toggling one carousel off never wipes a sibling's images.
func clearPaneImages(w io.Writer, pane string) {
	base := paneImageIDBase(pane)
	for id := base; id <= base+maxCellDim; id++ {
		fmt.Fprint(w, deleteImage(id)) //nolint:errcheck // best-effort tty escape-sequence write
	}
}

// countdownBar renders a depleting bar of `width` cells for `remaining` of a
// `total` window, suffixed with whole seconds remaining (e.g. "▓▓░░░ 2s"). Used
// for the pending-deletion undo countdown. Text only — no raster work.
func countdownBar(remaining, total time.Duration, width int) string {
	if remaining < 0 {
		remaining = 0
	}
	filled := clamp(int(math.Round(float64(remaining)/float64(total)*float64(width))), 0, width)
	secs := int(math.Ceil(remaining.Seconds()))
	return strings.Repeat("▓", filled) + strings.Repeat("░", width-filled) + fmt.Sprintf(" %ds", secs)
}

// ---------------------------------------------------------------------------
// Gallery bubbletea model — carousel (big preview + filmstrip)
// ---------------------------------------------------------------------------

type galleryModel struct {
	pane          string
	splitAxis     string // "side" | "bottom"; current tmux split, toggled by `s`
	images        []imageEntry
	backend       gridBackend
	rasterFormat  string // chafa -f value when backend == backendRaster (formatSixel/formatITerm)
	theme         string
	l             layout
	cursor        int // selected image index
	width         int
	height        int
	tty           *os.File // raw graphics sink (bypasses bubbletea's stdout)
	termname      string   // outer client terminal name, for clipboard capability
	storedIDs     []int    // live kitty image ids (one per slot) after the last transmit
	slots         []slotState
	repaintNeeded bool  // a store landed under an id the View already shows; cleared by refreshView
	keysValid     bool  // slots' keys describe what the store holds; false until the first transmit and after dropStore
	staleIDs      []int // ids replaced by a double-buffered store, deleted on the next transmit
	// lastTransmitSig signs the store set of the last successful transmitView;
	// a call with a matching signature is a no-op. nil forces the next
	// transmit — the restore paths clear it because tmux can drop the store
	// (alt-screen switch, hidden window) without any model state changing.
	lastTransmitSig *transmitSig
	mtime           int64       // manifest mtime at last load (for auto-refresh)
	update          updateWatch // newer aeye on PATH than this build (see probeUpdateCmd)
	ready           bool
	visible         bool                 // pane reachable by the image store at the last tick (see paneVisible)
	pinned          bool                 // follow the newest image until the user first navigates
	crop            cropFrac             // visible sub-rectangle of the source (fullCrop = fit)
	mini            minimapState         // selected thumb's viewport overlay (see syncMinimap)
	legend          legendState          // on-demand sidecar legend over the preview's corner (see syncLegend)
	crops           map[string]savedCrop // per-image crops remembered across selection changes, by cropKey (see ensureDecoded)
	curCropKey      string               // cropKey of the selection; where rememberCrop files its crop
	curStamp        imageStamp           // cropStamp of the selection when selected; validates a remembered crop
	curImg          image.Image          // decoded working copy of the selection; nil while its decode is pending
	curImgPath      string               // path the selection state (curSize, decode request) belongs to; empty while its header is unreadable or its decode failed, so the next ensureDecoded retries
	curSize         image.Point          // source pixel size of curImgPath; zero when its header is unreadable
	curScale        float64              // scale curImg was built at (workingScale); below 1 the copy is capped
	// decodeGen is bumped by every decode request (selection change, or a resize
	// that outgrew curScale); kicks and results carrying an older one are dropped,
	// mirroring vecGen/rasterGen. decodeArmedGen is the last gen given a kick, so
	// each request is scheduled once. decodeCancel aborts the running decode.
	decodeGen      uint64
	decodeArmedGen uint64
	decodeCancel   context.CancelFunc
	// Thumbnail cache fill (see armCache). The loop only looks thumbnails up; a miss
	// sets cacheMiss, and the Update that raised it arms a fill off the loop.
	// cacheGen supersedes an earlier fill's kick and result. cacheBusy/cacheFor mark
	// a notifying fill (it re-stores the view when it lands) for that target, so a
	// repeat miss on it doesn't restart the fill; a miss that arrives while the kick
	// is still pending (cachePending) sets cacheBusy to join it. A reload that
	// changed the list sets cacheReload, which restarts the fill so its rest pass
	// covers the new list. cacheFailed holds the cache files that could not be
	// produced, classified (see noteCacheFailed): a decode failure answers with the
	// source for the session, any other failure is retried after a backoff.
	cacheGen     uint64
	cacheMiss    bool
	cacheReload  bool
	cacheBusy    bool
	cachePending bool
	cacheFor     cacheTarget
	cacheCancel  context.CancelFunc
	cacheFailed  map[string]cacheFailure
	// Terminal cell size in pixels, measured once at startup (CSI 16 t), with the
	// cellPxW/cellPxH estimates as fallback. Load-bearing for crop geometry: the
	// estimates assume a 1:2 cell, so a real 10x22 cell skews every crop shaped
	// against them — measured here at 2.2, not 2.0.
	cellW, cellH int
	regions      *regionTree        // parsed lazily for the current d2 entry; nil when none
	regionPath   []string           // current drill level (container path components); empty = root
	regionIdx    int                // focused sibling index at the current level; -1 = not in region mode
	vecGen       uint64             // debounce generation: only the latest scheduled vector kick fires
	vecCancel    context.CancelFunc // cancels the in-flight sharp render
	vecCtx       context.Context    // ctx of the last kicked render, cancelled once it finishes or is superseded; nil before any kick and after a cancel with no new kick
	vecInflight  vecKey             // framing key of vecCtx's render; in flight only while vecCtx is live
	rasterGen    uint64             // debounce generation for the post-render sixel repaint
	animMode     animMode           // kitty frame playback for animated diagrams; animOff elsewhere
	anim         animState

	// A same-name republish keeps the previous preview up until its replacement
	// is ready (see holdsPreview). holdSince is non-zero while it does,
	// heldRaster is the replacement's static raster kept while its frames
	// render, and holdFailed marks a failed vector render waiting on the
	// zoomed decode.
	holdSince  time.Time
	heldRaster image.Image
	holdFailed bool

	// Transient one-line feedback (e.g. copy result), cleared on the next key.
	status string

	// Pending deletion: the selected entry is marked (danger border + countdown)
	// for undoWindow before the file(s) are removed. Single-level undo. delGen
	// invalidates in-flight commit/countdown ticks when the pending set changes,
	// mirroring vecGen/rasterGen.
	pending *pendingDeletion
	delGen  uint64

	// Mouse drag state for preview panning. lastPanAt/panGen throttle the re-store
	// to panFrameGapFor(bridged) so a fast drag renders current positions, not a
	// backlog. bridged also gates storePreviewCrop's raw-vs-PNG choice — see
	// preferEncodedFrame.
	dragging             bool
	dragMoved            bool // a drag was seen since the press, so the release is not a click
	lastDragX, lastDragY int
	lastPanAt            time.Time
	panGen               uint64
	bridged              bool
	tick                 *tickSnapshot
	seen                 map[string]bool // cropKeys already recorded in the .seen sidecar

	// ownerGone closes when the agent that launched this viewer exits (nil = no
	// watch). A carousel whose owner is gone outlives its purpose, so its exit
	// cleans up like any other quit.
	ownerGone <-chan struct{}

	// Native kitty OSC 72 drag-out: dragNative is probed once at startup and the
	// terminal is armed as a drag source; dragInFlight stops a second drag from
	// being initiated while one is already running.
	dragNative   bool
	dragInFlight bool

	// Theme colors, resolved once at startup (tmux options are session-invariant).
	selColor, dimColor, hintFg, textFg, dangerColor imgcolor.Color
}

type pendingDeletion struct {
	path     string   // manifest path; match key that survives the reload poll
	name     string   // caption, for the footer line
	files    []string // resolved at mark time; removed on commit
	deadline time.Time
}

const (
	undoWindow    = 5 * time.Second
	countdownTick = 300 * time.Millisecond
)

func (m galleryModel) Init() tea.Cmd {
	// Probed at startup too: the launcher can pin an old store path, so a viewer
	// is often already behind at its first frame.
	m.tick.publish(m)
	cmds := []tea.Cmd{galleryTickCmd(m.tick, m.pane), updateTickCmd(), probeUpdateCmd(m.update)}
	if m.ownerGone != nil {
		cmds = append(cmds, ownerExitCmd(m.ownerGone))
	}
	if m.dragNative && m.tty != nil {
		// Register as a drag source up front so a plain mouse drag exports the
		// image — no key to press. The terminal reports each gesture via OSC 72.
		cmds = append(cmds, func() tea.Msg {
			m.tty.WriteString(dragArmSeq()) //nolint:errcheck,gosec // best-effort tty escape-sequence write
			return nil
		})
	}
	return tea.Batch(cmds...)
}

type galleryTickMsg struct{}

// ownerExitedMsg is delivered once the watched owner process exits; the handler
// quits the program through the normal path so the terminal and alt-screen are
// restored exactly as on `q`.
type ownerExitedMsg struct{}

// ownerExitCmd blocks off the event loop until ownerGone closes, then asks the
// program to quit.
func ownerExitCmd(ownerGone <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		<-ownerGone
		return ownerExitedMsg{}
	}
}

const galleryTickInterval = 1500 * time.Millisecond

// previewHoldMax bounds a hold whose replacement render never returns; the tick
// then releases it.
const previewHoldMax = 10 * time.Second

func holdExpired(since time.Time) bool {
	return !since.IsZero() && time.Since(since) > previewHoldMax
}

// galleryTickCmd polls the manifest so the carousel auto-refreshes while the
// plugin hook appends new images. It polls off the event loop and delivers a
// tick only once the handler has something to act on: every delivered message
// costs a full View() render.
func galleryTickCmd(s *tickSnapshot, pane string) tea.Cmd {
	return func() tea.Msg {
		for {
			time.Sleep(galleryTickInterval)
			if s.stale(pane) {
				return galleryTickMsg{}
			}
		}
	}
}

// tickSnapshot mirrors the model fields the galleryTickMsg handler compares
// against, republished after every Update so the polling goroutine sees
// changes made by any message (reload, focus), not just by the tick.
type tickSnapshot struct {
	mu        sync.Mutex
	bridged   bool
	visible   bool
	theme     string
	mtime     int64
	holdSince time.Time
}

func (s *tickSnapshot) publish(m galleryModel) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.bridged, s.visible, s.theme, s.mtime, s.holdSince = m.bridged, m.visible, m.theme, m.mtime, m.holdSince
	s.mu.Unlock()
}

// stale reports whether the galleryTickMsg handler would change anything —
// the same comparisons it makes, cheapest (no tmux subprocess) first.
func (s *tickSnapshot) stale(pane string) bool {
	s.mu.Lock()
	bridged, visible, theme, mtime, holdSince := s.bridged, s.visible, s.theme, s.mtime, s.holdSince
	s.mu.Unlock()
	if holdExpired(holdSince) {
		return true
	}
	if manifestMtime(pane) != mtime || themestate.Detect() != theme {
		return true
	}
	v, relayed := tickProbe()
	return v != visible || bridgedPolicy(relayed) != bridged
}

type settleMsg struct{}

// settleCmd fires shortly after the first frame to force a repaint once the
// initial image store has been processed (see the WindowSizeMsg handler). One
// frame's grace is plenty for a tiny APC write through tmux passthrough.
func settleCmd() tea.Cmd {
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return settleMsg{} })
}

type sizeRetryMsg struct{ attempt int }

const (
	sizeRetryInterval = 50 * time.Millisecond
	sizeRetryMax      = 20 // ~1s of retries before giving up
)

func sizeRetryCmd(attempt int) tea.Cmd {
	return tea.Tick(sizeRetryInterval, func(time.Time) tea.Msg { return sizeRetryMsg{attempt} })
}

type deleteCommitMsg struct{ gen uint64 }
type deleteCountdownMsg struct{ gen uint64 }

// scheduleDeleteTicks arms the commit deadline and the countdown repaint for the
// current pending generation. Both carry delGen so a superseding x/u makes them
// no-op when they fire.
func (m *galleryModel) scheduleDeleteTicks() tea.Cmd {
	gen := m.delGen
	return tea.Batch(
		tea.Tick(undoWindow, func(time.Time) tea.Msg { return deleteCommitMsg{gen} }),
		tea.Tick(countdownTick, func(time.Time) tea.Msg { return deleteCountdownMsg{gen} }),
	)
}

// transmitSig captures everything that determines the set of stores
// transmitView emits: which images (preview + visible strip paths, with capture
// mtimes so a re-captured file re-stores), the cell geometry each is sized to,
// and the preview's crop. A call whose signature matches the last transmit
// would rewrite byte-identical APCs — pointless locally, and over the lazytmux
// bridge each t=f store costs the daemon an ssh round-trip while it holds the
// pane's output stream, so a no-op resize (e.g. a client re-attaching at the
// same size, which tmux surfaces as a resize) used to storm ~9 delete+re-stores
// (#218).
type transmitSig struct {
	cursor             int
	n                  int
	previewW, previewH int
	stripW, stripH     int
	stripCols          int
	stripFrom          int
	crop               cropFrac
	paths              uint64 // fnv over the preview + visible strip paths and mtimes
}

// computeTransmitSig signs the current store set. Callers guarantee a non-empty
// image list (transmitView's early return covers the rest).
func (m *galleryModel) computeTransmitSig() transmitSig {
	if len(m.images) == 0 {
		return transmitSig{}
	}
	start := stripStart(m.cursor, m.l.stripCols, len(m.images))
	h := fnv.New64a()
	hashEntry := func(e imageEntry) {
		fmt.Fprintf(h, "%s|%x|", e.Path, e.Mtime) //nolint:errcheck // hash.Hash.Write never returns an error
	}
	hashEntry(m.images[m.cursor])
	for s := 0; s < m.l.stripCols; s++ {
		idx := start + s
		if idx >= len(m.images) {
			break
		}
		hashEntry(m.images[idx])
	}
	return transmitSig{
		cursor:    m.cursor,
		n:         len(m.images),
		previewW:  m.l.previewW,
		previewH:  m.l.previewH,
		stripW:    m.l.stripW,
		stripH:    m.l.stripH,
		stripCols: m.l.stripCols,
		stripFrom: start,
		crop:      m.crop,
		paths:     h.Sum64(),
	}
}

// stripKey is the content key of the strip cell showing images[idx]: everything
// that decides the pixels stored for it, except the id they are stored under.
func (m *galleryModel) stripKey(idx int) string {
	if idx < 0 || idx >= len(m.images) {
		return ""
	}
	e := m.images[idx]
	if idx == m.cursor {
		w := m.minimapWant()
		w.id = 0
		return fmt.Sprintf("sel|%s|%x|%dx%d|%v", e.Path, e.Mtime, m.l.stripW, m.l.stripH, w)
	}
	return fmt.Sprintf("%s|%x|%dx%d", e.Path, e.Mtime, m.l.stripW, m.l.stripH)
}

func (m *galleryModel) previewKey() string {
	if m.cursor < 0 || m.cursor >= len(m.images) {
		return ""
	}
	e := m.images[m.cursor]
	zoomed := m.curImg != nil && !m.crop.isFull()
	return fmt.Sprintf("%s|%x|%dx%d|%v|%v", e.Path, e.Mtime, m.l.previewW, m.l.previewH, m.crop, zoomed)
}

// transmitView stores the preview + visible filmstrip images store-only (kitty
// backend). Writes to /dev/tty so the APC bytes never interleave with
// bubbletea's frame output.
//
// It repaints in place: only a slot whose content changed is stored again, and
// under the slot's idle id, so the old image stays on screen until the cell
// switches over and nothing is ever deleted before its replacement is written.
// Replaced ids are reaped by the next transmit (see reapStale). A transmit
// whose store contents are unknown (the first, or after dropStore) ignores the
// recorded keys and stores every slot.
func (m *galleryModel) transmitView() {
	if m.backend != backendKitty || m.tty == nil || len(m.images) == 0 {
		return
	}
	// The legend rides on the selection but not on the transmit signature.
	m.syncLegend()
	sig := m.computeTransmitSig()
	if m.lastTransmitSig != nil && *m.lastTransmitSig == sig {
		return
	}
	// An incomplete store leaves the keys of what did land valid, so the retry
	// (the cache fill arriving) sends only the slots still missing. Only a store
	// whose contents are unknown (first call, dropStore) sends everything.
	force := !m.keysValid
	m.keysValid = true
	// Until this call completes the last signature no longer describes the store.
	m.lastTransmitSig = nil

	start := stripStart(m.cursor, m.l.stripCols, len(m.images))
	shown := 0
	for s := 0; s < m.l.stripCols && start+s < len(m.images); s++ {
		shown++
	}
	nslots := 1 + shown
	for len(m.slots) < nslots {
		m.slots = append(m.slots, slotState{})
	}
	// A slot the strip no longer shows is abandoned.
	for sl := nslots; sl < len(m.slots); sl++ {
		if m.slots[sl].key != "" || m.slots[sl].path != "" {
			m.staleIDs = append(m.staleIDs, m.slotIDFor(sl, m.slots[sl].bit))
			m.slots[sl] = slotState{bit: m.slots[sl].bit}
		}
	}

	keys := make([]string, nslots)
	paths := make([]string, nslots)
	names := make([]string, nslots)
	keys[0], paths[0], names[0] = m.previewKey(), m.images[m.cursor].Path, cropKey(m.images[m.cursor])
	for s := range shown {
		e := m.images[start+s]
		keys[1+s], paths[1+s], names[1+s] = m.stripKey(start+s), e.Path, cropKey(e)
	}
	changed := make([]bool, nslots)
	keep := map[int]bool{}
	for sl := range nslots {
		if changed[sl] = force || m.slots[sl].key != keys[sl]; changed[sl] {
			keep[m.slotIDFor(sl, 1-m.slots[sl].bit)] = true
			keep[m.slotID(sl)] = true
		}
	}
	spared := m.reapStale(keep)

	// A thumbnail the cache doesn't hold yet is left out rather than transcoded
	// here: the view is stored again once the fill lands (see armCache).
	complete := true
	var firstErr error
	// store puts slot's new content under its idle id, then makes that id live;
	// the old id is queued for the next transmit to reap.
	store := func(sl int, build func() (string, bool)) {
		st := &m.slots[sl]
		oldBit := st.bit
		// A slot holding nothing stores under its own id; flipping only pays
		// off when there is an old image to keep up meanwhile.
		held := st.key != "" || st.path != ""
		if held {
			st.bit = 1 - oldBit
		}
		apc, ok := build()
		if !ok {
			st.bit = oldBit
			complete = false
			// The old image is only worth keeping while it still shows this
			// entry (a re-rendered file or same-name diagram swap); otherwise a
			// stale picture of another image would sit where the new one belongs.
			sameEntry := st.path == paths[sl] || (st.name != "" && st.name == names[sl])
			if !sameEntry && st.path != "" {
				fmt.Fprint(m.tty, deleteImage(m.slotIDFor(sl, oldBit))) //nolint:errcheck // best-effort tty escape-sequence write
				st.path = ""
				st.name = ""
			}
			st.key = ""
			return
		}
		n, err := fmt.Fprint(m.tty, apc)
		if traceEnabled {
			tracef("store slot=%d id=%d bytes=%d n=%d err=%v cur=%d nimg=%d", sl, m.slotIDFor(sl, st.bit), len(apc), n, err, m.cursor, len(m.images))
		}
		if err != nil {
			st.bit = oldBit
			st.key = ""
			complete = false
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		if held {
			m.staleIDs = append(m.staleIDs, m.slotIDFor(sl, oldBit))
		} else {
			// Same id as before, so the placeholder text is unchanged and the
			// cells need a repaint to resolve the image.
			m.repaintNeeded = true
		}
		st.key, st.path, st.name = keys[sl], paths[sl], names[sl]
		if sl == 0 {
			st.w, st.h = m.l.previewW, m.l.previewH
		}
	}

	if changed[0] && m.holdsPreview() {
		// The slot keeps its stale key on purpose: settlePreview re-syncs it
		// once the replacement is up.
		if m.holdSince.IsZero() {
			m.holdSince = time.Now()
		}
	} else if changed[0] {
		m.clearHold()
		m.cancelAnim()
		m.stopAnim()
		store(0, func() (string, bool) {
			src, ok := m.images[m.cursor].Path, true
			if m.curImg != nil && !m.crop.isFull() {
				src = m.renderZoom(m.l.previewW, m.l.previewH)
			} else {
				src, ok = m.cachedPNGOrMiss(src, m.l.previewW, m.l.previewH)
			}
			if !ok {
				return "", false
			}
			return transmitVirtual(m.previewID(), src, m.l.previewW, m.l.previewH), true
		})
	}
	for s := range shown {
		sl, idx := 1+s, start+s
		if !changed[sl] {
			continue
		}
		store(sl, func() (string, bool) {
			if idx == m.cursor {
				apc, got := m.selectedThumbStore(m.minimapWant())
				if apc == "" {
					m.mini.stored = minimapStamp{}
					return "", false
				}
				m.mini.stored = got
				return apc, true
			}
			thumb, ok := m.cachedPNGOrMiss(m.images[idx].Path, m.l.stripW, m.l.stripH)
			if !ok {
				return "", false
			}
			return transmitVirtual(m.stripID(s), thumb, m.l.stripW, m.l.stripH), true
		})
		if idx == m.cursor && m.slots[sl].key == "" {
			m.mini.stored = minimapStamp{}
		}
	}

	m.storedIDs = m.storedIDs[:0]
	live := map[int]bool{}
	for sl := range nslots {
		id := m.slotIDFor(sl, m.slots[sl].bit)
		m.storedIDs = append(m.storedIDs, id)
		live[id] = true
	}
	// A spared id whose store failed is still abandoned: reap it next time.
	for _, id := range spared {
		if !live[id] && !slices.Contains(m.staleIDs, id) {
			m.staleIDs = append(m.staleIDs, id)
		}
	}
	// Record the signature only when every write landed — a failed transmit
	// leaves the store incomplete, so the next call must retry, not skip.
	if complete {
		m.lastTransmitSig = &sig
	}
	if traceEnabled {
		tracef("transmit force=%v slots=%d complete=%v firstErr=%v", force, nslots, complete, firstErr)
	}
}

// repaintCmd forces the frame to be redrawn. A kitty placeholder cell only
// resolves its image id when the cell is painted, so a fresh store stays
// invisible until the screen is redrawn.
func (m *galleryModel) repaintCmd() tea.Cmd {
	if m.backend == backendRaster {
		// ClearScreen forces a full redraw of the blank holes; repaint the sixel
		// overlay just after, on top of them.
		return tea.Batch(tea.ClearScreen, m.schedulePaint())
	}
	return tea.ClearScreen
}

// dropStore records that tmux dropped the image store behind the viewer's back
// (alt-screen switch, hidden window): the model state is unchanged, but every
// slot is empty, so the next transmit stores all of them again under their own
// ids rather than double-buffering over images that no longer exist.
func (m *galleryModel) dropStore() {
	m.lastTransmitSig = nil
	m.keysValid = false
	for i := range m.slots {
		m.slots[i].key, m.slots[i].path, m.slots[i].name = "", "", ""
	}
	m.mini.stored = minimapStamp{}
	m.legend.stored = legendKey{}
	m.anim.attached = animKey{}
	m.anim.clearPhase()
	m.clearHold()
}

// holdsPreview reports whether a changed preview should keep showing what it
// shows: a same-name republish (a re-render or theme switch of the diagram on
// screen) whose only immediate store would be the un-zoomed PNG while the
// decode is pending, or would stop the running loop. The sharp raster and
// frames swap in when they are ready (settlePreview).
func (m *galleryModel) holdsPreview() bool {
	st, e := m.slots[0], m.images[m.cursor]
	return st.key != "" && st.path != "" && st.path != e.Path && e.Vector != "" &&
		st.name == cropKey(e) && st.w == m.l.previewW && st.h == m.l.previewH &&
		((m.curImg == nil && !m.crop.isFull()) || m.anim.attached != (animKey{}))
}

func (m *galleryModel) clearHold() {
	m.holdSince, m.heldRaster, m.holdFailed = time.Time{}, nil, false
}

// settlePreview ends a hold once the replacement is on the preview's live id:
// slot 0 now shows the current entry at the current framing.
func (m *galleryModel) settlePreview() {
	if m.holdSince.IsZero() {
		return
	}
	e := m.images[m.cursor]
	m.slots[0].key, m.slots[0].path, m.slots[0].name = m.previewKey(), e.Path, cropKey(e)
	m.slots[0].w, m.slots[0].h = m.l.previewW, m.l.previewH
	m.clearHold()
}

// releaseHold ends a hold whose replacement can't be shown sharp, falling back
// to transmitView's bitmap store. While the zoomed decode is pending that store
// would be the un-zoomed PNG, so the old preview stays up until it lands.
func (m *galleryModel) releaseHold() tea.Cmd {
	if m.curImg == nil && !m.crop.isFull() {
		m.holdFailed = true
		return nil
	}
	return m.dropHold()
}

// releaseFailedHold finishes a release that waited on the decode.
func (m *galleryModel) releaseFailedHold() tea.Cmd {
	if !m.holdFailed || m.holdSince.IsZero() {
		return nil
	}
	return m.releaseHold()
}

// dropHold forgets the held preview and stores the current entry over it.
func (m *galleryModel) dropHold() tea.Cmd {
	m.stopAnim()
	m.slots[0].key, m.slots[0].path, m.slots[0].name = "", "", ""
	m.clearHold()
	m.lastTransmitSig = nil
	return m.refreshView()
}

// restoreView re-stores the images and repaints. Every route back from a state
// where the store couldn't land — the first frame before the alt-screen, a
// window tmux wasn't displaying — needs both halves.
func (m *galleryModel) restoreView() tea.Cmd {
	// The store was dropped behind the viewer's back, so the model state (and
	// its transmit signature) is unchanged: force past the no-op guard.
	m.dropStore()
	m.transmitView()
	return m.repaintCmd()
}

// refreshView stores whatever slots are missing or changed and repaints only
// when a store reused an id the screen already shows. A changed slot lands under
// its idle id, which the next View puts in the placeholder cells, so a plain
// diff repaint is enough — no screen clear, and the unchanged images stay up.
func (m *galleryModel) refreshView() tea.Cmd {
	if m.backend != backendKitty {
		return m.restoreView()
	}
	m.repaintNeeded = false
	m.transmitView()
	if m.repaintNeeded {
		return m.repaintCmd()
	}
	return nil
}

// selectIndex moves the selection (clamped) and re-transmits. Any manual
// selection unpins, so streamed-in images stop stealing the cursor.
func (m *galleryModel) selectIndex(idx int) {
	m.pinned = false
	idx = clamp(idx, 0, max(0, len(m.images)-1))
	if idx != m.cursor {
		m.cursor = idx
		m.ensureDecoded()
		m.transmitView()
	}
}

func (m *galleryModel) reload() {
	m.mtime = manifestMtime(m.pane)
	var selected imageEntry
	if m.cursor < len(m.images) {
		selected = m.images[m.cursor]
	}
	prev := m.images
	m.images = loadManifest(m.pane, m.theme)
	if m.seen != nil {
		m.seen = readSeen(m.pane) // a manifest reset deletes the sidecar under us
	}
	m.cursor = clamp(m.cursor, 0, max(0, len(m.images)-1))
	// The hook re-appends an edited diagram, so follow it to its new slot rather
	// than let the cursor index land on a neighbour.
	if editSurvives(selected) {
		if i := slices.IndexFunc(m.images, func(e imageEntry) bool { return cropKey(e) == cropKey(selected) }); i >= 0 {
			m.cursor = i
		}
	}
	// Following the newest image means a genuinely new one: a background
	// rewrite re-appends an existing diagram, which must not steal the selection.
	if m.pinned && len(m.images) > 0 {
		newest := cropKey(m.images[len(m.images)-1])
		known := slices.ContainsFunc(prev, func(e imageEntry) bool { return cropKey(e) == newest })
		if !known {
			m.cursor = len(m.images) - 1
		}
	}
	if m.ready {
		m.l = computeLayout(m.width, m.height)
		m.ensureDecoded()
		m.transmitView()
		// Pre-warm every image's thumbnails so navigating to a freshly captured
		// one is a cache hit: the fill's rest pass does it (see armCache). An
		// unchanged list has nothing new to warm, so it keeps a running fill.
		m.cacheReload = !slices.EqualFunc(prev, m.images, func(a, b imageEntry) bool {
			return a.Path == b.Path && a.Mtime == b.Mtime
		})
	}
	m.pruneCrops()
	if m.pending != nil {
		found := slices.ContainsFunc(m.images, m.isPending)
		if !found {
			m.pending = nil
		}
	}
}

// markPending marks the selected entry for deletion. Any prior pending deletion
// on a different entry commits first (single-level undo). Re-marking the entry
// that is already pending is a no-op, so a stray second x can't skip the undo
// window and delete it early. No-op on an empty carousel. Reports whether it
// committed a prior deletion (and so reloaded).
func (m *galleryModel) markPending() (committed bool) {
	if len(m.images) == 0 {
		return false
	}
	e := m.images[m.cursor]
	if m.isPending(e) {
		return false
	}
	if m.pending != nil {
		m.commitPending()
		m.reload()
		committed = true
	}
	m.pending = &pendingDeletion{
		path:     e.Path,
		name:     e.caption(),
		files:    e.filesToDelete(),
		deadline: time.Now().Add(undoWindow),
	}
	m.delGen++
	return committed
}

// undoPending cancels a pending deletion, leaving every file on disk. Bumping
// delGen makes the scheduled commit tick a no-op when it fires.
func (m *galleryModel) undoPending() {
	if m.pending == nil {
		return
	}
	m.pending = nil
	m.delGen++
	m.status = "Deletion cancelled"
}

// commitPending removes the pending entry's files and clears the mark. The
// entry drops out of the carousel on the next reload via the existing
// "undecodable → dropped" path; the manifest is never rewritten.
func (m *galleryModel) commitPending() {
	if m.pending == nil {
		return
	}
	for _, f := range m.pending.files {
		os.Remove(f) //nolint:errcheck,gosec // best-effort removal of temp files
	}
	m.pending = nil
}

// isPending reports whether e is the entry currently marked for deletion. d2
// diagrams are matched theme-canonically because reload() re-resolves their
// -light/-dark variant on a live theme switch (resolveThemeVariants); plain
// captures — whose path never re-resolves — are matched exactly, so a non-d2
// file that merely happens to end in -light/-dark isn't conflated with a sibling.
func (m *galleryModel) isPending(e imageEntry) bool {
	if m.pending == nil {
		return false
	}
	if e.Source == "d2" {
		return withTheme(e.Path, "dark") == withTheme(m.pending.path, "dark")
	}
	return e.Path == m.pending.path
}

func (m galleryModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	prevLayout := m.l
	next, cmd := m.handle(msg)
	if nm, ok := next.(galleryModel); ok {
		// Decode requests and cache misses are raised in helpers that return no
		// Cmd; arming here schedules each one wherever it came from.
		cmd = tea.Batch(cmd, nm.armDecode(), nm.armCache(prevLayout))
		nm.markSeen()
		nm.tick.publish(nm)
		next = nm
	}
	return next, cmd
}

func (m galleryModel) handle(msg tea.Msg) (tea.Model, tea.Cmd) {
	if traceEnabled {
		switch msg.(type) {
		case tea.MouseMotionMsg, galleryTickMsg:
			// high-frequency; excluded so the first-frame sequence stays legible
		default:
			tracef("msg %T", msg)
		}
	}
	switch msg := msg.(type) {
	case ownerExitedMsg:
		// The owning agent exited: quit rather than commit a pending deletion —
		// the user is no longer watching to confirm it.
		return m, tea.Quit
	case tea.WindowSizeMsg:
		w, h := msg.Width, msg.Height
		if w == 0 || h == 0 {
			// A freshly-spawned tmux pane can report 0×0 with no follow-up
			// (seen under tmux 3.8): committing to it clamps the layout to 1×1
			// with no recovery. tmux always knows the real pane size, so ask it
			// directly; retry briefly if it isn't resolvable yet.
			pw, ph := tmuxPaneSize()
			tracef("WindowSizeMsg 0x0; tmux pane size=%dx%d", pw, ph)
			if pw == 0 || ph == 0 {
				return m, sizeRetryCmd(0)
			}
			w, h = pw, ph
		}
		firstReady := !m.ready
		m.width, m.height = w, h
		m.l = computeLayout(w, h)
		if m.curImg != nil {
			// A capped copy can't serve the bigger box losslessly: re-decode, and
			// keep rendering the current copy until the sharper one lands.
			if bw, bh := m.previewBoxPx(); workingScale(m.curSize, bw, bh) > m.curScale {
				m.requestDecode()
			}
		}
		m.ready = true
		tracef("size applied w=%d h=%d firstReady=%v previewW=%d previewH=%d", w, h, firstReady, m.l.previewW, m.l.previewH)
		m.transmitView()
		if firstReady {
			// The image store (transmitView → /dev/tty passthrough) and the
			// placeholder cells (View → bubbletea's grid via tmux) travel separate,
			// unsynchronized streams. On the very first frame the cells can reach the
			// terminal before the store does, referencing an id that isn't stored yet
			// → blank boxes that only fill once a later navigation repaints them.
			// Force one repaint after the store is surely processed.
			return m, tea.Batch(m.kickVector(), settleCmd())
		}
		return m, tea.Batch(m.scheduleVector(), m.schedulePaint())
	case tea.KeyPressMsg:
		var cmd tea.Cmd
		m.status = "" // any keypress clears the previous transient message
		// Until the pane is sized, the view is still "Loading…" and the layout is
		// zero (previewW/H == 0). Acting on input now feeds a 0-sized box into the
		// zoom/crop math (0/0 = NaN crop → image.NewRGBA panic), so drop everything
		// but quit — a stuck pane must still be closable.
		if !m.ready && msg.String() != "q" && msg.String() != "ctrl+c" {
			return m, nil
		}
		switch msg.String() {
		case "q", "ctrl+c":
			m.commitPending()
			return m, tea.Quit
		case "ctrl+h", "ctrl+j", "ctrl+k", "ctrl+l":
			// Cross the tmux/kitty boundary: hand focus to the neighbouring kitty
			// window (the tmux host). Focus leaves this window, so no repaint.
			dir, _ := neighborForKey(msg.String())
			kittyNeighbor(dir)
			return m, nil
		// While zoomed, hjkl and the arrows pan on an axis with slack; on an axis
		// whose crop already spans the whole image they switch images, as when not
		// zoomed. The switch goes through selectIndex, so the crop is saved and the
		// target's remembered one restored.
		case "right", "l":
			if m.crop.pansX() {
				m.panBy(0.1, 0)
				m.transmitPreviewOnly()
			} else {
				m.selectIndex(m.cursor + 1)
			}
		case "left", "h":
			if m.crop.pansX() {
				m.panBy(-0.1, 0)
				m.transmitPreviewOnly()
			} else {
				m.selectIndex(m.cursor - 1)
			}
		case "down", "j":
			if m.crop.pansY() {
				m.panBy(0, 0.1)
				m.transmitPreviewOnly()
			} else {
				m.selectIndex(m.cursor + 1)
			}
		case "up", "k":
			if m.crop.pansY() {
				m.panBy(0, -0.1)
				m.transmitPreviewOnly()
			} else {
				m.selectIndex(m.cursor - 1)
			}
		case "z", "+", "=":
			m.zoomBy(zoomStep)
			m.transmitPreviewOnly()
		case "Z", "-", "_":
			m.zoomBy(1 / zoomStep)
			m.transmitPreviewOnly()
		case "f":
			if m.regionIdx >= 0 {
				m.exitRegions()
			}
			m.toggleFill()
			m.transmitPreviewOnly()
		case "0", "esc":
			m.exitRegions()
			m.transmitPreviewOnly()
		case "tab":
			m.ensureRegions()
			if m.regions != nil {
				m.cycleRegion(+1)
				m.transmitPreviewOnly()
			}
		case "shift+tab":
			m.ensureRegions()
			if m.regions != nil {
				m.cycleRegion(-1)
				m.transmitPreviewOnly()
			}
		case "]":
			if m.regions != nil && m.regionIdx >= 0 {
				m.drillIn()
				m.transmitPreviewOnly()
			}
		case "[":
			if m.regions != nil && m.regionIdx >= 0 {
				m.drillOut()
				m.transmitPreviewOnly()
			}
		case "n":
			m.selectIndex(m.cursor + m.l.stripCols)
		case "p":
			m.selectIndex(m.cursor - m.l.stripCols)
		case "g", "home":
			m.selectIndex(0)
		case "G", "end":
			m.selectIndex(len(m.images) - 1)
		case "o", "enter":
			m.openSelected("")
		case "O":
			m.openSelected("dir")
		case "y":
			m.copySelected()
		case "d":
			m.dragSelected()
		case "r":
			m.reload()
		case "x":
			var kick tea.Cmd
			if m.markPending() {
				// The commit's reload may have cancelled the preview's animation.
				kick = m.kickVector()
			}
			return m, tea.Batch(m.scheduleDeleteTicks(), m.schedulePaint(), kick)
		case "u":
			m.undoPending()
			return m, m.schedulePaint()
		case "s":
			m.toggleSplitAxis()
			return m, nil
		case "L":
			m.toggleLegend()
			return m, m.schedulePaint()
		default:
			if d := digitKey(msg.String()); d >= 1 && d-1 < len(m.images) {
				m.selectIndex(d - 1)
			}
		}
		// After any key, debounce-schedule a sharp d2 re-render off the event loop.
		// nil for non-d2/non-kitty, so this is a no-op there.
		cmd = m.scheduleVector()
		return m, tea.Batch(cmd, m.schedulePaint())
	case tea.MouseMsg:
		if !m.ready {
			return m, nil // see the KeyPressMsg gate: no interaction before sizing
		}
		var cmd tea.Cmd
		m, cmd = m.handleMouse(msg)
		return m, tea.Batch(cmd, m.schedulePaint())
	case uv.UnknownOscEvent:
		// Native drag-out: the terminal's OSC 72 frames arrive here (bubbletea
		// passes events it doesn't model through verbatim).
		m.handleDragEvent(string(msg))
		return m, nil
	case panFlushMsg:
		// Trailing frame of a throttled drag burst: only the newest survives, so a
		// fast drag paints the position it ended at rather than every one it queued.
		if msg.gen != m.panGen {
			return m, nil
		}
		m.transmitPreviewOnly()
		m.lastPanAt = time.Now()
		return m, nil
	case vectorKickMsg:
		// Stale tick: a later keystroke superseded this one. Drop it; only the
		// latest generation gets to kick resvg.
		if msg.gen != m.vecGen {
			return m, nil
		}
		return m, m.kickVector()
	case vectorReadyMsg:
		// Ignore a stale render: the selection or framing changed while resvg ran.
		if msg.vector != m.curVector() || msg.crop != m.crop ||
			m.backend != backendKitty || m.tty == nil {
			return m, nil
		}
		// Kitty is already looping this framing; a static re-store would stop it.
		key := m.previewAnimKey(msg.vector, msg.crop)
		if key == m.anim.attached {
			m.settlePreview()
			return m, nil
		}
		// A successful render supersedes an earlier failure.
		m.holdFailed = false
		// A held loop keeps playing until the replacement's frames attach.
		if !m.holdSince.IsZero() && msg.animates && m.animMode != animOff && m.visible {
			// Frames that already failed for this framing won't come again
			// (kickAnim stays quiet while it is in flight), so show the raster.
			if key == m.anim.failed {
				m.storeVectorRaster(msg.raster)
				m.settlePreview()
				return m, nil
			}
			m.heldRaster = msg.raster
			return m, m.kickAnim(key, true)
		}
		m.storeVectorRaster(msg.raster)
		m.settlePreview()
		return m, m.kickAnim(key, msg.animates)
	case vectorFailedMsg:
		if m.holdSince.IsZero() || msg.vector != m.curVector() || msg.crop != m.crop {
			return m, nil
		}
		return m, m.releaseHold()
	case animReadyMsg:
		if msg.set == nil {
			if msg.gen == m.anim.gen {
				m.anim.failed = msg.key
			}
			// The frames failed to render. A held preview shows the replacement's
			// static raster instead; elsewhere the failed framing stays in flight,
			// so it isn't retried.
			if msg.gen != m.anim.gen || m.holdSince.IsZero() || m.heldRaster == nil ||
				msg.key != m.previewAnimKey(m.curVector(), m.crop) {
				return m, nil
			}
			m.storeVectorRaster(m.heldRaster)
			m.settlePreview()
			return m, nil
		}
		m.attachAnim(msg)
		if m.anim.attached == msg.key {
			m.settlePreview()
		}
		return m, nil
	case deleteCommitMsg:
		if msg.gen != m.delGen || m.pending == nil {
			return m, nil
		}
		m.commitPending()
		m.reload()
		// The reload may have cancelled the preview's animation render.
		return m, tea.Batch(m.schedulePaint(), m.kickVector())
	case deleteCountdownMsg:
		// Repaint-only tick: re-renders the depleting bar (text layer; rasters
		// are stored by id and not re-transmitted). Stops once pending clears.
		if msg.gen != m.delGen || m.pending == nil {
			return m, nil
		}
		return m, tea.Tick(countdownTick, func(time.Time) tea.Msg { return deleteCountdownMsg{msg.gen} })
	case galleryTickMsg:
		// A replacement whose render never returned must not keep the old
		// preview up for good. This drops the hold even with the zoomed decode
		// pending; the manifest and theme checks below re-fire next tick, since
		// m.mtime is unchanged.
		if holdExpired(m.holdSince) {
			tracef("preview hold expired")
			return m, tea.Batch(galleryTickCmd(m.tick, m.pane), m.dropHold(), m.kickVector())
		}
		// Frame policy (raw-vs-PNG, pan throttle) follows relay detection so a
		// viewer opened locally and later watched through a lazytmux mirror (or
		// the reverse) doesn't keep a stale policy from launch. Checked here
		// rather than per pan frame: relayTermName runs a tmux subprocess, and
		// this tick already fires at a fixed 1.5s cadence off the hot path.
		_, relayed := relayTermName()
		flipped := false
		if want := bridgedPolicy(relayed); want != m.bridged {
			m.bridged = want
			flipped = true
			tracef("bridged policy -> %v (relay=%v)", m.bridged, relayed)
		}
		// Anything stored while the pane was off screen was dropped by tmux, and a
		// window switch replays the pane from tmux's screen buffer without waking
		// us — so the hidden→visible edge is the only place to notice. Reload as
		// well: the manifest may have moved on while we were away.
		if v := paneVisible(); v != m.visible {
			m.visible = v
			tracef("visibility %v", v)
			if v {
				// Stores written while hidden were dropped by tmux; force the
				// re-store even when the manifest (and signature) is unchanged.
				m.dropStore()
				m.reload() // re-stores as a side effect
				return m, tea.Batch(galleryTickCmd(m.tick, m.pane), m.kickVector(), m.repaintCmd())
			}
			m.cancelAnim()
		}
		// A live light/dark switch repaints from the already-rendered variant —
		// reload() re-resolves every d2 path to the new theme. Force the reload by
		// clearing mtime so the diff below always fires.
		if th := themestate.Detect(); th != m.theme {
			tracef("theme switch %s -> %s", m.theme, th)
			m.theme = th
			m.mtime = 0
		}
		if mt := manifestMtime(m.pane); mt != m.mtime {
			tracef("reload manifest mtime changed")
			m.reload()
			return m, tea.Batch(galleryTickCmd(m.tick, m.pane), m.kickVector(), m.schedulePaint())
		}
		if flipped {
			// The attached loop is in the other form and its animKey now differs,
			// so the next vectorReadyMsg re-stores and re-kicks the animation.
			return m, tea.Batch(galleryTickCmd(m.tick, m.pane), m.kickVector())
		}
		return m, galleryTickCmd(m.tick, m.pane)
	case updateTickMsg:
		return m, tea.Batch(updateTickCmd(), probeUpdateCmd(m.update))
	case updateProbeMsg:
		m.update.path, m.update.ver = msg.path, msg.ver
		m.update.hint = driftHint(version(), msg.ver)
		return m, nil
	case sizeRetryMsg:
		if m.ready {
			return m, nil
		}
		pw, ph := tmuxPaneSize()
		tracef("sizeRetry attempt=%d tmux pane size=%dx%d", msg.attempt, pw, ph)
		if pw > 0 && ph > 0 {
			return m.handle(tea.WindowSizeMsg{Width: pw, Height: ph})
		}
		if msg.attempt+1 >= sizeRetryMax {
			return m, nil
		}
		return m, sizeRetryCmd(msg.attempt + 1)
	case settleMsg:
		tracef("settleMsg re-store")
		// The first transmitView (in the WindowSizeMsg handler) runs before
		// bubbletea switches to the alt-screen, so on a freshly spawned window
		// (e.g. a ghostty window outside tmux) the initial store doesn't stick.
		// Re-storing here — now that the alt-screen is active — is what a resize
		// would otherwise have to do.
		return m, tea.Batch(m.restoreView(), m.kickVector())
	case tea.FocusMsg:
		// Focus back on a pane whose store may have been dropped while its window
		// was off screen. The tick catches this too, but only up to 1.5s later —
		// long enough to watch the boxes sit blank.
		tracef("focus re-store")
		m.visible = true
		return m, tea.Batch(m.restoreView(), m.kickVector())
	case rasterPaintMsg:
		if msg.gen == m.rasterGen {
			m.paintRaster()
		}
		return m, nil
	case cacheKickMsg:
		return m, m.startCache(msg)
	case cacheFilledMsg:
		return m, m.cacheFilled(msg)
	case cacheWarmedMsg:
		m.noteCacheFailed(msg.failed)
		return m, nil
	case decodeKickMsg:
		if msg.gen != m.decodeGen {
			return m, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		m.decodeCancel = cancel
		w, h := m.previewBoxPx()
		return m, decodeCmd(ctx, msg.gen, m.curImgPath, w, h)
	case decodedMsg:
		// Only the latest request for the current selection lands.
		if msg.gen != m.decodeGen || msg.path != m.curImgPath {
			return m, nil
		}
		m.cancelDecode()
		if msg.img == nil {
			// Undecodable: fall back to the no-zoom geometry of an unknown size. The
			// crop was never visibly applied, since no pixels existed.
			tracef("decode failed: %s", msg.path)
			m.curImg, m.curSize, m.curImgPath = nil, image.Point{}, ""
			m.resetZoom()
			m.syncMinimap()
			return m, tea.Batch(m.schedulePaint(), m.releaseFailedHold())
		}
		// curSize takes the decoded size, so a re-capture at the same path with
		// new dimensions can't leave geometry and pixels disagreeing.
		m.curImg, m.curSize, m.curScale = msg.img, msg.src, msg.scale
		if bw, bh := m.previewBoxPx(); workingScale(msg.src, bw, bh) > msg.scale {
			m.requestDecode() // the box grew while this decode ran
		}
		release := m.releaseFailedHold()
		// Full crop: transmitView already stored the right frame from cachedPNG.
		// d2 on kitty: every crop change scheduled a sharp resvg render of it; a
		// bitmap re-store could overwrite that with a blurrier frame.
		if m.crop.isFull() || (m.curVector() != "" && m.backend == backendKitty) {
			return m, release
		}
		m.transmitPreviewOnly()
		return m, tea.Batch(m.schedulePaint(), release)
	}
	return m, nil
}

// openSelected launches the default app for the selected image (mode "") or its
// containing folder (mode "dir"), detached so it doesn't block the TUI.
func (m galleryModel) openSelected(mode string) {
	if len(m.images) == 0 {
		return
	}
	target := m.images[m.cursor].Path
	if mode == "dir" {
		target = filepath.Dir(target)
	}
	_ = exec.Command(openTool(runtime.GOOS), target).Start() //nolint:gosec // target is a local image path; args are not shell-interpreted
}

// openTool is the OS "open this path with its default app" launcher: macOS ships
// open, everything else uses the freedesktop xdg-open.
func openTool(goos string) string {
	if goos == "darwin" {
		return "open"
	}
	return "xdg-open"
}

// copySelected copies the current image onto the system clipboard and records a
// one-line result in m.status for the footer.
func (m *galleryModel) copySelected() {
	if len(m.images) == 0 {
		return
	}
	var out io.Writer
	if m.tty != nil {
		out = m.tty
	}
	kind, err := copyImageToClipboard(m.images[m.cursor].Path, m.termname, out)
	if err != nil {
		m.status = "copy failed: " + err.Error()
		return
	}
	m.status = kind.status()
}

// dragSelected hands the selected image to an external GUI drag-source so it can
// be dropped into another app, falling back to the clipboard with a hint when no
// helper is installed. Records a one-line result in m.status for the footer.
func (m *galleryModel) dragSelected() {
	if len(m.images) == 0 {
		return
	}
	if m.dragNative {
		// Native kitty: dragging the image already exports it (armed at startup);
		// the d key just surfaces that for anyone who reaches for a key.
		m.status = "Drag the image out with your mouse"
		return
	}
	if name := runDragHelper(m.images[m.cursor].Path); name != "" {
		m.status = "Opened drag window (" + name + ")"
		return
	}
	m.copySelected()
	m.status += dragFallbackHint(runtime.GOOS)
}

// dragFallbackHint explains why the d key copied instead of dragging. macOS has
// no CLI drag-source helper, so only kitty offers native drag there; Linux also
// has the ripdrag/dragon GTK helpers.
func dragFallbackHint(goos string) string {
	if goos == "darwin" {
		return " (drag-out needs kitty; copied to clipboard)"
	}
	return " (drag-out needs kitty or ripdrag/dragon)"
}

// handleDragEvent drives the OSC 72 round-trip from inbound terminal events
// (delivered as uv.UnknownOscEvent). When the user starts dragging after the d
// key armed us, we answer the gesture with the MIME offer, the file:// URI data,
// and the initiate; the terminal's t=E reply ends it. Every inbound payload is
// logged so a first live test reveals kitty's actual frames if tuning is needed.
func (m *galleryModel) handleDragEvent(payload string) {
	if !m.dragNative {
		return
	}
	switch {
	case isDragGesture(payload):
		// Zoomed in, a mouse drag pans the image (gallery_mouse.go), so leave the
		// gesture alone. Only the preview is draggable, and dragInFlight keeps a
		// second drag from starting mid-drag.
		if m.dragInFlight || !m.crop.isFull() || !m.gestureOverPreview(payload) {
			return
		}
		if m.tty != nil && len(m.images) > 0 {
			m.dragInFlight = true
			m.tty.WriteString(dragOfferSeq())                                //nolint:errcheck,gosec // best-effort tty escape-sequence write
			m.tty.WriteString(dragDataSeq(fileURI(m.images[m.cursor].Path))) //nolint:errcheck,gosec // best-effort tty escape-sequence write
			// While the selection is still decoding curImg is nil and dragIconFrames
			// omits the icon, so the terminal shows its default.
			for _, f := range dragIconFrames(m.curImg) {
				m.tty.WriteString(f) //nolint:errcheck,gosec // best-effort tty escape-sequence write
			}
			m.tty.WriteString(dragInitiateSeq()) //nolint:errcheck,gosec // best-effort tty escape-sequence write
			m.status = "Dragging out…"
		}
	case isDragFinished(payload):
		m.dragInFlight = false
		if dragWasCancelled(payload) {
			m.status = "Drag cancelled"
		} else {
			m.status = "Dragged out"
		}
	case isDragError(payload):
		m.dragInFlight = false
		m.status = "Drag failed: " + payload
	}
}

// gestureOverPreview reports whether a drag gesture's cell coordinates land on
// the preview image, so dragging the filmstrip or margins doesn't export the
// selection. If the coordinates can't be parsed, it allows the drag rather than
// silently swallowing it.
func (m galleryModel) gestureOverPreview(payload string) bool {
	x, okx := oscInt(payload, "x=")
	y, oky := oscInt(payload, "y=")
	if !okx || !oky {
		return true
	}
	return m.previewRect().contains(x, y)
}

func (m galleryModel) View() tea.View {
	content := "Loading..."
	if m.ready {
		content = m.renderView()
	}
	if traceEnabled && time.Since(traceStart) < time.Second {
		tracef("View emit ready=%v len=%d", m.ready, len(content))
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	// Focus-in is the fast signal that a dropped store needs redoing; tmux only
	// forwards it with focus-events on, so the tick poll stays the backstop.
	v.ReportFocus = true
	return v
}

// actionRow is the footer's second line: the pending-deletion countdown when a
// deletion is in flight, else a transient status, else the action-key hints.
func (m galleryModel) actionRow() string {
	actionKeys := "↵ open · O folder · y copy · d drag · x del · s split · L legend · r reload · q quit"
	if m.pending != nil {
		line := fmt.Sprintf("✗ Deleting %s  %s — u to undo",
			m.pending.name, countdownBar(time.Until(m.pending.deadline), undoWindow, 5))
		return lipgloss.NewStyle().Foreground(m.dangerColor).Render(truncateToWidth(line, m.width))
	}
	if m.status != "" {
		return lipgloss.NewStyle().Foreground(m.selColor).Render(truncateToWidth(m.status, m.width))
	}
	return lipgloss.NewStyle().Foreground(m.hintFg).Render(truncateToWidth(actionKeys, m.width))
}

// emptyState is the centered placeholder shown until the first image lands.
func (m galleryModel) emptyState() string {
	icon := lipgloss.NewStyle().Foreground(m.selColor).Bold(true).Render(galleryTitleIcon + "  " + galleryTitle)
	status := lipgloss.NewStyle().Foreground(m.textFg).Render("No images yet")
	hint := lipgloss.NewStyle().Foreground(m.hintFg).Render("Draw a D2 diagram or share a screenshot — it appears here automatically.")
	block := lipgloss.JoinVertical(lipgloss.Center, icon, "", status, "", hint)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, block)
}

func (m galleryModel) renderView() string {
	if len(m.images) == 0 {
		return m.emptyState()
	}

	selColor, dimColor := m.selColor, m.dimColor

	// Big preview of the selected image, framed and centered above the filmstrip.
	// The region keys / breadcrumb for the current entry ride on the box's top
	// border as a title, so they sit right on the image rather than floating
	// above it; blank for a plain image, leaving a plain border.
	var preview string
	switch m.backend {
	case backendKitty:
		if lg := m.legend.stored; lg.cols > 0 {
			preview = placeholderBlockOver(m.previewID(), m.l.previewW, m.l.previewH, m.legendID(), lg.cols, lg.rows)
		} else {
			preview = placeholderBlock(m.previewID(), m.l.previewW, m.l.previewH)
		}
	case backendRaster:
		preview = blankBlock(m.l.previewW, m.l.previewH)
	default:
		// Until pixels land renderZoom serves the unzoomed original; caching that
		// under the zoomed crop would keep showing it after the decode.
		crop := m.crop
		if m.curImg == nil {
			crop = fullCrop()
		}
		preview = cachedSymbols(m.images[m.cursor].Path, m.l.previewW, m.l.previewH, crop, func() string {
			return m.renderZoom(m.l.previewW, m.l.previewH)
		})
	}
	context := ""
	if m.curVector() != "" {
		context = "diagram: ⇥ region · ] [ drill"
	}
	if m.regions != nil && m.regionIdx >= 0 {
		if r, ok := m.focusedRegion(); ok {
			context = "region: " + r.path + " · ⇥ next · ⇧⇥ back · ] [ drill · esc exit"
		}
	}
	frameColor := selColor
	if len(m.images) > 0 && m.isPending(m.images[m.cursor]) {
		frameColor = m.dangerColor
	}
	preview = borderWithTitle(preview, m.l.previewW, context, frameColor)
	previewH := m.height - m.l.stripH - 6 // title + subtitle + filmstrip(stripH+2) + legend(2)
	previewArea := lipgloss.Place(m.width, previewH, lipgloss.Center, lipgloss.Center, preview)

	// Centered title + subtitle (current image).
	hintFg, textFg := m.hintFg, m.textFg
	center := func(s string) string { return lipgloss.PlaceHorizontal(m.width, lipgloss.Center, s) }
	versionChip := lipgloss.NewStyle().Foreground(hintFg).Render("  " + version())
	if m.update.hint != "" {
		versionChip += lipgloss.NewStyle().Foreground(selColor).
			Render(" → " + m.update.hint + " · restart pane")
	}
	title := center(lipgloss.NewStyle().Foreground(selColor).Bold(true).Render(galleryTitleIcon+"  "+galleryTitle) +
		versionChip)
	capText := m.images[m.cursor].caption()
	capFg := textFg
	if m.isPending(m.images[m.cursor]) {
		capText = "✗ " + capText
		capFg = m.dangerColor
	}
	subtitle := center(lipgloss.NewStyle().Foreground(capFg).Render(
		truncateToWidth(fmt.Sprintf("[%d/%d]  %s", m.cursor+1, len(m.images), capText), m.width)))

	// Filmstrip window: each thumb framed; the selected thumb's frame is colored.
	start := stripStart(m.cursor, m.l.stripCols, len(m.images))
	hgap := lipgloss.NewStyle().Width(stripGutter).Height(m.l.stripH + 2).Render("")
	var cells []string
	for s := 0; s < m.l.stripCols; s++ {
		idx := start + s
		if idx >= len(m.images) {
			break
		}
		if s > 0 {
			cells = append(cells, hgap)
		}
		var thumb string
		switch m.backend {
		case backendKitty:
			thumb = placeholderBlock(m.stripID(s), m.l.stripW, m.l.stripH)
		case backendRaster:
			thumb = blankBlock(m.l.stripW, m.l.stripH)
		default:
			path := m.images[idx].Path
			thumb = cachedSymbols(path, m.l.stripW, m.l.stripH, m.crop, func() string { return path })
		}
		border := dimColor
		if idx == m.cursor {
			border = selColor
		}
		if m.isPending(m.images[idx]) {
			border = m.dangerColor
		}
		cells = append(cells, lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(border).Render(thumb))
	}
	filmstrip := lipgloss.PlaceHorizontal(m.width, lipgloss.Center,
		lipgloss.JoinHorizontal(lipgloss.Top, cells...))

	// Bottom legend: two universal rows that never change — view/navigation
	// keys on the first, actions on the second. Zoom and pan sit here because
	// they apply to plain images and diagrams alike; the region keys ride on the
	// preview's top border instead (see above).
	hintStyle := lipgloss.NewStyle().Foreground(hintFg)
	navKeys := "h/l move · n/p page · g/G ends · z/Z zoom · f fill · hjkl pan/switch · 0 reset"
	second := m.actionRow()
	legend := lipgloss.JoinVertical(lipgloss.Left,
		center(hintStyle.Render(truncateToWidth(navKeys, m.width))),
		center(second))

	return lipgloss.JoinVertical(lipgloss.Left, title, subtitle, previewArea, filmstrip, legend)
}

// borderWithTitle frames inner in a rounded box (innerW = inner content width)
// and embeds title in the top edge, like "╭─ title ────╮". An empty title gives
// a plain border. The title is truncated to leave at least one trailing dash.
func borderWithTitle(inner string, innerW int, title string, c imgcolor.Color) string {
	style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(c)
	box := style.Render(inner)
	if title == "" {
		return box
	}
	mid := "─ " + title + " "
	if lipgloss.Width(mid) > innerW-1 {
		mid = truncateToWidth(mid, innerW-1)
	}
	mid += strings.Repeat("─", innerW-lipgloss.Width(mid))
	top := lipgloss.NewStyle().Foreground(c).Render("╭" + mid + "╮")
	lines := strings.SplitN(box, "\n", 2)
	if len(lines) == 2 {
		return top + "\n" + lines[1]
	}
	return top
}

// truncateToWidth cuts s to at most w display columns, on a rune boundary —
// the countdown line packs multibyte glyphs (▓ ░ ✗ —) and an interpolated
// diagram/user name, so a byte slice could split a multibyte rune mid-sequence.
func truncateToWidth(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	var out strings.Builder
	for _, r := range s {
		prefix := out.String() + string(r)
		if lipgloss.Width(prefix) > w {
			break
		}
		out.WriteRune(r)
	}
	return out.String()
}

// thmColor reads a tmux @thm_* color option, falling back per theme.
func (m galleryModel) thmColor(opt, dark, light string) imgcolor.Color {
	out, err := exec.Command("tmux", "show", "-gv", opt).Output() //nolint:gosec // args built by the tool, not shell-interpreted
	if err == nil {
		if v := strings.TrimSpace(string(out)); v != "" {
			return lipgloss.Color(v)
		}
	}
	if m.theme == "light" {
		return lipgloss.Color(light)
	}
	return lipgloss.Color(dark)
}

// runGallery is the entry point called by main with the key/pane positional arg.
func runGallery(pane, start string, printPosition bool) error {
	tty, _ := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	theme := themestate.Detect()
	// Init tracing before the first load so its owner decision is captured too.
	traceInit(pane)
	images := loadManifest(pane, theme)
	termname := termName()
	relayTerm, relayed := relayTermName()
	if relayed {
		termname = relayTerm
	}
	var backend gridBackend
	var rasterFmt string
	// The DA1 probe measures tmux's compile-time sixel support, which says
	// nothing about a relay's terminal, so the relay path never probes; it
	// trusts OG_RELAY_GRAPHICS instead (see chooseRelayBackend).
	if relayed || bridged() {
		backend, rasterFmt = chooseRelayBackend(termname, os.Getenv("OG_RELAY_GRAPHICS"))
	} else {
		backend, rasterFmt = chooseGridBackend(termname, os.Getenv("TMUX") != "", os.Getenv("TERM_PROGRAM"), os.Getenv("LC_TERMINAL"), os.Getenv("WEZTERM_PANE"), os.Getenv("TERM"), probeSixel)
	}
	tracef("start backend=%v nimg=%d tmux=%v term=%q", backend, len(images), os.Getenv("TMUX") != "", termname)
	// Only the kitty backend maps cells to pixels; on the others the query would
	// block for its timeout and a late reply could land on bubbletea's stdin, where
	// a digit is a navigation key.
	cellW, cellH := cellPxW, cellPxH
	if backend == backendKitty {
		cellW, cellH = measureCellPx(relayed, os.Getenv("AEYE_CELL_PX"), tmuxRelayCellPx, queryCellPx)
	}
	tracef("cell size %dx%d px", cellW, cellH)
	m := galleryModel{
		pane:         pane,
		cellW:        cellW,
		cellH:        cellH,
		splitAxis:    tmuxPaneAxis(),
		images:       images,
		backend:      backend,
		rasterFormat: rasterFmt,
		theme:        theme,
		tty:          tty,
		termname:     termname,
		mtime:        manifestMtime(pane),
		visible:      paneVisible(),
		cursor:       max(0, len(images)-1),
		pinned:       true,
		crop:         fullCrop(),
		ownerGone:    ownerWatch(),
		// OSC 72 can't cross tmux and only kitty implements it; probe only there,
		// where the query still confirms the running version actually supports it.
		dragNative: os.Getenv("TMUX") == "" && strings.HasPrefix(termName(), "xterm-kitty") && probeDragProtocol(),
		bridged:    bridgedPolicy(relayed),
		tick:       &tickSnapshot{},
		seen:       readSeen(pane),
	}
	if i, ok := startIndex(images, start); ok {
		m.cursor, m.pinned = i, false
	}
	if backend == backendKitty {
		m.animMode = animModeFor(termname, os.Getenv("AEYE_ANIMATE"))
	}
	// Record the initial selection and its size now, so zoom geometry works on the
	// first keystroke. Its pixels decode once the first WindowSizeMsg sizes the
	// box the working copy is capped against (input is gated on ready until then).
	m.ensureDecoded()
	// Resolve theme colors once (each is a tmux subprocess; don't do it per frame).
	m.selColor = m.thmColor("@thm_mauve", "#cba6f7", "#8839ef")
	m.dimColor = m.thmColor("@thm_surface_1", "#45475a", "#bcc0cc")
	m.hintFg = m.thmColor("@thm_subtext_0", "#a6adc8", "#6c6f85")
	m.textFg = m.thmColor("@thm_text", "#cdd6f4", "#4c4f69")
	m.dangerColor = m.thmColor("@thm_red", "#f38ba8", "#d20f39")
	// Teardown on pane-kill (toggle-off SIGTERM/SIGHUP), not just q.
	if tty != nil {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGHUP)
		go func() {
			<-sig
			clearPaneImages(tty, pane)
			os.Exit(0)
		}()
	}
	opts := programOptions(backend)
	final, err := tea.NewProgram(m, opts...).Run()
	if tty != nil {
		clearPaneImages(tty, pane)
		_ = tty.Close()
	}
	if fm, ok := final.(galleryModel); ok && printPosition {
		writePosition(os.Stdout, fm)
	}
	return err
}

// colorProfileFor returns the color profile to pin for the given backend, or
// colorprofile.Unknown if bubbletea's own env/terminfo detection should
// decide. The kitty backend encodes the kitty image id as the placeholder
// cell's 24-bit foreground color, which is protocol data, not a color to
// approximate — so it must always get TrueColor.
func colorProfileFor(backend gridBackend) colorprofile.Profile {
	if backend == backendKitty {
		return colorprofile.TrueColor
	}
	return colorprofile.Unknown
}

// programOptions returns the tea.ProgramOptions for the given backend.
func programOptions(backend gridBackend) []tea.ProgramOption {
	if p := colorProfileFor(backend); p != colorprofile.Unknown {
		return []tea.ProgramOption{tea.WithColorProfile(p)}
	}
	return nil
}

// termName returns the outer client terminal name (for backend selection).
func termName() string {
	self := selfPaneID()
	if self == "" {
		return os.Getenv("TERM")
	}
	out, err := exec.Command("tmux", "display-message", "-p", "-t", self, "#{client_termname}").Output() //nolint:gosec // fixed tmux binary; args built by the tool, not shell-interpreted
	if err != nil {
		return os.Getenv("TERM")
	}
	return strings.TrimSpace(string(out))
}

// relayTermName reports whether every client attached to THIS pane's session
// is control-mode (a relay-only session) and, if so, the first non-empty
// client_termname those relays advertise. Outside tmux, without a tty-resolved pane, on
// error, with no clients, or with any interactive client, returns ("", false)
// so callers keep the normal path. A package var so tests can fake the relay
// edge without a tmux server.
var relayTermName = tmuxRelayTermName

func tmuxRelayTermName() (string, bool) {
	if os.Getenv("TMUX") == "" {
		return "", false
	}
	// Must scope to this pane's session: bare list-clients is server-wide, so a
	// real client on any other session would defeat the relay gate.
	pane := selfPaneID()
	if pane == "" {
		return "", false
	}
	out, err := exec.Command("tmux", relayListClientsArgs(pane)...).Output() //nolint:gosec // fixed tmux binary; args built by the tool, not shell-interpreted
	if err != nil {
		return "", false
	}
	return parseRelayTermName(string(out))
}

// bridgedPolicy reports whether the viewer's frame policy (raw-vs-encoded
// frames, pan throttle — see preferEncodedFrame/panFrameGapFor) should treat
// the session as bridged: either the AEYE_BRIDGED force-on, or the relay
// detection this pane's tmux session reports right now.
func bridgedPolicy(relayed bool) bool { return bridged() || relayed }

// relayListClientsArgs builds the session-scoped list-clients argv. -t <pane>
// resolves to the pane's session; omitting it lists every client on the
// server and is a false-negative bug for the sixel gate.
func relayListClientsArgs(pane string) []string {
	return []string{"list-clients", "-t", pane, "-F", "#{client_control_mode} #{client_termname}"}
}

// parseRelayTermName interprets `tmux list-clients -F '#{client_control_mode}
// #{client_termname}'` output. All-control with ≥1 client → (first non-empty
// termname, true); anything else → ("", false).
func parseRelayTermName(out string) (string, bool) {
	out = strings.TrimSpace(out)
	if out == "" {
		return "", false
	}
	var term string
	n := 0
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		n++
		mode, name, _ := strings.Cut(line, " ")
		if mode != "1" {
			return "", false
		}
		if term == "" && name != "" {
			term = name
		}
	}
	if n == 0 {
		return "", false
	}
	return term, true
}

// hasControlClient reports whether any non-empty line in `tmux list-clients -F
// '#{client_control_mode} #{client_termname}'` output has control mode "1".
func hasControlClient(out string) bool {
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		mode, _, _ := strings.Cut(line, " ")
		if mode == "1" {
			return true
		}
	}
	return false
}

// tmuxPaneSize returns the viewer's own tmux pane size in cells, or 0,0 when it
// can't be determined (not in tmux, or tmux can't resolve it yet). Used to
// recover when bubbletea's first WindowSizeMsg is a bogus 0×0.
func tmuxPaneSize() (int, int) {
	self := selfPaneID()
	if self == "" {
		return 0, 0
	}
	out, err := exec.Command("tmux", "display-message", "-p", "-t", self, "#{pane_width} #{pane_height}").Output() //nolint:gosec // fixed tmux binary; args built by the tool, not shell-interpreted
	if err != nil {
		return 0, 0
	}
	var w, h int
	fmt.Sscanf(strings.TrimSpace(string(out)), "%d %d", &w, &h) //nolint:errcheck,gosec // zero w/h on parse failure is the intended fallback
	return w, h
}

// paneVisible reports whether the image store can currently reach the terminal.
// Indirected so tests can drive the transition without a tmux server.
var paneVisible = tmuxPaneVisible

// tmuxPaneVisible asks tmux whether this pane is on screen. tmux discards DCS
// passthrough written by a pane no client is displaying, so a store issued then
// is lost while its placeholder cells survive in the pane's screen buffer —
// blank boxes that no repaint fixes. Outside tmux nothing intercepts the write,
// so assume reachable.
func tmuxPaneVisible() bool {
	if os.Getenv("TMUX") == "" {
		return true
	}
	self := selfPaneID()
	if self == "" {
		return true
	}
	visible, _ := queryTickProbe(self)
	return visible
}

const paneVisibleFormat = "#{window_active} #{session_attached} #{window_zoomed_flag} #{pane_active}"

// tickProbe is paneVisible and relayTermName's relayed flag in one tmux
// invocation — the idle poll's only subprocess. A package var so tests can
// fake it alongside the other two.
var tickProbe = tmuxTickProbe

func tmuxTickProbe() (visible, relayed bool) {
	pane := selfPaneID()
	if os.Getenv("TMUX") == "" || pane == "" {
		_, relayed = relayTermName()
		return paneVisible(), relayed
	}
	return queryTickProbe(pane)
}

func queryTickProbe(pane string) (visible, relayed bool) {
	// -t is load-bearing: an untargeted display-message evaluates window_active
	// against the session's current window, where it is always 1 — which hides
	// the very transition this exists to catch.
	args := append([]string{"display-message", "-p", "-t", pane, paneVisibleFormat, ";"}, relayListClientsArgs(pane)...)
	out, err := exec.Command("tmux", args...).Output() //nolint:gosec // fixed tmux binary; args built by the tool, not shell-interpreted
	if err != nil {
		return true, false
	}
	return parseTickProbe(string(out))
}

// parseTickProbe splits combined `display-message ... ; list-clients ...`
// output into visibility and relay-only state.
func parseTickProbe(out string) (visible, relayed bool) {
	first, rest, _ := strings.Cut(out, "\n")
	_, relayed = parseRelayTermName(rest)
	return parsePaneVisible(first, hasControlClient(rest)), relayed
}

// parsePaneVisible mirrors tmux's own gate: tty_write skips interactive clients
// whose current window isn't the pane's, and window_pane_visible hides every
// non-active pane of a zoomed window. A control-mode client (such as a mirror
// relay) consumes pane output even when window_active is 0, so it keeps
// non-current windows visible while detached sessions and zoomed-other panes
// still hide them. Pane focus plays no part.
func parsePaneVisible(out string, controlClient bool) bool {
	var windowActive, attached, zoomed, paneActive int
	if _, err := fmt.Sscanf(strings.TrimSpace(out), "%d %d %d %d",
		&windowActive, &attached, &zoomed, &paneActive); err != nil {
		return true
	}
	if attached == 0 || (windowActive == 0 && !controlClient) {
		return false
	}
	return zoomed == 0 || paneActive == 1
}

// manifestMtime returns the manifest file's mtime in ns, or 0 if absent.
func manifestMtime(pane string) int64 {
	fi, err := os.Stat(manifestPath(pane))
	if err != nil {
		return 0
	}
	return fi.ModTime().UnixNano()
}

// neighborForKey maps a ctrl+hjkl keypress to a kitty neighboring_window
// direction. Bare h/l/j/k are gallery nav and are not handled here.
func neighborForKey(key string) (string, bool) {
	switch key {
	case "ctrl+h":
		return "left", true
	case "ctrl+j":
		return "down", true
	case "ctrl+k":
		return "up", true
	case "ctrl+l":
		return "right", true
	}
	return "", false
}

// kittyNeighbor moves kitty focus to the neighbouring window. Inert off-kitty:
// KITTY_LISTEN_ON is set only for windows kitty launched with remote control, so
// this is a no-op in tmux-split mode or any non-kitty host.
func kittyNeighbor(dir string) {
	if os.Getenv("KITTY_LISTEN_ON") == "" {
		return
	}
	_ = exec.Command("kitty", "@", "action", "neighboring_window", dir).Run() //nolint:gosec // args built by the tool, not shell-interpreted
}

// digitKey maps "1".."9" to 1..9, else 0.
func digitKey(s string) int {
	if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
		return int(s[0] - '0')
	}
	return 0
}
