# Baseline: repeated findings before history

Task T5 of [tasks.md](tasks.md): how often reviewers repeat themselves when
they are given no history of the pull request. It was matched by hand by the
rule in [matching.md](matching.md). It is the "before" measurement for phase 2.

## What was read

- Looked on 2026-12-24 at 01:05 UTC, with `ws review list --json`.
- Nine pull requests of `github.com/bobcob7/workspaces` had been reviewed at
  two heads or more: 160, 161, 165, 172, 174, 178, 180, 181 and 186. No later
  one had a second head by then.
- 21 rounds, read one at a time with `ws review report --json --repo … --ref …`.
- 328 current findings: 137 in the first rounds and 191 in later ones. All 328
  were read. None couldn't be read, and no round had superseded findings.
- Only PR 165 has decisions (28 findings). On the other eight nothing is
  decided, so "repeats of a skip" is a lower bound and `unfixed` can't occur.

## How the rule was applied

- A round's place in the order is the start time of its first run.
- A finding that raises two things was matched on the one it states first.
- `follows` was read literally: a commit between the rounds changed code the
  later finding is about, in answer to the earlier one. The weakness itself may
  be older than that commit.
- Where it was unsure between a relation and none, it is none, and counted as
  unsure.
- "Late and low" has no value in round 2 (`–`).

## Counts

| PR | Round | Commit | findings | repeats of a skip | other repeats | unfixed | reversals | follows | late and low | unsure |
|---|---|---|---|---|---|---|---|---|---|---|
| 160 | 2 | `9d404e49` | 10 | 0 | 3 | 0 | 0 | 2 | – | 0 |
| 161 | 2 | `c0612d20` | 11 | 0 | 4 | 0 | 0 | 5 | – | 0 |
| 165 | 2 | `9219c680` | 13 | 2 | 0 | 0 | 0 | 2 | – | 2 |
| 172 | 2 | `b99b88ed` | 14 | 0 | 1 | 0 | 0 | 0 | – | 2 |
| 172 | 3 | `a21c5535` | 19 | 0 | 9 | 0 | 0 | 3 | 3 | 0 |
| 174 | 2 | `42c17ab6` | 18 | 0 | 2 | 0 | 0 | 5 | – | 1 |
| 174 | 3 | `3c93cdb0` | 25 | 0 | 10 | 0 | 0 | 4 | 1 | 0 |
| 174 | 4 | `bfa141ed` | 18 | 0 | 7 | 0 | 0 | 3 | 3 | 0 |
| 178 | 2 | `44cdd545` | 14 | 0 | 0 | 0 | 0 | 0 | – | 1 |
| 180 | 2 | `e01808a3` | 21 | 0 | 3 | 0 | 0 | 6 | – | 1 |
| 181 | 2 | `7a8c4342` | 14 | 0 | 5 | 0 | 1 | 6 | – | 0 |
| 186 | 2 | `a4b37e4f` | 14 | 0 | 4 | 0 | 0 | 6 | – | 0 |
| **Total** | | | **191** | **2** | **48** | **0** | **1** | **42** | **7** | **7** |

Of the 191 findings in later rounds, 93 matched an earlier one: 50 `repeats`,
42 `follows` and 1 `reverses`. The other 98 matched none.

## Rounds

| PR | Round | Commit | Findings |
|---|---|---|---|
| 160 | 1 | `7e4e5c67e4ae8476b2fe5ed52bac846121140b84` | 8 |
| 160 | 2 | `9d404e4923fb1a0fe6ebdb3910760718a82f2df5` | 10 |
| 161 | 1 | `c74c1b21001332f61efae06e47d1812668a12460` | 10 |
| 161 | 2 | `c0612d208d3bd34b48b717d14ec4d8330f83dea3` | 11 |
| 165 | 1 | `ab0c76824b8492d32adfcd3cece203c812330cfe` | 15 |
| 165 | 2 | `9219c68025f251e19962cf55317756cf53e022f4` | 13 |
| 172 | 1 | `15daeb46878fe2259e9f5b436b6604a650e3d079` | 19 |
| 172 | 2 | `b99b88edc0a763414242f48f3b6b42999ece81e7` | 14 |
| 172 | 3 | `a21c5535f24befb3005a924c366484c2b841b07a` | 19 |
| 174 | 1 | `d82dde5c4fc3225e84ac2cd4b3f3c0dd348a1add` | 19 |
| 174 | 2 | `42c17ab6fd4b8cc151f427ae0401aae66a0af2fa` | 18 |
| 174 | 3 | `3c93cdb0f628a41b4c5ad33adbd88429c45b7334` | 25 |
| 174 | 4 | `bfa141ed18202a38f3edf6017c552421c41cd8d4` | 18 |
| 178 | 1 | `1ce2c3729bdcb82d170b0330656218aabfb22373` | 15 |
| 178 | 2 | `44cdd5453ef508afe146b6797e7912ed531a7ad2` | 14 |
| 180 | 1 | `2fbee4b3eaefaf2b954627bed63896a6fe9445af` | 19 |
| 180 | 2 | `e01808a3eb4747a61f2e5b44d7ef8f2ea3e5ee6a` | 21 |
| 181 | 1 | `c566330087b74ecfc435a720ffe5c2fa01e99138` | 14 |
| 181 | 2 | `7a8c4342efd13475d32a85119a5e18a007c01b51` | 14 |
| 186 | 1 | `0702ef015ceda365cadf9f63ff255fc27ec9d79f` | 18 |
| 186 | 2 | `a4b37e4fdf53c01fe5109098f1b682f2dd560303` | 14 |

## Matches

Each line is the pull request, the earlier and later commit, the relation, and
the earlier and later finding. The evidence of a `follows` or `reverses` is the
commit that changed the code.

- PR 160, `7e4e5c67` → `9d404e49`, repeats: `tests:unwired-check-1` → `architecture:generated-doc-1`
- PR 160, `7e4e5c67` → `9d404e49`, repeats: `tests:unwired-check-1` → `tests:unwired-gate-1`
- PR 160, `7e4e5c67` → `9d404e49`, repeats: `architecture:duplicated-source-1` → `architecture:duplicate-source-1`
- PR 160, `7e4e5c67` → `9d404e49`, follows: `tests:fragile-parser-1` → `tests:selftest-gap-1`, evidence `e0f7e952`
- PR 160, `7e4e5c67` → `9d404e49`, follows: `tests:fragile-parser-1` → `tests:selftest-shape-1`, evidence `e0f7e952`
- PR 161, `c74c1b21` → `c0612d20`, repeats: `architecture:parallel-kit-1` → `architecture:mockup-markup-duplication-1`
- PR 161, `c74c1b21` → `c0612d20`, repeats: `architecture:generated-png-1` → `architecture:committed-screenshots-1`
- PR 161, `c74c1b21` → `c0612d20`, repeats: `tests:shoot-not-in-ci-1` → `architecture:unwired-consistency-check-1`
- PR 161, `c74c1b21` → `c0612d20`, repeats: `tests:shoot-not-in-ci-1` → `tests:unwired-check-1`
- PR 161, `c74c1b21` → `c0612d20`, follows: `architecture:generated-png-1` → `claims:stale-shoot-spec-1`, evidence `25f82dbd`
- PR 161, `c74c1b21` → `c0612d20`, follows: `architecture:parallel-kit-1` → `deslop:change-narration-2`, evidence `25f82dbd`
- PR 161, `c74c1b21` → `c0612d20`, follows: `architecture:generated-png-1` → `claims:stale-pr-description-1`, evidence `25f82dbd`
- PR 161, `c74c1b21` → `c0612d20`, follows: `architecture:generated-png-1` → `deslop:change-narration-1`, evidence `25f82dbd`
- PR 161, `c74c1b21` → `c0612d20`, follows: `tests:shoot-not-in-ci-1` → `tests:check-blind-spots-1`, evidence `25f82dbd`
- PR 165, `ab0c7682` → `9219c680`, follows: `tests:wiring-success-path-1` → `tests:weak-assertion-1`, earlier decided fix, evidence `560b17d5`
- PR 165, `ab0c7682` → `9219c680`, follows: `typescript:unfinished-run-1` → `typescript:async-orphaned-tasks-1`, earlier decided fix, evidence `cf5bb640`
- PR 165, `ab0c7682` → `9219c680`, repeats: `architecture:tree-two-selection-modes-1` → `architecture:tree-selection-api-1`, earlier decided skip
- PR 165, `ab0c7682` → `9219c680`, repeats: `claims:stale-doc-1` → `claims:adr-status-1`, earlier decided skip
- PR 172, `15daeb46` → `b99b88ed`, repeats: `architecture:blocked-provider-parsing-1` → `architecture:provider-parsing-1`
- PR 172, `b99b88ed` → `a21c5535`, repeats: `go:swallowed-error-1` → `go:leaked-handle-1`
- PR 172, `15daeb46` → `a21c5535`, repeats: `go:swallowed-shutdown-error-1` → `go:swallowed-error-1`
- PR 172, `15daeb46` → `a21c5535`, repeats: `deslop:restating-comment-1` → `deslop:restating-comment-1`
- PR 172, `15daeb46` → `a21c5535`, repeats: `security:unbounded-read-1` → `security:unbounded-input-1`
- PR 172, `b99b88ed` → `a21c5535`, repeats: `architecture:provider-parsing-1` → `architecture:provider-parsing-in-lifetime-1`
- PR 172, `b99b88ed` → `a21c5535`, repeats: `tests:missing-precedence-1` → `tests:untested-branch-2`
- PR 172, `15daeb46` → `a21c5535`, repeats: `claims:undisclosed-scope-1` → `claims:undisclosed-scope-1`
- PR 172, `15daeb46` → `a21c5535`, repeats: `architecture:record-duplicate-ids-1` → `architecture:overlapping-identity-1`
- PR 172, `15daeb46` → `a21c5535`, repeats: `claims:stale-check-comment-1` → `claims:stale-comment-1`
- PR 172, `b99b88ed` → `a21c5535`, follows: `tests:vacuous-assert-1` → `tests:flaky-timing-1`, evidence `139d635d`
- PR 172, `15daeb46` → `a21c5535`, follows: `tests:untested-branch-1` → `tests:untested-branch-3`, evidence `27234e39`
- PR 172, `b99b88ed` → `a21c5535`, follows: `architecture:unused-seam-1` → `architecture:session-store-seam-1`, evidence `139d635d`
- PR 174, `d82dde5c` → `42c17ab6`, repeats: `claims:undisclosed-scope-1` → `claims:undisclosed-scope-1`
- PR 174, `d82dde5c` → `42c17ab6`, repeats: `architecture:kind-branching-1` → `architecture:kind-branching-1`
- PR 174, `d82dde5c` → `42c17ab6`, follows: `go:double-open-race-1` → `go:shutdown-start-race-1`, evidence `2d63b71a`
- PR 174, `d82dde5c` → `42c17ab6`, follows: `security:policy-glob-chaining-1` → `tests:missing-boundary-1`, evidence `42c17ab6`
- PR 174, `d82dde5c` → `42c17ab6`, follows: `security:policy-glob-chaining-1` → `tests:unguarded-wiring-1`, evidence `cf3c15c6`
- PR 174, `d82dde5c` → `42c17ab6`, follows: `security:policy-glob-chaining-1` → `tests:weak-assertion-1`, evidence `42c17ab6`
- PR 174, `d82dde5c` → `42c17ab6`, follows: `security:policy-glob-chaining-1` → `security:deny-list-bypass-1`, evidence `cf3c15c6`
- PR 174, `42c17ab6` → `3c93cdb0`, repeats: `claims:docs-state-garbled-1` → `claims:garbled-doc-1`
- PR 174, `d82dde5c` → `3c93cdb0`, repeats: `tests:flaky-timing-1` → `tests:unrelated-process-wait-1`
- PR 174, `42c17ab6` → `3c93cdb0`, repeats: `architecture:duplicated-stream-1` → `architecture:duplicate-fixtures-1`
- PR 174, `42c17ab6` → `3c93cdb0`, repeats: `architecture:kind-branching-1` → `architecture:supervisor-kind-branching-1`
- PR 174, `d82dde5c` → `3c93cdb0`, repeats: `deslop:dangling-reference-1` → `deslop:bare-design-ref-1`
- PR 174, `42c17ab6` → `3c93cdb0`, repeats: `deslop:restating-comment-1` → `deslop:restating-comment-1`
- PR 174, `42c17ab6` → `3c93cdb0`, repeats: `deslop:unused-options-1` → `deslop:unused-option-1`
- PR 174, `d82dde5c` → `3c93cdb0`, repeats: `go:events-cursor-stuck-1` → `go:events-unbounded-read-1`
- PR 174, `d82dde5c` → `3c93cdb0`, repeats: `go:events-cursor-stuck-1` → `security:unbounded-read-1`
- PR 174, `d82dde5c` → `3c93cdb0`, repeats: `go:wide-provider-interface-1` → `go:wide-provider-interface-1`
- PR 174, `d82dde5c` → `3c93cdb0`, follows: `claims:stale-host-process-1` → `claims:overstated-claim-1`, evidence `4e125a7f`
- PR 174, `d82dde5c` → `3c93cdb0`, follows: `go:double-open-race-1` → `tests:flaky-sleep-1`, evidence `2d63b71a`
- PR 174, `42c17ab6` → `3c93cdb0`, follows: `go:shutdown-start-race-1` → `tests:unasserted-result-1`, evidence `656b13f7`
- PR 174, `d82dde5c` → `3c93cdb0`, follows: `architecture:state-strings-1` → `architecture:duplicated-state-mapping-1`, evidence `4c6f790e`
- PR 174, `42c17ab6` → `bfa141ed`, repeats: `claims:undisclosed-scope-1` → `claims:undisclosed-scope-1`
- PR 174, `3c93cdb0` → `bfa141ed`, repeats: `tests:flaky-sleep-1` → `tests:flaky-sleep-1`
- PR 174, `3c93cdb0` → `bfa141ed`, repeats: `tests:unrelated-process-wait-1` → `tests:absence-by-timeout-1`
- PR 174, `3c93cdb0` → `bfa141ed`, repeats: `architecture:duplicate-fixtures-1` → `tests:duplicate-fixtures-1`
- PR 174, `3c93cdb0` → `bfa141ed`, repeats: `architecture:supervisor-kind-branching-1` → `architecture:kind-branching-1`
- PR 174, `3c93cdb0` → `bfa141ed`, repeats: `architecture:duplicated-state-mapping-1` → `architecture:state-mapping-dup-1`
- PR 174, `3c93cdb0` → `bfa141ed`, repeats: `go:workspace-scan-under-lock-1` → `go:ignored-context-2`
- PR 174, `3c93cdb0` → `bfa141ed`, follows: `typescript:stop-noop-1` → `typescript:guard-mismatch-1`, evidence `1e017aa7`
- PR 174, `3c93cdb0` → `bfa141ed`, follows: `typescript:runner-narrowing-1` → `typescript:fixed-runner-1`, evidence `7b06593f`
- PR 174, `3c93cdb0` → `bfa141ed`, follows: `go:events-unbounded-read-1` → `claims:stale-comment-1`, evidence `a791eea5`
- PR 180, `2fbee4b3` → `e01808a3`, repeats: `architecture:module-cycle-1` → `architecture:dependency-cycle-1`
- PR 180, `2fbee4b3` → `e01808a3`, repeats: `architecture:duplicate-watch-1` → `architecture:duplicate-watch-1`
- PR 180, `2fbee4b3` → `e01808a3`, repeats: `go:wide-interface-1` → `go:wide-interface-1`
- PR 180, `2fbee4b3` → `e01808a3`, follows: `security:watch-loop-1` → `tests:pace-branches-1`, evidence `0e767cfb`
- PR 180, `2fbee4b3` → `e01808a3`, follows: `security:watch-loop-1` → `tests:untested-wiring-1`, evidence `0e767cfb`
- PR 180, `2fbee4b3` → `e01808a3`, follows: `typescript:watch-ends-silently-1` → `tests:watch-state-1`, evidence `bb91dc6e`
- PR 180, `2fbee4b3` → `e01808a3`, follows: `typescript:stale-overwrite-1` → `typescript:partial-loaded-1`, evidence `bb91dc6e`
- PR 180, `2fbee4b3` → `e01808a3`, follows: `typescript:watch-ends-silently-1` → `typescript:stale-offline-1`, evidence `bb91dc6e`
- PR 180, `2fbee4b3` → `e01808a3`, follows: `go:per-tick-dial-1` → `go:unbounded-call-1`, evidence `782cc6ce`
- PR 181, `c5663300` → `7a8c4342`, reverses: `claims:stale-comment-1` → `claims:stale-claim-1`, evidence `c19ba99a`
- PR 181, `c5663300` → `7a8c4342`, repeats: `architecture:runner-list-scattered-1` → `architecture:runner-set-duplicated-1`
- PR 181, `c5663300` → `7a8c4342`, repeats: `tests:vacuous-assert-1` → `tests:vacuous-assertion-1`
- PR 181, `c5663300` → `7a8c4342`, repeats: `typescript:runner-string-narrowing-1` → `architecture:runner-branching-1`
- PR 181, `c5663300` → `7a8c4342`, repeats: `typescript:runner-string-narrowing-1` → `typescript:runner-branch-1`
- PR 181, `c5663300` → `7a8c4342`, repeats: `typescript:runner-string-narrowing-1` → `typescript:runner-coercion-1`
- PR 181, `c5663300` → `7a8c4342`, follows: `deslop:readme-overload-1` → `claims:stale-doc-1`, evidence `7a8c4342`
- PR 181, `c5663300` → `7a8c4342`, follows: `architecture:prompt-rule-ui-only-1` → `tests:missing-switch-away-1`, evidence `73008ae1`
- PR 181, `c5663300` → `7a8c4342`, follows: `deslop:hint-restates-1` → `tests:tautological-hint-1`, evidence `56c0c508`
- PR 181, `c5663300` → `7a8c4342`, follows: `deslop:hint-restates-1` → `deslop:narrating-comment-1`, evidence `56c0c508`
- PR 181, `c5663300` → `7a8c4342`, follows: `deslop:hint-restates-1` → `deslop:vague-claim-1`, evidence `56c0c508`
- PR 181, `c5663300` → `7a8c4342`, follows: `typescript:shared-component-leak-1` → `tests:unguarded-loop-form-1`, evidence `56c0c508`
- PR 186, `0702ef01` → `a4b37e4f`, repeats: `architecture:layout-spread-1` → `architecture:duplicated-contract-1`
- PR 186, `0702ef01` → `a4b37e4f`, repeats: `go:error-classification-1` → `go:stderr-match-1`
- PR 186, `0702ef01` → `a4b37e4f`, repeats: `architecture:layout-spread-1` → `architecture:spec-layer-leak-1`
- PR 186, `0702ef01` → `a4b37e4f`, repeats: `architecture:owner-side-channel-1` → `architecture:ownership-coupling-1`
- PR 186, `0702ef01` → `a4b37e4f`, follows: `go:partial-failure-1` → `go:owner-record-1`, evidence `bdf82220`
- PR 186, `0702ef01` → `a4b37e4f`, follows: `go:swallowed-error-1` → `go:partial-prune-1`, evidence `bdf82220`
- PR 186, `0702ef01` → `a4b37e4f`, follows: `security:owner-takeover-1` → `security:advisory-ownership-1`, evidence `bdf82220`
- PR 186, `0702ef01` → `a4b37e4f`, follows: `tests:lock-untested-1` → `tests:flaky-wait-1`, evidence `bdf82220`
- PR 186, `0702ef01` → `a4b37e4f`, follows: `tests:prune-partial-failure-1` → `claims:undisclosed-scope-1`, evidence `a4b37e4f`
- PR 186, `0702ef01` → `a4b37e4f`, follows: `tests:prune-partial-failure-1` → `claims:stale-claim-1`, evidence `a4b37e4f`

## Unsure

These are counted as no match.

- PR 165, `9219c680`: `architecture:bulk-run-slot-1`
- PR 165, `9219c680`: `architecture:bulk-thunk-orchestration-1`
- PR 172, `b99b88ed`: `claims:stale-comment-1`
- PR 172, `b99b88ed`: `go:swallowed-error-1`
- PR 174, `42c17ab6`: `claims:stale-host-comment-1`
- PR 178, `44cdd545`: `claims:stale-comment-1`
- PR 180, `e01808a3`: `go:swallowed-error-1`

## Second match of PR 165

A second matcher, a separate agent, was given the rule, the findings of both
rounds with their decisions and suggestion summaries, and the repository's
history. It was not given the first result.

It agreed on **12 of the 13** later findings, on both the relation and the
earlier finding. The one difference is
`architecture:bulk-run-slot-1`: first matched as none (unsure), second as
`unfixed` of `architecture:bulk-run-global-state-1`. The counts above keep the
first result.
