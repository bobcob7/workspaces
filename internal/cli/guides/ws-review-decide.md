# ws review decide

```
ws review decide [--env <name>] [--json] (<id> | --repo <repo> --ref <sha>) <finding>... (--comment | --fix [--suggestion <n>] | --skip | --clear) [--note <text>]
```

Records what to do with findings of a review: post them as comments,
fix them (with one of their suggestions, if you name it), or skip them.
The decisions are kept with the review's submissions, so the requester, a
fix agent, and the desktop app all see them in `ws review report`.

Name the review by its workspace, or by `--repo` and `--ref`, as for
`ws review report`. Name each finding by its `<profile>:<id>` from the
report's `comments`. Superseded findings (`#<n>:<id>`) can't be decided.
Decisions belong to one commit: a review of a new commit starts
undecided. When a profile resubmits on the same commit, its new findings
start undecided too, and the earlier decisions are kept with the
superseded submission.

Setting a decision replaces any earlier one, `done` included. `--clear`
removes it. All the findings are checked before any is changed.

## Who decided

Each decision records `authority`, `person` or `agent`. A call is an
agent's when `WS_AGENT_WORKSPACE` or `CLAUDECODE` is set, or the working
directory is in a workspace with an agent session or whose session record
can't be read. A decision sent by
`--env` or the desktop app is a person's. A desktop app launched from a
Claude Code session, or with `CLAUDECODE` set, is recorded as `agent`.

- `by` is the agent's workspace id, or null.
- `authority_reason` says why the call counted as an agent's, or is null.
- A decision made before this was recorded has `authority` null: unknown.

An agent:

- must give `--note` with the reason for a `--skip`;
- can't replace or clear a person's decision, or one of unknown authority,
  which may be a person's (`person_only`): ask them;
- can't use `--env`.

An agent can replace or clear another agent's decision, decide an undecided
finding, and record `acted` on any decision.

An older `ws` that rewrites `decisions.json` drops `authority`, with `by`
and `authority_reason`, and the whole `superseded` map. The decisions it
leaves read as unknown, so an agent can't replace or clear them.

Nobody can `decide` inside a review workspace. A refusal of an agent says
why it counts as one.

## Flags

| Flag                  | Meaning                                                  |
| --------------------- | -------------------------------------------------------- |
| `--comment`           | Post the findings as review comments                     |
| `--fix`               | Have the findings fixed                                  |
| `--suggestion <n>`    | With `--fix`, the suggestion to apply, counting from 0   |
| `--skip`              | Leave the findings as they are                           |
| `--clear`             | Remove the findings' decisions                           |
| `--note <text>`       | A note kept with the decisions; not with `--clear`; an agent's `--skip` needs it |
| `--repo <repo>`       | The reviewed repo's id, with `--ref`                     |
| `--ref <sha>`         | The reviewed commit, all 40 characters, with `--repo`    |
| `--env <name>`        | Decide on that environment, by id only; for people and the desktop app; refused to agents and inside a workspace |
| `--json`              | Print the result as JSON                                 |

## JSON output

```json
{
  "repo": "github.com/bobcob7/buff-bear",
  "ref": "3f2a9c1e…",
  "decisions": {
    "security:dropped-context-1": {"decision": "fix", "suggestion": 0, "note": "",
      "at": "2026-10-26T18:30:00Z", "done": null,
      "authority": "agent", "by": "fix-login-d8efb24f",
      "authority_reason": "WS_AGENT_WORKSPACE is set"},
    "go:naked-return-2": null
  },
  "warnings": []
}
```

`decisions` has each finding named, with its decision, or null once
cleared.

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Not exactly one of `--comment`, `--fix`, `--skip`, `--clear`; `--suggestion` without `--fix` or past the finding's suggestions; `--note` with `--clear`; no finding | `usage` | 2 |
| An agent's `--skip` without a `--note`, or with a blank one; an agent using `--env`; `decide` inside a review workspace | `usage` | 2 |
| An agent replacing or clearing a person's decision, or one of unknown authority; `details.findings` lists those, and nothing changes | `person_only` | 4 |
| No such workspace, or it isn't a review            | `review_not_found`  | 3    |
| A finding isn't in the current report, or is superseded; `details.findings` lists them | `finding_not_found` | 3 |

## Examples

```console
$ ws review decide --json review-buff-bear-42-3f2a9c1-d8efb24f security:dropped-context-1 --fix --suggestion 0
$ ws review decide review-buff-bear-42-3f2a9c1-d8efb24f go:naked-return-2 tests:missing-case-1 --skip --note "covered in #43"
$ ws review decide --repo github.com/bobcob7/buff-bear --ref 3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90 go:naked-return-2 --clear
```
