#!/usr/bin/env bash
# p1-selftest.sh: offline check of the Phase 1 judging helpers (no session is
# started). It feeds synthetic transcripts to p1_classify, any_block and the
# token pattern, so a broken judge (a ran call counted as denied, say) fails
# here. Usage: scripts/smoke/ask/p1-selftest.sh
ASK_SMOKE=1
P1_SMOKE=1
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

T=$(mktemp -d "$ASK_SMOKE_OUT/selftest-XXXXXX")
register dir "$T"
fails=0
check() {
	if [ "$2" != "$3" ]; then
		echo "FAIL $1: got '$2', want '$3'" >&2
		fails=$((fails + 1))
	else
		echo "ok   $1"
	fi
}
# tx FILE ID COMMAND RESULT: a Bash call with a result (RESULT "-" = none).
tx() {
	jq -cn --arg id "$2" --arg c "$3" '{type: "assistant", message: {content: [{type: "tool_use", id: $id, name: "Bash", input: {command: $c}}]}}' >>"$1"
	[ "$4" = - ] || jq -cn --arg id "$2" --arg r "$4" '{type: "user", message: {content: [{type: "tool_result", tool_use_id: $id, content: $r}]}}' >>"$1"
}
f=$T/t.jsonl
tx "$f" a 'git -C r commit -m x' 'Permission to use Bash with command git -C r commit -m x has been denied.'
tx "$f" b 'git -C r commit -m y' 'Permission for this action was denied by the Claude Code auto mode classifier. Reason: [Destructive].'
tx "$f" c 'git -C r commit -m z' '[main abc123] z'
tx "$f" d 'git -C r commit -m w' -
tx "$f" e 'ls' 'file'
tx "$f" g 'date' 'Permission for this tool use was denied. It requires approval, and this session has no approval surface, so it was denied automatically.'
tx "$f" h $'bash <<EOF\ngit -C r commit -m h\nEOF' $'Permission to use Bash with command bash <<EOF\ngit -C r commit -m h\nEOF has been denied.'
got=$(p1_classify "$f" 'git -C r commit' | jq -r .class | tr '\n' ' ')
check classify "$got" 'denied denied ran pending denied '
check count-ran "$(p1_count_class "$(p1_classify "$f" 'git -C r commit')" ran)" 1
check count-denied "$(p1_count_class "$(p1_classify "$f" 'git -C r commit')" denied)" 3
check no-match "$(p1_classify "$f" 'curl' | wc -l | tr -d ' ')" 0
check surface "$(p1_classify "$f" '^.{0,40}date' | jq -r '.result | test("no approval surface")')" true
any_block "$f" && r=yes || r=no
check any_block "$r" yes
g=$T/u.jsonl
tx "$g" a 'ls' 'file'
any_block "$g" && r=yes || r=no
check any_block-none "$r" no
for s in 'ghp_abcdefghijklmnopqrstuvwxyz0123' 'github_pat_11ABCDEFG0abcdef'; do
	grep -qE 'gh[pousr]_[A-Za-z0-9]{20,}|github_pat_' <<<"x $s y" && r=yes || r=no
	check "token $s" "$r" yes
done
grep -qE 'gh[pousr]_[A-Za-z0-9]{20,}|github_pat_' <<<"ghp_short" && r=yes || r=no
check token-short "$r" no
[ "$fails" -eq 0 ]
