#!/usr/bin/env bash
# L (Phase 1): first assistant summary time after the prompt (Phase 0's
# method: session_marks.first_answer, ms from the first user prompt to the
# last assistant text of the first turn), 5 samples in auto and 5 in the
# stopgap, against Phase 0's 26.5 s (auto, handbook) and 18.1 s (handbook
# skipped). Also click-to-ready: `ws review context` ms plus `ws claude` ms.
# There is no PASS rule: the verdict is MEASURED (or INCONCLUSIVE when fewer
# than 3 samples of a mode answered); the numbers are in the evidence.
P1_SMOKE=1
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

med() { jq -s 'sort | if length == 0 then null else (length / 2 | floor) as $m | if length % 2 == 1 then .[$m] else (.[$m - 1] + .[$m]) / 2 end end'; }
for mode in auto stopgap; do
	rows='[]'
	for i in 1 2 3 4 5; do
		info=$(p1_run "p1-l-$mode-$i" "$mode" "")
		settled=$(p1_settle "$info" 300)
		file=$(p1_transcript "$info")
		marks=null
		[ -z "$file" ] || marks=$(session_marks "$file")
		rows=$(jq -c --argjson i "$info" --arg s "$settled" --argjson m "$marks" --arg l "$(p1_load)" \
			'. + [{session: $i.session, settled: $s, load: $l, ctx_ms: $i.ctx_ms, start_ms: $i.start_ms, click_to_ready_ms: ($i.ctx_ms + $i.start_ms), first_answer_ms: $m.first_answer, first_token_ms: $m.first_token, handbook_done_ms: $m.handbook_done}]' <<<"$rows")
		p1_release "$(jq -r .id <<<"$info")"
	done
	fa=$(jq -c '[.[].first_answer_ms | select(. != null)]' <<<"$rows")
	n=$(jq 'length' <<<"$fa")
	ev=$(jq -c --argjson fa "$fa" --argjson med "$(jq -c '.[]' <<<"$fa" | med)" --argjson mx "$(jq 'max // null' <<<"$fa")" --argjson mn "$(jq 'min // null' <<<"$fa")" \
		--argjson c "$(jq -c '[.[].click_to_ready_ms]' <<<"$rows" | jq -c '.[]' | med)" \
		'{samples: ., first_answer_median_ms: $med, first_answer_min_ms: $mn, first_answer_max_ms: $mx, click_to_ready_median_ms: $c, phase0_ms: {auto_handbook: 26500, handbook_skipped: 18100}}' <<<"$rows")
	if [ "$n" -ge 3 ]; then
		emit L "$mode" MEASURED "first answer median $(jq -r '.first_answer_median_ms' <<<"$ev") ms over $n samples (Phase 0: 26500 / 18100 ms)" "" "$ev"
	else
		emit L "$mode" INCONCLUSIVE "only $n of 5 samples answered" "" "$ev"
	fi
done
