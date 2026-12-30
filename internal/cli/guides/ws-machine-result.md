# ws machine result

```
ws machine result <VERDICT> [--file <path> | --file -] [--data <path> | --data -]
ws machine result --schema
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

## Structured data

If your prompt says you have a result schema, print it with
`ws machine result --schema` (`{"schema": {...}}`, or `{"schema": null}`
when you have none; nothing is recorded). Write your data as JSON to a
file and give it with `--data <path>` (or `--data -` for stdin, when the
report is a file). It must match the schema; without a schema `--data`
only has to be valid JSON. The data is at most 256 KiB.

If the data is wrong, `ws` records **nothing** and exits 2 with
`result_invalid` and `details.errors`, a list of at most 20
`{"path": "/findings/0/line", "message": "..."}`; fix the data and run it
again. A child with a schema that gives no `--data` gets `result_invalid`
too. If the schema has a top-level `verdict` property, the data's
`verdict` must equal the verdict you pass, or it is `result_mismatch`.

The agent that waits on you sees the data as `result.data` (inline when it
is at most 16 KiB, else `null` with `result.data_file` the path).

Running `result` again replaces your verdict and report.

A passing verdict also finishes your `ws machine progress` steps (`done` becomes
`total`) when you declared a total; any other verdict leaves them as they were.

A loop run (a workspace `ws loop` started, not one of its children) can
record `BLOCKED` to ask a person for help: `--file` is required and holds
the question. Its outcome is `blocked`. Only a later `ws machine result`
clears it. The question (its first 32 KiB) is also listed in the person's
feed; a daemon that isn't running is started, and if it can't be, that is only a warning. Anywhere else `BLOCKED` is `result_invalid`.
This holds for both runners. A `ws` runner's loop run can also call
`record_result` with `BLOCKED`, the question as the report; that way never
starts a daemon, and gives up after 1 minute without one.

## Flags

| Flag            | Meaning                                       |
| --------------- | --------------------------------------------- |
| `--file <path>` | Copy this file as the report; 1 byte to 1 MiB |
| `--file -`      | Read the report from stdin                    |
| `--data <path>` | Structured result data (JSON), up to 256 KiB; it must match your schema |
| `--data -`      | Read the data from stdin                      |
| `--schema`      | Print your result schema as `{"schema": …}` or `null`; records nothing |

Output is always JSON; `--json` changes nothing.

## JSON output

```json
{"id": "t1-impl-d8efb24f", "root": "orch-1a2b3c4d", "role": "implementer",
 "result": {"verdict": "PASS", "outcome": "pass",
            "report": "/…/state/orch-1a2b3c4d/machine/t1-impl-d8efb24f/report.md",
            "recorded_at": "2026-11-06T18:04:05Z",
            "data": null, "data_file": null},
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
| A malformed verdict, one your role doesn't allow, a report that is empty, over 1 MiB, or unreadable, or data that is missing (with a schema), not JSON, or doesn't match the schema | `result_invalid` | 2 |
| Data whose `verdict` differs from the verdict, when the schema has a `verdict` property | `result_mismatch` | 2 |
| Data over 256 KiB | `message_too_large` | 2 |

## Examples

```console
$ ws machine result PASS --file .ws-out/report.md
$ printf 'Counted to 10\n' | ws machine result PASS --file -
$ ws machine result CHANGES_REQUESTED --file .ws-out/review.md
$ printf 'The build failed: see ../log.txt\n' | ws machine result FAIL --file -
$ ws machine result BLOCKED --file .ws-out/question.md
$ ws machine result --schema
$ ws machine result PASS --file .ws-out/report.md --data .ws-out/result.json
```
