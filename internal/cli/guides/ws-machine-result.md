# ws machine result

```
ws machine result <VERDICT> [--file <path> | --file -]
```

Records your own verdict, and a report, for the agent that started you.
It waits on you with `ws machine wait`, which returns your verdict and the
report's path. Run it as your **last** step, after your work is pushed.

The verdict is letters, digits, and `_`, and is stored in upper case. If
you were started with a role, it must be one of the role's verdicts; your
prompt says which. Otherwise use `PASS` or `FAIL`, or `APPROVED` or
`CHANGES_REQUESTED` for a review; any other verdict counts as a failure.

The report is free-form Markdown; one line is fine. Give it with `--file`,
never as an argument: `ws machine result PASS "done"` is a `usage` error.
Without `--file` no report is recorded, and `ws machine wait` shows
`report: null`, so always give one. It is copied, so it's kept after your
workspace is removed. Write it in `.ws-out/` in your workspace, such as `.ws-out/report.md` (`mkdir -p .ws-out` first); ws keeps that directory out of git.
Or pass it on stdin with `--file -`.

Running `result` again replaces your verdict and report.

A passing verdict also finishes your `ws machine progress` steps (`done` becomes
`total`) when you declared a total; any other verdict leaves them as they were.

A loop run (a workspace `ws loop` started, not one of its children) can
record `BLOCKED` to ask a person for help: `--file` is required and holds
the question. Its outcome is `blocked`. Only a later `ws machine result`
clears it. Anywhere else `BLOCKED` is `result_invalid`.

## Flags

| Flag            | Meaning                                       |
| --------------- | --------------------------------------------- |
| `--file <path>` | Copy this file as the report; 1 byte to 1 MiB |
| `--file -`      | Read the report from stdin                    |

Output is always JSON; `--json` changes nothing.

## JSON output

```json
{"id": "t1-impl-d8efb24f", "root": "orch-1a2b3c4d", "role": "implementer",
 "result": {"verdict": "PASS", "outcome": "pass",
            "report": "/…/state/orch-1a2b3c4d/machine/t1-impl-d8efb24f/report.md",
            "recorded_at": "2026-11-06T18:04:05Z"},
 "warnings": []}
```

`id` is your workspace, `root` the top of your tree, under which the
result is kept, and `role` your role or `null`. `outcome` is `pass` or
`fail`, or `blocked` for a loop run's `BLOCKED`.

## Exit codes

| Situation                                                   | Error code          | Exit |
| ----------------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                                     | `outside_workspace` | 2    |
| Not exactly one verdict, such as the report given as an argument | `usage`        | 2    |
| A malformed verdict, one your role doesn't allow, or a report that is empty, over 1 MiB, or unreadable | `result_invalid` | 2 |

## Examples

```console
$ ws machine result PASS --file .ws-out/report.md
$ printf 'Counted to 10\n' | ws machine result PASS --file -
$ ws machine result CHANGES_REQUESTED --file .ws-out/review.md
$ printf 'The build failed: see ../log.txt\n' | ws machine result FAIL --file -
$ ws machine result BLOCKED --file .ws-out/question.md
```
