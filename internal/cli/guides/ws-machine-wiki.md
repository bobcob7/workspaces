# ws machine wiki

```
ws machine wiki [get | search | list | scopes | project | create | update | mv | rm | links | graph | check | import-outline] …
```

Reads and writes the wiki: durable documentation that outlives a workspace. Pages live
in the repos you check out (`docs/wiki`), in the project your workspace tree
belongs to, on this machine (`local`), and in the global wiki. `get`, `search`,
`list`, `scopes` and `project` read it. `create`, `update`, `mv`, `rm` and
`import-outline` write pages; `links`, `graph` and `check` read the links between
them (`check --fix-ids` also writes ids). Each command has its own guide.

You may read and write the same scopes: your workspace's repos, your effective
project, and `local` and `global`. Another project, or a repo outside your
workspace, is `wiki_forbidden`; on an enrolled environment, project and `local`
pages are `wiki_unreachable`. `create` puts a page in your project, else `local`,
unless `--scope` names another scope you may write to; `import-outline` needs
`--scope`. A repo page is written, or deleted, in your checkout's `docs/wiki`:
commit it yourself.

`get` copies a page into your workspace so you can read it with your file tools.
`get` records that your conversation read the page; `search`, `list` and the other
commands record nothing.

Output is always JSON; `--json` changes nothing. Errors are one JSON line on
stderr. Run inside your workspace: outside one, every command fails with
`outside_workspace`.

Refs are `@wiki:<scope>/<path>` or `@wiki:<id>`, where the scope is `repo:<id>`,
`project:<name>`, `local` or `global`. A bare path is looked up in the scopes
you can read, in that order; the first match wins and the others are named in
`warnings`.

## Exit codes

| Situation                                          | Error code          | Exit |
| -------------------------------------------------- | ------------------- | ---- |
| Run outside a workspace                            | `outside_workspace` | 2    |
| Bad flags or arguments, or a `--limit` or `--sort` out of range | `usage` | 2 |
| A bad ref, scope, path, tag or query               | `wiki_invalid`      | 2    |
| No such page or scope                              | `wiki_unknown`      | 3    |
| Another project, or a repo outside your workspace  | `wiki_forbidden`    | 4    |
| Global wiki unreachable, or project and local pages on an enrolled environment | `wiki_unreachable` | 1 |

## Examples

```
ws machine wiki search "deploy rollback" --limit 5
ws machine wiki get @wiki:project:infra/runbooks/deploy --body
ws machine wiki list --scope repo:github.com/bobcob7/workspaces --prefix architecture
ws machine wiki scopes
```
