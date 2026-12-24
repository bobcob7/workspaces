# ws machine review start

```
ws machine review start [--profile <P>]... [--auto <P>]... [--model <M>] [--focus <TEXT>] [--base <B>] [--again] <PR-URL>
```

Starts an isolated review of a pull request URL. Use this command for a pull
request URL; `ws review start` is for work in your own repo. The review is owned by your workspace: it's removed
with yours, and `ws machine children` lists it.

The URL is `https://HOST/OWNER/REPO/pull/N` for GitHub, or
`https://HOST/OWNER/REPO/pulls/N` for Forgejo, on a host in the config. Any
other URL, or a repo spec, is refused with `pr_url_invalid`. A Forgejo URL
reviews the pull request against the default branch unless `--base` names
one.

If you already started an isolated review of this head of the pull request,
and its agent is still working or every one of its profiles has submitted,
the command returns the newest such review with `"already": true` and starts
nothing, even if it is finished or removed. A warning names any `--profile`,
`--auto`, `--model`, `--focus` or `--base` that this ignored. `--again`
starts a new review.

Run `wait_command` from the output, as a background command, to get the
report.

`--model` sets the model of the review's claude. `--focus` tells the reviewers
what to look at most. `--profile` and `--auto` choose review profiles, as
`ws review start` does. A `NAME:MODEL` model has the same limits as
`--model`.

Output is always JSON; `--json` changes nothing.

## JSON output

```json
{"id": "review-buff-bear-42-3f2a9c1-d8efb24f", "already": false, "url": "https://github.com/bobcob7/buff-bear/pull/42", "repo": "github.com/bobcob7/buff-bear", "number": 42, "head": "3f2a9c1e…", "base": "main", "profiles": [{"name": "security", "model": "", "auto": false}], "wait_command": "ws machine review wait review-buff-bear-42-3f2a9c1-d8efb24f", "warnings": []}
```

## Exit codes

| Situation                                                        | Error code          | Exit |
| ---------------------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                                          | `outside_workspace` | 2    |
| A reviewer's workspace, an argument after `--`, a bad `--model` or `--focus`, or `--base` with a GitHub URL | `usage` | 2 |
| Not a pull request URL                                           | `pr_url_invalid`    | 2    |
| The URL's host isn't in your config                              | `host_not_configured` | 3  |
| The profile named by `--profile` or `--auto` doesn't exist      | `profile_unknown`   | 2    |

## Examples

```console
$ ws machine review start https://github.com/bobcob7/buff-bear/pull/42
$ ws machine review start --profile security --focus "the token handling" https://git.example.org/bobcob7/buff-bear/pulls/7 --base release
$ ws machine review start --again https://github.com/bobcob7/buff-bear/pull/42
```
