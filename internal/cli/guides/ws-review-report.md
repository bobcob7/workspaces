# ws review report

```
ws review report [--format json|markdown|html] [--decided comment|fix|skip] [--env <name>] [--json] (<id> | --repo <repo> --ref <sha>)
```

Combines a review's stored submissions into one report. Name the review
by its workspace, or by `--repo` (`host/owner/name`) and `--ref` (the full
commit), which still works after the workspace is removed: submissions
outlive it.

Each profile's latest submission is current; a resubmission supersedes
the one before it. Findings are `<profile>:<id>`; a superseded
submission's are `#<n>:<id>`, under `superseded`.

## Flags

| Flag                | Meaning                                                          |
| ------------------- | ---------------------------------------------------------------- |
| `--format <f>`      | `json`, `markdown` (the default without `--json`), or `html`     |
| `--decided <d>`     | List only the findings decided `comment`, `fix`, or `skip`       |
| `--repo <repo>`     | The reviewed repo's id, with `--ref`                             |
| `--ref <sha>`       | The reviewed commit, all 40 characters, with `--repo`            |
| `--env <name>`      | Read the report from that environment, by id only (not with `--repo`/`--ref`); for people and the desktop app; refused inside a workspace |
| `--json`            | Print the report as JSON; the same as `--format json`            |

## JSON output

```json
{
  "repo": "github.com/bobcob7/buff-bear",
  "ref": "3f2a9c1e…",
  "review": {"version": 1, "repo": "github.com/bobcob7/buff-bear", "ref": "3f2a9c1e…", "profiles": [], "pr": null},
  "agent": {"workspace": "review-buff-bear-42-3f2a9c1-d8efb24f", "status": "idle"},
  "profiles": [
    {"name": "security", "model": "opus", "verdict": "request_changes",
     "severity": {"max": 9, "must_fix": 1, "should_fix": 0, "worth_fixing": 2, "optional": 0}, "missing": false, "draft": null,
     "withdrawn": [{"id": "lost-ctx-1", "priority": 6, "title": "The context is dropped."}],
     "lowered": [{"id": "slow-loop-1", "from": 7, "to": 3}], "withdrawn_omitted": 0, "lowered_omitted": 0},
    {"name": "go", "model": "", "verdict": null, "severity": null, "missing": true, "draft": null, "withdrawn": [], "lowered": [], "withdrawn_omitted": 0, "lowered_omitted": 0}
  ],
  "comments": [
    {"id": "security:dropped-context-1", "profile": "security", "priority": 9, "category": "correctness",
     "body": "…", "code": null, "anchors": [{"file": "client.go", "line": 3, "end_line": 5}],
     "suggestions": [{"summary": "…", "effort": "trivial", "scope": "line", "pros": [], "cons": [], "code": null}],
     "decision": {"decision": "fix", "suggestion": 0, "note": "", "at": "2026-10-26T18:30:00Z", "done": null},
     "prior": {"ref": "9219c68/security:dropped-context-1", "relation": "repeats", "why_now": "",
       "label": "reopens a skip from 9219c68", "unjustified": true,
       "decision": {"decision": "skip", "suggestion": null, "note": "by design", "at": "2026-10-25T10:00:00Z", "done": null,
         "authority": "agent", "by": "fix-login-3f2a9c1", "authority_reason": "CLAUDECODE is set"}}}
  ],
  "superseded": [],
  "warnings": []
}
```

- `review`: the record, or null once the workspace is removed. `agent`:
  the review agent's workspace and state (`working`, `starting`, `idle`,
  `stopped`, `unknown`), or null once it's removed.
- `profiles`: the record's, in order, then any other that submitted.
  `missing` means no submission yet; a finished review with missing
  profiles isn't an error. A missing profile's `draft` is the newest draft
  any run kept for it, `{"run", "path", "n", "at"}`, or null; it is always
  null for a profile that submitted.
- `priority` runs from 1 to 10: 9–10 must fix, 7–8 should fix, 4–6 worth
  fixing, 1–3 optional.
- `decision`: what `ws review decide` chose for the finding, or
  null when it's undecided. `suggestion` is the chosen suggestion's index,
  or null. `done` is null until `ws review acted` records the action:
  `{"commented": "<url>", "at": …}` or `{"fix_sent": "<agent>", "at": …}`.
  Superseded findings have no decision.
- `prior`: the earlier finding of the pull request this one relates to,
  as recorded at the final submit, or null. `relation` is `repeats`, `unfixed`,
  `reverses`, or `follows`; `decision` is the earlier finding's decision
  as it was then. `label` says it in a few words, and `unjustified` is
  true when it reverses, or reopens a skip, without a `why_now`.
  Superseded findings have none.
- `withdrawn` and `lowered`: findings of the run's first draft that the
  final review dropped, or gave a lower priority. A draft finding is matched
  to a final one with the same body and anchors, else to one with the same id
  and an anchor in the same file; an unmatched one is withdrawn. `lowered`
  names the final review's id. Both are empty without a draft, and hold at
  most 50 entries each; `withdrawn_omitted` and `lowered_omitted` count the
  rest.
- Markdown ends with an `Earlier findings` section when there is something
  to say: each labelled finding, with `no reason given` when unjustified,
  and each withdrawn or lowered one. HTML has no such section.
- With `--decided`, `comments` lists only the findings decided that way,
  and `superseded` is empty; `profiles` is unchanged. **To fix a review's
  findings**, read `--decided fix --json`: each finding, its chosen
  suggestion, and the note.

## Exit codes

| Situation                                          | Error code         | Exit |
| -------------------------------------------------- | ------------------ | ---- |
| Both or neither of a workspace and `--repo`/`--ref`, a short `--ref`, or an unknown `--format` or `--decided` | `usage` | 2 |
| No such review workspace or kept review            | `review_not_found` | 3    |

## Examples

```console
$ ws review report --json review-buff-bear-42-3f2a9c1-d8efb24f
$ ws review report --json --repo github.com/bobcob7/buff-bear --ref 3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90
$ ws review report --json --decided fix review-buff-bear-42-3f2a9c1-d8efb24f
$ ws review report --format html review-buff-bear-42-3f2a9c1-d8efb24f > report.html
```
