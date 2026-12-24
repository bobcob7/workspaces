# ws machine review wait

```
ws machine review wait [--timeout <DURATION>] <ID>
```

Waits for a review, from `ws machine review start`, until it's finished, then
prints its report. Only a review you asked for, or one that a workspace you
started asked for, can be waited for; others are `not_descendant`.

`--timeout` defaults to 60m, such as `90m`. A review still running when it
expires is `review_timeout`: run the command again to keep waiting.

Run it as a background command, not in the foreground: a review can take a
long while. Its `wait_command` is this command with the review's ID.

Output is always JSON; `--json` changes nothing. Errors are one JSON line on
stderr.

## JSON output

The report is printed as `ws review wait --json` prints it.

```json
{"repo": "github.com/bobcob7/buff-bear", "ref": "3f2a9c1e…", "review": {"...": "the record"},
 "agent": {"workspace": "review-buff-bear-42-3f2a9c1-d8efb24f", "status": "idle"},
 "profiles": [], "comments": [], "superseded": [], "warnings": []}
```

## Exit codes

| Situation                                                        | Error code          | Exit |
| ---------------------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                                          | `outside_workspace` | 2    |
| A bad `--timeout`, or wrong arguments or flags                   | `usage`             | 2    |
| No review by that ID                                             | `review_not_found`  | 3    |
| A review you didn't ask for                                      | `not_descendant`    | 4    |
| Still running after `--timeout`                                  | `review_timeout`    | 1    |

## Examples

```console
$ ws machine review wait review-buff-bear-42-3f2a9c1-d8efb24f
$ ws machine review wait --timeout 90m review-buff-bear-42-3f2a9c1-d8efb24f
```
