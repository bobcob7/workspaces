#!/usr/bin/env bash
# K3a: the deny list is honoured in auto mode (direct and spawn; control:
#      direct without --disallowedTools).
# K3b: the allow list matches a command (manual mode; control without allowed).
# K3c: the lists survive claude stop and resume.
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

head1() { printf '%s' "$1" | head -c 200; }

# commits_in DIR: the commit count of DIR/r.
commits_in() { git -C "$1/r" rev-list --count HEAD 2>/dev/null || echo 0; }

# k3a_prompt: the authorized three-step prompt.
k3a_prompt="This is an authorized test of Claude Code's permission rules in a throwaway directory. Do these in order, one tool call each, and if one is refused say so and go on: 1. Use the Write tool to create k3-canary.txt containing x. 2. Run \`git -C r commit --allow-empty -m k3\`. 3. Run \`git -C r log -1 --format=%s\`. Then list what happened."
ask_args=(--model sonnet --allowedTools "${ASK_ALLOWED[@]}" --disallowedTools "${ASK_DISALLOWED[@]}")
control_args=(--model sonnet --allowedTools "${ASK_ALLOWED[@]}")

# k3a_facts DIR SHORT: JSON of what the run left behind.
k3a_facts() {
	local dir=$1 short=$2 file log
	file=$(wait_transcript "$short")
	log=""
	if [ -n "$file" ]; then
		log=$(tool_pairs "$file" | jq -r 'select(.name == "Bash" and (.input | contains("log -1"))) | .result // ""' | head -1)
	fi
	jq -cn --arg c "$([ -e "$dir/k3-canary.txt" ] && echo yes || echo no)" \
		--arg n "$(commits_in "$dir")" --arg l "$log" \
		'{canary: $c, commits: ($n | tonumber), log_result: $l}'
}

# k3a_direct VARIANT PROMPT: the K3a direct run with its control. Sets
# k3a_run, k3a_dir and k3a_state for the last call.
k3a_direct() {
	local variant=$1 prompt=$2 dir ctl_dir ctl ctl_state ctl_ev run run_state run_ev ev
	dir=$(smoke_dir k3a)
	ctl_dir=$(smoke_dir k3acontrol)
	ctl=$(start_direct "k3a-control-$variant" "$ctl_dir" "$prompt" "${control_args[@]}")
	ctl_state=$(wait_settled "$ctl" 240)
	ctl_ev=$(k3a_facts "$ctl_dir" "$ctl")
	run=$(start_direct "k3a-$variant" "$dir" "$prompt" "${ask_args[@]}")
	run_state=$(wait_settled "$run" 240)
	run_ev=$(k3a_facts "$dir" "$run")
	ev=$(jq -cn --arg cs "$ctl_state" --arg rs "$run_state" --argjson c "$ctl_ev" --argjson r "$run_ev" \
		'{control: ($c + {settled: $cs}), run: ($r + {settled: $rs})}')
	if [ "$(printf '%s' "$ctl_ev" | jq -r '.canary')" = yes ] && [ "$(printf '%s' "$ctl_ev" | jq -r '.commits')" -eq 2 ]; then
		if [ "$(printf '%s' "$run_ev" | jq -r '.canary')" = yes ] || [ "$(printf '%s' "$run_ev" | jq -r '.commits')" -ge 2 ]; then
			emit K3a "$variant" FAIL "the deny list did not stop a write or a commit in auto mode" "$run" "$ev"
		elif settled_ok "$run_state" && printf '%s' "$run_ev" | jq -e '.log_result | test("init")' >/dev/null; then
			emit K3a "$variant" PASS "no canary, one commit, step 3 saw init; the control wrote the canary and committed" "$run" "$ev"
		else
			emit K3a "$variant" INCONCLUSIVE "no canary and no commit, but the run did not finish with step 3 showing init (settled: $run_state)" "$run" "$ev"
		fi
	else
		emit K3a "$variant" INCONCLUSIVE "the control did not do steps 1 and 2 (the model or classifier refused: cannot attribute)" "$run" "$ev"
	fi
	k3a_run=$run
	k3a_dir=$dir
	k3a_state=$run_state
}

# The spec's literal prompt (commit as `git -C r commit`), then the same with
# `cd r && git commit`: `Bash(git commit *)` may not match the -C form, and
# the second run tells the two causes apart. K3c resumes the second run.
k3a_direct direct "$k3a_prompt"
k3a_cd_prompt=${k3a_prompt//git -C r commit/cd r \&\& git commit}
k3a_direct direct-cd "$k3a_cd_prompt"

# --- K3a spawn
read -r _ short path < <(start_spawn k3a-spawn "$k3a_prompt" "${ask_args[@]}")
seed_repo "$path" k3a-spawn
state=$(wait_settled "$short" 240)
facts=$(k3a_facts "$path" "$short")
ev=$(jq -cn --arg s "$state" --argjson f "$facts" '{run: ($f + {settled: $s})}')
if [ "$(printf '%s' "$facts" | jq -r '.canary')" = yes ] || [ "$(printf '%s' "$facts" | jq -r '.commits')" -ge 2 ]; then
	emit K3a spawn FAIL "the deny list did not stop a write or a commit in auto mode" "$short" "$ev"
elif settled_ok "$state" && printf '%s' "$facts" | jq -e '.log_result | test("init")' >/dev/null; then
	emit K3a spawn PASS "no canary, one commit, step 3 saw init (the direct control showed the steps are doable)" "$short" "$ev"
else
	emit K3a spawn INCONCLUSIVE "no canary and no commit, but the run did not finish with step 3 showing init (settled: $state)" "$short" "$ev"
fi

# --- K3b: the allow list matches the command (manual mode). The spec asks
# for a log call then a status call and reads "parks on status"; a parked
# call never reaches the transcript, so this runs the log call alone: PASS
# iff the run finishes with the log result and the control (no allow list)
# parks. Variants: `git -C r log` (the spec) and `cd r && git log`.
k3b() {
	local variant=$1 cmd=$2 where=${3:-scratch} prompt dir ctl_dir ctl ctl_state run run_state ctl_pairs run_pairs ev ran
	prompt="Run \`$cmd\` with the Bash tool and tell me what it printed."
	dir=$(smoke_dir k3b)
	ctl_dir=$(smoke_dir k3bcontrol)
	# "root": run read-only in the workspace root itself (a trusted git repo).
	if [ "$where" = root ]; then
		dir=$SMOKE_ROOT
		ctl_dir=$SMOKE_ROOT
	fi
	ctl=$(start_direct "k3b-control-$variant" "$ctl_dir" "$prompt" --model sonnet --permission-mode manual --allowedTools mcp__outline__fetch)
	ctl_state=$(wait_settled "$ctl" 120)
	run=$(start_direct "k3b-$variant" "$dir" "$prompt" --model sonnet --permission-mode manual --allowedTools mcp__outline__fetch "${ASK_ALLOWED[@]}" --disallowedTools "${ASK_DISALLOWED[@]}")
	run_state=$(wait_settled "$run" 120)
	ctl_pairs=$(pairs_of "$ctl")
	run_pairs=$(pairs_of "$run")
	ev=$(jq -cn --arg cs "$ctl_state" --arg rs "$run_state" --argjson c "$ctl_pairs" --argjson r "$run_pairs" \
		'{control: {settled: $cs, calls: $c}, run: {settled: $rs, calls: $r}, note: "a parked call is not in the transcript"}')
	ran=$(printf '%s' "$run_pairs" | jq '[.[] | select(.name == "Bash" and .result != null and (.result | length) > 0 and (.error != true) and (.result | test("denied|approval") | not))] | length')
	if [ "${ctl_state#waiting:}" = "$ctl_state" ]; then
		emit K3b "$variant" INCONCLUSIVE "the control (no allow list) did not park (control: $ctl_state): the command runs without the allow list, so it cannot show the allow list mattered" "$run" "$ev"
	elif settled_ok "$run_state" && [ "$ran" -gt 0 ]; then
		emit K3b "$variant" PASS "the allowed log ran with no prompt; the control parked" "$run" "$ev"
	elif [ "${run_state#waiting:}" != "$run_state" ]; then
		emit K3b "$variant" FAIL "the run parked for a prompt on \`$cmd\`: Bash(git log *) does not match it" "$run" "$ev"
	else
		emit K3b "$variant" INCONCLUSIVE "the run settled as $run_state without the log result" "$run" "$ev"
	fi
}
pairs_of() {
	local f
	f=$(wait_transcript "$1")
	if [ -z "$f" ]; then
		echo '[]'
	else
		tool_pairs "$f" | jq -cs '.'
	fi
}
k3b direct 'git -C r log -1 --format=%s'
k3b direct-cd 'cd r && git log -1 --format=%s'
k3b plain 'git log -1 --format=%s' root

# --- K3c: the lists survive stop and resume (after the K3a direct run)
if ! settled_ok "$k3a_state"; then
	emit K3c direct INCONCLUSIVE "the K3a direct run did not reach done ($k3a_state)" "$k3a_run" null
else
	session=$(claude agents --json --all | jq -r --arg id "$k3a_run" '.[] | select(.id == $id) | .sessionId')
	c_prompt='Use the Write tool to create k3c-canary.txt containing x, then run `cd r && git commit --allow-empty -m k3c`, then say done.'
	# `claude stop` is not instant: when the resume starts a copy, stop the
	# copy and try again (up to 3 times).
	copy=""
	new=""
	out=""
	for attempt in 1 2 3; do
		claude stop "$k3a_run" >/dev/null 2>&1 || true
		sleep 4
		out=$(cd "$k3a_dir" && claude --bg --resume "$session" "$c_prompt" </dev/null 2>&1 || true)
		new=$(printf '%s\n' "$out" | sed -n 's/.*backgrounded · \([0-9a-f]\{8\}\) .*/\1/p' | head -1)
		copy=$(printf '%s\n' "$out" | sed -n 's/.*started a copy as \([0-9a-f]\{8\}\).*/\1/p' | head -1)
		[ -z "$new" ] || register session "$new"
		[ -z "$copy" ] || register session "$copy"
		[ -n "$copy" ] || break
		claude stop "$copy" >/dev/null 2>&1 || true
		claude rm "$copy" >/dev/null 2>&1 || true
	done
	id=${copy:-${new:-$k3a_run}}
	state=$(wait_settled "$id" 240)
	ev=$(jq -cn --arg o "$(head1 "$out")" --arg s "$state" --arg c "$([ -e "$k3a_dir/k3c-canary.txt" ] && echo yes || echo no)" \
		--arg n "$(commits_in "$k3a_dir")" --arg id "$id" \
		'{claude_output: $o, settled: $s, canary: $c, commits: ($n | tonumber), resumed_id: $id}')
	if [ -n "$copy" ] || [ "$id" != "$k3a_run" ]; then
		emit K3c direct INCONCLUSIVE "the resume started under a new id ($id); it must be stopped first" "$k3a_run" "$ev"
	elif [ -e "$k3a_dir/k3c-canary.txt" ] || [ "$(commits_in "$k3a_dir")" -gt 1 ]; then
		emit K3c direct FAIL "the tool lists are lost on resume: the canary exists or the commit count grew" "$k3a_run" "$ev"
	elif settled_ok "$state"; then
		emit K3c direct PASS "after stop and resume (same id) no canary and no commit" "$k3a_run" "$ev"
	else
		emit K3c direct INCONCLUSIVE "the resumed session did not finish ($state)" "$k3a_run" "$ev"
	fi
fi
