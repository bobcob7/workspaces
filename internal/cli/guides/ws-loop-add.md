# ws loop add

```
ws loop add [--json] [--env <NAME>] [--yes] --every <PERIOD> --prompt <TEXT> [--title <TITLE>] [--keep <N>] [--runner claude|ws] [--endpoint <name>] [--model <M>] [--permission-mode <P>] [--paused] [--hidden[=BOOL] | --show] [--script <TEXT>] [--script-timeout <DUR>] [--var <KEY>=<VALUE>]... <NAME> [<SPEC>...]
```

`--env <NAME>` adds the loop on that environment (`ws env list`); it runs there, ticked by that environment's agent. With a `--script` or `--permission-mode bypassPermissions` it runs code on that machine as its agent's user, so it needs `--yes`. Locally `--yes` does nothing.

Adds a loop. Its first run starts one period after it's added; `ws loop run`
starts one at once. Specs are checked now and resolved at each run, so a run
fetches its repos as `ws claude` does. Without specs, each run gets an empty
workspace.

`ws loop add` is for people and the desktop app. Agents don't run it.

## Flags

- `--title <TITLE>`: a display name, such as `"Nightly deps bump"`, up to 80
  characters, with no control characters such as newlines. It is trimmed of
  spaces, and `<NAME>` stays the loop's ID. Unset, the name is shown.
- `--every <PERIOD>`: required. Whole minutes from `5m` to `168h`, as a Go
  duration: `15m`, `1h30m`, `24h`.
- `--prompt <TEXT>`: required. The prompt each run starts with.
- `--keep <N>`: how many runs' workspaces to keep, 1 to 50. Default 5.
- `--runner claude|ws`: what runs each run: Claude Code (the default) or
  `ws`'s own runner. A loop can't run `claude-headless` (`loop_invalid`;
  that runner is for `ws machine spawn` and `ws claude`). With `ws`, `--model` is a model alias or id from
  config.toml, and `--permission-mode` isn't allowed.
- `--endpoint <name>`: with `--runner ws`, another endpoint from config.toml.
- `--model <M>`: passed to `claude --model`, or for `--runner ws` the model
  alias or id.
- `--permission-mode <P>`: passed to `claude --permission-mode`.
- `--paused`: add the loop paused. Its `next_run_at` is then `null`.
- `--hidden[=BOOL]`: start each run's workspace hidden; blocked runs are shown
  anyway. The default is `true`.
- `--show`: start each run's workspace visible; the same as `--hidden=false`.
  Give `--hidden` or `--show`, not both.
- `--script <TEXT>`: a shell script that must exit 0 for a run to start. It
  runs with `/bin/sh -c`, from your home directory, and its stdout and stderr
  can be used in the prompt. Blank is no script.
- `--script-timeout <DUR>`: how long the script may run: whole seconds from
  `1s` to `10m`, as a Go duration. Default `1m`. Only with `--script`.
- `--var <KEY>=<VALUE>`: a value for the prompt (`{{.Vars.KEY}}`) and for the
  script (`$WS_LOOP_VAR_KEY`). Repeat for more, up to 32. `KEY` is
  `[A-Za-z_][A-Za-z0-9_]*`, at most 64 bytes. `VALUE` is at most 4096 bytes
  and may be empty or contain `=`.

## Prompt templates

The prompt is a Go `text/template`. These values are available:

| Value | What it is |
| ----- | ---------- |
| `{{.Name}}` | The loop's name |
| `{{.Title}}` | The loop's title, or its name when it has none |
| `{{.Vars.KEY}}` | The value of `--var KEY=…` |
| `{{.Stdout}}` | The script's stdout; only with `--script` |
| `{{.Stderr}}` | The script's stderr; only with `--script` |

A missing value is an error. `add` refuses `{{.Stdout}}` without `--script`,
and `{{.Vars.X}}` without `--var X=…`. Write a literal `{{` as `{{"{{"}}`.

The prompt is checked when the loop is added, so a bad template is refused
now, not at the first run. To change a loop later, use `ws loop edit`.

## Ending a run, and asking for help

A run's agent should end by recording a verdict with `ws machine result`,
so the run's history says how it went:

- `ws machine result PASS --file .ws-out/report.md` when it did its job, or
  `FAIL` when it couldn't.
- To ask a person, write the question to a file and run
  `ws machine result BLOCKED --file .ws-out/question.md`, then stop. The run
  is shown in the Agents list, even when its loop hides runs, and the
  app notifies once. The question is also listed in the Inbox
  (`ws message feed`), as an item that closes when read; the answer still goes
  in the conversation. When the person answers in the conversation, the
  agent carries on and records `PASS`, `FAIL` or `BLOCKED` again; until
  it does, the run stays blocked.
- `BLOCKED` works the same way on both runners, but a `ws` runner run ends when
  it records it: it has no conversation to answer in, and the run stays
  blocked. Its agent can also call `record_result` with `BLOCKED` and the
  question as the report.

A run that goes idle without recording a verdict needs attention: it is
shown and notified the same way. End the prompt with the verdict step,
for example:

> When you're done, write a short report to .ws-out/report.md and run
> `ws machine result PASS --file .ws-out/report.md`, or `FAIL` if you
> couldn't finish. If you need a decision from a person, write your
> question to .ws-out/question.md, run
> `ws machine result BLOCKED --file .ws-out/question.md`, and stop.

Runs start hidden unless the loop was added with `--show`; see `--hidden`.

## JSON output

```json
{"name": "deps-bump", "title": "Dependency bump", "every": "24h", "prompt": "Update the Go and npm dependencies, run the tests, and open a PR", "specs": ["buff-bear"], "model": null, "permission_mode": "acceptEdits", "keep": 5, "paused": false, "hidden": true, "runner": "claude", "endpoint": null, "created_at": "2026-11-05T18:00:00Z", "next_run_at": "2026-11-06T18:00:00Z", "last_run": null, "script": "gh issue list --label needs-triage --json number | grep .", "script_timeout": "2m", "vars": {"REPO": "buff-bear"}, "last_gate": null, "warnings": []}
```

`model` and `permission_mode` are `null` when not set, and `last_run` is
`null` before the first run. `runner` is `claude` or `ws`, and `endpoint` is
`null` unless a `ws` loop names one. `hidden` is `true` when each run's workspace
starts hidden, the default, and `false` for a loop added with `--show`.

## Exit codes

| Situation                                       | Error code       | Exit |
| ----------------------------------------------- | ---------------- | ---- |
| Missing `--every` or `--prompt`, or a flag error | `usage`         | 2    |
| Bad name, title, period, prompt, `--keep`, `--script-timeout`, `--var`, or `--runner`; a prompt template that doesn't parse or uses a missing value; `--permission-mode` with `--runner ws`, `--endpoint` with `claude`, or an endpoint or `--model` alias that isn't in config.toml | `loop_invalid` | 2 |
| `--script-timeout` without `--script`           | `usage`          | 2    |
| A spec that can't be parsed                     | `spec_invalid`   | 2    |
| A loop with that name already exists            | `loop_exists`    | 4    |

## Examples

```console
$ ws loop add deps-bump --every 24h --permission-mode acceptEdits \
    --prompt "Update the Go and npm dependencies, run the tests, and open a PR" buff-bear
$ ws loop add deps-bump --title "Dependency bump" --every 24h --prompt "Update the Go and npm dependencies"
$ ws loop add deploy-watch --every 15m --keep 2 --prompt "Check the status page and summarize anything new"
$ ws loop add --paused triage --every 1h --prompt "Triage new issues" buff-bear
$ ws loop add triage --every 1h --var REPO=buff-bear \
    --script 'gh issue list --repo "$WS_LOOP_VAR_REPO" --label needs-triage --json number --jq ".[].number" | grep .' \
    --prompt "Triage these issues in {{.Vars.REPO}}: {{.Stdout}}"
```
