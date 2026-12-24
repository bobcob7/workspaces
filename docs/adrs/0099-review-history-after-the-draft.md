# 0099. Reviewers see a pull request's earlier findings after they draft, decisions record their authority, and a finding can name the one it relates to

- Status: Proposed
- Date: 2026-12-24

## Context

### Problem

Each round of `ws review` starts from zero, so reviewers raise points that
were already settled. How does a reviewer learn what was raised and decided
before, without losing its independent judgment, and without a skip hiding a
real defect?

### What a solution needs

1. **An independent first judgment.** A profile judges before it sees another
   round's framing ([0038](0038-review-fans-out-to-profile-subagents.md)).
2. **Nothing suppressed.** A skip never blocks a finding or a report.
3. **Explicit reopening.** A person can see which findings reopen a settled
   point, who settled it, and why it is back.
4. **Safe to show.** Earlier findings and notes are model output, and may
   derive from a diff that someone else wrote.
5. **Works with what is out there**: stored reviews, older `ws`, and older
   environments.

### Relevant facts

- Findings and decisions are stored per commit and outlive the review
  workspace. Run records carry the pull request's number
  ([0040](0040-review-decisions-kept-with-findings.md),
  [0045](0045-finished-reviews-are-removed.md)).
- Nine of this repo's 17 reviewed pull requests were reviewed at more than one
  head.[^stored]
- The largest, with 4 heads, has 80 findings and 41,727 bytes of bodies. Its
  largest profile has 8,279 bytes.[^stored]
- Claude Code gives an agent up to 30,000 characters of a command's output, and
  a 2 KB preview of anything longer.[^limit]
- An environment refuses an operation's argument that it doesn't
  know.[^strict]
- Claude Code sets `CLAUDECODE=1` in the shells it starts.[^claudecode]

## Decision

We will show a reviewer the pull request's history after it has submitted a
draft.

1. **Draft first.** `ws review submit --draft` checks and keeps a draft, then
   prints the history. The final submit needs a draft from the same run. When
   there is no history to show, `--draft` stores the review as final.
2. **Bounded, fenced history.** A reviewer gets its own profile's findings in
   full, and one line for each finding of another profile that was skipped.
   The text is sanitised, redacted, fenced, and labelled as data. It is at most
   24 KiB, and less when the rest of the output needs the room. The text says
   what was left out.
3. **Authority on decisions.** A decision records `authority`, `person` or
   `agent`, the agent's workspace, and `authority_reason`, why the call
   counted as an agent's. A refusal of an agent says the same. An agent must give a reason to skip. It
   can't replace or clear a person's decision, or one of unknown authority,
   which may be a person's. Nobody can decide from inside a review
   workspace.
4. **`prior` on a finding.** A finding can name an earlier one, how it relates
   to it, and why it is raised now. The report labels it. Reopening a skip
   without a reason is flagged, never rejected.
5. **Decisions are archived, not deleted**, when a profile is resubmitted on
   the same commit. This amends
   [0040](0040-review-decisions-kept-with-findings.md).
6. **No protocol change.** An environment records a decision that its
   controller sends as a person's.

Text from the pull request itself, its body and comments, is never part of the
history.

### Departures from the spec

The parent agent that ran the build confirmed or decided these rules on
2026-12-24. The person who owns the spec has not.

- **Who is a person.** The spec says "desktop, or CLI outside a workspace".
  Instead, a call is an agent's when `WS_AGENT_WORKSPACE` or `CLAUDECODE` is
  set, or the working directory is in a workspace with an agent session or
  with a session record that can't be read. Everyone else is a person. The spec's rule would record an agent that ran
  `cd /` as a person, and a person in `ws shell` as an agent.
- **Unknown authority.** The parent agent decided on 2026-12-24, not the
  person who owns the spec, that an agent can't replace or clear a decision of
  unknown authority. This replaces the earlier rule that it may.
- **When a draft is needed.** The spec says "the final submit requires a
  draft". Instead, it does only when there is history to show.

### Why this option

1. **Independence:** the draft is written before the history is printed, and is
   kept. A finding that a reviewer then drops is shown in the report. It is
   weak against a reviewer that reads the review store itself.
2. **Nothing suppressed:** `ws` filters no findings, and a skip changes no
   verdict.
3. **Explicit reopening:** the label and the earlier decision sit next to the
   reviewer's reason. It misses links that a reviewer doesn't make.
4. **Safe to show:** it reuses the fencing and redaction that the Ask bundle
   already has. Fencing lowers the risk of a planted instruction, and doesn't
   remove it.
5. **Compatibility:** the stored files only gain fields, and older versions
   ignore the new files. An older `ws` that rewrites `decisions.json` drops
   `authority`, with `by` and `authority_reason`, and the whole `superseded`
   map. The decisions it leaves are then protected from agents.

The authority rule guards against mistakes. It isn't a security boundary: a
local process can unset the variables it reads.

## Alternatives

| Option | Why not |
|---|---|
| Tell reviewers to run `ws review list` and `report` | Unbounded, unfenced, optional, and read before judging |
| Let the requester write the history in the focus | The author under review would frame it |
| Put a history file in the workspace at the start | Reading it second is only an instruction |
| Run a reconciler agent after the reviewers | The most independent, but one more agent in every round |
| Have `ws` filter repeats | Unreliable, and can hide a real defect |
| Require a draft every time | Every first round would submit its document twice for nothing |
| Send the authority over the protocol | Older environments refuse the argument, and only a person can make the call |

## Consequences

- A reviewer with history makes at least two submits, and reads up to 24 KiB
  more.
- History is per machine ([0080](0080-reviews-and-loops-on-environments.md)), and needs
  a review started with a pull request number.
- A person who types a decision inside Claude Code is recorded as an agent.
  So is a desktop app launched from a Claude Code session, or with
  `CLAUDECODE` set.
- The store keeps enough to count repeats, reversals and contested skips later.
  Nothing counts them yet.

[^stored]: Measured on 2026-12-24 from this repo's stored reviews, 34 runs from
    2026-12-02 to 2026-12-24, with `ws review list` and `ws review report`.
[^limit]: Measured with Claude Code 2.1.357: 30,000 characters arrive whole and
    30,001 don't. The documented default of `BASH_MAX_OUTPUT_LENGTH` is 30,000.
    Claude Code docs, "Environment variables."
    <https://code.claude.com/docs/en/env-vars> (accessed 2026-12-24).
[^strict]: `decodeStrict` in `internal/envproto/ops.go`. Tested with
    `review.decide` and a `by` argument: `unknown field "by"`.
[^claudecode]: Claude Code docs, "Environment variables," as above. It also says
    that IDE extensions set it in integrated terminals.
