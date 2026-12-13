# aeye: D2 diagrams in the carousel

**Date:** 2026-06-11
**Status:** Design approved, pending spec review
**Origin:** Brainstormed out of the D2 non-goal in `docs/2026-06-10-design.md` (§Non-Goals 1).

## Summary

Let the agent draw diagrams that appear in the carousel. When a diagram would
clarify an explanation, the agent **`Write`s a `.d2` file** to a scratch dir; a
`PostToolUse` hook — the same surface that already captures images — renders it
**browser-free** (`d2 → svg → resvg → png`) into the per-pane manifest, and the
carousel shows it like any other image.

This reuses the proven `images.sh` machinery (PostToolUse payload, `cwd`-relative
path resolution, manifest keying) instead of parsing the transcript, so there is
no new, unverified hook pattern. The cost is one visible `Write` tool call per
diagram — but the chat prose stays clean (no raw ```` ```d2 ```` block clutters
the reply).

Two behavioral decisions shape the feature:

- **Agent-proactive** — the agent decides when a diagram helps and writes one
  unprompted (not gated behind a user request or a slash command). This requires
  the "when to diagram" guidance to be *ambient* (in context every turn), so it
  is injected by a `SessionStart` hook — but only when a carousel host is
  present (see §Host-gating).
- **Auto-open once per session** — the first diagram of a session opens the
  carousel so the user notices it exists; after that, diagrams render to the
  manifest silently (the carousel refreshes if open, and is never force-opened
  again).

The manifest JSONL stays the stable interface — diagrams are appended as
ordinary `type:"image"` entries, so the viewer needs **zero display changes**.

## Goals

- The agent proactively writes `.d2` files where a picture beats prose
  (architecture, data flow, state machines, pipelines, entity relationships).
- A `PostToolUse` hook renders those files to PNG browser-free and appends them
  to the manifest; the carousel displays them with no viewer-display changes.
- The carousel auto-opens **once per session** on the first diagram, then leaves
  open/closed state under user control.
- The proactive nudge loads only where it can pay off (tmux or kitty-graphics
  host present).

## Non-Goals (explicit, to prevent scope creep)

1. **Codebase scanning / infra-from-code generation.** Tools like
   `heathdutton/claude-d2-diagrams` scan Terraform/K8s/Docker to *generate*
   architecture docs as committed files. Out of scope — this feature only
   renders a diagram the agent is *already drawing* to explain something.
2. **Mermaid for GitHub docs.** GitHub renders Mermaid inline but not D2; D2
   renders browser-free for the terminal but Mermaid's renderer needs Chromium.
   These are different surfaces with a separate authoring guideline ("emit D2 for
   the carousel, Mermaid for GitHub docs") — not part of this skill, and there is
   **no** Mermaid→D2 transpilation step (no reliable converter exists; the agent
   emits the right language per surface).
3. ~~**Animated diagrams.**~~ Lifted in #371; see §Animated diagrams (#371).
4. **D2 syntax auto-fix.** On a parse error the hook skips and logs (see §Error
   handling). We borrow the *validate* instinct, not the auto-fix machinery.

## Architecture

### Three components

**(a) Ambient guidance — `SessionStart` hook.**
Injects the "when to diagram" guidance into context every session (via the
hook's stdout / `additionalContext`), gated to hosts where the carousel can
render (see §Host-gating). The full guidance
(~10 lines) lives here so the agent's judgment about *when* to diagram is
reliable, not just a pointer:

- `Write` a `.d2` file when a diagram clarifies: architecture, data flow, state
  machines, pipelines, entity relationships.
- Write it to the **scratch dir the hook injects** (an absolute path under the
  carousel state dir, *outside* any repo — so `git status` stays clean and there
  is no cleanup burden); never into the working project.
- Do **not** diagram trivial/linear/one-step things; one diagram per concept;
  prose stays primary — a diagram supplements, never replaces, the explanation.

Because the agent needs a concrete absolute path to write to, the `SessionStart`
hook resolves the scratch dir (`<state-dir>/images/diagrams/src/`) and embeds it
literally in the injected text — the agent does not have to guess env vars. The
detailed d2 dialect/cheatsheet stays in an on-demand skill body (loaded only when
actually drawing) to keep the ambient footprint small.

**(b) Render hook — `PostToolUse` hook (`adapters/claude-code/plugin/scripts/diagrams.sh`).**
Fires after every tool call; structured like `images.sh`:

1. **Fast-bail:** read `tool_input.file_path` from the payload; exit immediately
   unless it ends in `.d2` and the file exists (resolving relative paths against
   `cwd`, exactly as `images.sh` does). The hook runs on *every* tool call, so the
   non-diagram path stays cheap.
2. Derive the manifest key with the **exact same logic as `images.sh`**:
   `${TMUX_PANE:-${CLAUDE_CODE_SESSION_ID}}`, strip a leading `%`, and apply the
   same `^[A-Za-z0-9_@:.-]+$` traversal guard — otherwise diagrams land in a
   different manifest than the captured images and the carousel splits in two.
3. Content-hash the `.d2` file contents → `<hash>.png`. **Render** only if that
   file is absent (re-writing identical source is a no-op; an edited diagram is a
   new hash). Render browser-free: `d2 <file.d2> <hash>.svg` then
   `resvg <hash>.svg <hash>.png` — never `d2 ... .png` (that shells to Chromium).
4. **Append** `{type:"image", path, source:"d2", ts, mtime}` to the per-pane
   manifest — guarded by a `path`-dedup check (mirroring `images.sh`'s
   `(path,mtime)` guard), *independent* of the render step, so a diagram missing
   from the manifest is re-added even when its PNG is already cached. The viewer
   decodes only `path` + `source` (`gallery_render.go:14`), so `type`/`ts`/`mtime`
   are inert decoration kept for manifest-format parity; `source:"d2"` records
   provenance.
5. If a new diagram rendered **and** this session has not auto-opened yet, call
   the viewer in `--ensure-open` mode and drop the once-per-session marker (see
   §Auto-open).

This hook coexists with `images.sh` under `PostToolUse` (the two fire
independently on the same event — the design already anticipates multiple
PostToolUse hooks). It triggers on any tool whose target is a `.d2` file —
`Write`, `Edit`, or `MultiEdit` — so editing a diagram re-renders it.

**Why not a `Stop` hook?** The earlier design read the transcript on `Stop` and
parsed ```` ```d2 ```` blocks. Nothing in aeye or lazytmux reads
`transcript_path` today, making that an unproven pattern; the `.d2`-file route
reuses the verified `PostToolUse` surface and keeps the chat free of raw d2
source. We accept one visible `Write` tool call per diagram in exchange.

**(c) Viewer change — `--ensure-open` on `scripts/tmux-claude-images.sh`.**
Today the script *toggles* (an existing viewer is killed). Add an
`--ensure-open` flag that opens-if-closed and **no-ops if already open** (skips
the kill branch in `launch_tmux`/`launch_kitty`). Manual toggle behavior is
unchanged; only the hook uses `--ensure-open`.

### Storage: diagrams are primary artifacts, not cache

Rendered diagram PNG files live in **`${AEYE_DIR:-…}/images/diagrams/`** —
durable, alongside the manifest. The `.d2` sources the agent writes sit beside
them in **`images/diagrams/src/`**. Neither is placed in the transcode cache
(`aeye-imgcache`): that cache holds *derived* artifacts regenerable
from a source image, so it is safely evictable. A diagram PNG referenced by the
manifest must persist — cache eviction would leave dangling paths and gaps in the
carousel. (The `.d2` source surviving means a diagram is always re-renderable,
but the manifest points at the PNG, so the PNG is the artifact that must stay.)

### Data flow

```
agent Writes <scratch>/images/diagrams/src/<name>.d2
  → PostToolUse hook (diagrams.sh)
    → file_path ends in .d2 and exists? (bail if not)
    → hash contents → d2 file→svg→png → images/diagrams/<hash>.png
    → append {type:"image", source:"d2", …} to manifest (path-dedup)
    → first diagram this session? → tmux-claude-images --ensure-open + touch marker
  → carousel refreshes → diagram appears
```

## Decisions

### Host-gating (#3 from review)

The `SessionStart` injection is guarded by
`[[ -n $TMUX || -n $KITTY_LISTEN_ON ]]`. Without tmux or a kitty-graphics host
there is nowhere to display a diagram, so the nudge would be pure context waste
and chat clutter. Gating to a present host means the proactive bias appears only
where it can pay off — and a developer who never uses tmux/kitty never sees it.
No opt-out flag for now (YAGNI); add an env kill-switch later if the nudge proves
noisy *even with a host*.

### Auto-open once per session (#4 from review)

The first diagram of a session opens the carousel (so the user discovers it);
subsequent diagrams render to the manifest only (refresh-if-open, never
force-open). This avoids the nag where the hook reopens a carousel the user
deliberately closed. Mechanism: a per-key marker file
`${AEYE_DIR:-…}/images/<key>.opened`. First render with no marker →
`--ensure-open` + touch marker; later renders skip the open. No viewer changes
and no need to distinguish *how* the carousel was closed — which the stricter
"dismiss sentinel" alternative would have required (the Go viewer writing a
marker on `q`-quit). New diagrams still land in the manifest and appear the
moment the user reopens. (Minor: `.opened` markers are not garbage-collected;
they share the cleanup story of the per-key manifests themselves, and a reused
tmux pane id at most suppresses one auto-open — acceptable.)

### Browser-free rasterization; markdown left unsupported (#43)

The raster step is `d2 → svg → resvg → png`, never `d2 … .png`. d2 generates the
SVG in pure Go (LaTeX included — MathJax runs in a Go JS engine and is baked in
as `<path>` glyphs), but d2's *own* PNG export shells out to headless Chromium.
resvg (pure Rust) does the pixel step instead, keeping the pipeline hermetic and
cron/SSH-safe — the same reason D2 was chosen over Mermaid (whose renderer needs
Chromium) in the first place.

The one cost: resvg is a static SVG rasterizer and does not implement
`<foreignObject>`. d2 emits `|md` / `|markdown` block bodies as live HTML inside
a `<foreignObject>` (it defers their layout to a browser), so those nodes paint
blank while `d2` still exits 0 — a silent failure that looks like a missing
entity. `|code` (native `<text>`) and `|latex`/`|tex` (`<path>`) are pre-rendered
to SVG primitives at generation time and rasterize fine; only markdown is left as
deferred HTML.

**Rejected: a browser rasterizer to render markdown.** Headless Chromium /
Playwright / `d2 … .png` would paint `<foreignObject>` correctly, but adopting
one reverts the founding browser-free constraint for *every* diagram: ~200 MB of
Chromium + font/GPU libs, slower renders, and flakiness in headless/cron runs.
The payoff is small — markdown adds nothing over plain quoted labels +
`style.bold/italic/font-size` + `|latex`/`|code`, except mixed inline formatting
in one node, which is an anti-pattern for ≤12-node sketches. So markdown stays
unsupported: the SKILL and SessionStart guidance steer to plain labels, and after
a successful render the hook checks the generated SVG for `<foreignObject>` (the
exact element resvg drops) and surfaces a warning (`additionalContext` +
`render-errors.log`) instead of failing silently. Checking the rendered SVG
rather than grepping the source is exact — it catches every markdown syntax,
never false-positives on the literal text `|md` inside a label, and only fires
when a render actually happened (renderers absent stays a silent no-op). If rich
text is ever needed, the cheaper path is a targeted hybrid — the detection
already exists, so only those diagrams would opt into a browser raster behind an
env flag (e.g. `AEYE_D2_BROWSER=1`), leaving the default hermetic.

## Animated diagrams (#371)

D2's `style.animated: true` is CSS (`animation: dashdraw`) that resvg ignores, so the
static raster has no motion. The carousel now turns it into a looping kitty
animation on the selected preview.

- **Detection.** In the processed SVG: D2 `<path class="… animated-connection">`
  edges, plus the producer hooks `aeye-flow` (a path or its group: dots flow
  along the path direction), `aeye-pulse` (a shape: opacity pulse) and
  `aeye-glow` (a shape: soft brighten). An SVG with neither is not animated: no
  frames, no extra work, nothing extra transmitted.
- **Frame text.** `animate.go` is a pure function over the SVG. Frame k of n
  rewrites each animated path's `stroke-dashoffset` by k/n of one dash period,
  in D2's direction (sign of the offset, negated by `animation-direction:
  reverse`). The hooks get an injected `<style>` whose keyframe state is fixed per
  frame. Frame k is identical to frame k mod n, so the loop is seamless.
- **Rasterization.** One resvg run per frame, directly at the box size
  (`--width`/`--height`; resvg fits within both, keeping aspect) rather than at
  preview width and shrunk. Frames are straight-alpha RGBA (kitty `f=32` expects
  non-premultiplied). Per-framing files are named from the vector path with the
  mtime in the suffix, so a republish evicts the previous set; they live under
  the `aeye-anim-` prefix (evicted only within it). At most 4 run concurrently;
  a newer request cancels the in-flight ones (`exec.CommandContext`). Any
  failure leaves the static image.
- **Partial-rectangle frames.** Each frame is diffed against frame 0 in 16 px
  tiles. The changed rectangles go into one blob of raw RGBA that kitty reads via
  `O`/`S`; a frame's first rect creates it on a copy of the base (`c=1`,
  `X=1` replaces pixels instead of blending) and its other rects edit it (`r=`).
  A frame falls back to a full frame when the changed area exceeds 50 % or it
  needs more than 256 rects. `AEYE_ANIMATE=full` forces full frames.
- **Playback.** The root frame is `a=T`, the others `a=f`, then `a=a` sets the
  gap and loops forever. kitty runs the loop itself; aeye adds no timers. Each
  escape is written to the tty separately so the kernel's chunking of large tty
  writes can't interleave bubbletea output inside one.
- **Eligibility.** kitty termname only (not Ghostty: it lacks animation frames)
  and `AEYE_ANIMATE` not `0`. Bridged/relayed viewers qualify too, but their root
  frame and rect blob are zlib-compressed on disk and sent with `o=z`, because the
  bridge fetches every frame file over ssh. If either compressed file would exceed
  the 8 MiB per-file cap, the render is abandoned as soon as the compressed
  frames pass it and retried with a proportionally smaller frame count (down to
  8 frames); only if that still misses the cap is the preview static.
- **Zoom.** The visible crop animates. Only the crop window is rasterized, so a
  crop frame costs the same as a fit frame. During pan/zoom the preview is static;
  the animation re-attaches once the sharp crop lands.
- **Visibility.** No frame render starts and nothing is attached while the
  viewer is hidden. An in-flight render is cancelled on the visible-to-hidden
  edge, on a selection change and on a framing change (pan/zoom); an unchanged
  framing is not restarted.
- **Frame budget.** n = clamp(ceil(loop / 50 ms), 12, 80), with 12 when the loop
  length is unknown (hooks and D2 edges). Frames are streamed: frame 0 is kept,
  every other frame is diffed against it and dropped once its changed rects are
  packed (and zlib-compressed over the wire), so only frame 0, the 4 frames in
  flight and the packed rects are held. The packed bytes are limited to 96 MiB
  (the 8 MiB relay cap over the wire); past the limit the render stops and
  retries with n scaled to what fits (at least one fewer, never under 8). When
  even 8 whole frames overrun 96 MiB the diagram renders 8 frames at a reduced
  resolution that kitty scales up. Hook-only loops keep a 100 ms gap, so 12 frames
  is 1.2 s; a SMIL loop's gap is loop / n.

### Measured

Headless harness: Xvfb + kitty 0.49.2 with software GL (llvmpipe), a scratch tmux
server with `allow-passthrough`, the real `aeye` binary. CPU in clock ticks at
100 Hz over 20 s.

Small diagram (3 nodes, 2 animated edges), visible:

| mode | aeye | kitty |
|---|---|---|
| static | 6 | 10 |
| partial | 10 | 1838 |
| full | 8 | 2075 |

Hidden (tmux window switched away): kitty 0 (partial) / 6 (full); aeye 6-9 (the
existing 1.5 s poll).

Large diagram (30 nodes, 40 animated edges; frames 539x1000 in a 1600x1000 box):

| | partial | full |
|---|---|---|
| one resvg frame | 137 ms, peak RSS 52 MB | same |
| 12 frames, wall (4 parallel) | ~550 ms | ~550 ms |
| blob | 4.6 MB (1144 rects) | 23.7 MB |
| escapes sent per attach | 261 KB | 2.7 KB |
| Go allocations during render (transient) | 281 MiB | 378 MiB |
| aeye RSS (static: 218 MB) | 273 MB | 288 MB |
| visible kitty CPU, ticks per 20 s | 1918 | 1903 |

The root frame is 2.2 MB. kitty RSS is unchanged (~182 MB) in all modes.

Caveat: kitty's visible CPU here is software-GL redraw of a 1400x900 window at
10 fps. On a GPU it should be far lower, but that was not measured. aeye's own
CPU while looping matches the static baseline.

## Error handling (define errors out of existence)

- **`d2` or `resvg` not on PATH** → hook no-ops silently, matching the viewer's
  "not installed → do nothing" convention.
- **Malformed d2** (`d2` exits non-zero) → skip that file, append the error to
  `images/diagrams/render-errors.log` (one line: timestamp + hash + stderr),
  **no manifest entry**. Never inject a broken image.
- **No tmux/kitty host** → `--ensure-open` no-ops, same as the toggle today.

## Known trade-offs (accepted)

- **A `Write` tool call is visible per diagram.** The agent writes a `.d2` file
  rather than printing the source inline, so the reply shows a `Write` tool-use
  (collapsed file diff) instead of a raw d2 block. Chat prose stays clean; the
  tradeoff is a tool call where a chat code block would otherwise be.
- **Render latency.** The diagram appears a beat after the `Write`, once the
  `PostToolUse` hook runs and the carousel refreshes.
- **Two new dependencies.** `d2` and `resvg` join `jq`/`tmux`/`kitty`. The
  viewer decodes raster only (no SVG path in `gallery_cache.go`), so `resvg` is
  mandatory for the browser-free pipeline. Both must be packaged in the flake;
  absent → graceful no-op.

## Testing

`bats` tests mirroring `tests/adapter.bats`, with fixture `PostToolUse` payloads
(like `tests/fixtures/hook-write-image.json`):

- `.d2` Write → asserts manifest entry + rendered PNG under `images/diagrams/`;
- duplicate Write (same contents) → asserts no second entry;
- malformed d2 → asserts skip + `render-errors.log` line, no manifest entry;
- `d2` absent on PATH → asserts clean no-op;
- fast-bail: non-`.d2` `file_path` → asserts no render / no entry;
- `Edit` of an existing `.d2` → asserts re-render (new hash, new entry);
- `--ensure-open` against an already-open pane → asserts it does **not** kill it;
- once-per-session: second diagram with marker present → asserts no second open.

## Files

| Path | Change |
|------|--------|
| `adapters/claude-code/plugin/scripts/diagrams.sh` | **new** — `PostToolUse` hook: on a `.d2` `Write`/`Edit`, render `d2→svg→png`, append manifest, once-per-session ensure-open. |
| `adapters/claude-code/plugin/scripts/diagram-guidance.sh` | **new** — `SessionStart` hook: host-gated ambient nudge with the resolved scratch dir embedded. |
| `adapters/claude-code/plugin/hooks/hooks.json` | add the second `PostToolUse` entry + a `SessionStart` registration. |
| `adapters/claude-code/plugin/skills/diagrams/SKILL.md` | **new** — on-demand d2 dialect/cheatsheet (sibling of `image-gallery`). |
| `scripts/tmux-claude-images.sh` | add `--ensure-open` (open-if-closed; no kill). |
| `flake.nix` | package `d2` + `resvg` into the plugin/devShell runtime. |
| `tests/diagrams.bats` | **new** — render/dedup/error/once-per-session tests. |
