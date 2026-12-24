# 0104. A release's version is worked out from its commits, by a script in the release workflow

- Status: Proposed
- Date: 2026-12-24

## Context

### Problem

How can a person release from one button, with the right version worked out
for them, and with the same files a tag release has?

### What a solution needs

1. The version is right, and is never reused or passed over.
2. The commit that is released is the commit that was tested.
3. No new long-lived secret, and no job with more write access than the release job has.
4. A failed run can be finished again without tagging by hand.

### Relevant facts

- All 15 `release.yml` runs, v0.0.1 to v0.11.0, failed, and all 15 releases
  have no files. See [design: what is there today](../design/auto-version/design.md#what-is-there-today).
- A workflow's `GITHUB_TOKEN` starts no new workflow runs, and the "Version"
  tag ruleset doesn't let it create `v*` tags. See
  [design: D5](../design/auto-version/design.md#d5-who-may-create-the-tag).

## Decision

We will release from **Run workflow** on `main`, in `release.yml`. Three jobs
run in order: `plan` works out the version with `scripts/next-version.sh`;
`ci` runs the existing CI on that commit; `release` runs `make dist` and
`scripts/publish-release.sh`. See [design.md](../design/auto-version/design.md).

- **D1, a script, not a tool.** About 100 lines of bash and git, no new
  dependency, tested by `make check-scripts`.
- **D2, the bump rules.** Start from the highest `vX.Y.Z` tag, and read the
  commits after it, without merge commits. The largest bump wins:
  - `type!:`, or a body line starting `BREAKING CHANGE: ` or `BREAKING-CHANGE: `:
    minor while 0.x, major from 1.0.
  - `feat:` or `feat(scope):`: minor.
  - Any other conventional commit: patch.
  - Not conventional: patch, and listed in the run's summary.
  - Prerelease tags are ignored. Only `bump=major` makes 1.0.0. A `feat:` line
    in a squashed commit's body doesn't count; its title does.
- **D3, the inputs.** `bump` is `auto` (the default), `patch`, `minor` or
  `major`. `dry_run` shows the version and stops. There is no typed version;
  a prerelease is still released by pushing its tag.
- **D4, one workflow.** A dispatched run and a tag push run the same jobs. The
  jobs check out `github.sha`, and the tag is pushed only after CI and the
  build pass.
- **D5, the ruleset.** A person unticks **Restrict creations** on the "Version"
  ruleset. Updates, deletions and force pushes stay restricted. Only the
  `release` job has `contents: write`.
- **D6, the tag is pushed with git**, as a person's would be. This doesn't
  avoid the `workflows` permission: see Consequences.
- **D7, images.** Whether Woodpecker gets a webhook for a tag that
  `GITHUB_TOKEN` pushed is not confirmed. See Consequences.

### Why this option

It is the smallest thing that gets the version right on this history.
`scripts/next-version.sh --bump auto`, replayed at each past release tag, agrees with 13 of 14 bumps
(the design lists the miss). Its weak point is that commit titles now decide versions.

## Alternatives

- **GitVersion:** bumps on `+semver:` messages by default, so conventional
  commits need custom rules, and it brings a .NET setup this repo doesn't use.
- **svu:** closest, but it only prints the version. The summary and recovery
  would still need a script. It is the tool to move to if the rules grow.
- **git-cliff, semantic-release:** changelog-first, or Node with 13 direct
  dependencies in a job that can write to the repository; semantic-release
  doesn't support 0.x starts.
- **release-please:** releases by merging a pull request it keeps open, not by
  a button, and what `GITHUB_TOKEN` makes starts no workflows.
- **Bypass for GitHub Actions in the ruleset:** not possible for a repository
  owned by a user.
- **Deploy key or personal access token:** works with the ruleset as it is, but
  is a long-lived secret with wider access.
- **`gh release create --target`:** refused if the workflow files differ from `main`'s.
- **A long-lived token with `workflows` permission:** would prevent the refused
  push below, but is the kind of secret requirement 3 rules out.

## Consequences

- **Easier:** one button; the version follows from the commits; a failed run is
  finished by re-running its failed jobs; a dry run checks the version first.
- **Refused push (others report it; not confirmed here):** if `main`'s workflows
  change during a run, GitHub may refuse the tag push. Start a new run.
- **Harder:** a person must change the ruleset first. A wrong commit prefix gives
  a wrong version, which the run's summary shows. Any job with `contents: write`
  may now create a `v*` tag, so that permission stays on `release`.
- **Image webhook, unconfirmed (D7).** GitHub's documentation doesn't say
  whether a tag pushed by `GITHUB_TOKEN` sends a `push` webhook. If the first
  release starts no image pipeline, publish the image by hand from the tag,
  then use the deploy key from D5.
- **Releases made by hand** still take the files, unless immutable releases are on.
- **Unverified until a real run:** the tag push after the ruleset change, the
  webhook, and the release's seven files.
