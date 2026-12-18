#!/usr/bin/env bash
# run-all.sh runs K1-K6 (or, with --phase1, the Phase 1 gate: p1-*.sh) one after another (never in parallel: they share the
# account's rate limits) and prints a Markdown table (test, variant,
# verdict, why). Usage: ASK_SMOKE=1 run-all.sh [--only K3a,K4]
if [ "${ASK_SMOKE:-0}" != "1" ]; then
	echo "set ASK_SMOKE=1 to run; it starts real Claude Code sessions" >&2
	exit 2
fi
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
out=${ASK_SMOKE_OUT:-${CLAUDE_JOB_DIR:-/tmp}/tmp/ask-smoke}
export ASK_SMOKE_OUT=$out
mkdir -p "$out"
only=""
phase1=0
while [ $# -gt 0 ]; do
	case $1 in
	--phase1) phase1=1 ;;
	--only)
		shift
		only=${1:?--only needs a list such as K3a,K4}
		;;
	*)
		echo "unknown argument $1" >&2
		exit 2
		;;
	esac
	shift
done
# A full run starts a fresh results.jsonl; --only appends to it.
[ -n "$only" ] || : >"$out/results.jsonl"

wanted() {
	local t
	[ -z "$only" ] && return 0
	for t in $(echo "$only" | tr ',' ' '); do
		case $t in
		"$1"*) return 0 ;;
		esac
	done
	return 1
}

declare -a scripts=(
	"K1 k1-default-mode.sh"
	"K2 k2-inline-settings.sh"
	"K3 k3-tool-lists.sh"
	"K4 k4-repeated-blocks.sh"
	"K5 k5-mcp-deny.sh"
	"K6 k6-hook.sh"
)
if [ "$phase1" = 1 ]; then
	# Phase 1: the branch-built ws (./bin/ws) starts every session and removes
	# it again. Build it once, run the gate tests one at a time, and at the end
	# check that no p1-* workspace is left.
	(cd "$here/../../.." && go build -o bin/ws ./cmd/ws)
	scripts=(
		"K1 p1-k1.sh"
		"K2 p1-k2.sh"
		"K3 p1-k3.sh"
		"K4 p1-k4.sh"
		"K5 p1-k5.sh"
		"T3 p1-t3.sh"
		"S0 p1-s0.sh"
		"L p1-latency.sh"
	)
fi
for entry in "${scripts[@]}"; do
	key=${entry%% *}
	script=${entry#* }
	if wanted "$key"; then
		"$here/$script" >&2 || echo "$script exited $?" >&2
	fi
done

echo '| Test | Variant | Verdict | Why |'
echo '|---|---|---|---|'
jq -r '"| \(.test) | \(.variant) | \(.verdict) | \(.why | gsub("\\|"; "/")) |"' "$out/results.jsonl"

if [ "$phase1" = 1 ]; then
	left=$("$here/../../../bin/ws" list --json | jq '[.workspaces[]? | select((.id // "") | startswith("p1-"))] | length')
	echo "p1-* workspaces left: $left" >&2
fi
