# When is a finding a repeat?

A written rule for matching findings by hand. Two people who follow it should
get the same counts. It is used for:

- the baseline taken before history is delivered to reviewers (T5), and
- the meaning of `prior.relation` that reviewers are given (T10).

`ws` never matches findings by itself.

## What to compare

Compare findings of one pull request, across its rounds. A round is one
reviewed commit. Two runs on one commit are the same round.

For each finding from round 2 on, look at every finding of the earlier rounds,
**of any profile**, current or superseded. Write down at most one match: the
first relation in the table below that fits, against the most recent earlier
finding that fits it.

## Same concern

Two findings are the same concern when all three hold:

1. **Same place.** They point at the same function, type, setting or document
   section. Moved or renamed code is the same place. Line numbers don't matter.
   A finding about something missing is at the place where it should be.
2. **Same problem.** The same thing goes wrong, for the same reason. Compare
   what would break, not the wording.
3. **Same remedy would do.** A change that settles one also settles the other.

These don't decide it, either way:

- the finding's id, priority or category
- the profile that raised it
- the wording, or the suggested fixes

## Relations

Take the first that fits.

| Relation | Fits when |
|---|---|
| `reverses` | Same place, and doing what the later finding asks would undo what the earlier one asked for. It needs an earlier finding that asked for something. Disagreeing with a skip isn't a reversal. |
| `unfixed` | Same concern, the earlier one was decided "fix", and the problem is still there. |
| `repeats` | Same concern, in any other case: skipped, undecided, or decided "comment". |
| `follows` | Not the same concern, but the code it is about was added or changed because of the earlier finding. Needs evidence: a commit between the two rounds that touches that code and fits the earlier finding. |
| none | Anything else. |

When unsure between a relation and none, choose none, and count it as
**unsure**.

## Examples

Made up, to show the edges.

| Earlier | Later | Relation | Why |
|---|---|---|---|
| "`load` drops the error from `Close`", skipped | "`load` ignores a failed `Close`" | `repeats` | Same place, problem and remedy |
| "`load` drops the error from `Close`", skipped | "`save` drops the error from `Close`" | none | Another place |
| "No test for an empty list", decided "fix" | "The empty list is still untested" | `unfixed` | Decided "fix", still there |
| "Show the runner's name on the card" | "Remove the runner's name from the card" | `reverses` | Undoes what was asked for |
| "Add a retry", then a commit adds it | "The retry has no limit" | `follows` | New problem in the code that the fix added |
| "This function is too long" | "This function has a data race" | none | Same place, other problem |

## What to count

For each pull request with two rounds or more, and for each round from the
second:

| Count | Meaning |
|---|---|
| findings | Findings in the round's current submissions |
| repeats of a skip | `repeats`, and the earlier finding was skipped |
| other repeats | `repeats`, and it wasn't |
| unfixed | `unfixed` |
| reversals | `reverses` |
| follows | `follows` |
| late and low | From round 3 on: relation none, and priority below 4 |
| unsure | Couldn't tell |

Most stored findings have no decision, so a count of "repeats of a skip" is a
lower bound: a skip that was only mentioned in a pull request isn't stored.
Don't go and look it up, since pull request text stays out of this.

## Limits

- The rule needs judgment in "same problem". Have a second person match one
  pull request without seeing the first result, and report how often they
  agree.
- A `follows` depends on commits that may be gone. If the diff can't be read,
  count it as unsure.
