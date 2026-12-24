#!/usr/bin/env bash
# publish-release.sh tags a commit, unless it is tagged already, and publishes
# its GitHub release with the files in a directory (ADR 0104). It can be run
# again after a failure at any point.
#
#   scripts/publish-release.sh <tag> <commit> <directory>
#
# It needs a checkout whose origin it may push to, and gh with GH_TOKEN.
set -euo pipefail

[[ $# -eq 3 ]] || {
	echo "usage: publish-release.sh <tag> <commit> <directory>" >&2
	exit 2
}
tag=$1 dir=$3
fail() {
	echo "publish-release: $*" >&2
	exit 1
}
[[ $tag == v* ]] || fail "$tag doesn't start with v"
commit=$(git rev-parse --verify --quiet "$2^{commit}") || fail "no such commit: $2"
files=("$dir"/*)
[[ -e ${files[0]} ]] || fail "no files in $dir"

# remote_commit prints the commit of the tag on origin, or nothing. An
# annotated tag has a second, peeled line, which sorts after the first.
remote_commit() {
	git ls-remote origin "refs/tags/$tag" "refs/tags/$tag^{}" | awk '{ sha = $1 } END { if (sha) print sha }'
}

at=$(remote_commit) || fail "couldn't look up $tag on origin"
[[ -z $at || $at == "$commit" ]] || fail "$tag is already at $at, not $commit"

# Another release may have come out while this one was being tested, or this
# may be an old run started again. Prerelease tags don't count.
refs=$(git ls-remote --refs --tags origin 'v*') || fail "couldn't list the tags on origin"
release='^refs/tags/v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
newest=$(printf '%s\n' "${tag#v}" "$(awk '{ print $2 }' <<<"$refs" | { grep -E "$release" || true; } | sed 's|^refs/tags/v||')" |
	sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
older=false
[[ $newest == "${tag#v}" ]] || older=true

if [[ -z $at ]]; then
	# Never make a tag below the newest.
	[[ $older == false ]] || fail "v$newest is already out, so $tag is out of date: start a new run"
	# Pushed with git, so that gh release create --verify-tag serves this and a
	# pushed tag alike. It doesn't get round the workflows permission: others
	# report that GitHub can refuse GITHUB_TOKEN's push too, when main's
	# workflow files have changed since the commit (not reproduced here).
	git push origin "$commit:refs/tags/$tag" || fail "couldn't push $tag. See git's message above.
  Creations restricted: the tag ruleset doesn't allow it. See \"Releasing\" in README.md, then re-run the failed job.
  Refused to create or update a workflow without \`workflows\` permission: main's workflows changed during this run. Start a new run, not a re-run: no tag was made, so it releases main's new head."
fi

# A person may have made the release by hand, which is how a tag is made in
# GitHub's UI, or an earlier run may have stopped part way.
if draft=$(gh release view "$tag" --json isDraft --jq .isDraft 2>/dev/null); then
	gh release upload "$tag" ${files[@]+"${files[@]}"} --clobber
	if [[ $draft == true ]]; then
		flags=(--draft=false)
		if [[ $tag == *-* ]]; then flags+=(--prerelease); fi
		if [[ $older == true ]]; then flags+=(--latest=false); fi
		gh release edit "$tag" ${flags[@]+"${flags[@]}"}
	fi
else
	# A tag like v0.2.0-rc.1 is a prerelease, so it never becomes latest.
	flags=(--verify-tag --generate-notes)
	if [[ $tag == *-* ]]; then flags+=(--prerelease); fi
	# Nor does a release that a newer one has passed.
	if [[ $older == true ]]; then flags+=(--latest=false); fi
	gh release create "$tag" ${files[@]+"${files[@]}"} ${flags[@]+"${flags[@]}"}
fi
echo "published $tag at $commit"
