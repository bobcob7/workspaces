# Design: release from a button, with the version worked out

A person presses **Run workflow** on the Release workflow. The next version is
worked out from the commits, CI runs on that commit, and then the commit is
tagged and released with the same files a tag release has. Facts were checked
on 2026-12-24.

## Do these first

1. **Change the tag ruleset, or the button can't work.** The active ruleset
   ["Version"](https://github.com/bobcob7/workspaces/rules/25827127) restricts
   creating `refs/tags/v*` to admins, and a workflow's `GITHUB_TOKEN` is not
   one. A person must untick **Restrict creations** and keep the other three
   rules (updates, deletions, force pushes). See [D5](#d5-who-may-create-the-tag).
2. **Release from the button or a pushed tag, not GitHub's "Draft a new
   release" page.** Releases made by hand first are the main reason none has files today (below).
   After this change it works too, but the button is simpler.

## What is there today

- **No release has ever had its binaries.** All 15 `release.yml` runs, v0.0.1
  to v0.11.0, failed, and all 15 releases have 0 assets. In 10 of them the last step failed. The
  v0.11.0 log says `a release with the same tag name already exists`: the
  release was published at 18:18:42 and the run started at 18:18:44, so it was
  made by hand first, most likely in GitHub's UI, which also makes the tag. The other 5 stopped at failing tests. The README's
  install command (`releases/latest/download/…`) returns 404.
- So "everything a tag release produces today" is, in practice, the release
  notes and the registry images. This design delivers what `release.yml` was
  meant to: those, plus 6 platform files and `SHA256SUMS`.
- **Images do work.** The registry has all 15 tags. The v0.11.0 commit has
  successful `ci/woodpecker/tag/image-*` and `manifest` statuses.
- Release tags are lightweight. Only squash merges are allowed on `main`.

### History

Subjects on the first-parent line, by release (`git log --first-parent`):

| Release | Commits | `feat` | Not conventional | Bump made | Bump by D2 |
|---|---|---|---|---|---|
| v0.0.1 | 100 | 51 | 3 | first | (minor) |
| v0.1.0 | 2 | 2 | 0 | minor | minor |
| v0.2.0 | 6 | 3 | 0 | minor | minor |
| v0.3.0 | 5 | 3 | 0 | minor | minor |
| v0.4.0 | 3 | 3 | 0 | minor | minor |
| v0.5.0 | 5 | 3 | 0 | minor | minor |
| v0.6.0 | 12 | 9 | 0 | minor | minor |
| v0.7.0 | 1 | 1 | 0 | minor | minor |
| v0.7.1 | 10 | 0 | 0 | patch | patch |
| v0.8.0 | 1 | 1 | 0 | minor | minor |
| v0.9.0 | 4 | 2 | 0 | minor | minor |
| v0.9.1 | 2 | 0 | 0 | patch | patch |
| v0.9.2 | 1 | 1 | 0 | patch | **minor** |
| v0.10.0 | 13 | 8 | 5 | minor | minor |
| v0.11.0 | 8 | 5 | 0 | minor | minor |

- `scripts/next-version.sh --bump auto`, run at each past release tag in a
  scratch clone (only the tag before it kept), agrees with 13 of the 14
  bumps after the first. The exception, v0.9.2, was one `feat:` commit released as a patch.
- There is no `!` and no `BREAKING CHANGE` anywhere. All 8 unconventional
  subjects in the whole history are listed by `git log --format=%s | grep -vE '^[a-z]+(\([^)]*\))?!?: '`;
  two are merge commits.
- Since v0.11.0 there are a `ci:` and a `fix:` commit, so the button would
  make **v0.11.1** today.

## Decisions

### D1. A small script, not a tool

| Tool | Fits | Doesn't |
|---|---|---|
| [GitVersion][gv] 7.0.2 |  | Bumps on `+semver:` messages by default; conventional commits need three custom regexes. It computes a version only, and brings .NET and a branch model that this repo doesn't use |
| [svu][svu] 3.4.4 | Closest: Go, one job, [`--always` and `--v0`][svu-flags] give nearly these rules | It only prints the version. The run summary, the list of unconventional commits and all the recovery would still be a script |
| [git-cliff][cliff] 2.14.2 | [0.x options][cliff], prints a version | A changelog tool with its own config; GitHub's generated notes are already used |
| [semantic-release][sr] 26 | Full release flow | Node 26.13+ and 13 direct dependencies in a job with write access. ["You deliberately cannot trigger a specific version release"][sr-faq], and it doesn't support 0.x starts |
| [release-please][rp] 17 | Good changelogs | Releases by merging a release PR that it keeps open, not by a button. [What it makes with `GITHUB_TOKEN` starts no workflows][rpa] |
| **Script** | About 100 lines of bash and git; no new dependency; tested on Linux and macOS in `make lint` | We own it |

The rule is small, and choosing the number is the easy part. Most of the work
is tagging and recovering safely in this repo, which no tool here does. The script also adds nothing to the job that can
write to the repo. If the rules grow (several release branches, say), svu is
the one to move to.

### D2. Bump rules

`scripts/next-version.sh` starts from the highest `vX.Y.Z` tag in the
repo and looks at the commits after it, without merge commits. The largest
bump wins.

| Commit | While 0.x | From 1.0 |
|---|---|---|
| `type!:`, or a line starting `BREAKING CHANGE: ` / `BREAKING-CHANGE: ` in the body | minor | major |
| `feat:`, `feat(scope):` | minor | minor |
| Any other conventional commit, `docs:` and `ci:` included | patch | patch |
| Not conventional | patch, and listed in the run's summary | same |

- **Docs-only changes still release.** A person asked for a release, so
  anything new is enough.
- **Unconventional commits are a patch, and are shown.** Of the 6 that aren't
  merges, some were features and some were docs, so neither guess is safe.
  The summary says how to override.
- **1.0.0 never happens by itself.** Someone must choose `major`.
- Prerelease tags are ignored when working out the version.
- A `feat:` line inside a squashed commit's body doesn't count; the title does.

### D3. The inputs

- `bump`: `auto` (default), `patch`, `minor`, `major`.
- `dry_run`: off by default. Shows the version and commits in the run's
  summary, and stops. Works from any branch.

There is no free-text version, because a typed one can be wrong: v0.10.0's
release is titled "v10.0.0". Prereleases such as `v0.12.0-rc.1` still
use a pushed tag.

### D4. One workflow, no `workflow_call`

`release.yml` gains `workflow_dispatch`. Both paths run the same jobs:
`plan` → `ci` → `release`.

[Events caused by `GITHUB_TOKEN` "will not create a new workflow run"][tok], so
the tag that the button makes doesn't start `release.yml` again. Here that is
what we want: the same run publishes the release, and nothing runs twice.

**The commit that is tested is the one released.** A dispatched run's
`GITHUB_SHA` is the [last commit on the branch when it was dispatched][wd], and
[re-runs keep it][rerun]. Every job checks it out, so it doesn't matter if
`main` moves. The tag is made only after CI and `make dist` have passed.

### D5. Who may create the tag

| Option | Verdict |
|---|---|
| Let GitHub Actions bypass the ruleset | Not possible. For a repo owned by a user, GitHub answers "Actor GitHub Actions integration must be part of the ruleset source or owner organization" ([one report][tmhs], [another][vultron]). Not in GitHub's docs |
| **Stop restricting creation; keep updates, deletions and force pushes restricted** | **Picked.** One setting, no secret. A published tag still can't be moved or deleted except by an admin |
| A write deploy key as a secret, with deploy keys in the bypass list | Works ([verified there][tmhs]), but is a long-lived secret |
| A personal access token | A long-lived secret with wider access |

**What it costs:** a workflow job with `contents: write` could create a `v*`
tag. Only the `release` job has that permission, and `bobcob7` is the only
collaborator. It is the owner's to change.

### D6. The tag is pushed with git, not made by the releases API

`scripts/publish-release.sh` pushes the tag first, then runs
`gh release create --verify-tag`. That release step is then the same as for a
pushed tag, and a run that failed after the tag finds it and carries on.

It does not protect against a workflow change on `main` during the roughly
20 minutes of CI. `gh release create --target <sha>` is ruled out because
[the API refuses][rel] when the commit's workflow files differ from the default
branch's. Others report that a `GITHUB_TOKEN` `git push` of a tag can be refused
for the same reason ("refusing to allow a GitHub App to create or update
workflow ... without `workflows` permission", run 47331900713 in
`owpac/actions-sandbox`). That is not in GitHub's docs and was not reproduced
here. If it happens, no tag is made, and a **new** run releases `main`'s new
head; a re-run would push the same commit. Preventing it would need a
long-lived token with `workflows` permission, which was rejected.

### D7. Images

| Step | Status |
|---|---|
| The repo's webhook sends `push` events to Woodpecker | Confirmed (`gh api repos/bobcob7/workspaces/hooks`). It doesn't send `release` events, so only the tag push matters |
| A pushed tag sends a `push` webhook | [Documented][hook]: "when a commit tag is pushed" |
| Woodpecker 3.21.0, the version running here, treats a push of `refs/tags/*` as its `tag` event | Confirmed in [its source][wp]. It has no filter on who pushed |
| The version matches the `^v[0-9]+[.][0-9]+[.][0-9]+$` filter in `.woodpecker/` | Yes, always |
| **GitHub sends that webhook when `GITHUB_TOKEN` pushed the tag** | **Not confirmed** |

GitHub's rule is only about workflow runs, and the webhook docs state no
exception for `GITHUB_TOKEN`. So the webhook should be sent, but no document
says so, and I found no public example that proves it. **Only the first real
release can.** If no image pipeline starts:

1. Publish that image from a machine that can build both platforms:
   `git checkout <tag> && make online-image-push IMAGE=registry.bobcob7.com/workspaces/ws-online TAG=<tag> VERSION=<tag>`
2. Then switch to the deploy key from D5, whose pushes aren't made by
   `GITHUB_TOKEN`.

## When things go wrong

| Case | What happens |
|---|---|
| Button pressed twice | The second run waits for the first. If it was started on the same commit and the first released it, it finds nothing new and ends green; otherwise it releases. With three, GitHub [cancels the middle one][conc]; nothing is lost |
| Nothing new since the last release | Ends green. The summary says so, and how to finish the last release if its run failed; `ci` and `release` are skipped. A forced `bump` doesn't change this |
| Run from another branch | Fails at once, unless it is a dry run |
| CI or the build fails | No tag. Fix it and press the button again, or re-run a flaky job |
| The tag was pushed, but the release failed | **Re-run failed jobs** (up to [30 days][rerun]) finds the tag on the same commit and carries on. Not **Re-run all jobs**, which finds nothing new. Or run the workflow with that tag chosen as the ref |
| An old run is re-run after a newer release, with no tag yet | Refused: it won't make a tag below the newest |
| A tag below the newest is released or repaired | Published, but never as "latest" |
| A draft of a prerelease tag | Published as a prerelease |
| The tags on `origin` can't be listed | Stops before making or publishing anything |
| A tag that isn't `vX.Y.Z` or `vX.Y.Z-suffix` | The `plan` job fails |
| The tag exists on another commit | Refused; the tag isn't moved |
| Someone pushes a tag during a run | Refused if it is the same version on another commit, or a higher one |
| The release was already made by hand | The files are added to it, and its text is kept. If [immutable releases][immut] are ever turned on, this stops working for releases made in the UI |
| The ruleset still restricts creation | Fails at the push, after about 20 minutes, with no tag. Change the ruleset, then re-run the failed job |
| `main`'s workflows changed during the run | Reported by others, not confirmed here: the push is refused, with no tag. Start a new run, not a re-run ([D6](#d6-the-tag-is-pushed-with-git-not-made-by-the-releases-api)) |

**Pushing a tag by hand** works as before, with the same CI, build, notes and
prerelease rule. It adds a short `plan` job, and now copes with an existing release.

Tags from before this change (v0.11.0 and earlier) can't use the workflow for
repair, because the workflow file comes from the tag. To add v0.11.0's missing files by hand, or
skip this and let the next release fix the install command:

```console
$ git checkout v0.11.0 && make dist VERSION=v0.11.0 && gh release upload v0.11.0 dist/*
```

## What else uses versions

Nothing breaks. The new tags have the same form as the old ones.

| Where | How it uses the version |
|---|---|
| `ws --version` | `-X main.version`, passed to `make dist` explicitly, so it doesn't matter that the tag doesn't exist yet |
| `internal/daemon` `Older` | Compares `X.Y.Z` as numbers, so v0.10 > v0.9, and v1.0.0 works |
| Remote environments | Compatibility uses the protocol number, not the `ws` version, which is only shown |
| Desktop app | Fixed at `0.1.0`. The image build shows the tag through `WS_DESKTOP_COMMIT` |
| Dockerfile, `.woodpecker/` | Take `VERSION` from the tag |
| `ci.yml` `windows-exe` | In a button run its test `ws.exe` artifact shows `v0.11.0-2-g…`, since the tag comes later. The released zips are right |
| `ws-dev-image`, `vega-infra` | Still bumped by hand after a release |

## Only a real run can show

1. That the ruleset change lets `GITHUB_TOKEN` push the tag.
2. That Woodpecker gets the webhook (D7).
3. That the release gets its 7 files. The upload has never once
   succeeded in this repo.

Do a dry run first: it checks the button and the version, but none of these three.

[gv]: https://github.com/GitTools/GitVersion/blob/main/docs/input/docs/reference/version-increments.md
[svu]: https://github.com/caarlos0/svu
[svu-flags]: https://github.com/caarlos0/svu/blob/main/main.go
[cliff]: https://git-cliff.org/docs/configuration/bump
[sr]: https://github.com/semantic-release/semantic-release/blob/master/package.json
[sr-faq]: https://semantic-release.gitbook.io/semantic-release/support/faq
[rp]: https://github.com/googleapis/release-please
[rpa]: https://github.com/googleapis/release-please-action#github-credentials
[tok]: https://docs.github.com/en/actions/concepts/security/github_token
[wd]: https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#workflow_dispatch
[rerun]: https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs
[tmhs]: https://github.com/TMHSDigital/Developer-Tools-Directory/issues/281
[vultron]: https://github.com/CERTCC/Vultron/issues/5545
[rel]: https://docs.github.com/en/rest/releases/releases#create-a-release
[hook]: https://docs.github.com/en/webhooks/webhook-events-and-payloads#push
[wp]: https://github.com/woodpecker-ci/woodpecker/blob/v3.21.0/server/forge/github/parse.go
[conc]: https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency
[immut]: https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases
