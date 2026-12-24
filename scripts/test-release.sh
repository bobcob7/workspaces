#!/usr/bin/env bash
# test-release.sh tests next-version.sh and publish-release.sh in scratch git
# repositories, with a stand-in gh. No network. Part of make check-scripts.
set -euo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.com GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.com
failed=0 count=0

# equal NAME WANT GOT
equal() {
	count=$((count + 1))
	if [[ $2 != "$3" ]]; then
		printf 'FAIL %s\n  want: %s\n  got:  %s\n' "$1" "$2" "$3" >&2
		failed=1
	fi
}

# contains NAME TEXT FILE
contains() {
	count=$((count + 1))
	if ! grep -qF -- "$2" "$3"; then
		printf 'FAIL %s\n  no "%s" in:\n%s\n' "$1" "$2" "$(cat "$3")" >&2
		failed=1
	fi
}

# repo starts an empty repository, with one commit and the given tag, if any.
n=0
repo() {
	n=$((n + 1))
	git init -q -b main "$tmp/repo$n"
	cd "$tmp/repo$n"
	commit 'chore: start'
	if [[ -n ${1:-} ]]; then git tag "$1"; fi
}
commit() { git commit -q --allow-empty -m "$1"; }

# next runs next-version.sh and prints its three lines as one.
next() { bash "$here/next-version.sh" "$@" 2>"$tmp/notes" | tr '\n' ' '; }

# bumps LAST WANT SUBJECT...: the version after commits with those messages.
bumps() {
	local name="$1 + $3" last=$1 want=$2
	shift 2
	repo "$last"
	local m
	for m in "$@"; do commit "$m"; done
	equal "$name" "$want" "$(next | sed 's/.*next=\([^ ]*\) .*/\1/')"
}

bumps v0.11.0 v0.11.1 'fix: a'
bumps v0.11.0 v0.11.1 'docs: a'
bumps v0.11.0 v0.12.0 'feat: a'
bumps v0.11.0 v0.12.0 'feat(cache): a' 'fix: b'
bumps v0.11.0 v0.12.0 'fix: a' 'feat: b'
bumps v0.11.0 v0.12.0 'feat: a' 'fix: b'
bumps v0.11.0 v0.11.1 'feature: not feat'
bumps v0.11.0 v0.12.0 'fix!: a'
bumps v0.11.0 v0.12.0 'refactor(api)!: a'
bumps v0.11.0 v0.12.0 $'fix: a\n\nBREAKING CHANGE: b'
bumps v0.11.0 v0.12.0 $'fix: a\n\nBREAKING-CHANGE: b'
bumps v0.11.0 v0.11.1 $'fix: a\n\nNot a BREAKING CHANGE: b'
bumps v0.11.0 v0.11.1 $'fix: a\n\n* feat: a squashed step'
bumps v0.11.0 v0.11.1 'Ask Phase 1: a'
bumps v1.2.3 v1.2.4 'fix: a'
bumps v1.2.3 v1.3.0 'feat: a'
bumps v1.2.3 v2.0.0 'feat!: a'
bumps '' v0.0.1 'fix: a'
bumps v0.9.9 v0.9.10 'fix: a'

repo v0.11.0
equal 'nothing new' 'last=v0.11.0 next= bump=none ' "$(next)"
contains 'nothing new is explained' 'Nothing to release: no commits since v0.11.0.' "$tmp/notes"
contains 'and how to finish a failed release' 'gh workflow run release.yml --ref v0.11.0' "$tmp/notes"
equal 'nothing new, forced' 'last=v0.11.0 next= bump=none ' "$(next --bump minor)"
commit 'fix: a'
equal 'forced patch' 'last=v0.11.0 next=v0.11.1 bump=patch ' "$(next --bump patch)"
equal 'forced minor' 'last=v0.11.0 next=v0.12.0 bump=minor ' "$(next --bump minor)"
equal 'forced major' 'last=v0.11.0 next=v1.0.0 bump=major ' "$(next --bump major)"
commit 'ADR 0092 and design: b'
next >/dev/null
contains 'unconventional commits are listed' 'ADR 0092 and design: b' "$tmp/notes"
contains 'and explained' 'Not conventional commits' "$tmp/notes"

repo v0.11.0
for m in 'docs: d' 'feat: c' 'fix!: b' 'Phase 1'; do commit "$m"; done
next >/dev/null
equal 'notes are grouped' '**v0.12.0** (minor, asked for: auto), after v0.11.0.

**Breaking**

- fix!: b

**Features**

- feat: c

**Other changes**

- docs: d

**Not conventional commits, counted as patch (is one a feature? run again with bump: minor)**

- Phase 1' "$(sed -E 's/^- [0-9a-f]{8} /- /' "$tmp/notes")"

repo v0.9.0
commit 'fix: a'
git tag v0.10.0
commit 'fix: b'
git tag v0.11.0-rc.1
git tag v9
git tag v01.0.0
git tag vnext
equal 'numeric order, other tags ignored' 'last=v0.10.0 next=v0.10.1 bump=patch ' "$(next)"

repo v0.1.0
commit 'feat: a'
old=$(git rev-parse HEAD)
commit 'feat: b'
git tag v0.2.0
equal 'a commit behind the last release' 'last=v0.2.0 next= bump=none ' "$(next "$old")"
git checkout -q -b hotfix v0.1.0
commit 'fix: c'
equal 'a branch without the last release' 'last=v0.2.0 next=v0.2.1 bump=patch ' "$(next)"

repo v0.11.0
git checkout -q -b topic
commit 'fix: a'
git checkout -q main
git merge -q --no-ff -m 'feat: a merge' topic
equal 'merge commits do not count' 'last=v0.11.0 next=v0.11.1 bump=patch ' "$(next)"

repo v0.1.0
for args in '--bump huge' '--bump' '--other' 'HEAD extra'; do
	rc=0
	# shellcheck disable=SC2086 # the words are separate arguments
	bash "$here/next-version.sh" $args >/dev/null 2>&1 || rc=$?
	equal "usage: $args" 2 "$rc"
done
rc=0
bash "$here/next-version.sh" nope >/dev/null 2>&1 || rc=$?
equal 'unknown commit' 1 "$rc"

# The stand-in gh logs its arguments. $GH_RELEASE is what release view finds:
# none, published, or draft.
mkdir "$tmp/bin"
cat >"$tmp/bin/gh" <<'GH'
#!/usr/bin/env bash
echo "$*" >>"$GH_LOG"
if [[ $2 == view ]]; then
	case $GH_RELEASE in
	none) exit 1 ;;
	published) echo false ;;
	draft) echo true ;;
	esac
fi
if [[ $2 == create && ${GH_FAIL:-} == 1 ]]; then exit 1; fi
if [[ $2 == upload && ${GH_UPLOAD_FAIL:-} == 1 ]]; then exit 1; fi
GH
chmod +x "$tmp/bin/gh"
export PATH="$tmp/bin:$PATH" GH_LOG="$tmp/gh.log" GH_RELEASE=none

# origin makes a repository tagged v0.9.0 and v0.11.0, with one new commit, and a
# shallow clone of it like the one actions/checkout makes.
origin() {
	repo v0.11.0
	git tag v0.9.0
	commit 'fix: a'
	git clone -q --bare "$tmp/repo$n" "$tmp/origin$n.git"
	git clone -q --depth 1 "file://$tmp/origin$n.git" "$tmp/clone$n"
	cd "$tmp/clone$n"
	mkdir dist
	echo a >dist/ws-a
	echo b >dist/SHA256SUMS
	head=$(git rev-parse HEAD)
	: >"$GH_LOG"
}
publish() {
	rc=0
	bash "$here/publish-release.sh" "$1" "$2" dist >"$tmp/out" 2>&1 || rc=$?
}
tagged() { git ls-remote origin "refs/tags/$1" | cut -f1; }
create='release create v0.11.1 dist/SHA256SUMS dist/ws-a --verify-tag --generate-notes'
view='release view v0.11.1 --json isDraft --jq .isDraft'

origin
GH_FAIL=1 publish v0.11.1 "$head"
equal 'gh fails: exit' 1 "$rc"
equal 'gh fails: the tag stays' "$head" "$(tagged v0.11.1)"
: >"$GH_LOG"
publish v0.11.1 "$head"
equal 'run again: exit' 0 "$rc"
equal 'run again: the tag is the same' "$head" "$(tagged v0.11.1)"
equal 'run again: gh' "$view"$'\n'"$create" "$(cat "$GH_LOG")"

GH_RELEASE=published publish v0.11.1 "$head"
contains 'a release made by hand gets the files' 'release upload v0.11.1 dist/SHA256SUMS dist/ws-a --clobber' "$GH_LOG"
equal 'and is not edited' 0 "$(grep -c 'release edit' "$GH_LOG" || true)"
GH_RELEASE=draft publish v0.11.1 "$head"
equal 'a draft is published' 'release edit v0.11.1 --draft=false' "$(grep 'release edit' "$GH_LOG")"

origin
GH_UPLOAD_FAIL=1 GH_RELEASE=draft publish v0.11.1 "$head"
equal 'upload fails on a draft: exit' 1 "$rc"
equal 'upload fails on a draft: not edited' 0 "$(grep -c 'release edit' "$GH_LOG" || true)"

origin
git tag -a -m rc v0.12.0-rc.1
git push -q origin v0.12.0-rc.1
publish v0.12.0-rc.1 "$head"
equal 'annotated prerelease tag: exit' 0 "$rc"
contains 'a tag with - is a prerelease' '--verify-tag --generate-notes --prerelease' "$GH_LOG"

origin
git -C "$tmp/origin$n.git" tag v0.12.0-rc.1 main
publish v0.11.1 "$head"
equal 'a higher prerelease: exit' 0 "$rc"
equal 'a higher prerelease: gh' "$view"$'\n'"$create" "$(cat "$GH_LOG")"

origin
commit 'fix: not tested'
publish v0.11.1 "$head"
equal 'not HEAD: exit' 0 "$rc"
equal 'not HEAD: the commit is tagged' "$head" "$(tagged v0.11.1)"

origin
git -C "$tmp/origin$n.git" tag v0.11.1 main
git -C "$tmp/origin$n.git" tag v0.12.0 main
publish v0.11.1 "$head"
equal 'tagged, below the newest: exit' 0 "$rc"
equal 'tagged, below the newest: not latest' "$view"$'\n'"$create --latest=false" "$(cat "$GH_LOG")"
: >"$GH_LOG"
GH_RELEASE=draft publish v0.11.1 "$head"
equal 'a draft below the newest is not latest' 'release edit v0.11.1 --draft=false --latest=false' "$(grep 'release edit' "$GH_LOG")"

origin
git -C "$tmp/origin$n.git" tag v0.12.0-rc.1 main
GH_RELEASE=draft publish v0.12.0-rc.1 "$head"
equal 'a draft prerelease stays one' 'release edit v0.12.0-rc.1 --draft=false --prerelease' "$(grep 'release edit' "$GH_LOG")"

# A git whose tag listing fails, and that is otherwise git.
mkdir "$tmp/nolist"
cat >"$tmp/nolist/git" <<GIT
#!/usr/bin/env bash
[[ "\$*" == 'ls-remote --refs'* ]] && exit 128
exec "$(command -v git)" "\$@"
GIT
chmod +x "$tmp/nolist/git"
for have in missing there; do
	origin
	want=
	if [[ $have == there ]]; then
		git -C "$tmp/origin$n.git" tag v0.11.1 main
		want=$head
	fi
	PATH="$tmp/nolist:$PATH" publish v0.11.1 "$head"
	equal "no tag list, tag $have: exit" 1 "$rc"
	equal "no tag list, tag $have: tag" "$want" "$(tagged v0.11.1)"
	equal "no tag list, tag $have: gh is not called" '' "$(cat "$GH_LOG")"
done

# Only the lookup of the tag itself fails: nothing is made.
mkdir "$tmp/nolookup"
sed "s/'ls-remote --refs'\*/'ls-remote origin'*/" "$tmp/nolist/git" >"$tmp/nolookup/git"
chmod +x "$tmp/nolookup/git"
origin
PATH="$tmp/nolookup:$PATH" publish v0.11.1 "$head"
equal 'no tag lookup: exit' 1 "$rc"
equal 'no tag lookup: no tag' '' "$(tagged v0.11.1)"
equal 'no tag lookup: gh is not called' '' "$(cat "$GH_LOG")"

origin
git remote set-url origin "$tmp/gone.git"
publish v0.11.1 "$head"
equal 'no origin: exit' 1 "$rc"
equal 'no origin: gh is not called' '' "$(cat "$GH_LOG")"

origin
git -C "$tmp/origin$n.git" tag v0.12.0 main
publish v0.11.1 "$head"
equal 'below the newest release: exit' 1 "$rc"
contains 'below the newest release: message' 'v0.12.0 is already out' "$tmp/out"
equal 'below the newest release: no tag' '' "$(tagged v0.11.1)"
equal 'below the newest release: gh is not called' '' "$(cat "$GH_LOG")"

origin
git -C "$tmp/origin$n.git" tag v0.11.1 v0.11.0
publish v0.11.1 "$head"
equal 'tag on another commit: exit' 1 "$rc"
contains 'tag on another commit: message' 'v0.11.1 is already at' "$tmp/out"

origin
printf '#!/bin/sh\necho creations are restricted >&2\nexit 1\n' >"$tmp/origin$n.git/hooks/pre-receive"
chmod +x "$tmp/origin$n.git/hooks/pre-receive"
publish v0.11.1 "$head"
equal 'push refused: exit' 1 "$rc"
contains 'push refused: message' "couldn't push v0.11.1" "$tmp/out"
contains 'push refused: the ruleset' 'then re-run the failed job' "$tmp/out"
contains 'push refused: changed workflows' 'Start a new run, not a re-run' "$tmp/out"
equal 'push refused: gh is not called' '' "$(cat "$GH_LOG")"

origin
rm -r dist
mkdir dist
publish v0.11.1 "$head"
equal 'no files: exit' 1 "$rc"
equal 'no files: no tag' '' "$(tagged v0.11.1)"

origin
publish 0.11.1 "$head"
equal 'no v: exit' 1 "$rc"
contains 'no v: message' "doesn't start with v" "$tmp/out"
equal 'no v: no tag' '' "$(tagged 0.11.1)"
equal 'no v: gh is not called' '' "$(cat "$GH_LOG")"

origin
rc=0
bash "$here/publish-release.sh" v0.11.1 "$head" >"$tmp/out" 2>&1 || rc=$?
equal 'missing argument: exit' 2 "$rc"
equal 'missing argument: no tag' '' "$(tagged v0.11.1)"
equal 'missing argument: gh is not called' '' "$(cat "$GH_LOG")"

origin
publish v0.11.1 nope
equal 'unknown commit: exit' 1 "$rc"
contains 'unknown commit: message' 'no such commit: nope' "$tmp/out"
equal 'unknown commit: no tag' '' "$(tagged v0.11.1)"
equal 'unknown commit: gh is not called' '' "$(cat "$GH_LOG")"

echo "test-release: $count checks"
exit "$failed"
