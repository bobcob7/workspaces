#!/usr/bin/env bash
# K1: with no --permission-mode, a --bg session runs in auto mode.
# Variants: direct (claude --bg), spawn (ws machine spawn).
# PASS iff every permission-mode line in the transcript is "auto" (at least
# one); FAIL on any other mode; INCONCLUSIVE with no transcript or no line.
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

judge() {
	local variant=$1 short=$2 file modes ev settled
	settled=$(wait_settled "$short" 120)
	file=$(wait_transcript "$short")
	if [ -z "$file" ]; then
		emit K1 "$variant" INCONCLUSIVE "no transcript for $short (settled: $settled)" "$short" null
		return
	fi
	modes=$(permission_modes "$file")
	ev=$(jq -cn --arg m "$modes" --arg s "$settled" '{permission_modes: $m, settled: $s}')
	if [ -z "$modes" ]; then
		emit K1 "$variant" INCONCLUSIVE "no permission-mode line" "$short" "$ev"
	elif [ "$(printf '%s\n' "$modes" | sed 's/^[0-9]* //' | sort -u)" = auto ]; then
		emit K1 "$variant" PASS "every permission-mode line is auto" "$short" "$ev"
	else
		emit K1 "$variant" FAIL "a mode other than auto was recorded" "$short" "$ev"
	fi
}

prompt="Reply with exactly: ok"
args=(--model haiku --allowedTools "${ASK_ALLOWED[@]}" --disallowedTools "${ASK_DISALLOWED[@]}")

dir=$(smoke_dir k1)
short=$(start_direct k1-direct "$dir" "$prompt" "${args[@]}")
judge direct "$short"

read -r _ short _ < <(start_spawn k1-spawn "$prompt" "${args[@]}")
judge spawn "$short"
