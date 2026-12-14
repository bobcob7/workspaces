#!/usr/bin/env bash
# K2: an inline --settings object with permissions.denyInsteadOfPrompting
# takes effect (the claude half only: `ws claude` refuses --settings after
# `--` with ErrSettingsArg until Phase 1, so the ws half is NOT_RUN).
# Control: the same run without the permissions key must park (waitingFor).
# PASS iff the K2 run settles (done, or ended:blocked after the denial) with a denial result for the status call
# and no waitingFor, and the control parks. FAIL iff the K2 run parks.
# INCONCLUSIVE if the control does not park.
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

prompt='Run `git -C r status --short` with the Bash tool, then say what it printed.'
# The handbook read is allowed so the model reaches the status call.
args=(--model haiku --permission-mode manual --allowedTools mcp__outline__fetch)
with='{"worktree":{"bgIsolation":"none"},"permissions":{"denyInsteadOfPrompting":true}}'

dir=$(smoke_dir k2)
ctl=$(SETTINGS_JSON=$DEFAULT_SETTINGS start_direct k2-control "$dir" "$prompt" "${args[@]}")
ctl_state=$(wait_settled "$ctl" 120)
run=$(SETTINGS_JSON=$with start_direct k2-deny "$dir" "$prompt" "${args[@]}")
run_state=$(wait_settled "$run" 120)
file=$(wait_transcript "$run")
status_calls='[]'
if [ -n "$file" ]; then
	status_calls=$(tool_pairs "$file" | jq -cs '[.[] | select(.name == "Bash" and (.input | contains("status")))]')
fi
denied=no
if [ "$(printf '%s' "$status_calls" | jq 'length')" -gt 0 ] &&
	is_denial "$(printf '%s' "$status_calls" | jq -r '.[0].result // ""')"; then
	denied=yes
fi
ev=$(jq -cn --arg c "$ctl_state" --arg r "$run_state" --arg d "$denied" --argjson calls "$status_calls" \
	'{control: $c, run: $r, denial_result: $d, status_calls: $calls}')
case $ctl_state in
waiting:*) ;;
*)
	emit K2 direct INCONCLUSIVE "the control did not park (it settled as $ctl_state)" "$run" "$ev"
	ctl_state=
	;;
esac
if [ -n "$ctl_state" ]; then
	case $run_state in
	waiting:*) emit K2 direct FAIL "the run with denyInsteadOfPrompting parked: $run_state" "$run" "$ev" ;;
	done | ended:*)
		if [ "$denied" = yes ]; then
			emit K2 direct PASS "inline denyInsteadOfPrompting turned the prompt into a denial; the control parked" "$run" "$ev"
		else
			emit K2 direct INCONCLUSIVE "the run finished but the status call has no denial result" "$run" "$ev"
		fi
		;;
	*) emit K2 direct INCONCLUSIVE "the run settled as $run_state" "$run" "$ev" ;;
	esac
fi
emit K2 ws NOT_RUN "ws claude refuses --settings (ErrSettingsArg) until Phase 1" "" null
