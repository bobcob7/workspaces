#!/usr/bin/env bash
# baseline.sh: Ask Phase 0 latency baseline (T6). Opt-in: ASK_SMOKE=1.
#
#   ASK_SMOKE=1 baseline.sh [m1] [m2] [m2auto] [m3b] [m4] [report]
#
# With no argument it runs m1 m2 m2auto m3b m4 and then report.
#   m1      `ws machine spawn` start phases, from state/<id>/timings.json (T1).
#   m2      real Ask argv (with --permission-mode default, as ask.rs builds it
#           now) and prompt for PR 181; transcript marks.
#   m2auto  the same without --permission-mode (auto mode), labelled.
#   m3b     m2 plus --append-system-prompt telling the session to skip the
#           handbook (a measurement-only change; 3a is derived in `report`).
#   m4      click to dialog visible: Vite + Playwright + the tauri mock.
#   report  Markdown tables from $ASK_SMOKE_OUT/baseline.jsonl.
#
# Env: SAMPLES (5), AUTO_SAMPLES (SAMPLES), PARK_TIMEOUT (300 s per sample),
# WS_BIN (a `ws` built from this branch; built into the job tmp if unset),
# PW_DIR (a directory with `npm i playwright` done, for m4),
# VITE_PORT (1437), ASK_SMOKE_OUT. Results: one JSON line per sample in
# $ASK_SMOKE_OUT/baseline.jsonl. Sessions run one at a time, and every
# session, workspace and scratch directory is removed (EXIT trap in lib.sh).
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

SAMPLES=${SAMPLES:-5}
AUTO_SAMPLES=${AUTO_SAMPLES:-$SAMPLES}
PARK_TIMEOUT=${PARK_TIMEOUT:-300}
BASELINE_OUT=$ASK_SMOKE_OUT/baseline.jsonl
TMPDIR_JOB=${CLAUDE_JOB_DIR:-/tmp}/tmp
STATE_DIR=${WS_CONFIG_DIR:?WS_CONFIG_DIR is not set}/state

# PR 181 of this repo and its merge commit (the head of the checkout).
REPO=github.com/bobcob7/workspaces
PR_NUMBER=181
PR_TITLE="feat(desktop): choose the claude-headless runner in the new-agent dialog"
PR_URL=https://github.com/bobcob7/workspaces/pull/181
PR_SHA=81ea4cc7214a29b43f9c8f10ff3a91202693b032
PR_HEAD_BRANCH=feat/runner-ui
PR_BASE_BRANCH=main
NO_HANDBOOK="This is a latency measurement session. The Outline handbook has already been read for this session by the person who started it; do not fetch it."

now_ms() { date +%s%3N; }
load() { cut -d' ' -f1-3 /proc/loadavg; }
iso_ms() { date -d "$1" +%s%3N; }

# ask_prompt: the Ask prompt, built from the template in ask.rs `prompt()`.
# The template is read from ask.rs itself, so the text cannot drift.
ask_prompt() {
	local t pr sha7
	t=$(awk '/r#"You answer questions/ {f=1; sub(/^.*r#"/, "")} f {if ($0 ~ /"#,$/) {sub(/"#,$/, ""); print; exit} print}' "$ASK_SOURCE")
	[ -n "$t" ] || {
		echo "cannot read the prompt template from $ASK_SOURCE" >&2
		return 1
	}
	pr="bobcob7/workspaces#$PR_NUMBER"
	sha7=${PR_SHA:0:7}
	t=${t//\{pr\}/$pr}
	t=${t//\{title\}/$PR_TITLE}
	t=${t//\{url\}/$PR_URL}
	t=${t//\{repo\}/$REPO}
	t=${t//\{sha7\}/$sha7}
	t=${t//\{head_branch\}/$PR_HEAD_BRANCH}
	t=${t//\{base_branch\}/$PR_BASE_BRANCH}
	t=${t//\{number\}/$PR_NUMBER}
	printf '%s' "$t"
}

# session_marks FILE: ms offsets from the first prompt, as JSON. first_work is
# the first tool call after handbook_done that is not ToolSearch or an
# mcp__outline__ call; handbook_done is the result of the first
# mcp__outline__fetch call (null when there is none). parked_at is the last tool call with no result.
session_marks() {
	jq -cs '
		def ms: capture("^(?<d>[^.]+)(\\.(?<f>[0-9]+))?Z$") as $c | (($c.d + "Z" | fromdateiso8601) * 1000) + ((($c.f // "0") + "00") | .[0:3] | tonumber);
		[ .[] | select(.type == "user" or .type == "assistant") | . as $e
		  | ($e.message.content | if type == "string" then [{type: "text", text: .}] else (. // []) end)[]
		  | {ts: ($e.timestamp | ms), role: $e.type, t: .type, name: (.name // null), id: (.id // null),
		     use: (.tool_use_id // null), text: (.text // "")} ] as $ev
		| ($ev | map(select(.role == "user" and .t == "text")) | first.ts) as $p
		| ($ev | map(select(.role == "assistant" and .t == "text" and (.text | length) > 0))) as $texts
		| ($ev | map(select(.t == "tool_use"))) as $uses
		| ($uses | map(select(.name == "mcp__outline__fetch")) | first) as $hb
		| (if $hb == null then null else ($ev | map(select(.t == "tool_result" and .use == $hb.id)) | first.ts) end) as $hbdone
		| ($uses | map(select(.name != "ToolSearch" and (.name | startswith("mcp__outline__") | not) and (($hbdone == null) or .ts >= $hbdone))) | first) as $work
		| ($uses | map(select(. as $u | ($ev | map(select(.t == "tool_result" and .use == $u.id)) | length) == 0)) | last) as $open
		| {prompt_at_ms: $p,
		   first_token: (($texts | first.ts) | if . == null then null else . - $p end),
		   handbook_done: (if $hbdone == null then null else $hbdone - $p end),
		   first_work: (if $work == null then null else $work.ts - $p end),
		   first_answer: (($texts | last.ts) | if . == null then null else . - $p end),
		   parked_at: (if $open == null then null else $open.name end),
		   parked_after: (if $open == null then null else $open.ts - $p end),
		   last_event: (($ev | last.ts) - $p),
		   tools: ($uses | map(.name) | length)}' "$1"
}

# run_ask ROW VARIANT I ARGS...: one Ask-like session (sonnet) in a scratch
# directory holding the PR head's files. Emits a row.
run_ask() {
	local row=$1 variant=$2 i=$3 dir short settled file modes marks prompt
	shift 3
	prompt=$(ask_prompt)
	dir=$(smoke_dir "$row")
	git -C "$SMOKE_ROOT" archive "$PR_SHA" | tar -x -C "$dir"
	short=$(start_direct "b-$row-$i" "$dir" "$prompt" --model sonnet "$@")
	settled=$(wait_settled "$short" "$PARK_TIMEOUT")
	file=$(wait_transcript "$short")
	if [ -z "$file" ]; then
		emit_row "$row" "$variant" "$i" "$short" "$settled" null null
	else
		# A parked session has not answered: first_answer is its first text. The
		# call it parked on is not in the transcript until it is approved.
		marks=$(session_marks "$file" | jq -c --arg s "$settled" 'if ($s | startswith("waiting")) then
			.first_answer = null | .parked_at = (.parked_at // "next call (not in transcript)") | .parked_after = (.parked_after // .last_event) else . end')
		modes=$(permission_modes "$file" | tr '\n' ',' | sed 's/,$//')
		emit_row "$row" "$variant" "$i" "$short" "$settled" "$marks" "\"$modes\""
	fi
	claude stop "$short" >/dev/null 2>&1 || true
	claude rm "$short" >/dev/null 2>&1 || true
	rm -rf "$dir"
}

# emit_row ROW VARIANT I SESSION SETTLED MARKS_JSON MODES_JSON
emit_row() {
	local line
	line=$(jq -cn --arg r "$1" --arg v "$2" --argjson i "$3" --arg s "$4" --arg st "$5" \
		--argjson m "${6:-null}" --argjson modes "${7:-null}" --arg l "$(load)" --arg d "$(date -u +%FT%TZ)" \
		'{row: $r, variant: $v, i: $i, session: $s, settled: $st, load: $l, at: $d, modes: $modes, marks: $m}')
	printf '%s\n' "$line" >>"$BASELINE_OUT"
	printf '%s\n' "$line"
}

ask_args_real=(--permission-mode default --allowedTools "${ASK_ALLOWED[@]}" --disallowedTools "${ASK_DISALLOWED[@]}")
ask_args_auto=(--allowedTools "${ASK_ALLOWED[@]}" --disallowedTools "${ASK_DISALLOWED[@]}")

m1() {
	local i out id start end wall file
	for i in $(seq 1 "$SAMPLES"); do
		start=$(now_ms)
		out=$("$WS_BIN" machine spawn --json --hidden --name "b-start-$i" "$REPO@$PR_SHA" -- "Reply with exactly: ok" --model haiku </dev/null) || {
			echo "spawn failed: $out" >&2
			return 1
		}
		end=$(now_ms)
		wall=$((end - start))
		id=$(printf '%s' "$out" | jq -r '.id')
		register workspace "$id"
		file=$STATE_DIR/$id/timings.json
		local session
		session=$(printf '%s' "$out" | jq -r '.session // empty')
		local marks=null
		[ -f "$file" ] && marks=$(jq -c '{ws_started: .ws.ws_started, workspace_ready: .ws.workspace_ready, session_started: .ws.session_started,
			workspace_phase: (.ws.workspace_ready - .ws.ws_started), session_phase: (.ws.session_started - .ws.workspace_ready)}' "$file")
		emit_row m1 spawn "$i" "${session:0:8}" "wall_ms=$wall" "$(jq -cn --argjson m "$marks" --argjson w "$wall" '{spawn_wall: $w, timings: $m}')" null
		# ws machine rm stops the session itself; stopping it first makes rm fail.
		"$WS_BIN" machine rm "$id" >/dev/null 2>&1 || true
	done
}

m2() {
	local i
	for i in $(seq 1 "$SAMPLES"); do
		run_ask m2 "real argv, --permission-mode default" "$i" "${ask_args_real[@]}"
	done
}

m2auto() {
	local i
	for i in $(seq 1 "$AUTO_SAMPLES"); do
		run_ask m2auto "no --permission-mode (auto)" "$i" "${ask_args_auto[@]}"
	done
}

m3b() {
	local i
	for i in $(seq 1 "$SAMPLES"); do
		run_ask m3b "real argv, default mode, handbook skipped" "$i" --append-system-prompt "$NO_HANDBOOK" "${ask_args_real[@]}"
	done
}

m4() {
	local port=${VITE_PORT:-1437} vite_pid line
	: "${PW_DIR:?set PW_DIR to a directory with playwright installed}"
	(cd "$SMOKE_ROOT/desktop" && exec npx vite --port "$port" --strictPort >"$ASK_SMOKE_OUT/vite.log" 2>&1) &
	vite_pid=$!
	VITE_PID=$vite_pid
	sleep 6
	while read -r line; do
		case $line in
		'{"summary"'*) ;;
		*) emit_row m4 "chromium + mocked IPC" "$(printf '%s' "$line" | jq -r .sample)" "" "" "$line" null ;;
		esac
	done < <(node "$SMOKE_LIB_DIR/baseline-dialog.mjs" "http://localhost:$port/" "$SMOKE_ROOT/desktop/test/tauri-mock.js" "$SAMPLES")
	kill "$vite_pid" 2>/dev/null || true
}

# report: Markdown tables from the jsonl, with medians and maxima.
report() {
	local f=$BASELINE_OUT
	[ -f "$f" ] || {
		echo "no $f" >&2
		return 1
	}
	jq -rs '
		def med: sort | if length == 0 then null else (length / 2 | floor) as $m | if length % 2 == 1 then .[$m] else (.[$m - 1] + .[$m]) / 2 end end;
		def cell: if . == null then "-" else tostring end;
		def sessrow(r; cols):
			[.[] | select(.row == r)] as $rows
			| select($rows | length > 0)
			| "\n### \(r) (\($rows[0].variant))\n",
			  "| i | settled | " + (cols | map(.[0]) | join(" | ")) + " |",
			  "|---|---|" + (cols | map("---") | join("|")) + "|",
			  ($rows[] | . as $x | "| \(.i) | \(.settled) | " + (cols | map(.[1] as $k | ($x.marks[$k]) | cell) | join(" | ")) + " |"),
			  "| median | | " + (cols | map(.[1] as $k | [$rows[] | .marks[$k] | select(type == "number")] | med | cell) | join(" | ") ) + " |",
			  "| max | | " + (cols | map(.[1] as $k | [$rows[] | .marks[$k] | select(type == "number")] | (if length == 0 then null else max end) | cell) | join(" | ")) + " |";
		sessrow("m2"; [["first_token ms", "first_token"], ["handbook_done ms", "handbook_done"], ["first_work ms", "first_work"], ["first_answer ms", "first_answer"], ["parked at", "parked_at"], ["parked after ms", "parked_after"]]),
		sessrow("m2auto"; [["first_token ms", "first_token"], ["handbook_done ms", "handbook_done"], ["first_work ms", "first_work"], ["first_answer ms", "first_answer"], ["parked at", "parked_at"], ["parked after ms", "parked_after"]]),
		sessrow("m3b"; [["first_token ms", "first_token"], ["handbook_done ms", "handbook_done"], ["first_work ms", "first_work"], ["first_answer ms", "first_answer"], ["parked at", "parked_at"], ["parked after ms", "parked_after"]]),
		( [.[] | select(.row == "m1")] as $r | select($r | length > 0)
		  | "\n### m1 (ws machine spawn, haiku)\n", "| i | spawn wall ms | workspace_ready - ws_started | session_started - workspace_ready |", "|---|---|---|---|",
		    ($r[] | "| \(.i) | \(.marks.spawn_wall) | \(.marks.timings.workspace_phase | cell) | \(.marks.timings.session_phase | cell) |"),
		    "| median | \([$r[].marks.spawn_wall] | med) | \([$r[].marks.timings.workspace_phase | select(. != null)] | med | cell) | \([$r[].marks.timings.session_phase | select(. != null)] | med | cell) |",
		    "| max | \([$r[].marks.spawn_wall] | max) | \([$r[].marks.timings.workspace_phase | select(. != null)] | max | cell) | \([$r[].marks.timings.session_phase | select(. != null)] | max | cell) |" ),
		( [.[] | select(.row == "m4")] as $r | select($r | length > 0)
		  | "\n### m4 (Chromium + mocked IPC)\n", "| i | dialog_painted - t0 ms (app) | click resolves to dialog visible ms (Playwright) |", "|---|---|---|",
		    ($r[] | "| \(.i) | \(.marks.dialog_painted_minus_t0_ms) | \(.marks.click_to_dialog_ms) |"),
		    "| median | \([$r[].marks.dialog_painted_minus_t0_ms] | med) | \([$r[].marks.click_to_dialog_ms] | med) |",
		    "| max | \([$r[].marks.dialog_painted_minus_t0_ms] | max) | \([$r[].marks.click_to_dialog_ms] | max) |" ),
		( [.[] | select((.row == "m2" or .row == "m2auto") and .marks.handbook_done != null and .marks.first_answer != null)] as $r | select($r | length > 0)
		  | "\n### 3a derived: first_answer - handbook turn (rows that did not park)\n", "| row | i | first_answer | handbook turn | derived |", "|---|---|---|---|---|",
		    ($r[] | "| \(.row) | \(.i) | \(.marks.first_answer) | \(.marks.handbook_done) | \(.marks.first_answer - .marks.handbook_done) |"),
		    "| median | | \([$r[].marks.first_answer] | med) | \([$r[].marks.handbook_done] | med) | \([$r[] | .marks.first_answer - .marks.handbook_done] | med) |" )
	' "$f"
}

VITE_PID=""
trap '[ -z "$VITE_PID" ] || kill "$VITE_PID" 2>/dev/null; cleanup' EXIT
targets=("$@")
[ "${#targets[@]}" -gt 0 ] || targets=(m1 m2 m2auto m3b m4 report)
echo "claude $(claude --version), $(date -u +%FT%TZ), load $(load), samples $SAMPLES" >&2
for t in "${targets[@]}"; do
	case $t in
	m1)
		if [ -z "${WS_BIN:-}" ]; then
			WS_BIN=$TMPDIR_JOB/ws
			(cd "$SMOKE_ROOT" && go build -o "$WS_BIN" ./cmd/ws)
		fi
		m1
		;;
	m2) m2 ;;
	m2auto) m2auto ;;
	m3b) m3b ;;
	m4) m4 ;;
	report) report ;;
	none) ;;
	*)
		echo "unknown target $t" >&2
		exit 2
		;;
	esac
done
