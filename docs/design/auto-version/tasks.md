# Tasks: release from a button

Implements [design.md](design.md). The code blocks below were run by the
designer: 55 checks pass on Linux with bash 5.2 and in a bash 3.2 container,
and shellcheck 0.11.0 and actionlint 1.7.12 are clean. Copy them exactly; if
one seems wrong, say so in the report instead of changing it.

**Order:** T1, then T2. Both are small. T2 calls T1's scripts.

**Rules for both tasks**

- Never create or push a tag, make a release, run or dispatch a workflow, or
  change a repository setting on `bobcob7/workspaces`. The tests use scratch repos.
- No `Co-Authored-By` or other AI attribution in commits.
- No new dependency: `go.mod` and `go.sum` don't change.
- The scripts are indented with tabs.
- Never use `pkill -f` or wait on `pgrep -f`, and leave no background job running.
- List anything you couldn't run under `## Not run here`.

| File | Task |
|---|---|
| `scripts/next-version.sh`, `scripts/publish-release.sh`, `scripts/test-release.sh` (new), `Makefile` | T1 |
| `.github/workflows/release.yml`, `README.md`, `docs/adrs/0104-release-versions-from-commits.md` (new), `docs/adrs/README.md` | T2 |

---

## T1. The scripts and their tests

### Interfaces

`scripts/next-version.sh [--bump auto|patch|minor|major] [<commit>]` reads git
and changes nothing. `<commit>` defaults to `HEAD`.

| | |
|---|---|
| stdout | Three lines: `last=`, `next=`, `bump=`. With nothing to release, `next=` is empty and `bump=none` |
| stderr | Markdown: the choice, then the commits in groups |
| Exit | 0, also with nothing to release; 1 for an unknown commit; 2 for bad usage |

`scripts/publish-release.sh <tag> <commit> <directory>` tags and publishes.

| `<tag>` on `origin` | What it does |
|---|---|
| Missing | Stops if a higher `vX.Y.Z` exists; else pushes a lightweight tag |
| On `<commit>` (lightweight or annotated) | Carries on |
| On another commit | Stops |

| GitHub release | What it does |
|---|---|
| Missing | `gh release create --verify-tag --generate-notes`, and `--prerelease` when the tag has a `-` |
| Published | Uploads the files, replacing any with the same name |
| Draft | Uploads the files, then publishes it |

Exit: 0 when published, 1 when stopped or failed, 2 for bad usage.

### Files

All three scripts are executable (`chmod +x`; check `git ls-files -s scripts`
shows `100755`).

`scripts/next-version.sh`:

````bash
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
````

`scripts/publish-release.sh`:

````bash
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

at=$(remote_commit)
if [[ -z $at ]]; then
	# Another release may have come out while this one was being tested, or
	# this may be an old run started again. Never publish below the newest.
	release='^refs/tags/v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
	newest=$(printf '%s\n' "${tag#v}" "$(git ls-remote --refs --tags origin 'v*' | awk '{ print $2 }' | { grep -E "$release" || true; } | sed 's|^refs/tags/v||')" |
		sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
	[[ $newest == "${tag#v}" ]] || fail "v$newest is already out, so $tag is out of date: start a new run"
	# Pushed with git, not made by the releases API: the API refuses
	# GITHUB_TOKEN when main's workflow files have changed since the commit.
	git push origin "$commit:refs/tags/$tag" || fail "couldn't push $tag. If the message above says that creations are restricted, see \"Releasing\" in README.md"
elif [[ $at != "$commit" ]]; then
	fail "$tag is already at $at, not $commit"
fi

# A person may have made the release by hand, which is how a tag is made in
# GitHub's UI, or an earlier run may have stopped part way.
if draft=$(gh release view "$tag" --json isDraft --jq .isDraft 2>/dev/null); then
	gh release upload "$tag" ${files[@]+"${files[@]}"} --clobber
	if [[ $draft == true ]]; then
		gh release edit "$tag" --draft=false
	fi
else
	# A tag like v0.2.0-rc.1 is a prerelease, so it never becomes latest.
	flags=(--verify-tag --generate-notes)
	if [[ $tag == *-* ]]; then flags+=(--prerelease); fi
	gh release create "$tag" ${files[@]+"${files[@]}"} ${flags[@]+"${flags[@]}"}
fi
echo "published $tag at $commit"
````

`scripts/test-release.sh`:

````bash
#!/usr/bin/env bash
# test-release.sh tests next-version.sh and publish-release.sh in scratch git
# repositories, with a stand-in gh. No network. Part of make check-scripts.
set -euo pipefail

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
equal 'nothing new, forced' 'last=v0.11.0 next= bump=none ' "$(next --bump minor)"
commit 'fix: a'
equal 'forced patch' 'last=v0.11.0 next=v0.11.1 bump=patch ' "$(next --bump patch)"
equal 'forced minor' 'last=v0.11.0 next=v0.12.0 bump=minor ' "$(next --bump minor)"
equal 'forced major' 'last=v0.11.0 next=v1.0.0 bump=major ' "$(next --bump major)"
commit 'ADR 0092 and design: b'
next >/dev/null
contains 'unconventional commits are listed' 'ADR 0092 and design: b' "$tmp/notes"
contains 'and explained' 'Not conventional commits' "$tmp/notes"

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
contains 'a draft is published' 'release edit v0.11.1 --draft=false' "$GH_LOG"

origin
git tag -a -m rc v0.12.0-rc.1
git push -q origin v0.12.0-rc.1
publish v0.12.0-rc.1 "$head"
equal 'annotated prerelease tag: exit' 0 "$rc"
contains 'a tag with - is a prerelease' '--verify-tag --generate-notes --prerelease' "$GH_LOG"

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
equal 'push refused: gh is not called' '' "$(cat "$GH_LOG")"

origin
rm -r dist
mkdir dist
publish v0.11.1 "$head"
equal 'no files: exit' 1 "$rc"
equal 'no files: no tag' '' "$(tagged v0.11.1)"

echo "test-release: $count checks"
exit "$failed"
````

`Makefile`: in `check-scripts`, add the last line shown here, and change the
comment above the target to end with "and runs the release scripts' tests.
Part of lint."

```make
check-scripts:
	bash scripts/check-portable.sh
	@if command -v shellcheck >/dev/null 2>&1; then shellcheck scripts/*.sh; else echo "shellcheck not installed: skipped"; fi
	bash scripts/test-release.sh
```

CI needs no change: `make lint` runs on Linux and macOS in `ci.yml`, and in
Woodpecker.

### What the tests cover

- **Version:** each row of the design's D2 table, on 0.x and 1.x; the first
  release; each forced bump; nothing new, also when forced; `v0.10.0` above
  `v0.9.0`; prerelease and malformed tags; merge commits; a commit behind the
  last release; a branch without it; bad arguments.
- **Publishing**, from a shallow clone with a stand-in `gh`: `gh` fails after
  the tag was pushed, then the same command succeeds; a release made by hand;
  a draft; an annotated prerelease tag; a newer release already out; the tag on
  another commit; a refused push; no files.

### Verify

```bash
make check-scripts          # ends with: test-release: 55 checks
scripts/next-version.sh     # read-only
scripts/next-version.sh --bump major 2>/dev/null
git diff --exit-code origin/main -- go.mod go.sum
```

With no release after v0.11.0, the second prints `next=v0.12.0` once this branch
has a `feat:` commit (`v0.11.1` before that), and the third `next=v1.0.0`.

Commit: `feat: work out the next version and publish a release by script`

---

## T2. The workflow, README and ADR

Depends on T1.

### `.github/workflows/release.yml`

Replace the file:

````yaml
name: Release

# ADR 0104. "Run workflow" on main works out the next version, tests the
# commit, tags it, and publishes the release. A pushed v* tag is released as
# it is. "Run workflow" on a v* tag finishes or repairs that tag's release.
on:
  push:
    tags: ["v*"]
  workflow_dispatch:
    inputs:
      bump:
        description: "What to raise (auto: from the commits since the last release)"
        type: choice
        options: [auto, patch, minor, major]
        default: auto
      dry_run:
        description: "Only show the version, in the run's summary"
        type: boolean
        default: false

permissions:
  contents: read

# One release from a ref at a time. A second one waits, and then finds
# nothing new. A dry run doesn't wait for a release.
concurrency:
  group: release-${{ github.ref }}${{ inputs.dry_run && '-dry-run' || '' }}
  cancel-in-progress: false

jobs:
  plan:
    runs-on: ubuntu-latest
    outputs:
      tag: ${{ steps.plan.outputs.next }}
      release: ${{ steps.plan.outputs.release }}
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 0 # next-version.sh needs the history and the tags
      - id: plan
        env:
          BUMP: ${{ inputs.bump || 'auto' }}
          DRY_RUN: ${{ inputs.dry_run || false }}
          MAIN: refs/heads/${{ github.event.repository.default_branch }}
        run: |
          if [[ "$GITHUB_REF" == refs/tags/v* ]]; then
            echo "next=$GITHUB_REF_NAME" >plan
            echo "Releasing the tag $GITHUB_REF_NAME." >notes
          elif [[ "$GITHUB_REF" == "$MAIN" || "$DRY_RUN" == true ]]; then
            scripts/next-version.sh --bump "$BUMP" "$GITHUB_SHA" >plan 2>notes || { cat notes; exit 1; }
          else
            echo "::error::Release from main or from a v* tag, not $GITHUB_REF_NAME. Other branches can only do a dry run."
            exit 1
          fi
          release=true
          if [[ "$DRY_RUN" == true ]]; then
            release=false
            printf '\nDry run: nothing was tagged or released.\n' >>notes
          elif grep -qx 'next=' plan; then
            release=false
          fi
          echo "release=$release" >>plan
          cat plan notes
          cat plan >>"$GITHUB_OUTPUT"
          cat notes >>"$GITHUB_STEP_SUMMARY"

  ci:
    needs: plan
    if: needs.plan.outputs.release == 'true'
    uses: ./.github/workflows/ci.yml

  # Every job, and a re-run, checks out github.sha, so what is tagged is what
  # was tested, even when main has moved on.
  release:
    needs: [plan, ci]
    runs-on: ubuntu-latest
    permissions:
      contents: write
    env:
      TAG: ${{ needs.plan.outputs.tag }}
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version: 1.27.x
          check-latest: true
      # ADR 0002: every target builds with CGO_ENABLED=0; the linux ones
      # must be static.
      - run: make dist VERSION="$TAG"
      # dist/* also carries ws-windows-amd64.zip and ws-windows-arm64.zip (ADR 0081).
      - run: scripts/publish-release.sh "$TAG" HEAD dist
        env:
          GH_TOKEN: ${{ github.token }}
````

Don't change `ci.yml`, `windows-full.yml` or `.woodpecker/`.

### `README.md`

In "Development", the paragraph after the console block starts "CI lints, tests,
and builds". Keep its first sentence, with its parenthesis. Remove everything from
"To release, push a tag" to the end of the paragraph ("is a prerelease."). Add
after the paragraph:

```markdown
### Releasing

In GitHub, open **Actions**, **Release**, **Run workflow**, on `main`. The
[release workflow](.github/workflows/release.yml) works out the version from
the commits since the last release, runs CI, tags the commit, and publishes a
GitHub release with the binaries and checksums
([0104](docs/adrs/0104-release-versions-from-commits.md)). Or:

    gh workflow run release.yml -f dry_run=true   # only show the version
    gh workflow run release.yml
    gh workflow run release.yml -f bump=minor     # or patch, or major

- A `feat:` or a breaking change (`!` or `BREAKING CHANGE:`) raises the minor
  version, and anything else the patch version. From 1.0, a breaking change
  raises the major version. Only `bump=major` makes 1.0.0.
- For a prerelease, push a tag with a `-`, such as `v0.2.0-rc.1`. Pushing any
  `v*` tag releases it.
- If a run fails, re-run its failed jobs. To repair a tag's release, run the
  workflow with that tag as the ref: `gh workflow run release.yml --ref v0.12.0`.
- Woodpecker builds the Workspace Online image from the tag. Check that
  `ci/woodpecker/tag/manifest` passed on the released commit.

The workflow must be allowed to create tags: the "Version" tag ruleset must not
have **Restrict creations** on. It should keep restricting updates, deletions
and force pushes.
```

In the "Release" item of the status list, change "a GitHub release for each
`v*` tag" to "a GitHub release from **Run workflow** or a `v*` tag", and add
`[0104](docs/adrs/0104-release-versions-from-commits.md)` beside the link to 0002.

### `docs/adrs/0104-release-versions-from-commits.md`

0100 to 0103 are taken by open branches. First check that 0104 is still free on
every branch; if not, use the next number everywhere, including the comments in
the scripts and the workflow:

```bash
git fetch -q origin
git for-each-ref --format='%(refname)' refs/remotes/origin | while read -r b; do git ls-tree --name-only "$b" docs/adrs/; done | sort -u | tail -5
```

Follow `docs/adrs/template.md`, in at most 100 lines, with `Status: Proposed`
and the date you write it. Take the facts and links from design.md and link to
it; don't repeat its tables.

- **Title:** "A release's version is worked out from its commits, by a script in
  the release workflow"
- **Context:** the need (one button, the right version); that every release run
  so far failed; that `GITHUB_TOKEN` starts no workflows and can't bypass the
  tag ruleset.
- **Decision:** D1 to D6, a sentence or two each. State the bump rules in full,
  since they are the contract.
- **Alternatives:** the tools from D1; a deploy key; the releases API making the tag.
- **Consequences:** the ruleset setting; the image webhook, which isn't confirmed,
  and what to do if it doesn't arrive (D7); that commit titles now decide versions.

Add a row for it at the end of the index table in `docs/adrs/README.md`, in the
style of the 0099 row.

### Verify

```bash
mkdir -p "$CLAUDE_JOB_DIR/tmp/bin"
GOBIN="$CLAUDE_JOB_DIR/tmp/bin" go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
"$CLAUDE_JOB_DIR/tmp/bin/actionlint" .github/workflows/release.yml   # no output, exit 0
make check-scripts
make dist VERSION=v9.9.9 && ls dist && strings dist/ws-linux-amd64 | grep -m1 -F v9.9.9 && make clean
git diff --exit-code origin/main -- go.mod go.sum .github/workflows/ci.yml .woodpecker
```

- `dist` holds 7 files: 4 `ws-<os>-<arch>` binaries, 2 Windows zips, and `SHA256SUMS`.
- Lint only `release.yml`. With shellcheck installed, actionlint reports two SC1007
  warnings in `ci.yml` that were there before.
- `make dist` needs `zip`, `file` and `shasum`. If one is missing, say so.

Also run the `plan` step's script by hand in a scratch clone, with `GITHUB_OUTPUT` and
`GITHUB_STEP_SUMMARY` set to files, `GITHUB_SHA` to HEAD, and
`MAIN=refs/heads/main`:

| `GITHUB_REF` (and `GITHUB_REF_NAME`) | `DRY_RUN` | `BUMP` | Expect |
|---|---|---|---|
| `refs/heads/main` | `false` | `auto` | a version, `release=true` |
| `refs/heads/main` | `true` | `minor` | a version, `release=false` |
| `refs/heads/main`, at the last release's commit | `false` | `auto` | `next=`, `release=false` |
| `refs/heads/x` | `false` | `auto` | exit 1, no output |
| `refs/heads/x` | `true` | `auto` | a version, `release=false` |
| `refs/tags/v0.12.0-rc.1` | `false` | `auto` | `next=v0.12.0-rc.1`, `release=true` |

Commit: `feat: release from Run workflow with the version worked out`

---

## For the person, around the merge

Put this list in the PR body.

1. In [the "Version" ruleset](https://github.com/bobcob7/workspaces/rules/25827127),
   untick **Restrict creations**. Leave the rest on.
2. After the merge, run the workflow with `dry_run` ticked and read the summary.
3. Run it for real. Check that the release has 7 files, and that
   `ci/woodpecker/tag/manifest` passes on the commit. If no Woodpecker pipeline
   starts, see D7 in design.md.
