# Installing aeye (agent guide)

A step-by-step install you can follow autonomously. After each step, **run the
verification command and confirm the output** before moving on — don't assume.

aeye has two parts:

1. **Two PATH binaries** — the `aeye` viewer and the
   `tmux-claude-images` toggle that opens it. The toggle launches the viewer
   into a fresh tmux/kitty pane, which resolves `aeye` from *that
   pane's* PATH — so **both must be on PATH**, not just the toggle.
2. **A capture adapter** — the Claude Code plugin (a PostToolUse hook) that
   records every image the session touches into a per-pane manifest, so the
   carousel has something to show.

You need both: binaries to *render*, plugin to *capture*.

## Step 0 — Check the host

The carousel renders into a tmux split or a kitty window. It needs **one** of:

- **tmux** — `[ -n "$TMUX" ]` is true, or `tmux info` succeeds.
- **kitty with remote control** — `[ -n "$KITTY_LISTEN_ON" ]`, which requires
  `allow_remote_control yes` + `listen_on …` in `kitty.conf`.

```bash
[ -n "$TMUX" ] && echo "host: tmux" || { [ -n "$KITTY_LISTEN_ON" ] && echo "host: kitty" || echo "NO HOST — install tmux or enable kitty remote control"; }
```

If neither is present the toggle just prints a hint and does nothing — fix the
host before continuing.

> Note: if you run tmux *inside* kitty, tmux always wins (the viewer opens as a
> tmux split). The kitty-window path is only for kitty **without** tmux.

## Step 1 — Install the two binaries

Pick the method that fits the environment. **Prefer prebuilt binaries unless Nix
is already in use** — it's toolchain-free and ships both entrypoints.

**A. Prebuilt binaries (no toolchain — recommended default).** Linux/macOS,
amd64/arm64. Downloads the viewer *and* the toggle:

```bash
os=$(uname -s | tr '[:upper:]' '[:lower:]'); arch=$(uname -m)
case "$arch" in x86_64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; esac
mkdir -p ~/.local/bin   # must be on PATH
curl -fsSL "https://github.com/noamsto/aeye/releases/latest/download/aeye_${os}_${arch}.tar.gz" \
  | tar -xz -C ~/.local/bin aeye tmux-claude-images
```

(Or download an archive manually from
<https://github.com/noamsto/aeye/releases> and extract both onto PATH.)

**B. Nix (each installs separately — run both):**

```bash
nix profile install github:noamsto/aeye          # viewer  (packages.default)
nix profile install github:noamsto/aeye#toggle   # toggle  (tmux-claude-images)
```

**C. Go (viewer only — still need the toggle):**

```bash
go install github.com/noamsto/aeye@latest   # installs ONLY the viewer
```

The toggle is a shell script, not a Go binary, so `go install` can't fetch it —
get `tmux-claude-images` from the release archive (method A) or
`scripts/tmux-claude-images.sh` in this repo, and put it on PATH.

> Already running [lazytmux](https://github.com/noamsto/lazytmux)? Both binaries
> are already on PATH and `prefix + I` is bound — skip to Step 3.

### Verify

```bash
command -v aeye && command -v tmux-claude-images && echo "OK: both on PATH"
```

Both paths must print. If only one does, the missing half isn't installed —
revisit this step before continuing (the toggle is useless without the viewer,
and vice-versa).

## Step 2 — Optional dependencies

- **`chafa`** — block-art fallback for terminals without the kitty graphics
  protocol. Not needed on kitty/ghostty (they render directly). Install only if
  the target terminal is neither.
- **`d2` + `resvg`** — let the agent draw [D2](https://d2lang.com) diagrams that
  render into the carousel. Without them the diagram hook no-ops silently;
  install only if diagrams are wanted.

```bash
command -v chafa || echo "(optional) chafa not installed — needed only off kitty/ghostty"
command -v d2 && command -v resvg && echo "diagrams: ready" || echo "(optional) diagrams need d2 + resvg"
```

## Step 3 — Install the capture adapter for your agent

### Claude Code

These are **Claude Code slash commands**, run inside the Claude Code session
(not the shell):

```
/plugin marketplace add noamsto/aeye
/plugin install aeye@aeye
```

This repo doubles as its own single-plugin marketplace; both the marketplace and
the plugin are named `aeye`. The plugin only *captures* — opening the
carousel still uses the `tmux-claude-images` binary from Step 1.

### Codex CLI

Run in a shell (not inside Codex). The marketplace root is `adapters/codex/`,
not the repo root:

```bash
codex plugin marketplace add <path-to-aeye>/adapters/codex
codex plugin add aeye@aeye
```

Then, **inside** Codex, run `/hooks` once to review and trust the plugin's
hooks — Codex won't run them until you do. Trust is keyed to the hooks' hash,
so a plugin update requires re-running `/hooks`.

<!-- TODO(codex): finalize once Nix wiring lands (Nix/Home-Manager auto-install
for the Codex plugin is not done yet). -->

### Cursor Agent

Capture registers through [hookyard](https://github.com/noamsto/hookyard) from
the manifest `adapters/cursor/hookyard.json`. On Nix, import
`aeye.homeModules.default` beside hookyard's module (it contributes the
manifest to `programs.hookyard.manifests` and links the skills). Without Nix,
use the hookyard release binary:

```bash
sed "s|/ADAPTER_DIR|<path-to-aeye>/adapters/cursor|" <path-to-aeye>/adapters/cursor/hookyard.json > ~/.config/aeye-cursor-hookyard.json
hookyard install --manifest ~/.config/aeye-cursor-hookyard.json
```

Pass every manifest on the machine to the one `hookyard install` (repeat
`--manifest`): a separate run strips the previous run's rows.

Then link the skills and, if you used the old `install.sh`, remove its hook
entries once — see
[`adapters/cursor/README.md`](../adapters/cursor/README.md#install).
Cursor skips hooks in untrusted workspaces; `hookyard doctor` reports whether
they will run. Needs `jq` on PATH.

Requires the binaries from Step 1 (`aeye`, `tmux-claude-images`) and, for
diagrams, `resvg` on PATH (`aeye` embeds the d2 compiler and runs
`aeye render-diagram`). Open the carousel with `tmux-claude-images` after an
image is captured.

Primary runtime is Cursor CLI (`cursor-agent`) in tmux. See
[`adapters/cursor/README.md`](../adapters/cursor/README.md) for smoke steps
and limitations.

### pi

Run in a shell (not inside pi). The package root is `adapters/pi/`:

```bash
pi install <path-to-aeye>/adapters/pi
```

This registers aeye's hookyard handlers and command, and the `image-gallery` /
`diagrams` skills, in your pi settings. Then, inside pi, open the carousel with
`/aeye`, or from the shell with `tmux-claude-images`. See
[`adapters/pi/README.md`](../adapters/pi/README.md) for details, the smoke test,
and limitations.

Requires `jq` on PATH. Primary runtime is pi in tmux; outside tmux the manifest
is keyed by the pi session id (exported as `$AEYE_SESSION_ID` by the `/aeye`
command's exec script), and diagrams need `resvg` (`aeye` embeds the d2
compiler).

### Antigravity CLI (`agy`)

Capture registers through [hookyard](https://github.com/noamsto/hookyard) from
`adapters/agy/hookyard.json`, and the `diagrams` / `image-gallery` skills ship as
an `agy` plugin at `adapters/agy/plugin/`. On Nix, import
`aeye.homeModules.default` beside hookyard's module and set
`programs.aeye.agy.enable = true;` (it contributes the manifest to
`programs.hookyard.manifests` and installs the plugin into
`~/.gemini/config/plugins/aeye`). Without Nix:

```bash
mkdir -p ~/.gemini/config/plugins
cp -rL <path-to-aeye>/adapters/agy/plugin ~/.gemini/config/plugins/aeye
sed "s|/ADAPTER_DIR|<path-to-aeye>/adapters/agy|" <path-to-aeye>/adapters/agy/hookyard.json > ~/.config/aeye-agy-hookyard.json
hookyard install --manifest ~/.config/aeye-agy-hookyard.json
```

Pass every manifest on the machine to the one `hookyard install` (repeat
`--manifest`): a separate run strips the previous run's rows. See
[`adapters/agy/README.md`](../adapters/agy/README.md) for smoke steps and
limitations.

## Step 4 — Smoke test

1. Cause an image to be captured — e.g. have the session `Read` any
   `.png`/`.jpg`, or take a screenshot. The hook appends it to the manifest at
   `${AEYE_DIR:-${CLAUDE_STATUS_DIR:-/tmp/claude-status}}/images/<key>.jsonl`, where
   `<key>` is `<tmux server pid>-<pane>` inside tmux and the session id outside.
2. Confirm the manifest exists and is non-empty:

   ```bash
   ls -l "${AEYE_DIR:-${CLAUDE_STATUS_DIR:-/tmp/claude-status}}"/images/*.jsonl
   ```

3. Open the carousel:

   ```bash
   tmux-claude-images
   ```

   It should open a split/window showing a preview + filmstrip. Run it again to
   close. (If no images are captured yet, in tmux it prints
   `no images yet for this pane` — that's expected, not a failure.)

**Done when:** both binaries are on PATH (Step 1), the plugin is installed
(Step 3), and `tmux-claude-images` opens the carousel after an image is captured
(Step 4).

## Publishing a diagram from a script

A script can put a D2 diagram into a pane's carousel without an agent turn:

```bash
aeye publish-diagram "$AEYE_DIR/images/diagrams/src/status.d2" [--pane %7] [--open]
```

- The file must live under `<state dir>/images/diagrams/src/` (the state dir
  resolves as above); anything else is refused, so a scratch copy never files a
  second entry. `*-check.d2` / `*-test.d2` are refused too.
- `--pane` defaults to `$TMUX_PANE`; the key matches the hooks', so the viewer
  opened by the toggle in that pane shows it.
- Both theme variants render; republishing the same file name replaces that
  entry in place. A compile error exits non-zero with the d2 message on stderr
  and keeps the previous render.
- `--open` starts the viewer beside the pane without taking focus if none is
  open (it never opens a second); without it, no viewer is opened.
- Needs `jq` and `resvg` on PATH, and `tmux-claude-images` for `--open`.

## Reference — environment variables

| Variable | Purpose |
|---|---|
| `AEYE_BIN` | Override the viewer binary the toggle launches (default: `aeye` on PATH). |
| `AEYE_DIR` | State dir for manifests. Falls back to `CLAUDE_STATUS_DIR`, then `/tmp/claude-status`. |
| `AEYE_SESSION_ID` | Agent-neutral session id used to key the manifest (and viewer) outside tmux. Exported by the pi `/aeye` command's exec script; `CLAUDE_CODE_SESSION_ID` is the Claude equivalent. |
| `AEYE_OWNER_PID` | Agent pid the launcher resolves and forwards so the viewer exits when its owner does. Set by `tmux-claude-images` on the tmux path when the owner is resolvable; never set over the remote bridge. |
| `CLAUDE_STATUS_DIR` | Secondary state-dir fallback (shared with claude-status tooling). |
| `AEYE_D2` / `AEYE_RESVG` | Override the `d2` / `resvg` binaries used for diagram rendering. |
