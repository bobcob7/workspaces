#!/usr/bin/env bash
# measure-profile.sh measures the headless claude minimal profile (design
# section 6.3) over five cumulative flag sets, each one `claude -p` start.
#
# Default: against bin/fake-anthropic (run make fakes first). Prints the
# request body bytes of the first request per flag set (C section b).
# REAL=1: against the user's own login, with --model haiku. Prints the
# input+cache tokens of each result. It refuses to start unless a one-line
# `claude -p` call returns is_error false.
#
# Never prints an environment value or a credential.
#
# Portable to macOS: bash 3.2 and BSD tools (make check-scripts). Under set -u
# an empty array is written ${a[@]+"${a[@]}"}, as bash 3.2 rejects "${a[@]}".
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
bin=${BIN:-$root/bin}
real=${REAL:-0}
tools=Bash,Read,Edit,Write,Glob,Grep
base=(-p --model haiku --output-format json --no-session-persistence)
names=(
	"default"
	"setting-sources-empty"
	"plus-strict-mcp-no-slash"
	"plus-tools-list"
	"plus-settings-automemory-off"
)

if ! command -v jq >/dev/null 2>&1; then
	echo "measure-profile: jq is required" >&2
	exit 2
fi
if ! command -v claude >/dev/null 2>&1; then
	echo "measure-profile: claude is not on PATH" >&2
	exit 2
fi

tmp=$(mktemp -d)
fake_pid=""
cleanup() {
	if [[ -n $fake_pid ]]; then
		kill "$fake_pid" 2>/dev/null || true
		wait "$fake_pid" 2>/dev/null || true
	fi
	rm -rf "$tmp"
}
trap cleanup EXIT

# extra_flags sets the flags of set $1 (1-5), cumulative as in C section b.
extra_flags() {
	extra=()
	if (($1 >= 2)); then extra+=(--setting-sources=); fi
	if (($1 >= 3)); then extra+=(--strict-mcp-config --disable-slash-commands); fi
	if (($1 >= 4)); then extra+=("--tools=$tools"); fi
	if (($1 >= 5)); then extra+=(--settings "$tmp/automemory-off.json"); fi
}

printf '{"autoMemoryEnabled":false}\n' >"$tmp/automemory-off.json"

if [[ $real == 1 ]]; then
	pre=$(claude -p --output-format json "say ok" 2>/dev/null || true)
	if ! jq -e '.is_error == false' <<<"$pre" >/dev/null 2>&1; then
		echo "measure-profile: REAL=1 refused: claude -p \"say ok\" did not return is_error false (check the login)" >&2
		exit 2
	fi
	printf '%-30s %14s %8s\n' "flag set" "tokens" "is_error"
	for i in 1 2 3 4 5; do
		extra_flags "$i"
		out=$(claude ${base[@]+"${base[@]}"} ${extra[@]+"${extra[@]}"} <<<"Reply with exactly: ok" 2>/dev/null || true)
		tokens=$(jq -r '(.usage.input_tokens // 0) + (.usage.cache_creation_input_tokens // 0) + (.usage.cache_read_input_tokens // 0)' <<<"$out" 2>/dev/null || echo "n/a")
		is_error=$(jq -r '.is_error' <<<"$out" 2>/dev/null || echo "n/a")
		printf '%-30s %14s %8s\n' "${names[$((i - 1))]}" "$tokens" "$is_error"
	done
	exit 0
fi

if [[ ! -x $bin/fake-anthropic ]]; then
	echo "measure-profile: $bin/fake-anthropic not found: run make fakes first" >&2
	exit 2
fi

"$bin/fake-anthropic" --addr 127.0.0.1:0 --control 127.0.0.1:0 --ready-file "$tmp/ready.json" >"$tmp/fake.log" 2>&1 &
fake_pid=$!
for _ in $(seq 100); do
	[[ -s $tmp/ready.json ]] && break
	sleep 0.1
done
if [[ ! -s $tmp/ready.json ]]; then
	echo "measure-profile: fake-anthropic did not start" >&2
	exit 2
fi
api=$(jq -r .api "$tmp/ready.json")
control=$(jq -r .control "$tmp/ready.json")

printf '%-30s %14s %8s\n' "flag set" "body bytes" "is_error"
for i in 1 2 3 4 5; do
	extra_flags "$i"
	cfg="$tmp/cfg-$i"
	mkdir -p "$cfg"
	before=$(curl -fsS "$control/requests" | jq 'length')
	env -i HOME="$HOME" PATH="$PATH" TERM=dumb LANG=en_US.UTF-8 \
		CLAUDE_CONFIG_DIR="$cfg" ANTHROPIC_BASE_URL="$api" ANTHROPIC_API_KEY=fake \
		CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 DISABLE_AUTOUPDATER=1 \
		claude ${base[@]+"${base[@]}"} ${extra[@]+"${extra[@]}"} <<<"say hi" >"$tmp/out-$i.json" 2>"$tmp/err-$i.log" || true
	bytes=$(curl -fsS "$control/requests" | jq -r --argjson n "$before" '.[$n].body_bytes // "no request"')
	is_error=$(jq -r '.is_error' "$tmp/out-$i.json" 2>/dev/null || echo "n/a")
	printf '%-30s %14s %8s\n' "${names[$((i - 1))]}" "$bytes" "$is_error"
done
