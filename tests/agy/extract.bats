#!/usr/bin/env bats

setup() {
	ROOT="$(dirname "$(dirname "$BATS_TEST_DIRNAME")")"
	LIB="$ROOT/adapters/agy/scripts/lib/shim.sh"
	FIXTURES="$ROOT/tests/fixtures/agy"
	# shellcheck source=/dev/null
	source "$LIB"
}

@test "agy_extract_touched_paths: write_file of existing png via Path with empty cwd + workspacePaths" {
	PNG="$FIXTURES/shot.png"
	payload="$(jq -nc --arg p "$PNG" --arg wp "$FIXTURES" \
		'{toolCall:{name:"write_file",args:{Path:$p}},cwd:"",workspacePaths:[$wp]}')"
	run agy_extract_touched_paths "$payload"
	[ "$status" -eq 0 ]
	[ "$output" = "$PNG" ]
}

@test "agy_extract_touched_paths: read_file / edit_file / view_file of existing png" {
	PNG="$FIXTURES/shot.png"
	for tool in read_file edit_file view_file; do
		payload="$(jq -nc --arg t "$tool" --arg p "$PNG" --arg c "$FIXTURES" \
			'{toolCall:{name:$t,args:{Path:$p}},cwd:$c}')"
		run agy_extract_touched_paths "$payload"
		[ "$status" -eq 0 ]
		[ "$output" = "$PNG" ]
	done
}

@test "agy_extract_touched_paths: write_file of relative auth-flow.d2 resolves against workspacePaths[0]" {
	D2="$BATS_TEST_TMPDIR/auth-flow.d2"
	printf 'a -> b\n' >"$D2"
	payload="$(jq -nc --arg wp "$BATS_TEST_TMPDIR" \
		'{toolCall:{name:"write_file",args:{Path:"auth-flow.d2"}},cwd:"",workspacePaths:[$wp]}')"
	run agy_extract_touched_paths "$payload"
	[ "$status" -eq 0 ]
	[ "$output" = "$D2" ]
}

@test "agy_extract_touched_paths: write_file of README.md is not echoed" {
	printf 'x\n' >"$BATS_TEST_TMPDIR/README.md"
	payload="$(jq -nc --arg c "$BATS_TEST_TMPDIR" --arg p "$BATS_TEST_TMPDIR/README.md" \
		'{toolCall:{name:"write_file",args:{Path:$p}},cwd:$c}')"
	run agy_extract_touched_paths "$payload"
	[ "$status" -eq 0 ]
	[ -z "$output" ]
}

@test "agy_extract_touched_paths: run_command result embedding a screenshot path is captured" {
	PNG="$FIXTURES/shot.png"
	payload="$(jq -nc --arg wp "$FIXTURES" --arg r "saved to $PNG\n" \
		'{toolCall:{name:"run_command",args:{CommandLine:"ls"}},result:$r,cwd:"",workspacePaths:[$wp]}')"

	paths=()
	while IFS= read -r p; do [[ -n $p ]] && paths+=("$p"); done < <(agy_extract_touched_paths "$payload")

	printf '%s\n' "${paths[@]}" | grep -qF "$PNG"
}

@test "agy_extract_touched_paths: read_file result mentioning a png does NOT capture the mentioned png" {
	printf 'see %s/shot.png\n' "$FIXTURES" >"$BATS_TEST_TMPDIR/notes.md"
	payload="$(jq -nc --arg c "$FIXTURES" --arg p "$BATS_TEST_TMPDIR/notes.md" --arg r "see $FIXTURES/shot.png" \
		'{toolCall:{name:"read_file",args:{Path:$p}},result:$r,cwd:$c}')"
	run agy_extract_touched_paths "$payload"
	[ "$status" -eq 0 ]
	[ -z "$output" ]
}

@test "agy_extract_touched_paths: failed tool call (non-empty error) is ignored" {
	PNG="$FIXTURES/shot.png"
	payload="$(jq -nc --arg p "$PNG" --arg c "$FIXTURES" \
		'{error:"exit status 1",toolCall:{name:"write_file",args:{Path:$p}},cwd:$c}')"
	run agy_extract_touched_paths "$payload"
	[ "$status" -eq 0 ]
	[ -z "$output" ]
}

@test "agy_session_id: prefers conversationId; falls back to session_id; missing both -> empty" {
	payload="$(jq -nc '{conversationId:"conv-1",session_id:"sess-1"}')"
	run agy_session_id "$payload"
	[ "$status" -eq 0 ]
	[ "$output" = "conv-1" ]

	payload="$(jq -nc '{session_id:"sess-1"}')"
	run agy_session_id "$payload"
	[ "$status" -eq 0 ]
	[ "$output" = "sess-1" ]

	payload="$(jq -nc '{cwd:"/repo"}')"
	run agy_session_id "$payload"
	[ "$status" -eq 0 ]
	[ -z "$output" ]
}

@test "agy_effective_cwd: non-empty cwd wins; empty cwd falls back to workspacePaths[0]" {
	payload="$(jq -nc '{cwd:"/from-cwd",workspacePaths:["/from-roots"]}')"
	run agy_effective_cwd "$payload"
	[ "$status" -eq 0 ]
	[ "$output" = "/from-cwd" ]

	payload="$(jq -nc '{cwd:"",workspacePaths:["/from-roots"]}')"
	run agy_effective_cwd "$payload"
	[ "$status" -eq 0 ]
	[ "$output" = "/from-roots" ]
}

@test "agy_resume_transcript: requires non-empty readable transcript containing tool_calls" {
	run agy_resume_transcript '{}'
	[ "$status" -eq 0 ]
	[ -z "$output" ]

	T="$BATS_TEST_TMPDIR/transcript.jsonl"
	: >"$T"
	run agy_resume_transcript "$(jq -nc --arg t "$T" '{transcriptPath:$t}')"
	[ "$status" -eq 0 ]
	[ -z "$output" ]

	printf '{"type":"USER_INPUT","content":"hi"}\n' >"$T"
	run agy_resume_transcript "$(jq -nc --arg t "$T" '{transcriptPath:$t}')"
	[ "$status" -eq 0 ]
	[ -z "$output" ]

	printf '{"type":"PLANNER_RESPONSE","tool_calls":[{"name":"read_file"}]}\n' >>"$T"
	run agy_resume_transcript "$(jq -nc --arg t "$T" '{transcriptPath:$t}')"
	[ "$status" -eq 0 ]
	[ "$output" = "$T" ]
}
