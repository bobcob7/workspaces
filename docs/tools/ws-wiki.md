# ws wiki

Reads and edits the wiki for people and the desktop app. `ws wiki` is
hidden from `ws --help` and `ws llm`: the desktop app's Wiki section runs
it, and a person can run it from a terminal. Agents don't use it; they run
[`ws machine wiki`](ws-machine.md#ws-machine-wiki), which is documented in
`ws-machine.md`. Decided in [0088](../adrs/0088-wiki.md).

```
ws wiki scopes [--workspace <id>]
ws wiki list [--scope <s>]... [--prefix <p>] [--tag <t>] [--limit <n>] [--workspace <id>]
ws wiki show <REF> [--workspace <id>]
ws wiki put - [--workspace <id>]
ws wiki mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite] [--workspace <id>]
ws wiki rm <REF> [--base-etag <e>] [--workspace <id>]
ws wiki search <QUERY> [--scope <s>]... [--limit <n>] [--sort relevance|updated|title] [--workspace <id>]
ws wiki links <REF> [--workspace <id>]
ws wiki graph [--scope <s>]... [--root <REF>] [--depth <1-3>] [--limit <n>] [--workspace <id>]
ws wiki check [--scope <s>]... [--fix-ids] [--workspace <id>]
ws wiki project list
ws wiki project add <NAME> [--description <text>]
ws wiki project set <WORKSPACE> <NAME>
ws wiki project clear <WORKSPACE>
ws wiki project unset <WORKSPACE>
ws wiki conversations --workspace <id>
ws wiki cite <REF>... --workspace <id>
ws wiki scan cursors
ws wiki scan record -
ws wiki sync
ws wiki serve --dir <d> [--listen <addr>] [--tls-cert <f> --tls-key <f> [--client-ca <f>]] [--token-file <f>]
```

## Description

`ws wiki` acts as a person: it sees every project, and `local`, the
repos of any workspace given with `--workspace <id>`, and `global`. Every
command takes `--workspace <id>` to add that workspace's repos and project
to the visible scopes; an unknown id is `workspace_not_found`.

The global flags (`--config-dir`, `--json`, `--quiet`, `--verbose`) are
described in [Global flags](README.md#global-flags). Results are JSON on stdout. An error is a line of text on stderr, and with
`--json` it is one JSON line instead: `{"error":{"code":"workspace_not_found","message":"no workspace nope on this machine","details":null}}`.

### Scopes

| Scope | Where the pages are |
| --- | --- |
| `local` | `wiki/local/pages/` under the config directory |
| `project:<name>` | `wiki/projects/<name>/pages/` |
| `repo:<id>` | `docs/wiki/` in a repo's checkout, inside a workspace; the files are yours to commit |
| `global` | the wiki server named by [`[wiki.global]`](../config.md#wikiglobal), read through an offline cache |

A reference is `@wiki:<scope>/<path>` or `@wiki:wp-<12 hex>`, with an
optional `#<heading>`. A path without a scope is looked up in the visible
scopes in order (repo, project, local, global); the first match wins, and
the other matches are listed in `warnings`.

Pages are Markdown files with front matter. Each page has an `id`
(`wp-` and 12 hex digits) that survives `mv`; a file without one gets a
provisional id until a write stores it, and `check --fix-ids` writes them.

Writes take `--base-etag`, the `etag` the page had when you read it. A
mismatch is `wiki_conflict`. Without it the write goes ahead with a warning.
A delete moves the file to `.trash/` for 30 days where the scope keeps one;
global and repo deletes have no trash (git keeps repo files).

### Input for `put`

`put -` reads one JSON object from stdin (at most 1 MiB and 64 KiB). With
an `id`, it updates that page and the path must match, otherwise
`wiki_invalid` ("use mv"). `create_only` makes an existing path
`wiki_exists`.

```json
{"version": 1, "scope": "local", "id": null, "path": "notes/deploy", "title": "Deploy notes",
 "tags": ["ops"], "frontmatter": {}, "body": "Run the deploy job.\n", "base_etag": null, "create_only": true}
```

## Output

`scopes`:

```json
{"scopes":[{"scope":"project:infra","kind":"project","writable":true,"status":"ok","pages":0,"dir":null,"cached_at":null,"reason":null},{"scope":"local","kind":"local","writable":true,"status":"ok","pages":1,"dir":null,"cached_at":null,"reason":null}],"project":null,"warnings":[]}
```

`dir` is set only for repo scopes. `status` is `ok`, or `stale` for a global
scope served from its cache (with `reason`, such as `dial`). `project` is
`null` when no project is set.

`put` (a create):

```json
{"page":{"id":"wp-0da253425e6f","id_provisional":false,"scope":"local","path":"notes/deploy","ref":"@wiki:local/notes/deploy","title":"Deploy notes","tags":["ops"],"updated_at":"2026-12-01T11:30:33Z","etag":"sha256:c6c982441b7b96322569edb9b63aaa211721debee9c2f22fbe299f6a2e809c83","size":187,"stale":false,"aliases":[],"frontmatter":{},"created_at":"2026-12-01T11:30:33Z","body":null},"created":true,"links":{"outgoing":1,"broken":[{"text":"[[notes/rollback]]","line":1,"reason":"not_found"}],"unresolved":[]},"warnings":[]}
```

`list`:

```json
{"pages":[{"id":"wp-0da253425e6f","id_provisional":false,"scope":"local","path":"notes/deploy","ref":"@wiki:local/notes/deploy","title":"Deploy notes","tags":["ops"],"updated_at":"2026-12-01T11:30:33Z","etag":"sha256:c6c982441b7b96322569edb9b63aaa211721debee9c2f22fbe299f6a2e809c83","size":187,"stale":false}],"truncated":false,"scopes":[{"scope":"project:infra","status":"ok","reason":null},{"scope":"local","status":"ok","reason":null}],"warnings":[]}
```

`show` returns the page with its `body`, its `links` (`outgoing`, `broken`,
`backlinks` counts), and `conversations`, the workspaces whose agents read
or cited it:

```json
{"page":{"id":"wp-0da253425e6f","id_provisional":false,"scope":"local","path":"notes/deploy","ref":"@wiki:local/notes/deploy","title":"Deploy notes","tags":["ops"],"updated_at":"2026-12-01T11:30:33Z","etag":"sha256:c6c982441b7b96322569edb9b63aaa211721debee9c2f22fbe299f6a2e809c83","size":187,"stale":false,"aliases":[],"frontmatter":{},"created_at":"2026-12-01T11:30:33Z","body":"Run the deploy job, then see [[notes/rollback]].\n"},"links":{"outgoing":1,"broken":1,"backlinks":0},"conversations":[],"warnings":[]}
```

Each `conversations` entry has `workspace`, `name`, `environment`, `actions`
(`read`, `cited`), `first_at`, `last_at` and `removed`.

`links`:

```json
{"page":{"id":"wp-0da253425e6f","id_provisional":false,"scope":"local","path":"notes/deploy","ref":"@wiki:local/notes/deploy","title":"Deploy notes","tags":["ops"],"updated_at":"2026-12-01T11:30:33Z","etag":"sha256:c6c982441b7b96322569edb9b63aaa211721debee9c2f22fbe299f6a2e809c83","size":187,"stale":false},"outgoing":[{"kind":"wikilink","text":"[[notes/rollback]]","line":1,"fragment":null,"status":"broken","reason":"not_found","target":null}],"backlinks":[],"warnings":[]}
```

`search`:

```json
{"query":"deploy","results":[{"page":{"id":"wp-0da253425e6f","id_provisional":false,"scope":"local","path":"notes/deploy","ref":"@wiki:local/notes/deploy","title":"Deploy notes","tags":["ops"],"updated_at":"2026-12-01T11:30:33Z","etag":"sha256:c6c982441b7b96322569edb9b63aaa211721debee9c2f22fbe299f6a2e809c83","size":187,"stale":false},"score":1,"snippet":"…deploy job, then see notes/rollback.","highlights":[[1,7]]}],"total":1,"truncated":false,"scopes":[{"scope":"project:infra","status":"ok","reason":null},{"scope":"local","status":"ok","reason":null}],"warnings":[]}
```

`score` is 0 to 1, merged across scopes; `highlights` are byte ranges in `snippet`.

`check` reports `broken` and `unresolved` links, `orphans`, `provisional`
pages and `fixed_ids` (`[]` without `--fix-ids`). `graph` returns `nodes`
and `edges`; a link to a missing page is a node with `missing: true`.

`project list`:

```json
{"projects":[{"name":"infra","description":"Infra pages","created_at":"2026-12-01T11:30:33Z","pages":0,"workspaces":[]}],"workspaces":[],"warnings":[]}
```

`workspaces` lists every live workspace with its effective project; `project`
is `null` and `source` is `"none"` when it has none. `project set`, `clear` and
`unset` return `{"workspace":"…","project":{"name":…,"source":…,"from":…}|null,"warnings":[]}`.
`source` is `set`, `inherited`, `ancestor` or `cleared`.

`conversations --workspace <id>` lists the pages that workspace's agent read or
cited, newest first, at most 200: `{"pages":[{"page":{summary},"actions":["read"],"first_at":"…","last_at":"…"}],"warnings":[]}`.

`cite <REF>... --workspace <id>` records that a person named pages to an
agent, at most 100 refs: `{"recorded":2,"skipped":[{"ref":"@wiki:local/x","reason":"not_found"}],"warnings":[]}`.

`scan cursors` prints where the desktop's transcript scan of each workspace
stopped. `scan record -` takes the scan's citations on stdin (at most 1 MiB
and 1000 citations) and returns `{"offset":4096,"recorded":2,"skipped":0,"failed":0,"warnings":[]}`.
Both are used by the desktop app.

`sync` pulls the global wiki's changes into the offline cache:
`{"fetched":12,"removed":1,"pages":210,"bytes":123456,"since":"…","warnings":[]}`,
or `wiki_unreachable`.

## Global wiki and the reference server

`[wiki.global]` in `config.toml` names the global wiki's server; see
[config](../config.md#wikiglobal). Its token is `WIKI_GLOBAL_TOKEN` from the
environment or `secrets.env`, never in `config.toml`. Global pages are read
from the offline cache when the server can't be reached, and writes to the
global wiki are refused, not queued (`wiki_unreachable`).

`ws wiki serve --dir <d>` serves a wiki directory as the global wiki, for
tests and self-hosting. It listens on `127.0.0.1:8890` by default, without
TLS. With `--tls-cert` and `--tls-key` it serves HTTPS, `--client-ca`
requires client certificates, and `--token-file` (mode 0600 or tighter)
requires a bearer token. `--dir` is required.

## Errors

| Situation | Error code | Exit |
| --- | --- | --- |
| A bad path, scope, ref, query, front matter, page over 1 MiB, invalid UTF-8 | `wiki_invalid` | 2 |
| No such page or scope; no such workspace | `wiki_unknown` | 3 |
| Workspace not found for `--workspace` | `workspace_not_found` | 3 |
| Another project's page, or a repo outside the workspace | `wiki_forbidden` | 4 |
| `create`/`mv`: the path or an alias is taken | `wiki_exists` | 4 |
| `--base-etag` doesn't match; the scope is locked for over 5 s | `wiki_conflict` | 4 |
| 10 000 pages in the scope; the global cache or server is full | `wiki_full` | 4 |
| Global unreachable (and not cached), or a write to global | `wiki_unreachable` | 1 |
| `[wiki.global]` invalid | `config_invalid` | 1 |

`wiki_conflict` details are `{"etag": "…"|null, "reason": "etag"|"busy"}`;
`wiki_exists` has `{"id": "…"}`; `wiki_forbidden` has `{"reason": "…"}`;
`wiki_unreachable` has `{"reason": "…", "endpoint": "…"|null}`.

## See also

- [`ws machine wiki`](ws-machine.md#ws-machine-wiki): the commands agents run
- [`ws llm`](ws-llm.md): the guides agents read
- [Config](../config.md#wikiglobal) and [State](../state.md#layout)
