#!/usr/bin/env bash
# K1 (Phase 1): an Ask started through ./bin/ws claude WITHOUT
# --permission-mode records only `auto`. 2 samples. PASS iff every sample has
# at least one permission-mode line and all are auto; FAIL on any other mode;
# INCONCLUSIVE when a sample has no transcript or line.
P1_SMOKE=1
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

fail=0 inc=0 ev='[]'
for i in 1 2; do
	info=$(p1_run "p1-k1-$i" auto "")
	settled=$(p1_settle "$info" 240)
	file=$(p1_transcript "$info")
	modes=""
	[ -z "$file" ] || modes=$(permission_modes "$file" | sed 's/^[0-9]* //' | sort -u | tr '\n' ' ')
	ev=$(jq -c --arg m "$modes" --arg s "$settled" --argjson i "$info" '. + [{session: $i.session, modes: $m, settled: $s}]' <<<"$ev")
	if [ -z "$modes" ]; then
		inc=1
	elif [ "$(printf '%s' "$modes" | xargs)" != auto ]; then
		fail=1
	fi
done
if [ $fail = 1 ]; then
	emit K1 auto FAIL "a permission-mode other than auto was recorded" "" "$ev"
elif [ $inc = 1 ]; then
	emit K1 auto INCONCLUSIVE "a sample has no transcript or no permission-mode line" "" "$ev"
else
	emit K1 auto PASS "2 of 2 Ask starts without --permission-mode record only auto" "" "$ev"
fi
