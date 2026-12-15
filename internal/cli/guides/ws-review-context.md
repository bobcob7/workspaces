# ws review context

```
ws review context --repo <repo> --pr <n> --out <dir> [--head <sha>] [--finding <id>]... [--forge-json <file>] [--json]
```

Writes a pull request's context bundle into `<dir>`: `trusted.md`, what ws
knows (the repo, the head commit, the review findings and their decisions),
and `untrusted.md`, what other people wrote (the description, comments,
reviews, review threads, commit messages, the diff), sanitised, redacted,
size-capped and fenced so a model can quote it without taking it for
instructions. `ws claude --context <dir>` copies both into a new workspace.

The forge data comes from one read-only `gh api graphql` call (20 s limit,
output capped at 8 MiB), and only for `github.com`. The diff comes from the
repo cache with `git diff` (10 s limit). A failure of either is not an
error: the bundle says what is missing, and `forge` is `unavailable` (or
`unsupported` for another host). Both files are written with mode 0600; `<dir>`
is created with mode 0700 if missing.

## Flags

| Flag                | Meaning                                                              |
| ------------------- | -------------------------------------------------------------------- |
| `--repo <repo>`     | The repo's id, `host/owner/name`                                     |
| `--pr <n>`          | The pull request's number                                            |
| `--out <dir>`       | The directory to write both files in                                 |
| `--head <sha>`      | The head commit, all 40 hex digits; default: the pull request's      |
| `--finding <id>`    | A finding the question is about; repeatable                          |
| `--forge-json <f>`  | Hidden, for tests: read the GraphQL answer from this file, not gh    |
| `--json`            | Print the result as JSON; without it, print the two paths            |

## JSON output

```json
{
  "dir": "/tmp/ctx",
  "trusted_path": "/tmp/ctx/trusted.md",
  "untrusted_path": "/tmp/ctx/untrusted.md",
  "trusted": "# Pull request bobcob7/buff-bear#42\n…",
  "head": "3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90",
  "forge": "ok",
  "bytes": {"trusted": 1200, "untrusted": 48000},
  "left_out": [],
  "redactions": 0,
  "warnings": []
}
```

- `forge`: `ok`, `unavailable` (the reason is in `warnings`) or `unsupported`.
- `left_out`: what the size limits cut. `redactions`: how many secrets were
  replaced by `[redacted:<kind>]`.

## Exit codes

| Situation                                                        | Error code | Exit |
| ---------------------------------------------------------------- | ---------- | ---- |
| A bad `--repo`, `--pr` or `--head`, no `--out`, or no head commit | `usage`    | 2    |

An unwritable `<dir>` or an unreadable review store fails the command.

## Examples

```console
$ ws review context --json --repo github.com/bobcob7/buff-bear --pr 42 --out /tmp/ctx
$ ws review context --repo github.com/bobcob7/buff-bear --pr 42 --head 3f2a9c1e4b5d6f7a8b9c0d1e2f3a4b5c6d7e8f90 --out /tmp/ctx --finding go:3
```
