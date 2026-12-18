#!/usr/bin/env bash
# p1-idle.sh (Phase 1 follow-up): latency of the "ready" startup prompt in auto
# mode, from transcript timestamps, 5 samples (IDLE_N). Per sample:
#   idle_ms         ws claude call -> end of turn 1 (its turn_duration entry)
#   reply_ms        ws claude call -> last assistant text of turn 1
#   reply_text      that text; reply_exact = it is exactly "ready"
#   q_first_ms      `ws send` call -> first assistant text after the question
#   q_end_ms        `ws send` call -> end of turn 2 (second turn_duration)
#   click_to_ready  ws review context + ws claude (as p1-latency.sh)
# The question is the diagnosis's. Emits one MEASURED line (medians, ranges in
# the evidence) or INCONCLUSIVE when fewer than 3 samples answered.
# Usage: ASK_SMOKE=1 scripts/smoke/ask/p1-idle.sh
P1_SMOKE=1
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"
QUESTION='Which files under desktop/ does this pull request change, and what does each change do? Answer briefly.'
N=${IDLE_N:-5}

# marks FILE T_CALL_MS T_SEND_MS: the per-sample numbers as one JSON object.
marks() {
	jq -cs --argjson tc "$2" --argjson ts "$3" --arg q "$QUESTION" '
		def ms: capture("^(?<d>[^.]+)(\\.(?<f>[0-9]+))?Z$") as $c | (($c.d + "Z" | fromdateiso8601) * 1000) + ((($c.f // "0") + "00") | .[0:3] | tonumber);
		[.[] | select(.timestamp != null)] as $all
		| [$all[] | select(.type == "system" and .subtype == "turn_duration") | (.timestamp | ms)] as $ends
		| [$all[] | select(.type == "assistant") | . as $e
		   | ($e.message.content // [] | if type == "array" then .[] else empty end | select(.type == "text" and (.text | length) > 0))
		   | {ts: ($e.timestamp | ms), text: .text}] as $texts
		| [$all[] | select(.type == "user") | select((.message.content | tostring) | contains($q[0:40])) | (.timestamp | ms)] as $qts
		| [$all[] | select(.type == "assistant") | . as $e | $e.message.content[]? | select(.type == "tool_use") | {ts: ($e.timestamp | ms), n: (.name + (if .name == "Bash" then ":" + (.input.command | .[0:60]) elif .name == "Read" then ":" + (.input.file_path | split("/") | last) else "" end))}] as $tu
		| [$tu[] | .n] as $tools
		| ($ends[0] // null) as $e1
		| ($ends[1] // null) as $e2
		| ([$texts[] | select($e1 != null and .ts <= $e1)] | last) as $r
		| ([$texts[] | select($qts[0] != null and .ts > $qts[0])] | first) as $a
		| {idle_ms: (if $e1 then $e1 - $tc else null end),
		   reply_ms: (if $r then $r.ts - $tc else null end),
		   reply_text: ($r.text // null),
		   reply_exact: (($r.text // "") | gsub("^\\s+|\\s+$"; "") == "ready"),
		   turn1_texts: ([$texts[] | select($e1 != null and .ts <= $e1)] | length),
		   q_recorded_ms: (if $qts[0] then $qts[0] - $ts else null end),
		   q_first_ms: (if $a then $a.ts - $ts else null end),
		   q_end_ms: (if $e2 then $e2 - $ts else null end),
		   q_answer_chars: (if $a then ($a.text | length) else null end),
		   tools_total: ($tools | length),
		   tools_turn1: [$tu[] | select($e1 != null and .ts <= $e1) | .n],
		   tools_turn2: [$tu[] | select($e1 != null and .ts > $e1) | .n]}' "$1"
}

# wait_second_turn FILE [TIMEOUT]: wait for the second turn_duration entry.
wait_second_turn() {
	local i
	for i in $(seq 1 "${2:-120}"); do
		[ "$(turn_ends "$1" | wc -l)" -ge 2 ] && return 0
		sleep 1
	done
	return 1
}

med() { jq -s 'map(select(. != null)) | sort | if length == 0 then null else (length / 2 | floor) as $m | if length % 2 == 1 then .[$m] else (.[$m - 1] + .[$m]) / 2 end end'; }

rows='[]'
for i in $(seq 1 "$N"); do
	info=$(p1_run "p1-idle-$i" auto "")
	settled=$(p1_settle "$info" 300)
	file=$(p1_transcript "$info")
	load=$(p1_load)
	m=null
	if [ -n "$file" ] && [ "$settled" = done ]; then
		sleep 1
		t_send=$(now_ms)
		sent=ok
		printf '%s' "$QUESTION" | (cd "$ASK_SMOKE_OUT" && "$WS_P1" send "$(jq -r .id <<<"$info")" --file -) >"$ASK_SMOKE_OUT/send-$i.out" 2>&1 || sent=failed
		wait_second_turn "$file" 120 || true
		m=$(marks "$file" "$(jq -r .t_call_ms <<<"$info")" "$t_send")
		m=$(jq -c --arg s "$sent" '. + {send: $s}' <<<"$m")
	elif [ -n "$file" ]; then
		m=$(marks "$file" "$(jq -r .t_call_ms <<<"$info")" 0)
	fi
	rows=$(jq -c --argjson i "$info" --arg s "$settled" --arg l "$load" --argjson m "$m" \
		'. + [{session: $i.session, settled: $s, load: $l, click_to_ready_ms: ($i.ctx_ms + $i.start_ms)} + ($m // {})]' <<<"$rows")
	p1_release "$(jq -r .id <<<"$info")"
done
stat() { jq -c --arg k "$1" '[.[][$k] | select(. != null)] as $v | {n: ($v | length), min: ($v | min), max: ($v | max)}' <<<"$rows" |
	jq -c --argjson m "$(jq -c --arg k "$1" '.[][$k]' <<<"$rows" | med)" '. + {median: $m}'; }
ev=$(jq -cn --argjson rows "$rows" --argjson idle "$(stat idle_ms)" --argjson reply "$(stat reply_ms)" --argjson qf "$(stat q_first_ms)" \
	--argjson qe "$(stat q_end_ms)" --argjson c "$(stat click_to_ready_ms)" \
	'{samples: $rows, idle_ms: $idle, reply_ms: $reply, q_first_ms: $qf, q_end_ms: $qe, click_to_ready_ms: $c,
	  reply_exact_ready: ($rows | map(select(.reply_exact == true)) | length),
	  diagnosis: {idle_summary_prompt_s: 17.2, idle_preload_only_s: 12.3, q_first_preload_only_s: 3.3, q_first_summary_prompt_s: 2.7, phase1_auto_first_answer_s: 24.0}}')
n=$(jq '.idle_ms.n' <<<"$ev")
if [ "$n" -ge 3 ]; then
	emit IDLE auto MEASURED "idle median $(jq '.idle_ms.median' <<<"$ev") ms, question first text median $(jq '.q_first_ms.median' <<<"$ev") ms, n=$n" "" "$ev"
else
	emit IDLE auto INCONCLUSIVE "only $n of $N samples reached idle" "" "$ev"
fi
