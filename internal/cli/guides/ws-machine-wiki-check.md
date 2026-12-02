# ws machine wiki check

```
ws machine wiki check [--scope <s>]... [--fix-ids]
```

Checks the links and ids of the pages you can read: broken links, links that can't
be resolved because their scope is unavailable, orphan pages (no links in), and
provisional pages, which have no stored id yet. `--fix-ids` writes ids for the
provisional pages of the scopes checked, and lists them in `fixed_ids`. Without it,
`fixed_ids` is empty. An `index` page is never an orphan.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--scope <s>`     | only check this scope; repeat for several |
| `--fix-ids`       | write ids for provisional pages |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"broken": [{"page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "local", "path": "runbooks/deploy",
   "ref": "@wiki:local/runbooks/deploy", "title": "Deploy runbook", "tags": [], "updated_at": "2026-12-01T10:05:00Z",
   "etag": "sha256:9e2a…", "size": 1902, "stale": false},
   "text": "[[nope]]", "line": 4, "reason": "not_found"}],
 "unresolved": [],
 "orphans": [],
 "provisional": [],
 "fixed_ids": [],
 "warnings": []}
```

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments                                       | `usage`             | 2    |
| A bad scope                                                  | `wiki_invalid`      | 2    |
| Another project, or a repo outside your workspace            | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki check
ws machine wiki check --scope local --fix-ids
```
