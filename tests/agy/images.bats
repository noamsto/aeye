#!/usr/bin/env bats

setup() {
	ROOT="$(dirname "$(dirname "$BATS_TEST_DIRNAME")")"
	export PLUGIN_ROOT="$ROOT/adapters/agy"
	APP="$PLUGIN_ROOT/scripts/images.sh"
	FIXTURES="$ROOT/tests/fixtures/agy"

	export AEYE_DIR="$BATS_TEST_TMPDIR/state"
	export TMUX_PANE="%7"
	export TMUX="fake,4242,0"
	MANIFEST="$AEYE_DIR/images/4242-7.jsonl"

	export AEYE_TOGGLE=true
}

tool_payload() {
	local tool="$1" path="$2"
	jq -nc --arg t "$tool" --arg p "$path" --arg wp "$(dirname "$path")" \
		'{conversationId:"conv-1",hookEventName:"PostToolUse",cwd:"",workspacePaths:[$wp],toolCall:{name:$t,args:{Path:$p}},result:"ok",error:""}'
}

shell_payload() {
	local path="$1"
	jq -nc --arg p "$path" --arg wp "$(dirname "$path")" --arg r "saved to $path\n" \
		'{conversationId:"conv-1",hookEventName:"PostToolUse",cwd:"",workspacePaths:[$wp],toolCall:{name:"run_command",args:{CommandLine:"ls"}},result:$r,error:""}'
}

@test "write_file / read_file / edit_file of a real fixture png append image lines" {
	PNG="$FIXTURES/shot.png"
	for tool in write_file read_file edit_file; do
		rm -f "$MANIFEST"
		tool_payload "$tool" "$PNG" | bash "$APP"
		[ -f "$MANIFEST" ]
		run wc -l <"$MANIFEST"
		[ "$output" -eq 1 ]
		run jq -r '.path' "$MANIFEST"
		[ "$output" = "$PNG" ]
		run jq -r '.type' "$MANIFEST"
		[ "$output" = "image" ]
		run jq -r '.source' "$MANIFEST"
		[ "$output" = "$tool" ]
	done
}

@test "run_command result embedding a screenshot path appends one image line" {
	PNG="$FIXTURES/shot.png"
	shell_payload "$PNG" | bash "$APP"
	[ -f "$MANIFEST" ]
	run jq -r '.path' "$MANIFEST"
	[ "$output" = "$PNG" ]
	run jq -r '.source' "$MANIFEST"
	[ "$output" = "run_command" ]
}

@test "read_file of a generated d2 theme variant appends nothing" {
	PNG="$AEYE_DIR/images/diagrams/0123456789abcdef-light.png"
	mkdir -p "$(dirname "$PNG")"
	printf 'x' >"$PNG"

	tool_payload read_file "$PNG" | bash "$APP"
	[ ! -f "$MANIFEST" ]
}

@test "write_file of a .d2 appends nothing (that's diagrams.sh's job)" {
	D2="$BATS_TEST_TMPDIR/flow.d2"
	printf 'a -> b\n' >"$D2"
	tool_payload write_file "$D2" | bash "$APP"
	[ ! -f "$MANIFEST" ]
}

@test "failed tool call (non-empty error) appends nothing" {
	PNG="$FIXTURES/shot.png"
	jq -nc --arg p "$PNG" --arg wp "$(dirname "$PNG")" \
		'{conversationId:"conv-1",hookEventName:"PostToolUse",cwd:"",workspacePaths:[$wp],toolCall:{name:"write_file",args:{Path:$p}},error:"exit status 1"}' |
		bash "$APP"
	[ ! -f "$MANIFEST" ]
}

@test "no touched paths -> clean no-op, no state dir created" {
	D2="$BATS_TEST_TMPDIR/nope.d2"
	tool_payload write_file "$D2" | bash "$APP"
	[ ! -f "$MANIFEST" ]
	[ ! -e "$AEYE_DIR/images/4242-7.lock" ]
	[ ! -e "$AEYE_DIR/images/4242-7.owner" ]
}

@test "keyed by TMUX_PANE inside tmux, and by conversationId outside tmux" {
	PNG="$FIXTURES/shot.png"
	tool_payload write_file "$PNG" | bash "$APP"
	[ -f "$MANIFEST" ]
	[ ! -f "$AEYE_DIR/images/conv-1.jsonl" ]

	unset TMUX_PANE TMUX
	tool_payload write_file "$PNG" | bash "$APP"
	[ -f "$AEYE_DIR/images/conv-1.jsonl" ]
}
