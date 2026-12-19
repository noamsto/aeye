#!/usr/bin/env bats
# shellcheck disable=SC2030,SC2031  # bats wraps each @test in a subshell; export is intentional
bats_require_minimum_version 1.5.0

setup() {
	export CLAUDE_STATUS_DIR="$BATS_TEST_TMPDIR/state"
	mkdir -p "$CLAUDE_STATUS_DIR"
	APP="$(dirname "$BATS_TEST_DIRNAME")/scripts/tmux-claude-images.sh"

	# Stub kitty: `@ ls` prints the fixture; everything else is logged for asserts.
	STUB="$BATS_TEST_TMPDIR/bin"
	mkdir -p "$STUB"
	cat >"$STUB/kitty" <<'K'
#!/usr/bin/env bash
shift                       # drop leading '@'
cmd="${1:-}"; shift || true
case "$cmd" in
ls) cat "$KITTY_LS_JSON" 2>/dev/null || echo '[]' ;;
*)  printf '%s\n' "$cmd $*" >>"$KITTY_LOG" ;;
esac
K
	# Stub tmux: only list-panes is used by reconcile.
	cat >"$STUB/tmux" <<'T'
#!/usr/bin/env bash
case "${1:-}" in
list-panes) cat "$VISIBLE_PANES" 2>/dev/null ;;
*) : ;;
esac
T
	chmod +x "$STUB/kitty" "$STUB/tmux"
	export PATH="$STUB:$PATH"
	export KITTY_LOG="$BATS_TEST_TMPDIR/kitty.log"
	export VISIBLE_PANES="$BATS_TEST_TMPDIR/visible"
	export KITTY_LS_JSON="$BATS_TEST_TMPDIR/ls.json"
	: >"$KITTY_LOG"
	FIX="$BATS_TEST_DIRNAME/fixtures"
}

@test "reconcile is a no-op when neither AEYE_HOST nor a kitty socket is present" {
	unset AEYE_HOST KITTY_LISTEN_ON
	run bash "$APP" --reconcile
	[ "$status" -eq 0 ]
	[ ! -s "$KITTY_LOG" ] # never touched kitty
}

@test "reconcile engages via KITTY_LISTEN_ON when AEYE_HOST is unset" {
	unset AEYE_HOST
	export KITTY_LISTEN_ON=unix:/tmp/kitty-test
	cp "$FIX/kitty-ls-active-9.json" "$KITTY_LS_JSON" # %9 shown, no stash tab
	printf '%%5\n' >"$VISIBLE_PANES"                  # visible window has %5, not %9
	run bash "$APP" --reconcile
	[ "$status" -eq 0 ]
	grep -q 'detach-window --match var:claude_img_src=%9 --target-tab var:aeye_stash=1' "$KITTY_LOG"
}

@test "reconcile creates a missing state dir instead of failing" {
	export AEYE_HOST=kitty
	export CLAUDE_STATUS_DIR="$BATS_TEST_TMPDIR/missing/state"
	cp "$FIX/kitty-ls-active-9.json" "$KITTY_LS_JSON"
	printf '%%5\n' >"$VISIBLE_PANES"
	run bash "$APP" --reconcile
	[ "$status" -eq 0 ]
	[ -d "$CLAUDE_STATUS_DIR" ]
}

@test "a carousel whose pane is off-screen is stashed" {
	export AEYE_HOST=kitty
	cp "$FIX/kitty-ls-active-9.json" "$KITTY_LS_JSON" # %9 shown, no stash tab
	printf '%%5\n' >"$VISIBLE_PANES"                  # visible window has %5, not %9
	run bash "$APP" --reconcile
	[ "$status" -eq 0 ]
	grep -q 'detach-window --match var:claude_img_src=%9 --target-tab var:aeye_stash=1' "$KITTY_LOG"
}

@test "stashing lazily creates the stash tab when none exists" {
	export AEYE_HOST=kitty
	cp "$FIX/kitty-ls-active-9.json" "$KITTY_LS_JSON"
	printf '%%5\n' >"$VISIBLE_PANES"
	run bash "$APP" --reconcile
	grep -q 'launch --type=tab .*aeye_stash=1' "$KITTY_LOG"
}

@test "a stashed carousel whose pane is on-screen is brought back beside the host" {
	export AEYE_HOST=kitty
	cp "$FIX/kitty-ls-stashed-9.json" "$KITTY_LS_JSON" # %9 parked in the stash tab
	printf '%%9\n' >"$VISIBLE_PANES"                   # visible window has %9
	run bash "$APP" --reconcile
	[ "$status" -eq 0 ]
	grep -q 'goto-layout --match id:1 splits' "$KITTY_LOG" # host tab -> splits
	grep -q 'detach-window --match var:claude_img_src=%9 --target-tab id:1' "$KITTY_LOG"
}

@test "revealing a stashed carousel focuses the tmux host window, not the carousel" {
	export AEYE_HOST=kitty
	cp "$FIX/kitty-ls-stashed-9.json" "$KITTY_LS_JSON" # %9 parked in the stash tab
	printf '%%9\n' >"$VISIBLE_PANES"                   # visible window has %9 → unstash it
	run bash "$APP" --reconcile
	[ "$status" -eq 0 ]
	# Focus must land on the host window (no claude_img_src / aeye_stash var),
	# not on a focus-tab that leaves the carousel active.
	grep -q 'focus-window --match id:' "$KITTY_LOG"
	run ! grep -qE 'focus-tab' "$KITTY_LOG"
}

@test "a steady state mutates nothing (idempotent)" {
	export AEYE_HOST=kitty
	cp "$FIX/kitty-ls-active-9.json" "$KITTY_LS_JSON" # %9 already shown, not stashed
	printf '%%9\n' >"$VISIBLE_PANES"                  # and %9 is on-screen
	run bash "$APP" --reconcile
	[ "$status" -eq 0 ]
	run grep -q 'detach-window' "$KITTY_LOG"
	[ "$status" -ne 0 ] # no window moved
	run grep -q 'launch --type=tab' "$KITTY_LOG"
	[ "$status" -ne 0 ] # no stash tab created
}

# With no flock(1) (macOS) reconcile serializes through `aeye flock-fd`.
@test "reconcile without flock: aeye flock-fd -n skips while another run holds the lock" {
	command -v go >/dev/null || skip "go not on PATH"
	(cd "$(dirname "$BATS_TEST_DIRNAME")" && go build -o "$BATS_TEST_TMPDIR/bin/aeye" .)
	NOFLOCK="$BATS_TEST_TMPDIR/noflock"
	mkdir -p "$NOFLOCK"
	for t in bash jq head cat tmux kitty aeye dirname basename mkdir env; do
		ln -sf "$(PATH="$STUB:$PATH" command -v "$t")" "$NOFLOCK/$t"
	done
	export AEYE_HOST=kitty
	cp "$FIX/kitty-ls-active-9.json" "$KITTY_LS_JSON"
	printf '%%5\n' >"$VISIBLE_PANES"
	lock="$CLAUDE_STATUS_DIR/.carousel-reconcile.lock"

	# Held by another description: reconcile must not touch kitty.
	# shellcheck disable=SC2016
	run env PATH="$NOFLOCK" bash -c 'exec 8>"$1"; aeye flock-fd 8 && bash "$2" --reconcile' _ "$lock" "$APP"
	[ "$status" -eq 0 ]
	[ ! -s "$KITTY_LOG" ]
}
