# ws machine wiki import-outline

```
ws machine wiki import-outline <PATH> --scope <s> [--prefix <path>] [--map <json>] [--dry-run]
```

Imports an Outline Markdown export, a `.zip` or an unpacked directory, as pages in
`--scope`. Each folder becomes a path segment, and each document `<Title>.md` becomes a
page whose path is its slugged title under its folders. `--prefix` puts every page under
a path. A leading `# <Title>` line is removed from the body, and `tags` gets `outline`.

Links to Outline documents, `/doc/<slug>-<urlId>` or the same with a host, become wiki
links. Without `--map` a link is matched by its slug to the one imported page with that
title; with `--map <json>`, a JSON array of `{"id", "urlId", "title"}` from the Outline
API, a link is matched exactly by its `urlId`. A link that matches no page, or more than
one, stays as it was and is listed in `links.unresolved`. Mentions become plain names.
Attachment links are kept and reported as warnings.

Skipped entries are listed with a reason: `unsafe_path`, `symlink`, `not_markdown`,
`too_large`, `invalid_text`, `invalid_title`, `invalid_path`, or `exists` when the path
is taken. `--dry-run` writes nothing and lists the pages it would create. Pages created
before an error stay; the import does not roll back.

## Options

| Option            | Description |
| ----------------- | ----------- |
| `--scope <s>`     | the scope to import into (required) |
| `--prefix <path>` | a path every page goes under |
| `--map <json>`    | a JSON file of the Outline API's documents, `[{"id", "urlId", "title"}]` |
| `--dry-run`       | list what would be imported and write nothing |

## JSON output

Output is always JSON; `--json` changes nothing.

```json
{"imported": [{"source": "Handbook/Procedures/Git workflow.md", "path": "handbook/procedures/git-workflow",
  "ref": "@wiki:local/handbook/procedures/git-workflow", "page": {"id": "wp-3f9a0c1d2e4b", "path": "handbook/procedures/git-workflow"}}],
 "skipped": [{"source": "uploads/x.png", "reason": "not_markdown"}],
 "links": {"rewritten": 120, "unresolved": [{"source": "Handbook/Procedures/Git workflow.md", "text": "[Git](/doc/git-workflow-Qq11Ww22Ee)"}]},
 "dry_run": false,
 "warnings": ["attachment link kept in Handbook/Procedures/Git workflow.md: /api/attachments.redirect?id=att1"]}
```

`page` is the created page, as `ws machine wiki get` shows it, and `null` in a dry run.

## Exit codes

| Situation                                                    | Error code          | Exit |
| ------------------------------------------------------------ | ------------------- | ---- |
| Run outside a workspace                                      | `outside_workspace` | 2    |
| Bad flags or arguments, or a `--map` that is not valid or is over 16 MiB | `usage` | 2 |
| The export is not a zip or directory, is over 512 MiB, or has over 20 000 entries; or a bad `--prefix` or scope | `wiki_invalid` | 2 |
| The scope is another project, or a repo outside your workspace | `wiki_forbidden` | 4 |
| The scope holds 10 000 pages                                 | `wiki_full`         | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki import-outline export/ --scope project:infra --prefix outline --dry-run
ws machine wiki import-outline outline-export.zip --scope local --map documents.json
```
