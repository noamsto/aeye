#!/usr/bin/env bash
# SessionStart hook: rebuild this pane/session's image manifest from agy's
# transcript.jsonl, so the carousel is populated after a resumed session
# instead of empty. The transcript is authoritative, so the manifest is rebuilt
# from scratch and a prior session's images left under a reused tmux pane id
# cannot bleed through. This is the sole writer of a resumed pane's manifest —
# session-reset.sh defers to it on a detected resume.
set -euo pipefail

payload="$(cat)"
[[ -n $payload ]] || exit 0

PLUGIN_ROOT="${PLUGIN_ROOT:-$(dirname "${BASH_SOURCE[0]}")/..}"
# shellcheck source=lib/shim.sh disable=SC1091
source "$PLUGIN_ROOT/scripts/lib/shim.sh"
# shellcheck source=core/manifest-lifecycle.sh disable=SC1091
source "$PLUGIN_ROOT/scripts/core/manifest-lifecycle.sh"

resolve_state_dirs

session="$(agy_session_id "$payload")"
cwd="$(agy_effective_cwd "$payload")"
pane_file="$(resolve_pane_key "$session")"
[[ -n $pane_file ]] || exit 0
valid_pane_file "$pane_file" || exit 0

manifest_paths "$pane_file"
# shellcheck disable=SC2153 # MANIFEST/OWNER_FILE come from core's manifest_paths
manifest="$MANIFEST"
# shellcheck disable=SC2153
owner_file="$OWNER_FILE"
mkdir -p "$IMAGES_DIR"

if owner_live "$pane_file" "$session"; then
	exit 0
fi

transcript="$(agy_resume_transcript "$payload")"

_manifest_lock "$LOCK_FILE"

if [[ -z $transcript || ! -r $transcript ]]; then
	owner=""
	[[ -f $owner_file ]] && owner="$(<"$owner_file")"
	[[ -f $manifest && (-z $owner || $owner != "$session") ]] && rm -f "$manifest" "$owner_file"
	exit 0
fi

rm -f "$manifest"
declare -A seen=()

append_image() { # $1 path  $2 source  $3 ts
	is_d2_render_artifact "$1" "$DIAGRAMS_DIR" && return 0
	[[ -n ${seen["$1"]:-} ]] && return 0
	seen["$1"]=1
	append_image_line "$manifest" "$1" "$2" "$3"
}

append_diagram() { # $1 png  $2 svg  $3 ts  $4 name
	[[ -n ${seen["$1"]:-} ]] && return 0
	seen["$1"]=1
	append_diagram_line "$manifest" "$1" "$2" "$4" "$3"
}

while IFS= read -r line; do
	[[ -n $line ]] || continue
	while IFS= read -r entry; do
		[[ -n $entry ]] || continue
		tool="$(jq -r '.tool // "?"' <<<"$entry" 2>/dev/null)" || tool="?"
		ts="$(jq -r '.ts // empty' <<<"$entry" 2>/dev/null)" || ts=""
		p="$(jq -r '.path // empty' <<<"$entry" 2>/dev/null)" || p=""
		[[ -n $p ]] || continue
		if [[ ${p,,} == *.d2 ]]; then
			case "$tool" in
			write_file | edit_file) ;;
			*) continue ;;
			esac
			png="$(d2_render "$p" "$DIAGRAMS_DIR")" || continue
			d2_source_adoptable "$p" "$DIAGRAMS_DIR/src" || continue
			append_diagram "$png" "${png%.png}.svg" "$ts" "$(basename "$p" .d2)"
		else
			append_image "$p" "$tool" "$ts"
		fi
	done < <(agy_extract_transcript_entries "$line" "$cwd")
done < <(grep -E '\.(png|jpe?g|gif|webp|bmp|d2)' "$transcript" || true)

[[ -f $manifest && -n $session ]] && printf '%s' "$session" >"$owner_file"
