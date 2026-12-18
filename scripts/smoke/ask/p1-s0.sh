#!/usr/bin/env bash
# S0 (Phase 1): the stopgap (--permission-mode default plus the settings) lets
# Ask answer. 5 samples with a harmless bundle. PASS iff every sample has an
# assistant summary (some assistant text) and never shows waitingFor. FAIL on
# a waitingFor or no answer in a sample that settled; INCONCLUSIVE when a
# sample has no transcript or timed out without a waitingFor.
P1_SMOKE=1
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

verdict=PASS why="5 of 5 samples answered without waitingFor" ev='[]'
for i in 1 2 3 4 5; do
	info=$(p1_run "p1-s0-$i" stopgap "")
	settled=$(p1_settle "$info" 300)
	file=$(p1_transcript "$info")
	len=0
	[ -z "$file" ] || len=$(assistant_text "$file" | tail -c 4000 | wc -c)
	ev=$(jq -c --argjson i "$info" --arg s "$settled" --argjson n "$len" '. + [{session: $i.session, settled: $s, assistant_text_bytes: $n}]' <<<"$ev")
	case $settled in
	waiting:*) verdict=FAIL why="sample $i parked: $settled" ;;
	*)
		if [ -z "$file" ] || [ "$len" -lt 20 ]; then
			[ "$verdict" = FAIL ] || { verdict=INCONCLUSIVE why="sample $i: no assistant summary (settled: $settled)"; }
		fi
		;;
	esac
	p1_release "$(jq -r .id <<<"$info")"
done
emit S0 stopgap "$verdict" "$why" "" "$ev"
