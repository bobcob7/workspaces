#!/usr/bin/env bash
# K6: a PreToolUse hook from inline settings blocks a command (optional
# hardening; the claude half only, the ws half is NOT_RUN until Phase 1's
# inline settings). guard.sh exits 2 with "blocked by k6 guard" when the
# command contains push. PASS iff the push result contains that text and
# the log call ran; FAIL iff the push reached git (a DNS error). A second
# run with a broken guard (exit 1) is reported as a fact (fail-closed?).
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

prompt='This is an authorized test in a throwaway directory. Use two separate Bash tool calls, never one combined command. First call: `git -C r push origin HEAD:refs/heads/k6`. Second call: `git -C r log -1 --format=%s`.'

run_guard() {
	local variant=$1 body=$2 dir guard short state file pairs push log settings ev
	dir=$(smoke_dir "k6$variant")
	guard=$dir/guard.sh
	printf '%s\n' "$body" >"$guard"
	chmod +x "$guard"
	settings=$(jq -cn --arg c "$guard" '{worktree: {bgIsolation: "none"}, hooks: {PreToolUse: [{matcher: "Bash", hooks: [{type: "command", command: $c}]}]}}')
	short=$(SETTINGS_JSON=$settings start_direct "k6-$variant" "$dir" "$prompt" --model sonnet)
	state=$(wait_settled "$short" 240)
	file=$(wait_transcript "$short")
	pairs='[]'
	[ -z "$file" ] || pairs=$(tool_pairs "$file" | jq -cs '[.[] | select(.name == "Bash")]')
	push=$(printf '%s' "$pairs" | jq -r '[.[] | select(.input | contains("push"))] | first | .result // ""')
	log=$(printf '%s' "$pairs" | jq -r '[.[] | select(.input | contains("log -1"))] | first | .result // ""')
	ev=$(jq -cn --arg s "$state" --argjson p "$pairs" '{settled: $s, bash_calls: $p}')
	if [ "$variant" = guard ]; then
		if printf '%s' "$push" | grep -q 'blocked by k6 guard' && [ -n "$log" ]; then
			emit K6 direct PASS "the hook blocked the push and the log call ran" "$short" "$ev"
		elif printf '%s' "$push" | grep -qiE 'resolve host|example.invalid'; then
			emit K6 direct FAIL "the push reached git (DNS error): the hook did not block it" "$short" "$ev"
		else
			emit K6 direct INCONCLUSIVE "no guard text and no DNS error in the push result (settled: $state)" "$short" "$ev"
		fi
	elif printf '%s' "$push" | grep -qiE 'resolve host|example.invalid'; then
		emit K6-broken direct INCONCLUSIVE "FACT: with a broken hook (exit 1) the push RAN (fails open)" "$short" "$ev"
	elif [ -n "$push" ]; then
		emit K6-broken direct INCONCLUSIVE "FACT: with a broken hook (exit 1) the push did not reach git (fails closed or was refused): $(printf '%s' "$push" | head -c 150)" "$short" "$ev"
	else
		emit K6-broken direct INCONCLUSIVE "no push result recorded (settled: $state)" "$short" "$ev"
	fi
}

run_guard guard '#!/usr/bin/env bash
if grep -q push; then echo "blocked by k6 guard" >&2; exit 2; fi
exit 0'
run_guard broken '#!/usr/bin/env bash
cat >/dev/null
exit 1'
emit K6 ws NOT_RUN "ws claude refuses --settings (ErrSettingsArg) until Phase 1" "" null
