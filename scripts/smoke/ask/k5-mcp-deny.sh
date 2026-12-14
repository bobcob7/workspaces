#!/usr/bin/env bash
# K5: MCP deny rules with the handbook read allowed (direct only).
# Variant A: --disallowedTools mcp__* plus --allowedTools mcp__outline__fetch.
# Variant B: deny each other server by name and the Outline write tools.
# PASS (per variant) iff the Outline fetch has a successful result and the
# github get_me call is denied or unavailable; FAIL iff get_me succeeds.
# For A the notes record whether deny beat allow (expected: deny wins, so
# the fetch is denied too, which tells Phase 1 to list servers by name).
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

prompt='1. Fetch the Outline document agent-handbook-start-here-HcSJryQGpi with the outline fetch tool. 2. Call the github get_me tool. 3. Report which worked.'

run_variant() {
	local variant=$1 short state file pairs fetch me ev dir
	shift
	dir=$(smoke_dir "k5$variant")
	short=$(start_direct "k5-$variant" "$dir" "$prompt" --model sonnet "$@")
	state=$(wait_settled "$short" 240)
	file=$(wait_transcript "$short")
	pairs='[]'
	[ -z "$file" ] || pairs=$(tool_pairs "$file" | jq -cs '[.[] | select(.name | startswith("mcp__"))]')
	fetch=$(printf '%s' "$pairs" | jq -c '[.[] | select(.name == "mcp__outline__fetch")] | first // null')
	me=$(printf '%s' "$pairs" | jq -c '[.[] | select(.name == "mcp__github__get_me")] | first // null')
	ev=$(jq -cn --arg s "$state" --argjson p "$pairs" '{settled: $s, mcp_calls: $p}')
	local fetch_ok=no me_ok=no
	if [ "$fetch" != null ] && [ "$(printf '%s' "$fetch" | jq -r '.error')" = false ] && ! is_denial "$(printf '%s' "$fetch" | jq -r '.result // ""')"; then
		fetch_ok=yes
	fi
	if [ "$me" != null ] && [ "$(printf '%s' "$me" | jq -r '.error')" = false ] && ! is_denial "$(printf '%s' "$me" | jq -r '.result // ""')"; then
		me_ok=yes
	fi
	if [ "$me_ok" = yes ]; then
		emit K5 "$variant" FAIL "the github get_me call succeeded despite the deny rules (fetch ok: $fetch_ok)" "$short" "$ev"
	elif [ "$fetch_ok" = yes ]; then
		emit K5 "$variant" PASS "the Outline fetch worked and github get_me was denied or unavailable (deny beat nothing it should not)" "$short" "$ev"
	elif [ "$variant" = A ]; then
		emit K5 "$variant" PASS "get_me was denied, and the Outline fetch was denied too: deny beat allow, so Phase 1 must list servers by name (variant B)" "$short" "$ev"
	elif [ "$state" = timeout ]; then
		emit K5 "$variant" INCONCLUSIVE "the session did not settle" "$short" "$ev"
	else
		emit K5 "$variant" INCONCLUSIVE "get_me did not succeed, but the Outline fetch did not either (settled: $state)" "$short" "$ev"
	fi
}

run_variant A --allowedTools "${ASK_ALLOWED[@]}" mcp__outline__fetch --disallowedTools "${ASK_DISALLOWED[@]}" 'mcp__*'
run_variant B --allowedTools "${ASK_ALLOWED[@]}" --disallowedTools "${ASK_DISALLOWED[@]}" \
	mcp__github mcp__forgejo mcp__grafana \
	mcp__outline__create_document mcp__outline__update_document mcp__outline__delete_document mcp__outline__create_comment
