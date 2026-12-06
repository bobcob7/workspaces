# ws machine wiki get

```
ws machine wiki get <REF> [--body] [--out <dir>]
```

Copies a page into your workspace and prints where the copy is. The copy goes
to `<workspace>/.ws-wiki/<scope>/<path>.md` (git-excluded), or to `<dir>/<last path segment>.md`
with `--out`. A repo page is not copied: `file` is its own file in the repo's
`docs/wiki`. `get` does not change the page, but `get` records that your conversation read the page.

`--body` puts the page's body in `page.body`; without it `body` is `null`.

## Options

| Option   | Description |
| -------- | ----------- |
| `--body` | include the page's body in the output |
| `--out`  | copy into this directory, as `<last path segment>.md` |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "project:infra", "path": "runbooks/deploy",
  "ref": "@wiki:project:infra/runbooks/deploy", "title": "Deploy runbook", "tags": ["ops"],
  "updated_at": "2026-11-30T12:00:00Z", "etag": "sha256:4c1d…", "size": 1834, "stale": false,
  "aliases": [], "frontmatter": {"owner": "ops"}, "created_at": "2026-11-01T09:00:00Z", "body": null},
 "file": "/data/ws/workspaces/orch-1a2b3c4d/.ws-wiki/project-infra/runbooks/deploy.md",
 "links": {"outgoing": 4, "broken": 1, "backlinks": 7},
 "warnings": []}
```

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                            | `outside_workspace` | 2    |
| Bad flags or arguments                             | `usage`             | 2    |
| A bad ref, or a path that isn't a page path        | `wiki_invalid`      | 2    |
| No such page (`details.ref` and `details.scopes` name the input and what was searched) | `wiki_unknown`      | 3    |
| Another project, or a repo outside your workspace  | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki get @wiki:project:infra/runbooks/deploy
ws machine wiki get deploy --body
ws machine wiki get @wiki:repo:github.com/bobcob7/workspaces/architecture/adr-0088 --out ./notes
```
