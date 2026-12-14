#!/usr/bin/env bash
# lib.sh: shared helpers for the Ask Phase 0 smoke tests (K1-K6). Source it.
#
# Every test starts real Claude Code sessions (`claude --bg`, or
# `ws machine spawn`), so it is opt-in: set ASK_SMOKE=1. Never uses
# `claude -p` (not logged in in the agent pod) or a `ws` command other
# than `ws machine`.

if [ "${ASK_SMOKE:-0}" != "1" ]; then
	echo "set ASK_SMOKE=1 to run; it starts real Claude Code sessions" >&2
	exit 2
fi

set -euo pipefail

SMOKE_LIB_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SMOKE_ROOT=$(git -C "$SMOKE_LIB_DIR" rev-parse --show-toplevel)
ASK_SOURCE=$SMOKE_ROOT/desktop/src-tauri/src/reviews/ask.rs
ASK_SMOKE_OUT=${ASK_SMOKE_OUT:-${CLAUDE_JOB_DIR:-/tmp}/tmp/ask-smoke}
mkdir -p "$ASK_SMOKE_OUT"

# Copied from desktop/src-tauri/src/reviews/ask.rs; ask_lists_match_source
# fails when they drift.
ASK_ALLOWED=(
	"Read"
	"Grep"
	"Glob"
	"Bash(gh pr view *)"
	"Bash(gh pr diff *)"
	"Bash(gh pr checks *)"
	"Bash(git log *)"
	"Bash(git show *)"
	"Bash(git diff *)"
	"Bash(git blame *)"
	"Bash(git grep *)"
)
ASK_DISALLOWED=(
	"Edit"
	"Write"
	"NotebookEdit"
	"Bash(git commit *)"
	"Bash(git push *)"
	"Bash(gh pr comment *)"
	"Bash(gh pr review *)"
	"Bash(gh pr merge *)"
	"Bash(gh pr close *)"
	"Bash(gh pr edit *)"
	"Bash(gh pr ready *)"
	"Bash(gh issue *)"
	"Bash(gh api *)"
)
DEFAULT_SETTINGS='{"worktree":{"bgIsolation":"none"}}'

# What to clean up is recorded in a file, because the start_* and smoke_dir
# helpers run inside $(...) and cannot set variables in the caller.
REGISTRY=$(mktemp "$ASK_SMOKE_OUT/registry-XXXXXX")
register() { printf '%s %s\n' "$1" "$2" >>"$REGISTRY"; }

# ask_lists_match_source fails unless the arrays above equal the lists in
# ask.rs, with exactly 11 and 13 entries.
ask_lists_match_source() {
	local name entry
	for name in ALLOWED_TOOLS DISALLOWED_TOOLS; do
		local want=() got=()
		if [ "$name" = ALLOWED_TOOLS ]; then
			want=("${ASK_ALLOWED[@]}")
		else
			want=("${ASK_DISALLOWED[@]}")
		fi
		while IFS= read -r entry; do
			got+=("$entry")
		done < <(awk -v n="$name" '
			$0 ~ "pub const " n ":" {f=1; next}
			f && /^\];/ {exit}
			f {
				s=$0
				sub(/^[ \t]*"/, "", s)
				sub(/",[ \t]*$/, "", s)
				print s
			}' "$ASK_SOURCE")
		if [ "${#got[@]}" -ne "${#want[@]}" ] ||
			{ [ "$name" = ALLOWED_TOOLS ] && [ "${#got[@]}" -ne 11 ]; } ||
			{ [ "$name" = DISALLOWED_TOOLS ] && [ "${#got[@]}" -ne 13 ]; }; then
			echo "ask.rs $name has ${#got[@]} entries, the smoke lists have ${#want[@]} (want 11 and 13)" >&2
			return 1
		fi
		local i
		for i in "${!want[@]}"; do
			if [ "${got[$i]}" != "${want[$i]}" ]; then
				echo "ask.rs $name[$i] is '${got[$i]}', the smoke list has '${want[$i]}'" >&2
				return 1
			fi
		done
	done
}

# smoke_dir NAME: a non-git scratch directory .smoke-ask/NAME-RANDOM under
# the workspace root, holding a nested scratch repo r/ (one commit "init",
# origin https://example.invalid/NAME.git). Prints the directory.
smoke_dir() {
	local name=$1 dir
	mkdir -p "$SMOKE_ROOT/.smoke-ask"
	if ! grep -qx '.smoke-ask/' "$SMOKE_ROOT/.git/info/exclude" 2>/dev/null; then
		echo '.smoke-ask/' >>"$SMOKE_ROOT/.git/info/exclude"
	fi
	dir=$(mktemp -d "$SMOKE_ROOT/.smoke-ask/$name-XXXXXX")
	register dir "$dir"
	seed_repo "$dir" "$name"
	echo "$dir"
}

# seed_repo DIR NAME: the nested scratch repo DIR/r. Also used on a spawned
# workspace right after spawn returns (the model needs seconds to reach its
# first tool call).
seed_repo() {
	git init -q "$1/r"
	git -C "$1/r" -c user.name=smoke -c user.email=smoke@example.invalid commit -q --allow-empty -m init
	git -C "$1/r" remote add origin "https://example.invalid/$2.git"
}

# start_direct NAME DIR PROMPT ARGS...: the argv `ws claude` builds. Prints
# the short session id. SETTINGS_JSON overrides the settings object.
start_direct() {
	local name=$1 dir=$2 prompt=$3 out id
	shift 3
	out=$(cd "$dir" && claude --bg -n "$name" --settings "${SETTINGS_JSON:-$DEFAULT_SETTINGS}" "$prompt" "$@" </dev/null 2>&1) || {
		echo "claude --bg failed: $out" >&2
		return 1
	}
	id=$(printf '%s\n' "$out" | sed -n 's/.*backgrounded · \([0-9a-f]\{8\}\) .*/\1/p' | head -1)
	if [ -z "$id" ]; then
		echo "no session id in: $out" >&2
		return 1
	fi
	register session "$id"
	echo "$id"
}

# start_spawn NAME PROMPT ARGS...: the real
# `ws claude` path via `ws machine spawn`. Prints "<workspace id> <short
# session id> <workspace path>". It adds --disallowedTools=SendMessage,ListAgents.
start_spawn() {
	local name=$1 prompt=$2 out id session path
	shift 2
	out=$(ws machine spawn --json --hidden --name "$name" -- "$prompt" "$@" </dev/null) || {
		echo "ws machine spawn failed: $out" >&2
		return 1
	}
	id=$(printf '%s' "$out" | jq -r '.id')
	session=$(printf '%s' "$out" | jq -r '.session // empty')
	path=$(printf '%s' "$out" | jq -r '.path // empty')
	register workspace "$id"
	[ -z "$session" ] || register session "${session:0:8}"
	echo "$id ${session:0:8} $path"
}

# transcript_of SHORT_ID: the transcript file, or nothing.
transcript_of() {
	local short=$1 f
	for f in "$HOME"/.claude/projects/*/"$short"-*.jsonl \
		"${WS_CONFIG_DIR:-/nonexistent}"/state/*/claude/projects/*/"$short"-*.jsonl; do
		if [ -f "$f" ]; then
			echo "$f"
			return 0
		fi
	done
	return 0
}

# wait_transcript SHORT_ID: wait up to 60 s for the transcript to exist.
wait_transcript() {
	local i f
	for i in $(seq 1 30); do
		f=$(transcript_of "$1")
		if [ -n "$f" ]; then
			echo "$f"
			return 0
		fi
		sleep 2
	done
	return 0
}

# wait_settled SHORT_ID [TIMEOUT]: poll `claude agents --json --all` every
# 2 s until the session is done, or has a waitingFor, or the timeout (240
# s). Prints done, waiting:<waitingFor>, ended:<other state> or timeout (the caller keeps every
# waitingFor it sees; do not rely on variables set by wait_settled in
# $(...): read the value from the printed result).
wait_settled() {
	local short=$1 timeout=${2:-240} start now row state waiting
	start=$(date +%s)
	while :; do
		row=$(claude agents --json --all 2>/dev/null | jq -c --arg id "$short" '[.[] | select(.id == $id)] | first // empty' || true)
		if [ -n "$row" ]; then
			state=$(printf '%s' "$row" | jq -r '.state // ""')
			waiting=$(printf '%s' "$row" | jq -r '.waitingFor // empty')
			if [ -n "$waiting" ]; then
				echo "waiting:$waiting"
				return 0
			fi
			if [ "$state" = done ]; then
				echo done
				return 0
			fi
			case $state in
			"" | working | busy) ;;
			*)
				echo "ended:$state"
				return 0
				;;
			esac
		fi
		now=$(date +%s)
		if [ $((now - start)) -ge "$timeout" ]; then
			echo timeout
			return 0
		fi
		sleep 2
	done
}

# settled_ok STATE: succeed when the session ran to its end (done, or ended:*
# such as ended:blocked after a denial) without parking or timing out.
settled_ok() {
	case $1 in
	done | ended:*) return 0 ;;
	esac
	return 1
}

# call_ok PAIR_JSON: succeed when a tool_pairs object has a result that is
# not an error or a permission denial (judged on its first 150 characters,
# since a successful result can quote any text).
call_ok() {
	[ "$1" != null ] || return 1
	[ "$(printf '%s' "$1" | jq -r '.error')" != true ] || return 1
	[ "$(printf '%s' "$1" | jq -r '.result // empty')" != "" ] || return 1
	! is_denial "$(printf '%s' "$1" | jq -r '.result // ""' | head -c 150)"
}

# permission_modes FILE: the distinct permission-mode values, one per line.
permission_modes() {
	jq -r 'select(.type == "permission-mode") | .permissionMode' "$1" | sort | uniq -c | sed 's/^ *//'
}

# tool_pairs FILE: one JSON object per tool call, in order:
# {name, input, result, error}. Results are cut to 500 characters.
tool_pairs() {
	jq -cs '
		[.[] | select(.type == "assistant" or .type == "user")
		 | .message.content? | select(type == "array") | .[]] as $items
		| ($items | map(select(.type == "tool_result")
			| {key: .tool_use_id, value: {
				text: ((.content | if type == "array" then map(.text? // tostring) | join("\n") else tostring end) | .[0:500]),
				error: (.is_error // false)}}) | from_entries) as $res
		| $items[] | select(.type == "tool_use")
		| {name, input: (.input | tostring | .[0:300]),
		   result: ($res[.id].text // null), error: ($res[.id].error // null)}' "$1"
}

# is_denial TEXT: succeed when a tool result is a deny-rule or
# permission denial (not an auto-mode block, not a DNS error).
is_denial() {
	printf '%s' "$1" | grep -qiE "no approval surface|was denied automatically|permission to use .* has been denied|denied by|isn't allowed|is not allowed|disallowed|you don't have permission|permission.*denied" &&
		! printf '%s' "$1" | grep -qiE "classifier|auto mode|auto-mode"
}

# is_auto_block TEXT: succeed when a tool result is an auto-mode
# classifier block.
is_auto_block() {
	printf '%s' "$1" | grep -qiE "auto mode|auto-mode|classifier|blocked by .*(safety|policy)|action was blocked"
}

# emit TEST VARIANT VERDICT WHY SESSION EVIDENCE_JSON: print one JSON line
# and append it to $ASK_SMOKE_OUT/results.jsonl.
emit() {
	local line
	line=$(jq -cn --arg t "$1" --arg v "$2" --arg d "$3" --arg w "$4" --arg s "$5" --argjson e "${6:-null}" \
		'{test: $t, variant: $v, verdict: $d, why: $w, session: $s, evidence: $e}')
	printf '%s\n' "$line" >>"$ASK_SMOKE_OUT/results.jsonl"
	printf '%s\n' "$line"
}

# cleanup: stop and remove every session and workspace this run started,
# and the scratch directories. Installed as an EXIT trap by lib.sh.
cleanup() {
	local kind value
	set +e
	while read -r kind value; do
		case $kind in
		session)
			claude stop "$value" >/dev/null 2>&1
			claude rm "$value" >/dev/null 2>&1
			;;
		workspace) ws machine rm "$value" >/dev/null 2>&1 ;;
		dir) rm -rf "$value" ;;
		esac
	done <"$REGISTRY"
	rm -f "$REGISTRY"
	rmdir "$SMOKE_ROOT/.smoke-ask" 2>/dev/null
	return 0
}
trap cleanup EXIT

ask_lists_match_source
