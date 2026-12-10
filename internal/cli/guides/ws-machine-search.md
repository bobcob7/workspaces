# ws machine search

```
ws machine search [--child <WORKSPACE>]... [--kinds <k,k>] [--limit <n>] <REGEXP>
```

Searches the transcripts of your workspace and its descendants, removed
ones included, for events whose text matches `REGEXP` (a Go regular
expression). It prints the matching events in workspace order (yours
first), oldest first within each workspace. The searched transcript is the
`ws` runner or headless log of each workspace; a `--bg` child has none.

## When to use it

- To find where a child said or did something, without reading its whole
  log with `ws machine logs`. Then read on from that event with
  `ws machine logs --since <seq - 1> <WORKSPACE>`.
- To check whether a child hit an error before you `ws machine wait` on it.

## Flags

| Flag | Meaning |
| --- | --- |
| `--child <WORKSPACE>` | Search only this descendant's transcript; repeatable. The workspace is named as `ws machine logs` names one, and must be one of your descendants, else `not_descendant` |
| `--kinds a,b` | Only events of these kinds, as `ws machine logs --kinds` |
| `--limit <n>` | At most `n` hits, from 1 to 500; default `50` |

Output is always JSON; `--json` changes nothing.

## What matches

`REGEXP` is matched against the text of each event's payload: every string
in it, nested ones included. The envelope fields `v`, `seq`, `time`,
`step` and `kind` never match, so searching for a kind name finds nothing
unless some payload text says it too. A `snippet` is up to 160 characters
around the first match in the event.

## Limits

- A search reads at most 256 MiB of transcripts per call. When it stops
  there, `more` is `true` and `warnings` says so: narrow the search with
  `--child` or `--kinds`.
- A transcript line longer than 64 KiB is skipped with a warning, as is a
  line that isn't JSON. The rest of the transcript is still searched.
- `more` is also `true` when there are matches past `--limit`.

## JSON output

```json
{
  "hits": [
    {"id": "fix-login-d8efb24f", "seq": 41, "time": "2026-11-13T17:46:09Z", "kind": "response", "snippet": "…the v2 endpoint, not the v1 one…"}
  ],
  "more": false,
  "warnings": []
}
```

- `hits`: each matching event. `id` is the workspace whose transcript holds
  it, `seq` its sequence number (pass it to `ws machine logs --since`), and
  `kind` its kind. `hits` is `[]` when nothing matches.
- `more`: `true` when matches were left out, by `--limit` or the byte budget.
- `warnings`: lines skipped or reads cut short.

## Exit codes

| Situation | Error code | Exit |
| --- | --- | --- |
| Run outside a workspace | `outside_workspace` | 2 |
| `REGEXP` doesn't compile, `--limit` outside 1 to 500, or `--kinds` has an empty kind | `usage` | 2 |
| `--child` names a workspace that isn't known | `workspace_not_found` | 3 |
| `--child` names a workspace you didn't start, or one that isn't yours | `not_descendant` | 4 |

## Examples

```console
$ ws machine search 'needs input|blocked' --limit 10
$ ws machine search --child fix-login-d8efb24f --kinds response 'v2 endpoint'
$ ws machine search --kinds tool_result 'exit code [1-9]'
```
