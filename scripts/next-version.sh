#!/usr/bin/env bash
# next-version.sh works out the version of the next release from the commits
# since the last one (ADR 0104). It reads git and changes nothing.
#
#   scripts/next-version.sh [--bump auto|patch|minor|major] [<commit>]
#
# stdout is three lines, ready for $GITHUB_OUTPUT:
#   last=v0.11.0   the highest vMAJOR.MINOR.PATCH tag, or empty
#   next=v0.12.0   the next version, or empty when there is nothing to release
#   bump=minor     what was raised: patch, minor, major, or none
# stderr explains the choice in Markdown, and lists the commits.
set -euo pipefail

usage() {
	echo "usage: next-version.sh [--bump auto|patch|minor|major] [<commit>]" >&2
	exit 2
}

want=auto
if [[ ${1:-} == --bump ]]; then
	[[ $# -ge 2 ]] || usage
	want=$2
	shift 2
fi
case $want in auto | patch | minor | major) ;; *) usage ;; esac
[[ $# -le 1 && ${1:-} != -* ]] || usage
commit=$(git rev-parse --verify --quiet "${1:-HEAD}^{commit}") || {
	echo "next-version: no such commit: ${1:-HEAD}" >&2
	exit 1
}

# The highest release tag anywhere, not only behind the commit: a version is
# never reused or passed over, and a commit that is already behind the last
# release has nothing to release. Prerelease tags don't count.
release='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
last=
while IFS= read -r tag; do
	if [[ $tag =~ $release ]]; then
		last=$tag
		break
	fi
done < <(git tag --list 'v*' --sort=-version:refname)

range=$commit
[[ -z $last ]] || range=refs/tags/$last..$commit

# rank: 0 none, 1 patch, 2 minor, 3 breaking.
subject_re='^([a-z]+)(\([^()]*\))?(!)?: '
breaking_re='^BREAKING[ -]CHANGE: '
rank=0
breaking='' features='' others='' unknown=''
while IFS= read -r sha; do
	[[ -n $sha ]] || continue
	subject=$(git show --no-patch --format=%s "$sha")
	line="- ${sha:0:8} $subject"$'\n'
	r=1
	if [[ $subject =~ $subject_re ]]; then
		if [[ -n ${BASH_REMATCH[3]:-} ]]; then
			r=3
		elif [[ ${BASH_REMATCH[1]} == feat ]]; then
			r=2
		fi
	else
		r=0
	fi
	while IFS= read -r body; do
		if [[ $body =~ $breaking_re ]]; then r=3; fi
	done < <(git show --no-patch --format=%b "$sha")
	case $r in
	3) breaking+=$line ;;
	2) features+=$line ;;
	1) others+=$line ;;
	0) unknown+=$line r=1 ;;
	esac
	if ((r > rank)); then rank=$r; fi
done < <(git rev-list --no-merges "$range")

if ((rank == 0)); then
	printf 'last=%s\nnext=\nbump=none\n' "$last"
	echo "Nothing to release: no commits since ${last:-the start}." >&2
	[[ -z $last ]] || printf '\nIf the run that released %s failed, run the workflow on that tag: %s\n' \
		"$last" "\`gh workflow run release.yml --ref $last\`" >&2
	exit 0
fi

core=${last:-v0.0.0}
IFS=. read -r major minor patch <<<"${core#v}"
case $want in
auto)
	case $rank in
	3) if ((major == 0)); then bump=minor; else bump=major; fi ;;
	2) bump=minor ;;
	*) bump='patch' ;;
	esac
	;;
*) bump=$want ;;
esac
case $bump in
major) next=v$((major + 1)).0.0 ;;
minor) next=v$major.$((minor + 1)).0 ;;
patch) next=v$major.$minor.$((patch + 1)) ;;
esac
printf 'last=%s\nnext=%s\nbump=%s\n' "$last" "$next" "$bump"

section() {
	[[ -z $2 ]] || printf '\n**%s**\n\n%s' "$1" "$2" >&2
}
echo "**$next** ($bump, asked for: $want), after ${last:-no release}." >&2
section 'Breaking' "$breaking"
section 'Features' "$features"
section 'Other changes' "$others"
section 'Not conventional commits, counted as patch (is one a feature? run again with bump: minor)' "$unknown"
