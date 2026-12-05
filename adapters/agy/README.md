# Antigravity CLI (`agy`) adapter

Captures image paths from Antigravity CLI (`agy`) `read_file` / `write_file` /
`edit_file` / `run_command` tool calls and D2 diagram renders into the aeye
carousel. Ships the `diagrams` and `image-gallery` skills as an `agy` plugin
(`plugin/`) and registers lifecycle hooks through
[hookyard](https://github.com/noamsto/hookyard).

Primary runtime: `agy` inside tmux.

## Requirements

On PATH:

- `aeye` — the carousel viewer (embeds the d2 compiler; `aeye render-diagram`)
- `tmux-claude-images` — toggle that opens the viewer
- `resvg` — SVG → PNG raster for diagram renders
- `jq` — JSON payload parsing in the hook handlers

## Install

Hooks register through [hookyard](https://github.com/noamsto/hookyard), which
owns the writes into `~/.gemini/config/hooks.json`; aeye ships the manifest
([`hookyard.json`](hookyard.json)), the handler shims ([`handlers/`](handlers/)),
and the plugin bundle ([`plugin/`](plugin/)).

**Nix / Home Manager** — import aeye's module next to hookyard's and enable
`programs.aeye.agy.enable`:

```nix
imports = [inputs.hookyard.homeModules.default inputs.aeye.homeModules.default];
programs.hookyard.enable = true;
programs.aeye.agy.enable = true;
```

This adds `adapters/agy/hookyard.json` to `programs.hookyard.manifests` (only
when hookyard's module is present) and copies `adapters/agy/plugin` into
`~/.gemini/config/plugins/aeye`. Never run `hookyard install` yourself in this
setup; hookyard's module runs the single install pass.

**Without Nix** — copy the plugin directory into `~/.gemini/config/plugins/aeye`
and install the rendered manifest with the `hookyard` release binary:

```bash
mkdir -p ~/.gemini/config/plugins
rm -rf ~/.gemini/config/plugins/aeye
cp -rL <path-to-aeye>/adapters/agy/plugin ~/.gemini/config/plugins/aeye
sed "s|/ADAPTER_DIR|<path-to-aeye>/adapters/agy|" <path-to-aeye>/adapters/agy/hookyard.json > ~/.config/aeye-agy-hookyard.json
hookyard validate --manifest ~/.config/aeye-agy-hookyard.json
hookyard install --manifest ~/.config/aeye-agy-hookyard.json
```

`hookyard install` takes every manifest on the machine in one pass: add other
tools' `--manifest` flags to the same command, because a separate run strips
the rows of the previous one.

After installing, run `hookyard doctor` to confirm `agy` will run the hooks.

### Handler lanes

hookyard caps `timeout_ms` at 4300 ms. `session-backfill.sh` (a transcript
rebuild with no verdict to give) runs in the `fire_and_forget` lane; the others
finish well inside the cap, including `diagrams.sh` (about 0.35 s per theme
render, two themes per `.d2` file written by the call), which stays in the
verdict lane so compile/markdown warnings can be returned to the agent.

## Smoke test

1. **Read a PNG** — after a session calls `read_file` on any `.png`, the path
   appears in `$AEYE_DIR/images/*.jsonl` (default state dir:
   `${AEYE_DIR:-${CLAUDE_STATUS_DIR:-/tmp/claude-status}}`).
2. **Write a `.d2`** under `${AEYE_DIR:-/tmp/claude-status}/images/diagrams/src/`
   with `write_file` → a PNG lands in the carousel (needs `aeye` + `resvg`).
3. Open the carousel: `tmux-claude-images`.

## Limitations

- **tmux-primary** — designed for `agy` in tmux; outside tmux, manifests key
  by `conversationId`.
- **`SessionStart` guidance** — `diagram-guidance.sh` creates the scratch dir
  and emits `additionalContext`; hookyard's `agy` engine does not yet render
  `SessionStart` `injectSteps`, so the guidance text will start reaching the
  model automatically once hookyard adds `agy` `session_start` advisory
  rendering. Meanwhile, the `diagrams` skill documents the exact scratch path.
- **`PostToolUse` warnings** — `diagrams.sh` compile-failure and `<foreignObject>`
  warnings are delivered by hookyard via agy's `overwriteResult`. `diagrams.sh`
  only matches `write_file`/`edit_file` and prints nothing on clean renders, so
  `run_command` output is never overwritten.
- **Resume backfill** — reads `transcriptPath` from `SessionStart` when
  non-empty and containing prior `tool_calls` (so an initial `USER_INPUT` line
  on a brand-new conversation is not mistaken for a resume).
- **Failed tool calls not captured** — `PostToolUse` calls with a non-empty
  `error` field are skipped.
