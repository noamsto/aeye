#!/usr/bin/env bats
# shellcheck disable=SC2030,SC2031  # bats wraps each @test in a subshell; export is intentional
# shellcheck disable=SC2016  # the tmux stub writes literal $vars into a script on purpose

payload() { # $1=conversationId (optional) $2=transcriptPath (optional)
	local cid="${1:-}" tp="${2:-}"
	jq -nc --arg c "$cid" --arg t "$tp" '
		{hookEventName:"SessionStart",workspacePaths:["/tmp/ws"],cwd:"/tmp/ws"}
		+ (if $c != "" then {conversationId:$c} else {} end)
		+ (if $t != "" then {transcriptPath:$t} else {} end)
	'
}

setup() {
	ROOT="$(dirname "$(dirname "$BATS_TEST_DIRNAME")")"
	export PLUGIN_ROOT="$ROOT/adapters/agy"
	APP="$PLUGIN_ROOT/scripts/session-reset.sh"

	export AEYE_DIR="$BATS_TEST_TMPDIR/state"
	export TMUX_PANE="%7"
	export TMUX="fake,4242,0"
	MANIFEST="$AEYE_DIR/images/4242-7.jsonl"
	mkdir -p "$AEYE_DIR/images"
	printf '{"type":"image","path":"/x.png"}\n' >"$MANIFEST"
}

run_with_live_panes() { # $1=live nums  $2=stdin json
	local stub="$BATS_TEST_TMPDIR/bin"
	mkdir -p "$stub"
	{
		echo '#!/usr/bin/env bash'
		echo 'for p in '"$1"'; do echo "%$p"; done'
	} >"$stub/tmux"
	chmod +x "$stub/tmux"
	PATH="$stub:$PATH" TMUX="fake,4242,0" bash "$APP" <<<"$2"
}

@test "SessionStart removes the manifest" {
	run bash "$APP" <<<"$(payload)"
	[ "$status" -eq 0 ]
	[ ! -f "$MANIFEST" ]
}

@test "SessionStart also removes the owner sidecar" {
	owner="$AEYE_DIR/images/4242-7.owner"
	printf 'sess-A' >"$owner"
	run bash "$APP" <<<"$(payload)"
	[ "$status" -eq 0 ]
	[ ! -f "$owner" ]
}

@test "no key (no pane, no session) is a clean no-op" {
	unset TMUX_PANE
	run bash "$APP" <<<"$(payload)"
	[ "$status" -eq 0 ]
}

@test "outside tmux: keys by conversationId and removes that manifest" {
	unset TMUX_PANE
	sess_manifest="$AEYE_DIR/images/conv-abc.jsonl"
	printf '{"type":"image","path":"/y.png"}\n' >"$sess_manifest"
	run bash "$APP" <<<"$(payload conv-abc)"
	[ "$status" -eq 0 ]
	[ ! -f "$sess_manifest" ]
}

@test "missing manifest -> exit 0, no error" {
	rm -f "$MANIFEST"
	run bash "$APP" <<<"$(payload)"
	[ "$status" -eq 0 ]
}

@test "empty payload -> clean no-op" {
	run bash "$APP" <<<''
	[ "$status" -eq 0 ]
	[ -f "$MANIFEST" ]
}

@test "SessionStart stamps the owner with the conversationId" {
	run bash "$APP" <<<"$(payload conv-A)"
	[ "$status" -eq 0 ]
	[ "$(cat "$AEYE_DIR/images/4242-7.owner")" = "conv-A" ]
}

@test "SessionStart with a foreign owner clears the manifest and restamps" {
	printf 'conv-old' >"$AEYE_DIR/images/4242-7.owner"
	run bash "$APP" <<<"$(payload conv-new)"
	[ "$status" -eq 0 ]
	[ ! -f "$MANIFEST" ]
	[ "$(cat "$AEYE_DIR/images/4242-7.owner")" = "conv-new" ]
}

@test "resume detected (transcript with tool_calls) defers to session-backfill.sh, does not clear" {
	tp="$BATS_TEST_TMPDIR/transcript.jsonl"
	printf '{"type":"PLANNER_RESPONSE","tool_calls":[{"name":"read_file"}]}\n' >"$tp"
	run bash "$APP" <<<"$(payload conv-resume "$tp")"
	[ "$status" -eq 0 ]
	[ -f "$MANIFEST" ]
}

@test "fresh transcript with only USER_INPUT (no tool_calls) still clears the manifest" {
	tp="$BATS_TEST_TMPDIR/transcript-new.jsonl"
	printf '{"type":"USER_INPUT","content":"hello"}\n' >"$tp"
	run bash "$APP" <<<"$(payload conv-new "$tp")"
	[ "$status" -eq 0 ]
	[ ! -f "$MANIFEST" ]
}

@test "GC sweeps manifests for tmux panes that no longer exist" {
	printf 'conv-A' >"$AEYE_DIR/images/4242-7.owner"
	printf '{}\n' >"$AEYE_DIR/images/4242-8.jsonl"
	printf '{}\n' >"$AEYE_DIR/images/4242-9.jsonl"
	run run_with_live_panes "7 9" "$(payload conv-A)"
	[ "$status" -eq 0 ]
	[ ! -f "$MANIFEST" ]
	[ "$(cat "$AEYE_DIR/images/4242-7.owner")" = "conv-A" ]
	[ -f "$AEYE_DIR/images/4242-9.jsonl" ]
	[ ! -f "$AEYE_DIR/images/4242-8.jsonl" ]
}

@test "GC ages out a stale session-keyed manifest but keeps a fresh one" {
	old="$AEYE_DIR/images/sess-old.jsonl"
	new="$AEYE_DIR/images/sess-fresh.jsonl"
	printf '{}\n' >"$old"
	printf '{}\n' >"$new"
	touch -d '8 days ago' "$old"
	run bash "$APP" <<<"$(payload)"
	[ "$status" -eq 0 ]
	[ ! -f "$old" ]
	[ -f "$new" ]
}

@test "GC sweeps an orphan owner sidecar for a dead pane (no matching jsonl)" {
	printf 'conv-A' >"$AEYE_DIR/images/4242-7.owner"
	printf 'conv-dead' >"$AEYE_DIR/images/4242-8.owner"
	printf 'conv-live' >"$AEYE_DIR/images/4242-9.owner"
	run run_with_live_panes "7 9" "$(payload conv-A)"
	[ "$status" -eq 0 ]
	[ -f "$AEYE_DIR/images/4242-9.owner" ]
	[ ! -f "$AEYE_DIR/images/4242-8.owner" ]
	[ "$(cat "$AEYE_DIR/images/4242-7.owner")" = "conv-A" ]
}
