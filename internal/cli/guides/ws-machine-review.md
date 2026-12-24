# ws machine review

```
ws machine review start [--profile <P>]... [--auto <P>]... [--model <M>] [--focus <TEXT>] [--base <B>] [--again] <PR-URL>
ws machine review wait [--timeout <DURATION>] <ID>
```

Gets a pull request reviewed for you: `start` begins an isolated review of
a pull request URL, and `wait` prints its report once it's finished. It is
`ws review start <PR-URL>` with the limits of an agent's commands: the URL
must be a pull request on a host in the config, and the review is always
isolated, so the pull request's own settings, hooks and permission rules
aren't loaded.

Use `ws machine review start` for a pull request URL. `ws review start` is
for work in your own repo.

The review is yours: it's removed with your workspace, `ws machine children`
lists it, and only you, or a workspace you started, can wait for it. A
reviewer agent can't start a review. Run the `wait_command` that `start`
prints, as a background command.

Output is always JSON; `--json` changes nothing. Errors are one JSON line
on stderr.

## Subcommands

- `start`: starts a review, or returns the newest isolated review you already
  started for the same pull request head whose agent is still working, or
  whose every profile has submitted, even if it is finished or removed. It
  then starts nothing, returns `"already": true`, and warns about any
  `--profile`, `--auto`, `--model`, `--focus` or `--base` it ignored.
  `--again` starts a new review. A review that isn't isolated, such as one
  from `ws review start --pr`, is never returned.
- `wait`: waits for a review you asked for, or one started by a workspace
  you started, then prints its report. `--timeout` defaults to 60m.

Neither command takes `--env`, `--requester`, `--name`, `--offline`, or
arguments after `--`. There is no `ws machine review` for a commit: only a
pull request URL.

## JSON output

`start` prints the review, and `wait` prints the report as `ws review report`
does.

```json
{"id": "review-buff-bear-42-3f2a9c1-d8efb24f", "already": false, "url": "https://github.com/bobcob7/buff-bear/pull/42", "repo": "github.com/bobcob7/buff-bear", "number": 42, "head": "3f2a9c1e…", "base": "main", "profiles": [{"name": "security", "model": "", "auto": false}], "wait_command": "ws machine review wait review-buff-bear-42-3f2a9c1-d8efb24f", "warnings": []}
```

## Exit codes

| Situation                                                        | Error code          | Exit |
| ---------------------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                                          | `outside_workspace` | 2    |
| A reviewer's workspace, or a bad argument or flag                | `usage`             | 2    |
| Not a pull request URL in an accepted form                       | `pr_url_invalid`    | 2    |
| The URL's host isn't in your config                              | `host_not_configured` | 3  |
| `wait`: no review by that ID                                     | `review_not_found`  | 3    |
| `wait`: a review you didn't ask for                              | `not_descendant`    | 4    |
| `wait`: still running after `--timeout`                          | `review_timeout`    | 1    |

## Examples

```console
$ ws machine review start --profile security https://github.com/bobcob7/buff-bear/pull/42
$ ws machine review wait review-buff-bear-42-3f2a9c1-d8efb24f
```
