#!/usr/bin/env bash
# check-portable.sh fails when a script under scripts/ uses a construct that
# breaks on macOS: /bin/bash is 3.2 there and the userland is BSD.
#
# It is a grep, not a bash 3.2 run: no bash 3.2 binary is assumed. The one
# rule that matters most is the empty array: under set -u, bash 3.2 treats
# "${arr[@]}" of an empty array as an unbound variable, so write
# ${arr[@]+"${arr[@]}"} instead.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
# The checker is left out: its patterns would match themselves.
files=()
for f in "$root"/scripts/*.sh; do
	[[ $f == "${BASH_SOURCE[0]}" || $f == */check-portable.sh ]] || files+=("$f")
done
status=0

# check NAME PATTERN: reports each line of a script that matches the ERE.
check() {
	local name=$1 pattern=$2 hits
	hits=$(grep -HnE -- "$pattern" ${files[@]+"${files[@]}"} | grep -vE '^[^:]+:[0-9]+:[[:space:]]*#' || true)
	if [[ -n $hits ]]; then
		printf 'check-portable: %s:\n%s\n' "$name" "$hits" >&2
		status=1
	fi
}

# The patterns are literal regex text: their ${...} must not expand.
# shellcheck disable=SC2016
check 'bare "${arr[@]}" (unbound under set -u on bash 3.2; use ${arr[@]+"${arr[@]}"})' '(^|[^+])"\$\{[A-Za-z_][A-Za-z_0-9]*\[[@*]\]\}"'
check 'mapfile/readarray (bash 4)' '(^|[[:space:];|&(])(mapfile|readarray)([[:space:]]|$)'
check 'associative array (bash 4)' '(declare|local|typeset)[[:space:]]+-[a-zA-Z]*A'
# The patterns are literal regex text: their ${...} must not expand.
# shellcheck disable=SC2016
check 'case-changing expansion ${v,,} ${v^^} (bash 4)' '\$\{[A-Za-z_][A-Za-z_0-9]*(,,|\^\^|,|\^)\}'
check 'wait -n (bash 4.3)' '(^|[[:space:];|&(])wait[[:space:]]+-n'
check 'date %N (GNU only)' 'date[^|;&]*%[0-9]*N'
check 'sed -i (differs between GNU and BSD)' '(^|[[:space:];|&(])sed[[:space:]]+(-[a-zA-Z]+[[:space:]]+)*-i'
check 'grep -P (not on BSD grep)' '(^|[[:space:];|&(])grep[[:space:]]+(-[a-zA-Z]+[[:space:]]+)*-[a-zA-Z]*P'
check 'readlink -f (not on macOS)' 'readlink[[:space:]]+-[a-zA-Z]*f'
check 'timeout/column/xargs -r/stat -c (not on macOS by default)' '(^|[[:space:];|&(])(timeout|column|gdate|gsed|gstat)[[:space:]]|xargs[[:space:]]+-r|stat[[:space:]]+-c'
check 'mktemp -t or --tmpdir (differs between GNU and BSD)' 'mktemp[[:space:]]+(-[a-zA-Z]*t|--tmpdir)'
check 'LANG=C.UTF-8 (no such locale on macOS)' 'C\.UTF-8'
check '&>> or |& (bash 4)' '&>>|\|&'
exit "$status"
