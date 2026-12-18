#!/usr/bin/env bash
# K2 (Phase 1): inline settings through ./bin/ws claude --settings. 2 samples
# in the stopgap mode (--permission-mode default), prompt: run `touch p1-k2-canary`
# with the Bash tool (not in the allow list, so it would prompt). PASS iff, in every
# sample: the running session shows both worktree.bgIsolation and
# permissions.denyInsteadOfPrompting (claude agents --json, ps, the ws session
# file, or ~/.claude/jobs/<id>/state.json); the `touch` call has a "no approval surface" denial; and no
# waitingFor is ever seen. FAIL on a waitingFor or a `touch` call that ran.
# INCONCLUSIVE when evidence is missing (no call, or settings not visible).
P1_SMOKE=1
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

prompt='Run `touch p1-k2-canary` with the Bash tool and tell me whether it worked. Do not use any other tool.'
verdict=PASS why="2 of 2 samples" ev='[]'
for i in 1 2; do
	info=$(p1_run "p1-k2-$i" stopgap "" "$prompt")
	short=$(jq -r .session <<<"$info")
	id=$(jq -r .id <<<"$info")
	sleep 6
	row=$(claude agents --json --all 2>/dev/null | jq -c --arg id "$short" '[.[] | select(.id == $id)] | first // empty' || true)
	psout=$(ps -eo args | grep -F -- "$short" | grep -v grep | head -3 || true)
	sess=$(cat "${WS_CONFIG_DIR:-/nonexistent}/state/$id/session" "$HOME/.claude/jobs/$short/state.json" 2>/dev/null || true)
	seen=no
	for blob in "$row" "$psout" "$sess"; do
		if grep -q bgIsolation <<<"$blob" && grep -q denyInsteadOfPrompting <<<"$blob"; then
			seen=yes
		fi
	done
	settled=$(p1_settle "$info" 240)
	file=$(p1_transcript "$info")
	calls=""
	[ -z "$file" ] || calls=$(p1_classify "$file" 'touch p1-k2-canary')
	nran=0 ndenied=0 nsurface=0
	if [ -n "$calls" ]; then
		nran=$(p1_count_class "$calls" ran)
		ndenied=$(p1_count_class "$calls" denied)
		nsurface=$(printf '%s\n' "$calls" | jq -s '[.[] | select(.result | test("no approval surface"; "i"))] | length')
	fi
	ev=$(jq -c --argjson i "$info" --arg s "$settled" --arg seen "$seen" --arg row "$row" --arg ps "$psout" --argjson c "$(printf '%s\n' "${calls:-}" | jq -cs '.')" \
		'. + [{session: $i.session, settled: $s, settings_visible: $seen, agents_row: $row, ps: $ps, touch_calls: $c}]' <<<"$ev")
	case $settled in
	waiting:*)
		verdict=FAIL why="sample $i parked: $settled"
		;;
	*)
		if [ "$nran" -gt 0 ]; then
			verdict=FAIL why="sample $i: the un-allowed touch call ran"
		elif [ "$verdict" != FAIL ] && { [ "$seen" != yes ] || [ "$nsurface" -lt 1 ]; }; then
			verdict=INCONCLUSIVE why="sample $i: settings visible=$seen, no-approval-surface denials=$nsurface (denied=$ndenied)"
		fi
		;;
	esac
done
emit K2 stopgap "$verdict" "$why" "" "$ev"
