#!/usr/bin/env bats
# adapters/agy/hookyard.json is the hook registration path for Antigravity CLI
# (agy) capture, and adapters/agy/plugin is the plugin bundle installed into
# ~/.gemini/config/plugins/aeye.

setup() {
	ROOT="$(dirname "$(dirname "$BATS_TEST_DIRNAME")")"
	ADAPTER_DIR="$ROOT/adapters/agy"
	MANIFEST="$ADAPTER_DIR/hookyard.json"
	PLUGIN_DIR="$ADAPTER_DIR/plugin"
}

@test "manifest declares the five aeye agy handlers on agy only" {
	run jq -e '.handlers | length == 5 and all(.engines == ["agy"])' "$MANIFEST"
	[ "$status" -eq 0 ]
	run jq -r '.handlers[].id' "$MANIFEST"
	[ "${lines[0]}" = aeye-agy-diagram-guidance ]
	[ "${lines[1]}" = aeye-agy-session-reset ]
	[ "${lines[2]}" = aeye-agy-session-backfill ]
	[ "${lines[3]}" = aeye-agy-images ]
	[ "${lines[4]}" = aeye-agy-diagrams ]
}

@test "manifest matchers target the expected normalized tools" {
	run jq -e '.handlers[] | select(.id == "aeye-agy-images") | .match == ["Read", "Write", "Bash"]' "$MANIFEST"
	[ "$status" -eq 0 ]
	run jq -e '.handlers[] | select(.id == "aeye-agy-diagrams") | .match == ["Write"]' "$MANIFEST"
	[ "$status" -eq 0 ]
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
	run jq -e '.handlers[] | select(.id == "aeye-agy-session-backfill") | .lane == "fire_and_forget" and (has("timeout_ms") | not)' "$MANIFEST"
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
	envelope="$(jq -nc --arg p "$png" '{engine: "agy", session_id: "conv1", tool_name: "Read",
		native: {conversationId: "conv1", hookEventName: "PostToolUse", toolCall: {name: "read_file", args: {Path: $p}}}}')"
	cd "$BATS_TEST_TMPDIR/cwd"
	run bash -c 'printf "%s" "$1" | "$2"' _ "$envelope" "$ADAPTER_DIR/handlers/images.sh"
	[ "$status" -eq 0 ]
	grep -q "shot.png" "$AEYE_DIR"/images/*.jsonl
}

@test "plugin bundle ships plugin.json matching release version and both skills" {
	ver="$(jq -r '.["."]' "$ROOT/.release-please-manifest.json")"
	run jq -e --arg v "$ver" '.name == "aeye" and .version == $v' "$PLUGIN_DIR/plugin.json"
	[ "$status" -eq 0 ]
	[ -f "$PLUGIN_DIR/skills/diagrams/SKILL.md" ]
	[ -f "$PLUGIN_DIR/skills/image-gallery/SKILL.md" ]
	[ ! -e "$PLUGIN_DIR/hooks.json" ]
}

@test "flake homeModules.default wires agy opt-in cleanly with and without hookyard" {
	command -v nix >/dev/null || skip "nix not on PATH"

	eval_hm() {
		local agy_enable="$1" with_hookyard="$2" err_file="$BATS_TEST_TMPDIR/nix.err"
		# shellcheck disable=SC2016  # single-quoted Nix expression contains ${builtins.currentSystem}
		if ! ROOT="$ROOT" nix eval --impure --json --expr '
      let
        flake = builtins.getFlake ("path:" + builtins.getEnv "ROOT");
        pkgs = flake.inputs.nixpkgs.legacyPackages.${builtins.currentSystem};
        hmLib = pkgs.lib.extend (_: _: {
          hm.dag.entryAfter = _deps: data: { inherit data; };
        });
        hookyardStub = if '"$with_hookyard"' then [{
          options.programs.hookyard.manifests = hmLib.mkOption {
            type = hmLib.types.listOf hmLib.types.path;
            default = [];
          };
        }] else [];
        eval = hmLib.evalModules {
          specialArgs = { inherit pkgs; };
          modules = [
            flake.homeModules.default
            {
              options.home.file = hmLib.mkOption { type = hmLib.types.attrsOf hmLib.types.anything; default = {}; };
              options.home.activation = hmLib.mkOption { type = hmLib.types.attrsOf hmLib.types.anything; default = {}; };
              config.programs.aeye.agy.enable = '"$agy_enable"';
            }
          ] ++ hookyardStub;
        };
      in {
        hasActivation = eval.config.home.activation ? aeyeAgyPlugin;
        activationData = eval.config.home.activation.aeyeAgyPlugin.data or "";
        manifests = if '"$with_hookyard"' then map (p: builtins.readFile p) eval.config.programs.hookyard.manifests else [];
      }
    ' 2>"$err_file"; then
			cat "$err_file" >&2
			return 1
		fi
	}

	# Default (agy disabled): cursor manifest only, no aeyeAgyPlugin activation.
	run eval_hm false true
	[ "$status" -eq 0 ]
	run jq -e '.hasActivation == false and (.manifests | length) == 1' <<<"$output"
	[ "$status" -eq 0 ]

	# agy enabled with hookyard: both manifests rendered without /ADAPTER_DIR, activation present.
	run eval_hm true true
	[ "$status" -eq 0 ]
	run jq -e '
		.hasActivation == true
		and (.activationData | contains(".gemini/config/plugins/aeye"))
		and (.manifests | length) == 2
		and (.manifests[1] | contains("aeye-agy-images"))
		and (.manifests[1] | contains("/ADAPTER_DIR") | not)
	' <<<"$output"
	[ "$status" -eq 0 ]

	# agy enabled without hookyard: evaluates cleanly with activation present.
	run eval_hm true false
	[ "$status" -eq 0 ]
	run jq -e '.hasActivation == true and (.manifests | length) == 0' <<<"$output"
	[ "$status" -eq 0 ]
}
