# Cursor adapter

Captures image paths from Cursor Agent `Read` / `Write` / `Shell` tool calls
and D2 diagram renders into the aeye carousel. On `sessionStart`, injects
scratch-dir guidance via `additional_context` and resets the per-pane
manifest.

Primary runtime: Cursor CLI (`cursor-agent`) inside tmux. Hooks live in
user/project `hooks.json` — not a Cursor plugin.

## Requirements

On PATH:

- `aeye` — the carousel viewer (embeds the d2 compiler; `aeye render-diagram`)
- `tmux-claude-images` — toggle that opens the viewer
- `resvg` — SVG → PNG raster for diagram renders

## Install

Cursor capture is registered through
[hookyard](https://github.com/noamsto/hookyard), which owns the writes into
`~/.cursor/hooks.json`; aeye ships the manifest
([`hookyard.json`](hookyard.json)) and the handlers it names
([`handlers/`](handlers/), thin shims that unwrap Cursor's raw payload from
hookyard's envelope for the scripts in `scripts/`). Requires `jq` on PATH.

**Nix / Home Manager** — import aeye's module next to hookyard's; it adds the
manifest to `programs.hookyard.manifests` (only when hookyard's module is
present) and links the skills into `~/.cursor/skills`:

```nix
imports = [inputs.hookyard.homeModules.default inputs.aeye.homeModules.default];
programs.hookyard = { enable = true; };
```

Never run `hookyard install` yourself in this setup; hookyard's module runs
the single install pass.

**Without Nix** — download the `hookyard` release binary (see its
[README](https://github.com/noamsto/hookyard#without-nix)), render the
manifest against your checkout and install it. hookyard needs absolute exec
paths that exist, so the template's `/ADAPTER_DIR` placeholder is replaced:

```bash
sed "s|/ADAPTER_DIR|$PWD/adapters/cursor|" adapters/cursor/hookyard.json > ~/.config/aeye-cursor-hookyard.json
hookyard validate --manifest ~/.config/aeye-cursor-hookyard.json
hookyard install --manifest ~/.config/aeye-cursor-hookyard.json
mkdir -p ~/.cursor/skills
ln -sfn "$PWD/adapters/cursor/skills/diagrams" ~/.cursor/skills/aeye-diagrams
ln -sfn "$PWD/adapters/cursor/skills/image-gallery" ~/.cursor/skills/aeye-image-gallery
```

`hookyard install` takes every manifest on the machine in one pass: add other
tools' `--manifest` flags to the same command, because a separate run strips
the rows of the previous one.

**Trust.** Cursor skips hooks in a workspace you have not trusted. After
installing, run `hookyard doctor` to confirm each engine will actually run
them.

### Handler lanes

hookyard caps `timeout_ms` at 4300 ms, below the 15/30/60 s the old installer
used. `session-backfill.sh` (a ~20 s transcript rebuild with no verdict to
give) runs in the `fire_and_forget` lane; the others finish well inside the
cap, including `diagrams.sh` (about 0.35 s per theme render, two themes per
`.d2` file written by the call), which stays in the verdict lane because it
returns failure advice to the agent. A single call that writes many diagrams
can overrun the cap; hookyard then abandons that render.

### Migrating from `install.sh`

Earlier versions registered the session hooks with an `install.sh` script. Its
entries in `~/.cursor/hooks.json` would fire alongside hookyard's, so remove
them once, before enabling hookyard. This drops exactly the entries whose
command ends in one of aeye's five script paths (`/adapters/cursor/scripts/{diagram-guidance,session-reset,session-backfill,images,diagrams}.sh`) and leaves every other hook
untouched:

```bash
cp ~/.cursor/hooks.json ~/.cursor/hooks.json.bak
jq '.hooks |= with_entries(.value |= if type == "array" then map(select((.command | type) != "string" or (.command | test("/adapters/cursor/scripts/(diagram-guidance|session-reset|session-backfill|images|diagrams)\\.sh$") | not))) else . end)' \
  ~/.cursor/hooks.json.bak > ~/.cursor/hooks.json
```

If you registered aeye's post-tool capture (`images.sh` / `diagrams.sh`) in
your own hookyard manifest, remove those rows: this manifest now declares
them, and both would run.

On Nix, also remove the old skill symlinks so Home Manager can take them
over: `rm ~/.cursor/skills/aeye-diagrams ~/.cursor/skills/aeye-image-gallery`.

`AEYE_CURSOR_HOME` (default `$HOME/.cursor`) is still read live by
`session-backfill.sh` and `session-reset.sh` at hook time: export it in the
environment `cursor-agent` runs in if your Cursor config lives elsewhere.

## Smoke test

1. **Read a PNG** — after a session `Read`s any `.png`, the path appears in
   `$AEYE_DIR/images/*.jsonl` (default state dir:
   `${AEYE_DIR:-${CLAUDE_STATUS_DIR:-/tmp/claude-status}}`).
2. **Write a `.d2`** under the scratch dir named in the SessionStart
   guidance → a PNG lands in the carousel (needs `aeye` + `resvg`).
3. Open the carousel: `tmux-claude-images`.

## Limitations

From the [hook-contract spike](../../docs/superpowers/spikes/2026-07-28-cursor-hook-contract.md):

- **tmux-primary** — designed for `cursor-agent` in tmux.
- **No browser/MCP screenshot capture** — only Read/Write/Shell path
  extraction.
- **Resume backfill** — Cursor's `sessionStart` payload carries no `source`
  field, so a resume is detected by probing for a non-empty
  `agent-transcripts/<id>/<id>.jsonl` under `AEYE_CURSOR_HOME`. When found,
  `session-backfill.sh` rebuilds the pane's manifest from that transcript and
  `session-reset.sh` defers to it; when not found (a genuinely new
  conversation), startup semantics apply as before.
- **Failed tool calls not captured** — `postToolUseFailure` is not hooked
  (v1 matches Claude/Codex: `postToolUse` only).
- **Cursor IDE plugin hooks unproven** — CLI `hooks.json` is the supported
  path; IDE plugin-bundled hooks remain an unproven follow-up.
