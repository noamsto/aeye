#!/usr/bin/env bash
# Antigravity CLI (agy)-specific session id, path-extraction, and transcript
# helpers, layered on the agent-agnostic core. agy payloads carry camelCase
# fields (conversationId, cwd, workspacePaths, transcriptPath,
# toolCall.{name,args}, result, error). Pure: no manifest writes, no keying, no
# toggle. Each function echoes a result (or nothing) and returns 0 so callers
# under `set -euo pipefail` are never aborted by a "not found" outcome.

# shellcheck source=../core/manifest-extract.sh disable=SC1091
source "$(dirname "${BASH_SOURCE[0]}")/../core/manifest-extract.sh"

# agy_session_id PAYLOAD -> echoes .conversationId // .session_id or nothing.
agy_session_id() {
	jq -r '.conversationId // .session_id // empty' <<<"$1" 2>/dev/null
	return 0
}

# agy_effective_cwd PAYLOAD -> echoes .cwd if non-empty, else
# .workspacePaths[0], else nothing.
agy_effective_cwd() {
	jq -r 'if (.cwd // "") != "" then .cwd else (.workspacePaths[0] // empty) end' <<<"$1" 2>/dev/null
	return 0
}

# agy_tool_name PAYLOAD -> echoes .toolCall.name // .tool_name or nothing.
agy_tool_name() {
	jq -r '.toolCall.name // .tool_name // empty' <<<"$1" 2>/dev/null
	return 0
}

# agy_extract_touched_paths PAYLOAD -> echoes newline-separated existing
# image/.d2 paths this call wrote, read, or saved (run_command output).
agy_extract_touched_paths() {
	local payload="$1" err cwd name
	err="$(jq -r '.error // empty' <<<"$payload" 2>/dev/null)" || err=""
	[[ -z $err ]] || return 0

	cwd="$(agy_effective_cwd "$payload")"
	name="$(agy_tool_name "$payload")"

	emit() { # $1 raw path -> resolve, filter, existence-check, print
		local q="$1"
		[[ -z $q ]] && return 0
		[[ $q != /* && -n $cwd ]] && q="$cwd/$q"
		[[ ${q,,} =~ \.(png|jpe?g|gif|webp|bmp|d2)$ ]] || return 0
		[[ -f $q ]] || return 0
		printf '%s\n' "$q"
	}

	case "$name" in
	read_file | write_file | edit_file | view_file)
		emit "$(jq -r '.toolCall.args.Path // .toolCall.args.AbsolutePath // .toolCall.args.TargetFile // empty' <<<"$payload" 2>/dev/null)"
		;;
	run_command)
		# Restrict Phase-2 scanning to run_command: read_file places full file
		# contents in .result, which would falsely capture incidental .png mentions.
		local rewritten resp
		rewritten="$(jq -c --arg c "$cwd" '{cwd: $c, tool_response: (.result // .tool_response)}' <<<"$payload" 2>/dev/null)" || rewritten=""
		if [[ -n $rewritten ]]; then
			resp="$(scan_response_image_path "$rewritten")"
			[[ -n $resp ]] && printf '%s\n' "$resp"
		fi
		;;
	esac
	return 0
}

# agy_resume_transcript PAYLOAD -> echoes .transcriptPath iff it exists, is
# readable, non-empty, and contains prior tool_calls (so an initial USER_INPUT
# record on a fresh session is not mistaken for a resume).
agy_resume_transcript() {
	local tp
	tp="$(jq -r '.transcriptPath // empty' <<<"$1" 2>/dev/null)" || tp=""
	[[ -n $tp && -f $tp && -r $tp && -s $tp ]] || return 0
	grep -q '"tool_calls"' "$tp" 2>/dev/null || return 0
	printf '%s' "$tp"
	return 0
}

# agy_extract_transcript_entries LINE CWD -> echoes compact JSON lines
# {"tool":...,"ts":...,"path":...} for every existing image/.d2 file touched
# in one transcript.jsonl record.
agy_extract_transcript_entries() {
	local line="$1" cwd="$2" kind
	kind="$(jq -r '.type // empty' <<<"$line" 2>/dev/null)" || return 0

	case "$kind" in
	PLANNER_RESPONSE)
		local tool ts p
		while IFS=$'\t' read -r tool ts p; do
			[[ -n $p ]] || continue
			[[ $p != /* && -n $cwd ]] && p="$cwd/$p"
			[[ ${p,,} =~ \.(png|jpe?g|gif|webp|bmp|d2)$ ]] || continue
			[[ -f $p ]] || continue
			jq -nc --arg tool "$tool" --arg ts "$ts" --arg path "$p" '{tool: $tool, ts: $ts, path: $path}'
		done < <(jq -r '
			.created_at as $ts
			| (.tool_calls // [])[]
			| .name as $tool
			| select($tool == "read_file" or $tool == "write_file" or $tool == "edit_file" or $tool == "view_file")
			| ((.args.Path // .args.AbsolutePath // .args.TargetFile // empty)
				| if type == "string" then (fromjson? // .) else empty end) as $p
			| select(($p | type) == "string" and $p != "")
			| "\($tool)\t\($ts // "")\t\($p)"
		' <<<"$line" 2>/dev/null || true)
		;;
	GENERIC)
		local content ts rewritten resp
		content="$(jq -r '.content // empty' <<<"$line" 2>/dev/null)" || content=""
		if [[ $content == *"Command exited with code"* ]]; then
			ts="$(jq -r '.created_at // empty' <<<"$line" 2>/dev/null)" || ts=""
			rewritten="$(jq -nc --arg c "$cwd" --arg r "$content" '{cwd: $c, tool_response: $r}' 2>/dev/null)" || rewritten=""
			if [[ -n $rewritten ]]; then
				resp="$(scan_response_image_path "$rewritten")"
				if [[ -n $resp ]]; then
					jq -nc --arg tool "run_command" --arg ts "$ts" --arg path "$resp" '{tool: $tool, ts: $ts, path: $path}'
				fi
			fi
		fi
		;;
	esac
	return 0
}
