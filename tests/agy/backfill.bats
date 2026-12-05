#!/usr/bin/env bats

setup() {
	ROOT="$(dirname "$(dirname "$BATS_TEST_DIRNAME")")"
	export PLUGIN_ROOT="$ROOT/adapters/agy"
	APP="$PLUGIN_ROOT/scripts/session-backfill.sh"
	FIXTURES="$ROOT/tests/fixtures/agy"

	export AEYE_DIR="$BATS_TEST_TMPDIR/state"
	export TMUX_PANE="%9"
	export TMUX="fake,4242,0"
	MANIFEST="$AEYE_DIR/images/4242-9.jsonl"
	OWNER="$AEYE_DIR/images/4242-9.owner"

	CONV_ID="fixture-conv-1"

	WORKDIR="$AEYE_DIR/images/diagrams/src"
	mkdir -p "$WORKDIR"
	printf 'a -> b: hi\n' >"$WORKDIR/diagram.d2"
	printf 'a -> b: read only\n' >"$WORKDIR/readonly.d2"
	printf 'x' >"$WORKDIR/sample.png"
	printf 'x' >"$WORKDIR/shot2.png"
	printf 'x' >"$WORKDIR/decoy.png"

	D2ART="$AEYE_DIR/images/diagrams/0123456789abcdef-light.png"
	mkdir -p "$(dirname "$D2ART")"
	printf 'x' >"$D2ART"

	TRANSCRIPT="$BATS_TEST_TMPDIR/transcript.jsonl"
	sed -e "s#WORKDIR#$WORKDIR#g" \
		-e "s#PNGPATH#$WORKDIR/sample.png#g" \
		-e "s#READD2PATH#$WORKDIR/readonly.d2#g" \
		-e "s#DECOYPATH#$WORKDIR/decoy.png#g" \
		-e "s#SHOTPATH#$WORKDIR/shot2.png#g" \
		-e "s#D2ARTPATH#$D2ART#g" \
		"$FIXTURES/transcript-basic.jsonl" >"$TRANSCRIPT"

	STUB="$BATS_TEST_TMPDIR/bin"
	mkdir -p "$STUB"
	cat >"$STUB/aeye" <<'STUB'
#!/usr/bin/env bash
[[ ${1:-} == render-diagram ]] || exit 0
printf '<svg/>' >"${3%.png}.svg"
printf 'PNG' >"$3"
STUB
	chmod +x "$STUB/aeye"
	export PATH="$STUB:$PATH"
}

run_app() {
	jq -nc --arg c "$CONV_ID" --arg t "$TRANSCRIPT" --arg w "$WORKDIR" \
		'{conversationId:$c,transcriptPath:$t,cwd:$w,workspacePaths:[$w],hookEventName:"SessionStart"}' |
		bash "$APP"
}

@test "backfills the write_file .d2 as a rendered diagram" {
	run_app
	run jq -rc 'select(.name=="diagram") | .path' "$MANIFEST"
	[[ $output == *"/diagrams/"*.png ]]
	[ -f "$output" ]
}

@test "does not adopt a read_file .d2 as a diagram" {
	run_app
	run jq -s '[.[] | select(.name=="readonly")] | length' "$MANIFEST"
	[ "$output" -eq 0 ]
}

@test "backfills the read_file png path with source=read_file" {
	run_app
	run jq -rc 'select(.path=="'"$WORKDIR"'/sample.png") | .source' "$MANIFEST"
	[ "$output" = "read_file" ]
}

@test "backfills the run_command screenshot path with source=run_command" {
	run_app
	run jq -rc 'select(.path=="'"$WORKDIR"'/shot2.png") | .source' "$MANIFEST"
	[ "$output" = "run_command" ]
}

@test "does not backfill decoy png mentioned inside a read_file GENERIC output" {
	run_app
	run jq -s --arg p "$WORKDIR/decoy.png" '[.[] | select(.path == $p)] | length' "$MANIFEST"
	[ "$output" -eq 0 ]
}

@test "does not backfill the generated d2 theme-variant path as a plain image" {
	run_app
	run jq -s --arg p "$D2ART" '[.[] | select(.path == $p)] | length' "$MANIFEST"
	[ "$output" -eq 0 ]
	run jq -s '[.[] | select(.source == "d2")] | length' "$MANIFEST"
	[ "$output" -eq 1 ]
}

@test "produces exactly the three expected manifest lines, nothing from unrelated lines" {
	run_app
	run wc -l <"$MANIFEST"
	[ "$output" -eq 3 ]
	run grep -c 'decoy-marker' "$MANIFEST"
	[ "$output" -eq 0 ]
	run grep -c 'truncated-tail-marker' "$MANIFEST"
	[ "$output" -eq 0 ]
}

@test "a truncated/non-JSON final transcript line does not abort the backfill" {
	run run_app
	[ "$status" -eq 0 ]
	run wc -l <"$MANIFEST"
	[ "$output" -eq 3 ]
}

@test "ts is taken from the transcript record (chronological)" {
	run_app
	run jq -r 'select(.path=="'"$WORKDIR"'/sample.png") | .ts' "$MANIFEST"
	[ "$output" = "2026-12-01T10:00:02Z" ]
}

@test "claims the manifest via the owner sidecar (conversationId)" {
	run_app
	run cat "$OWNER"
	[ "$output" = "$CONV_ID" ]
}

@test "drops a foreign entry not in the transcript (reused-pane bleed)" {
	mkdir -p "$AEYE_DIR/images"
	printf '{"type":"image","path":"/OLD-SESSION.png","source":"read_file","ts":"old","mtime":0}\n' >"$MANIFEST"
	printf 'conv-old' >"$OWNER"
	run_app
	run grep -c 'OLD-SESSION' "$MANIFEST"
	[ "$output" -eq 0 ]
}

@test "absent or USER_INPUT-only transcript -> clean exit 0, no manifest" {
	printf '{"type":"USER_INPUT","content":"hi"}\n' >"$TRANSCRIPT"
	run run_app
	[ "$status" -eq 0 ]
	[ ! -f "$MANIFEST" ]

	rm -f "$TRANSCRIPT"
	run run_app
	[ "$status" -eq 0 ]
	[ ! -f "$MANIFEST" ]
}

@test "empty payload -> clean exit 0, pre-seeded manifest left byte-for-byte unchanged" {
	mkdir -p "$AEYE_DIR/images"
	printf '{"type":"image","path":"/PRESEED.png","source":"read_file","ts":"old","mtime":0}\n' >"$MANIFEST"
	before="$(cat "$MANIFEST")"
	run bash -c 'printf "" | bash "'"$APP"'"'
	[ "$status" -eq 0 ]
	[ "$(cat "$MANIFEST")" = "$before" ]
}

@test "no key at all (no tmux pane, no session id) -> clean exit 0, no crash" {
	unset TMUX_PANE
	run bash -c 'jq -nc "{}" | bash "'"$APP"'"'
	[ "$status" -eq 0 ]
}

@test "outside tmux, conversationId-keyed path" {
	unset TMUX_PANE
	run run_app
	[ "$status" -eq 0 ]
	sess_manifest="$AEYE_DIR/images/$CONV_ID.jsonl"
	[ -f "$sess_manifest" ]
	run wc -l <"$sess_manifest"
	[ "$output" -eq 3 ]
}
