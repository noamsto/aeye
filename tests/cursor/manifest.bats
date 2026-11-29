#!/usr/bin/env bats
# adapters/cursor/hookyard.json is the only registration path for Cursor capture.
# Its exec paths carry a /ADAPTER_DIR placeholder that Nix (or the documented
# sed) swaps for the adapter directory.

setup() {
	ROOT="$(dirname "$(dirname "$BATS_TEST_DIRNAME")")"
	ADAPTER_DIR="$ROOT/adapters/cursor"
	MANIFEST="$ADAPTER_DIR/hookyard.json"
}

@test "manifest declares the five aeye Cursor handlers on cursor only" {
	run jq -e '.handlers | length == 5 and all(.engines == ["cursor"])' "$MANIFEST"
	[ "$status" -eq 0 ]
	run jq -r '.handlers[].id' "$MANIFEST"
	[ "${lines[0]}" = aeye-cursor-diagram-guidance ]
	[ "${lines[4]}" = aeye-cursor-diagrams ]
}

@test "every exec resolves to an executable handler once rendered" {
	mapfile -t execs < <(jq -r '.handlers[].exec' "$MANIFEST")
	[ "${#execs[@]}" -eq 5 ]
	for exec_path in "${execs[@]}"; do
		rendered="${exec_path/\/ADAPTER_DIR/$ADAPTER_DIR}"
		[[ $rendered == /* ]]
		[ -x "$rendered" ]
	done
}

@test "long-running backfill uses the fire_and_forget lane without a timeout" {
	run jq -e '.handlers[] | select(.id == "aeye-cursor-session-backfill") | .lane == "fire_and_forget" and (has("timeout_ms") | not)' "$MANIFEST"
	[ "$status" -eq 0 ]
}

@test "no handler timeout exceeds hookyard's 4300 ms cap" {
	run jq -e '[.handlers[].timeout_ms // 0] | max <= 4300' "$MANIFEST"
	[ "$status" -eq 0 ]
}

@test "hookyard validate accepts the template" {
	command -v hookyard >/dev/null || skip "hookyard not on PATH"
	run hookyard validate -build-time --manifest "$MANIFEST"
	[ "$status" -eq 0 ]
}

@test "handler shims run from any cwd and unwrap the native payload" {
	export AEYE_DIR="$BATS_TEST_TMPDIR/state"
	mkdir -p "$AEYE_DIR/images" "$BATS_TEST_TMPDIR/cwd"
	png="$BATS_TEST_TMPDIR/shot.png"
	printf 'x' >"$png"
	envelope="$(jq -nc --arg p "$png" '{engine: "cursor", session_id: "sess1", tool_name: "Read",
		native: {conversation_id: "sess1", tool_name: "Read", tool_input: {file_path: $p}}}')"
	cd "$BATS_TEST_TMPDIR/cwd"
	run bash -c 'printf "%s" "$1" | "$2"' _ "$envelope" "$ADAPTER_DIR/handlers/images.sh"
	[ "$status" -eq 0 ]
	grep -q "shot.png" "$AEYE_DIR"/images/*.jsonl
}

# The legacy cleanup documented in adapters/cursor/README.md.
legacy_cleanup='.hooks |= with_entries(.value |= if type == "array" then map(select((.command | type) != "string" or (.command | test("/adapters/cursor/scripts/(diagram-guidance|session-reset|session-backfill|images|diagrams)\\.sh$") | not))) else . end)'

@test "legacy cleanup removes only aeye entries" {
	f="$BATS_TEST_TMPDIR/hooks.json"
	cat >"$f" <<'EOF'
{"version":1,"customKey":true,"hooks":{
  "sessionStart":[
    {"command":"/home/u/aeye/adapters/cursor/scripts/diagram-guidance.sh","timeout":15},
    {"command":"/home/u/aeye/adapters/cursor/scripts/session-backfill.sh","timeout":30},
    {"command":"/x/hookyard route --registered-for cursor"},
    {"command":"/home/u/dispatcher/adapters/cursor/scripts/dispatch-notify.sh"},
    {"command":"cat > /tmp/keep.json"}],
  "postToolUse":[{"command":"/home/u/other/scripts/x.sh"}]}}
EOF
	run jq -c "$legacy_cleanup" "$f"
	[ "$status" -eq 0 ]
	[ "$output" = '{"version":1,"customKey":true,"hooks":{"sessionStart":[{"command":"/x/hookyard route --registered-for cursor"},{"command":"/home/u/dispatcher/adapters/cursor/scripts/dispatch-notify.sh"},{"command":"cat > /tmp/keep.json"}],"postToolUse":[{"command":"/home/u/other/scripts/x.sh"}]}}' ]
}
