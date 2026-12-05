#!/usr/bin/env bash
# SessionStart hook. Keeps the carousel from showing a different session's images
# when a tmux pane id is reused (tmux renumbers panes from low values on every
# server restart, and the manifest dir is shared machine-wide). Two jobs:
#   1. This pane's manifest — agy has no `source` field, so a detected resume
#      (a non-empty transcriptPath containing prior tool_calls) defers entirely
#      to session-backfill.sh, which is the sole writer of a resumed pane's
#      manifest. Otherwise, apply startup semantics: clear the pane manifest and
#      stamp the owner with conversationId.
#   2. GC — sweep manifests (and their orphaned owner sidecars) for tmux panes no
#      longer in the server, and session-keyed files past a TTL.
set -euo pipefail

PLUGIN_ROOT="${PLUGIN_ROOT:-$(dirname "${BASH_SOURCE[0]}")/..}"
# shellcheck source=lib/shim.sh disable=SC1091
source "$PLUGIN_ROOT/scripts/lib/shim.sh"
# shellcheck source=core/manifest-lifecycle.sh disable=SC1091
source "$PLUGIN_ROOT/scripts/core/manifest-lifecycle.sh"

payload="$(cat)"
[[ -n $payload ]] || exit 0

resolve_state_dirs
[[ -d $IMAGES_DIR ]] || exit 0

# Same keying as images.sh/diagrams.sh so we act on the right manifest.
session="$(agy_session_id "$payload")"
pane_file="$(resolve_pane_key "$session")"

clear_pane() { rm -f "$IMAGES_DIR/$1.jsonl" "$IMAGES_DIR/$1.owner" "$IMAGES_DIR/$1.ownerpid" "$IMAGES_DIR/$1.lock"; }

# --- This pane's manifest ---
if [[ -n $pane_file ]] && valid_pane_file "$pane_file"; then
	if [[ -z $(agy_resume_transcript "$payload") ]]; then
		_manifest_lock "$IMAGES_DIR/$pane_file.lock"
		if ! owner_live "$pane_file" "$session"; then
			clear_pane "$pane_file"
			owner_claim "$pane_file" "$session"
		fi
	fi
fi

# --- GC the shared dir ---
live=""
if [[ -n ${TMUX:-} ]] && command -v tmux >/dev/null 2>&1; then
	live="$(tmux list-panes -a -F '%#{pane_id}' 2>/dev/null | tr -d '%')" || live=""
fi

gc_sweep "$pane_file" "$live"

exit 0
