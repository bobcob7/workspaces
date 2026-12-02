# ws machine wiki graph

```
ws machine wiki graph [--scope <s>]... [--root <REF>] [--depth <1-3>] [--limit <n>]
```

Shows the pages you can read and the links between them, as nodes and counted edges.
A broken link's missing target is a node with `missing` set. With `--root`, only the
pages within `--depth` links of that page, in either direction, are shown. `--limit`
keeps the most-linked nodes when there are more; `truncated` is `true` then.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--scope <s>`     | only pages of this scope; repeat for several |
| `--root <REF>`    | only pages within `--depth` links of this page |
| `--depth <1-3>`   | how many links from `--root` to follow; default 1 |
| `--limit <n>`     | how many nodes to show, from 1 to 2000; default 2000 |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"nodes": [{"id": "wp-3f9a0c1d2e4b", "scope": "local", "path": "runbooks/deploy", "title": "Deploy runbook",
   "tags": ["ops"], "degree": 3, "missing": false}],
 "edges": [{"from": "wp-3f9a0c1d2e4b", "to": "wp-0a1b2c3d4e5f", "kind": "wikilink", "count": 1}],
 "truncated": false,
 "warnings": []}
```

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments, or a depth or limit out of range     | `usage`             | 2    |
| A bad scope or ref                                           | `wiki_invalid`      | 2    |
| `--root` names no page                                       | `wiki_unknown`      | 3    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki graph --root @wiki:project:infra/runbooks/deploy --depth 2
ws machine wiki graph --scope local --limit 100
```
