# Wiki: design

Builds [ADR 0088](../../adrs/0088-wiki.md). Read with
[constraints.md](constraints.md) (pinned values, lint rules, limits, what
the pod can run) and [tasks.md](tasks.md) (the build order). Everything a
task needs to write code is here: types, file formats, grammars, JSON,
commands, error codes, the HTTP protocol and the desktop's commands and
components. Where the ADR and this page disagree, this page is newer and
wins; record the change in the task's report.

Contents: [Decisions](#decisions) · [Package layout](#package-layout-and-files) ·
[Data model](#data-model) · [Page files](#page-files) ·
[Identity](#page-identity) · [Scopes](#scopes) · [Projects](#projects-and-inheritance) ·
[Links](#links) · [Link graph](#link-graph) · [Search](#search) ·
[Backends](#backend-interface) · [Global HTTP API](#global-http-api) ·
[Config](#config) · [Degradation and cache](#degradation-and-offline-cache) ·
[Conversations](#conversation-references) · [`ws machine wiki`](#ws-machine-wiki-reference) ·
[`ws wiki`](#ws-wiki-hidden-people-and-desktop) · [Errors](#error-codes) ·
[Desktop](#desktop) · [Import from Outline](#import-from-outline) ·
[State layout](#state-layout)

## Decisions

Ambiguities in the request, resolved here. Each is final for this build.

| # | Question | Decision |
| --- | --- | --- |
| W1 | Storage and index | Markdown files are the source of truth; a derived per-scope `index.gob` (BM25, links, metadata). No database, no new Go module (ADR D2). |
| W2 | Repo directory | Always `docs/wiki/` at the repo's root. Not configurable in v1. |
| W3 | Where a repo scope is read | Only in a checkout inside a workspace (the caller's for agents; `--workspace <id>` for people). Never the bare cache. Writes are left uncommitted. |
| W4 | Page identity | `wp-` + 12 lowercase hex in front matter `id`. A page file without `id` (hand-written in a repo) gets a **provisional id** `wp-` + first 12 hex of SHA-256 of `"<scope>\n<path>"`, flagged `id_provisional: true`; the next `ws` write of that page stores it. `ws machine wiki check --fix-ids` writes ids for a scope's provisional pages. |
| W5 | Rename | `mv` keeps the id, appends the old path to `aliases` (max 32, oldest dropped), and by default rewrites links to the old path in the **same scope** (`--no-rewrite` skips). Links from other scopes keep resolving through the alias. |
| W6 | Conflict check | `etag` = `"sha256:" + hex(SHA-256 of the whole file)`. Every write takes `--base-etag`; a mismatch is `wiki_conflict` with the current etag in details. Without `--base-etag` the write goes ahead with a warning. |
| W7 | History | None beyond git (repo) and a 30-day trash for deletes (local, project, reference server). No restore command; the trash path is printed. |
| W8 | Who can do what | People: every scope. Agents: their workspace's repos (checkouts under their workspace), their **effective project** only (another project is `wiki_forbidden`), `local`, and `global`. Agents may create, update, move and remove. |
| W9 | Default scope | Agents' `create` without `--scope`: their project if they have one, else `local`. People's `ws wiki put` requires `scope`. A path reference without a scope is looked up in the caller's visible scopes in order (repo, project, local, global); the first match wins and other matches are listed in a warning. |
| W10 | Project tag storage | `state/<id>/project.toml`, not `workspace.toml` (no record version bump, so `TestReadRecord`'s "a newer version" cases and older `ws` builds are untouched). |
| W11 | Inheritance | `ws machine spawn` (claude and ws runners, local children) writes the child's `project.toml` with the caller's effective project, `source = "inherited"`. A workspace with no file takes its nearest ancestor's (walk `parent`, max 64 hops). `project = ""` with `source = "cleared"` stops inheritance. Children on remote environments don't inherit in v1. |
| W12 | Setting a project | People: `ws claude --project <name>`, `ws wiki project set|clear|unset`, the desktop. Agents: read only (`ws machine wiki project`). |
| W13 | Remote environments | On an enrolled agent machine, `project` and `local` scopes are refused with `wiki_unreachable`, reason `remote_environment` (they'd be the remote's own, which nobody looks at); `repo` and `global` work. A follow-up may serve `/v1/wiki` on the controller's `api_listen`. |
| W14 | Global auth | TLS always (plain `http://` only to a loopback host, for tests). Optional mutual TLS (`cert_file`, `key_file`, `ca_file`) and optional bearer token `WIKI_GLOBAL_TOKEN` from the environment or `secrets.env`. Never a token in `config.toml`. |
| W15 | Global offline writes | Refused (`wiki_unreachable`), nothing queued. |
| W16 | Cross-scope ranking | Each scope scores with its own BM25; scores are divided by that scope's best score in the result, then merged; ties by `updated_at` desc, then scope order, then path. |
| W17 | Stemming, languages | None. Tokens are runs of Unicode letters and digits, lower-cased; `*` suffix for prefix search. |
| W18 | Mermaid safety | Rendered with `securityLevel: "strict"`, `htmlLabels: false`, then shown as `<img src="data:image/svg+xml;base64,…">`, like artifact images (no inline SVG, no script). |
| W19 | Graph rendering | No graph library: a deterministic force layout in TypeScript and React-drawn SVG. |
| W20 | Editor | A `<textarea>` with a rendered preview (side by side when wide, Edit/Preview tabs at phone width). No CodeMirror. |
| W21 | Conversation records | Kept locally per page id in `CONFIG_DIR/wiki/links/<id>.json` for every scope (including repo and global), because conversations are local. |
| W22 | Desktop transcript scan | A second scanner beside the artifact one (`wiki_citations.rs`), with its own cursor file `state/<id>/wiki-citations.json`. |
| W23 | Outline import | Markdown export (a `.zip` or an unpacked directory). Links `/doc/<slug>-<urlId>` (relative or with a host) are mapped by the slug; an optional `--map <json>` (from the Outline API) maps `urlId` exactly. Attachments are left as links with a warning. |
| W24 | Index and orphans | A page whose path is `index` is never an orphan. |
| W25 | Reference server storage | `ws wiki serve --dir <d>` uses the same file-backed store; scope `global`. |

## Package layout and files

```
internal/wiki/                core: types, scope refs, ids, paths, front matter, limits, errors   (T1)
  wiki.go  scope.go  id.go  path.go  frontmatter.go  page.go  ref.go  errors.go  store.go
internal/wiki/links/          link extraction and resolution (pure)                                (T2)
  extract.go  resolve.go
internal/wiki/search/         tokenizer, query parser, index, ranking, snippets                    (T3, T4)
  token.go  query.go  index.go  rank.go  snippet.go  persist.go
internal/wiki/fsstore/        file-backed Backend: local, project, repo, reference server           (T5, T6)
  store.go  files.go  scan.go  trash.go  indexer.go  graph.go
internal/wiki/projects/       project tags, inheritance, registry                                   (T7)
  tag.go  registry.go
internal/wiki/hub/            a caller's visible scopes; cross-scope get, search, links, graph     (T8)
  hub.go  caller.go  merge.go
internal/wiki/convo/          reads and citations per page; transcript scan state                  (T12)
  links.go  scan.go
internal/wiki/wikihttp/       protocol types and the server handler                                 (T13)
  protocol.go  handler.go
internal/wiki/global/         HTTP client Backend and the offline cache                             (T14)
  client.go  cache.go  backend.go
internal/wiki/outline/        Outline Markdown export converter                                     (T22, optional)
  convert.go  archive.go
internal/cli/                 commands                                                              (T9-T12, T14, T22)
  wiki.go  wiki_read.go  wiki_write.go  wiki_project.go  wiki_refs.go  wiki_scan.go  wiki_serve.go  wiki_import.go
  machine_wiki.go  (+ guides/ws-machine-wiki*.md)
e2e/wiki/                     end-to-end: real ws, reference server on loopback                     (T21)
desktop/src-tauri/src/wiki.rs, wiki_citations.rs                                                     (T16)
desktop/src/features/wiki/…                                                                          (T17-T20)
```

Dependencies point one way: `wiki` ← `links`, `search` ← `fsstore` ←
`hub`, `projects` ← `hub`; `wikihttp` ← `global` ← `hub`; `convo` uses
`wiki` only. Nothing under `internal/wiki` imports `internal/cli`, cobra,
`internal/config` (paths are passed in) or runs a program.

## Data model

```go
package wiki

// ScopeKind is one of the four kinds of scope (ADR 0088).
type ScopeKind string

const (
	KindRepo    ScopeKind = "repo"
	KindProject ScopeKind = "project"
	KindLocal   ScopeKind = "local"
	KindGlobal  ScopeKind = "global"
)

// Scope names one wiki: Kind, and Name for repo (host/owner/name) and project.
type Scope struct {
	Kind ScopeKind
	Name string
}

func ParseScope(s string) (Scope, error)   // "local" | "global" | "project:<name>" | "repo:<host>/<owner>/<name>"
func (s Scope) String() string             // the same forms; the JSON value of every "scope" field
func (s Scope) DirName() string            // "local", "global", "project-<name>", "repo-<host>-<owner>-<name>" (host ':' -> '_')

// Page is one page: its metadata and body.
type Page struct {
	ID            string
	IDProvisional bool
	Scope         Scope
	Path          string
	Title         string
	Tags          []string
	Aliases       []string
	Extra         map[string]any // string, int64, float64, bool or []string only
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Body          string
	ETag          string
	Size          int64
}

// Summary is a page without its body, for lists and search results.
type Summary struct {
	ID, Path, Title, ETag string
	IDProvisional         bool
	Scope                 Scope
	Tags                  []string
	UpdatedAt             time.Time
	Size                  int64
	Stale                 bool // served from the global cache
}

func (p *Page) Summary() Summary
func (s Summary) Ref() string // "@wiki:<scope>/<path>"
```

Name rules (all checked in `internal/wiki`, `ErrInvalid` otherwise):

| Thing | Rule |
| --- | --- |
| project name | `^[a-z0-9][a-z0-9-]{0,62}$` |
| repo scope name | a repo id `host/owner/name`: host `^[a-z0-9.-]+(:[0-9]{1,5})?$`, owner and name `^[A-Za-z0-9._-]{1,100}$`, neither `.` nor `..` |
| page path | 1-8 `/`-separated segments, each `^[a-z0-9][a-z0-9._-]{0,63}$`, no segment `.`/`..`, none ending `.md`, total ≤ 200 bytes; no leading or trailing `/` |
| page id | `^wp-[0-9a-f]{12}$` |
| tag | `^[a-z0-9][a-z0-9_/-]{0,47}$` (stored lower-cased) |
| front-matter key | `^[a-z][a-z0-9_]{0,31}$`, not one of `id title tags aliases created_at updated_at` |

`Slugify(title string) string`: NFKD (golang.org/x/text/unicode/norm,
already a dependency), drop non-ASCII, lower-case, every run of characters
outside `[a-z0-9]` becomes `-`, trim `-`, cut to 64 bytes (then trim `-`
again), `"page"` when empty.

JSON of a summary (every command uses exactly this):

```json
{
  "id": "wp-3f9a0c1d2e4b",
  "id_provisional": false,
  "scope": "project:infra",
  "path": "runbooks/deploy",
  "ref": "@wiki:project:infra/runbooks/deploy",
  "title": "Deploy runbook",
  "tags": ["ops", "deploy"],
  "updated_at": "2026-11-30T12:00:00Z",
  "etag": "sha256:9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
  "size": 1834,
  "stale": false
}
```

A full page adds `"aliases": [...]`, `"frontmatter": {...}` (the `Extra`
keys only), `"created_at"` and `"body"` (a string, or `null` when the
command didn't ask for it).

## Page files

A page is the UTF-8 file `<path>.md` under its scope's page directory:

```markdown
---
id: wp-3f9a0c1d2e4b
title: Deploy runbook
tags: [ops, deploy]
aliases: [runbooks/old-deploy]
created_at: 2026-11-01T09:00:00Z
updated_at: 2026-11-30T12:00:00Z
owner: ops
---
# Deploy runbook

See [[runbooks/rollback]] and [[wiki:global/go/testing|Go testing]].
```

- Front matter is optional. When present it starts at byte 0 with
  `---\n` and ends at the next line that is exactly `---`; at most 8 KiB;
  YAML mapping only (`go.yaml.in/yaml/v3`, decoding into `yaml.Node` and
  walking it, so anchors, aliases and tags are refused, `wiki_invalid`).
- Values of extra keys: string (≤ 1024 bytes), integer, float, bool, or a
  list of ≤ 64 strings. At most 32 extra keys.
- **Title** is `title`, else the first ATX `# ` heading, else the last path
  segment. `Render` writes `title` always.
- `created_at`/`updated_at` are RFC 3339 UTC to the second. Missing on read:
  the file's modification time for both.
- `Render(p *Page) []byte` writes keys in the order above, extra keys
  sorted, then the body unchanged. `Parse(scope, path, data) (*Page, error)`
  is its inverse; `Parse(Render(p))` equals `p` (round-trip test).
- Whole file ≤ 1 MiB (`MaxPageBytes`), valid UTF-8, no NUL; CRLF is kept
  as is in the body.

## Page identity

- `NewID(io.Reader) (string, error)`: `wp-` + 12 hex digits from 6 random
  bytes (`crypto/rand` in production, a fixed reader in tests).
- `ProvisionalID(scope Scope, path string) string`: `wp-` + first 12 hex of
  SHA-256 of `scope.String() + "\n" + path`.
- Two files in one scope with the same `id`: the one whose path sorts first
  keeps it; the other is indexed with its provisional id and a warning
  `"<path>: id wp-… is also used by <other path>"`.
- Ids are unique per scope. Across scopes a page copied by hand may share
  an id; `@wiki:wp-…` then resolves in the visible-scope order (W9) with a
  warning naming the others.

## Scopes

### Page directories

| Scope | Page directory | Index and cache directory | Lock |
| --- | --- | --- | --- |
| `local` | `CONFIG_DIR/wiki/local/pages/` | `CONFIG_DIR/wiki/local/` (`index.gob`, `.trash/`) | `CONFIG_DIR/wiki/local/.lock` |
| `project:<n>` | `CONFIG_DIR/wiki/projects/<n>/pages/` | `CONFIG_DIR/wiki/projects/<n>/` | `…/projects/<n>/.lock` |
| `repo:<id>` | `<workspace path>/<repo.Path>/docs/wiki/` | `CONFIG_DIR/wiki/cache/repo/<first 16 hex of SHA-256 of the checkout's absolute path>/` (`index.gob`, `checkout` = the absolute path, for pruning) | `…/cache/repo/<hash>/.lock` |
| `global` | the service | `CONFIG_DIR/wiki/cache/global/` (see [cache](#degradation-and-offline-cache)) | `…/cache/global/.lock` |
| reference server | `--dir <d>/pages/` | `<d>/` | `<d>/.lock` |

- All file access to a page directory goes through one `*os.Root` opened on
  it (`os.OpenRoot`), so a path can't escape it and a symlink that points
  outside is refused by the OS. The scan skips every symlink (`fs.ModeSymlink`
  from `Root.Lstat`/`ReadDir`) with a warning `"<path>: symlink skipped"`.
- Writes: under the scope lock (`internal/lockfile`, exclusive, waiting at
  most 5 s, then `wiki_conflict` with reason `busy`); file written to
  `<pagedir>/.tmp-<random>` then renamed; directories 0700 and files 0600
  for `CONFIG_DIR` scopes; **repo** scope files 0644 and directories 0755
  (they are the repo's files, committed by the user). Empty directories
  left by a move or delete are removed up to the page directory.
- Reads take no lock. The index is rewritten through a temp file and
  rename, under the lock; a reader that sees a stale index re-stats the
  files anyway.
- Stale repo caches: every write to any repo scope deletes
  `cache/repo/<hash>/` entries whose `checkout` no longer exists.
- `.tmp-*`, `.trash/`, dot-files and non-`.md` files in a page directory
  are not pages and aren't listed.

### Visible scopes of a caller

`hub.Caller` is built by the CLI:

```go
type Caller struct {
	Person      bool              // ws wiki (people, desktop): sees every project
	Workspace   *workspace.Workspace // the agent's, or --workspace for people; nil for none
	Project     string            // the effective project, "" for none
	Remote      bool              // an enrolled environment's agent (W13)
}
```

Visible scopes, in this order (W9):

1. `repo:<id>` for each repo of `Caller.Workspace`, in record order, whose
   checkout directory exists (the page directory may not exist yet; it is
   made on the first write).
2. `project:<Caller.Project>`, if set. People also see every other project
   that has a directory, after it, sorted by name, for listing and search
   (`scope:` filters narrow it).
3. `local`.
4. `global`, when `[wiki.global] url` is set.

`hub.(*Hub).Scopes(ctx)` returns them with status. Access (W8) is checked
by `hub.(*Hub).Backend(scope)`: an agent naming another project, or a repo
not in its workspace, gets `wiki_forbidden` (reason `other_project`,
`not_in_workspace`); on a remote environment `project`/`local` get
`wiki_unreachable` reason `remote_environment`.

## Projects and inheritance

`internal/wiki/projects`.

**Tag file** `state/<id>/project.toml`, version 1:

```toml
version = 1
project = "infra"          # "" means: explicitly no project (source "cleared")
source = "inherited"       # "set" | "inherited" | "cleared"
from = "orch-1a2b3c4d"     # the parent it was inherited from; only for "inherited"
set_at = 2026-11-30T12:00:00Z
```

```go
type Tag struct {
	Project string
	Source  string // "set", "inherited", "cleared"
	From    string
	SetAt   time.Time
}

// ReadTag is workspace id's own tag; ok false when it has no file.
func ReadTag(stateDir, id string) (tag Tag, ok bool, err error)
// WriteTag writes id's tag through a temp file renamed into place (0600).
func WriteTag(stateDir, id string, t Tag) error
// RemoveTag removes id's file (inherit again); missing is no error.
func RemoveTag(stateDir, id string) error

// Effective is id's project and where it came from: its own tag, else the
// nearest ancestor's through parentOf, at most 64 hops; a cycle or a missing
// parent stops the walk with no project. A "cleared" tag stops it too.
func Effective(stateDir, id string, parentOf func(string) string) (Effective, error)

type Effective struct {
	Project string // "" for none
	Source  string // "set", "inherited", "cleared", "ancestor", "none"
	From    string // the workspace whose tag decided it ("" for none)
}
```

- A file with a newer `version`, unknown keys, or a bad project name is
  ignored for inheritance with a warning (`Effective` returns no project and
  an error wrapping `ErrInvalid`, which the CLI turns into a warning).
- **Registry**: `CONFIG_DIR/wiki/projects/<name>/project.toml` (`version = 1`,
  `name`, `description` ≤ 200 runes, `created_at`), written the first time
  the project is set on a workspace or by `ws wiki project add`.
  `List(wikiDir) ([]Project, error)` lists directories with a valid record.
- **spawn** (local child, both runners): after the child's `workspace.toml`
  exists and before its agent starts, the CLI writes the child's tag from
  the caller's `Effective` (`source = "inherited"`, `from = caller`) when it
  is non-empty. A failure is a warning in the spawn's `warnings`, never a
  failed spawn.
- **`ws claude --project <name>`** writes `source = "set"` at the same point,
  and makes the registry entry. `--project ""` writes `cleared`.
- Removal: the tag goes with `state/<id>/`; projects and their pages are
  never removed by workspace removal.

## Links

`internal/wiki/links`, pure functions.

### Syntax

Links are found in the body **outside** fenced code blocks (```` ``` ```` or
`~~~` fences, any info string, closed by a fence of the same character and
at least the same length, or the end of the file), inline code spans
(backtick runs, matched by length), and HTML comments `<!-- … -->`.

| Kind | Form | Target |
| --- | --- | --- |
| `wikilink` | `[[T]]`, `[[T\|label]]`, `[[T#heading]]`, `[[T#heading\|label]]` | `T` as below |
| `markdown` | `[text](dest)` or `[text](dest "title")`, also inside images `![…](…)` only when `dest` ends `.md` | `dest` as below |
| `reference` | `@wiki:<scope>/<path>` or `@wiki:wp-<12hex>` (optionally followed by `#heading`) | as in `wiki:` targets |

Regular expressions (Go RE2; the TypeScript copies in the desktop must
match the same strings):

```
wikilink   \[\[([^\[\]|#\n]{1,256})(?:#([^\[\]|\n]{1,128}))?(?:\|([^\[\]\n]{1,256}))?\]\]
mdlink     \[((?:[^\[\]\n]|\[[^\[\]\n]*\]){0,512})\]\(\s*<?([^()\s<>]{1,1024})>?(?:\s+"[^"\n]{0,256}")?\s*\)
reference  @wiki:((?:wp-[0-9a-f]{12})|(?:local|global|project:[a-z0-9][a-z0-9-]{0,62}|repo:[a-z0-9.-]+(?::[0-9]{1,5})?/[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100})/[a-z0-9][a-z0-9._/-]{0,199})(?:#([A-Za-z0-9._-]{1,128}))?
```

A reference's path is trimmed of trailing `.`, `,`, `)` and `/` (prose
punctuation) before parsing.

**Targets.** `T` (wikilink) and `dest` (markdown) are classified:

1. Starts `wiki:` → `wiki:wp-<12hex>` is by **id**; otherwise
   `wiki:<scope>/<path>` where `<scope>` is parsed by `ParseScope` and for
   `repo:` the first three `/` segments after `repo:` are the repo id.
   An invalid one is `broken`, reason `invalid`.
2. Markdown only: has a URL scheme (`^[a-zA-Z][a-zA-Z0-9+.-]*:`) or starts
   `#` or `//` → **not a link** (external), ignored. Doesn't end `.md`
   (before an optional `#fragment`) → ignored. Starts `/` → relative to the
   scope root; else relative to the linking page's directory. `path.Clean`;
   a result starting `..` is `broken`, reason `outside_scope`. Then strip
   `.md`, percent-decode (`url.PathUnescape`), lower-case, validate as a
   page path (invalid → `broken`, `invalid`).
3. Wikilink: if `T` (trimmed, lower-cased, a leading `/` removed) is a
   valid page path, it is a **path** target with a title fallback; else it
   is a **title** target (`T` trimmed, compared case-insensitively after
   collapsing whitespace).

```go
type Kind string // "wikilink", "markdown", "reference"

// Raw is one link as written.
type Raw struct {
	Kind     Kind
	Text     string // the whole match, at most 300 bytes (cut with "…")
	Line     int    // 1-based
	Scope    *wiki.Scope // nil: the linking page's scope
	ID       string      // id targets
	Path     string      // path targets (may also be tried as a title, see Title)
	Title    string      // title targets, and the fallback for a wikilink path
	Fragment string
	Invalid  string      // "", "invalid" or "outside_scope": broken before resolution
}

// Extract is every link in body, in order, at most MaxLinksPerPage
// (2000); truncated reports whether more were dropped. pagePath is the
// linking page's path, for relative markdown links.
func Extract(body, pagePath string) (links []Raw, truncated bool)
```

### Resolution

```go
// Status of a resolved link.
const (
	StatusOK      = "ok"
	StatusBroken  = "broken"  // reasons: not_found, ambiguous, invalid, outside_scope
	StatusUnknown = "unknown" // reason: scope_unavailable (repo not checked out here, global offline)
)

// Table is what resolution looks pages up in: one scope's pages.
type Table interface {
	ByID(id string) (wiki.Summary, bool)
	ByPath(path string) (wiki.Summary, bool)   // current paths
	ByAlias(path string) (wiki.Summary, bool)  // aliases; ok false when two pages share it
	ByTitle(title string) ([]wiki.Summary)     // case-insensitive, whitespace-collapsed
}

type Resolved struct {
	Raw    Raw
	Scope  wiki.Scope   // the target's scope
	Status string
	Reason string
	Target *wiki.Summary
}

// Resolve resolves r against the table of its target scope, found with
// tables (nil table: StatusUnknown/scope_unavailable). from is the linking
// page's scope.
func Resolve(r Raw, from wiki.Scope, tables func(wiki.Scope) Table) Resolved
```

Order: id → path → alias → title. A title matching more than one page is
`broken`/`ambiguous`. A wikilink path that misses tries its title fallback
(the original `T`).

Rewrite on move (W5): `Rewrite(body, pagePath string, oldPath, newPath string, scope wiki.Scope) (string, int)`
replaces, outside code, every same-scope wikilink, `wiki:` link and
markdown link whose target is `oldPath` (path form only, not title form)
with the same form pointing at `newPath`, keeping labels, fragments and the
relative style of markdown links; returns the new body and the count.

## Link graph

Each file-backed index stores, per page, its `[]links.Raw` (after
`Extract`) and, for same-scope targets, the resolved target id at index
time. Derived views (`fsstore` for one scope, `hub` across scopes):

```go
// BacklinkEdge is one link into a page (package links, graph.go).
type BacklinkEdge struct {
	From wiki.Summary
	Raw  Raw
}

// Backend methods (see Backend interface):
Outgoing(ctx, id) ([]links.Resolved, error)  // the page's links, resolved; cross-scope targets resolved by the hub
Backlinks(ctx, target wiki.Summary) ([]links.BacklinkEdge, error) // links in this scope that resolve to target (by id, path or alias)
Graph(ctx, GraphOptions) (Graph, error)
Check(ctx) (CheckResult, error)               // broken links, orphans, provisional ids in this scope
```

- **Backlinks across scopes**: the hub asks every visible backend for
  `Backlinks(target)`; each matches its stored links whose target scope
  is `target.Scope` (or the linking scope for unscoped links) and whose id,
  path, alias or title resolves to `target`.
- **Orphan**: a page with no backlinks from any visible scope, except
  path `index` (W24). `check` computes orphans over the scopes it is given,
  using backlinks from **all** visible scopes.
- **Broken**: a link with `StatusBroken`. `StatusUnknown` is reported
  separately as `unresolved` and never counted as broken.
- **Graph**: nodes are pages; edges are resolved links, deduplicated per
  (from, to, kind) with a `count`. A broken target becomes a node with
  `missing: true` and id `missing:<scope>/<path-or-title>`. Whole-wiki
  graph: at most 2000 nodes and 5000 edges; past that the nodes with the
  highest degree are kept and `truncated` is true. Page graph: `--root`
  and `--depth` 1-3 (default 1), breadth first over both directions.

```go
type Graph struct {
	Nodes     []Node
	Edges     []GraphEdge
	Truncated bool
}
type Node struct {
	ID      string // page id, or "missing:<scope>/<target>"
	Scope   wiki.Scope
	Path    string
	Title   string
	Tags    []string
	Degree  int
	Missing bool
}
type GraphEdge struct {
	From, To string
	Kind     links.Kind
	Count    int
}
type GraphOptions struct {
	Root  string // page id, "" for the whole scope
	Depth int
	Limit int // nodes, default and max 2000
}
```

## Search

`internal/wiki/search`.

### Tokens

`Tokens(s string) []string`: lower-case (`unicode.ToLower`), split on every
rune that isn't `unicode.IsLetter` or `unicode.IsDigit`; tokens longer than
64 bytes are dropped. No stop words, no stemming (W17). Index fields:
`title` (title), `path` (path with `/`, `-`, `_`, `.` as separators),
`tags` (each tag's tokens), `body` (body with Markdown link targets and
code fences kept as text).

### Query grammar

```
query     = [ or_expr ] ;
or_expr   = and_expr { "OR" and_expr } ;
and_expr  = unary { [ "AND" ] unary } ;
unary     = ( "-" | "NOT" ) unary | atom ;
atom      = "(" or_expr ")" | filter | phrase | word ;
filter    = field ":" ( phrase | value ) ;
field     = "title" | "path" | "tag" | "scope" | "id" | "links" | "linkedfrom"
          | "updated" | "created" | "is" | "fm." key ;
phrase    = '"' { any char but '"' } '"' ;
word      = token-chars [ "*" ] ;
value     = non-space chars, up to the next space or ")" ;
```

- `AND`, `OR`, `NOT` are operators only in upper case; `and` is a word.
  Precedence: `NOT`/`-` > `AND` (implicit between atoms) > `OR`.
- A `field:` that isn't one of the fields is parsed as a word (`foo:bar`
  → words `foo`, `bar`).
- Errors (`wiki_invalid`, with the column): unbalanced `(`/`"`, an empty
  `()`, an operator with no operand, a bad filter value, more than 64
  atoms, nesting deeper than 16, query over 1024 bytes.
- A query with no positive text atom (only filters and negations) matches
  by filters and sorts by `updated_at` desc. An empty query lists all
  pages (same sort).

```go
// Node is a parsed query.
type Node interface{ node() }
type And struct{ Children []Node }
type Or struct{ Children []Node }
type Not struct{ Child Node }
type Word struct{ Text string; Prefix bool }        // lower-cased
type Phrase struct{ Words []string }                // tokens of the quoted text
type Filter struct{ Field, Key, Op, Value string }  // Key for fm.<key>; Op "", ">", "<", ">=", "<=" for dates

func Parse(q string) (Node, error)
func (n And) String() string // etc.: a canonical form; Parse(String(n)) == n
```

**Filters:**

| Filter | Matches |
| --- | --- |
| `title:w`, `title:"a b"` | the title's tokens contain the word / phrase |
| `path:runbooks/` | path has the prefix (value ends `/`) |
| `path:runbooks/*` | `path.Match` on the whole path |
| `path:runbooks/deploy` | exact path or alias |
| `tag:ops` | a tag equals `ops` (case-insensitive) |
| `scope:local`, `scope:global`, `scope:project:infra`, `scope:repo:host/o/n` | the page's scope; `scope:project`, `scope:repo` match the kind |
| `id:wp-…` | the id |
| `links:<target>` | pages with a link that resolves to target (backlinks of target); target is `wp-…`, `wiki:<scope>/<path>`, or a path resolved in the **result page's** scope |
| `linkedfrom:<target>` | pages that target links to (outgoing of target) |
| `updated:>2026-11-01`, `updated:<=2026-11-30T12:00:00Z`, `updated:7d` | dates (`YYYY-MM-DD` = start of day UTC; `<n>h\|d\|w` = within the last n hours/days/weeks); `created:` the same |
| `is:orphan`, `is:broken`, `is:provisional`, `is:stale` | as in Link graph; `is:stale` = served from the global cache |
| `fm.owner:ops` | front matter `owner` equals (string, case-insensitive), contains (list), or equals the decimal / `true`/`false` text (number, bool) |

`links:`/`linkedfrom:`/`is:orphan`/`is:broken` need the link graph; the
hub evaluates them (cross-scope), a single backend evaluates them within
its scope.

### Index

```go
type Index struct {
	Version  int                      // 1; gob of another version is rebuilt
	Docs     []Doc                    // dense doc numbers
	Terms    map[string][]Posting     // term -> postings, doc ascending
	FieldLen [4]float64               // average length per field
}
type Doc struct {
	Summary  wiki.Summary
	Aliases  []string
	Extra    map[string]string        // front matter values as text, lists joined by "\x1f"
	Links    []links.Raw
	LinkIDs  []string                 // same-scope resolution at index time, "" unresolved
	Len      [4]int32                 // title, path, tags, body token counts
	File     FileStat                 // size, mod time (ns), sha256 hex
	CreatedAt time.Time
}
type Posting struct {
	Doc  int32
	Freq [4]int32 // per field
}

func Build(pages []*wiki.Page) *Index
func (ix *Index) Upsert(p *wiki.Page, st FileStat)
func (ix *Index) Remove(id string)
func Load(r io.Reader) (*Index, error)   // gob; ErrStale for another version
func (ix *Index) Save(w io.Writer) error
func (ix *Index) Search(n Node, opts Options) *Result

type Options struct {
	Limit int              // 1-200, default 20
	Sort  string           // "relevance", "updated", "title"
	Now   time.Time        // for recency and relative dates
	Graph GraphFacts       // nil: links:/linkedfrom:/is:orphan/is:broken match nothing
	Body  func(id string) (string, error) // loads a body for phrase checks and snippets
}
// GraphFacts answers the link filters; the backend (one scope) or the hub (all) supplies it.
type GraphFacts interface {
	LinksTo(target string) map[string]bool    // page ids with a link resolving to target
	LinkedFrom(target string) map[string]bool // page ids target links to
	Orphan(id string) bool
	Broken(id string) bool
}
type Hit struct {
	Summary    wiki.Summary
	Score      float64
	Snippet    string
	Highlights [][2]int
}
type Result struct {
	Hits     []Hit
	Total    int
	Warnings []string
}
```

A removed doc is tombstoned (`Summary.ID == ""`) and its postings skipped;
`Save` compacts when tombstones exceed 10%.

### Ranking

BM25F with `k1 = 1.2`, `b = 0.75` and field weights title 3.0, tags 2.0,
path 2.0, body 1.0:

```
tf'(t,d)  = Σ_f  w_f · freq_f(t,d) / (1 − b + b · len_f(d) / avglen_f)
idf(t)    = ln(1 + (N − df(t) + 0.5) / (df(t) + 0.5))
score(d)  = Σ_{t in positive words}  idf(t) · tf'(t,d) · (k1 + 1) / (tf'(t,d) + k1)
```

- A prefix word `dep*` expands to the index terms with that prefix (at most
  50, most frequent first) and scores as their maximum.
- A phrase scores as its words, and only matches a page whose tokenised
  title or body contains the words consecutively (checked on the stored
  body: the backend loads the page; at most `limit × 5` candidates are
  checked, best BM25 first). A matched phrase adds `1.0 × Σ idf` of its
  words.
- `NOT` and filters only exclude; they never add score.
- Recency: `final = score × (1 + 0.1 × exp(−age_days / 90))`, age from
  `updated_at`.
- Sort `relevance` (default; ties: `updated_at` desc, path asc),
  `updated` (desc), `title` (asc, case-insensitive). Limit 1-200, default
  20; `total` counts all matches before the limit.

### Snippets

`Snippet(body string, terms []string, width int) (text string, highlights [][2]int)`:
Markdown is flattened first (strip front matter, fence markers, leading
`#`, `>`, list markers, `[[`/`]]`, `*`, `_`, backticks; a markdown link
keeps its text), whitespace collapsed. The window of `width` (200) runes
with the most distinct matched terms wins (ties: the earliest); it starts
at a word boundary, gets `…` at a cut end. `highlights` are **rune**
offsets `[start, end)` into `text` of each matched token (the desktop
indexes `Array.from(text)`). No match: the first 200 runes, no highlights.

## Backend interface

Declared in `internal/wiki/hub/interfaces.go` (the consumer); the request
and result types below are in package `wiki` (`internal/wiki/store.go`),
`Graph`, `GraphOptions` and `BacklinkEdge` in package `links`
(`internal/wiki/links/graph.go`), and `search.Options`/`search.Result` in
package `search`:

```go
// Backend is one scope's wiki.
type Backend interface {
	Scope() Scope
	// Get is the page with id, or (when Ref.Path is set) at path or alias.
	Get(ctx context.Context, ref PageRef) (*Page, error)
	List(ctx context.Context, opts ListOptions) (ListResult, error)
	Put(ctx context.Context, req *PutRequest) (*PutResult, error)
	Move(ctx context.Context, req *MoveRequest) (*MoveResult, error)
	Delete(ctx context.Context, id, baseETag string) (*DeleteResult, error)
	Search(ctx context.Context, q search.Node, opts search.Options) (*search.Result, error)
	Outgoing(ctx context.Context, id string) ([]links.Raw, error)
	Backlinks(ctx context.Context, target Summary) ([]BacklinkEdge, error)
	Table(ctx context.Context) (links.Table, error) // for resolving links into this scope
	Graph(ctx context.Context, opts GraphOptions) (*Graph, error)
}
```

To keep `wiki` free of an import cycle, `search.Node`, `search.Options`,
`search.Result`, `links.Raw` and `links.Table` live in packages that import
only `wiki`'s **leaf** types; so the interface is declared in
`internal/wiki/hub/interfaces.go` (the consumer, per the handbook's
"interfaces at the consumer"), and `fsstore`, `global` implement it
implicitly. `Graph`, `GraphOptions` and `BacklinkEdge` are declared in
`internal/wiki/links` (`graph.go`) since they are link-graph data.

```go
type PageRef struct{ ID, Path string }
type ListOptions struct {
	Prefix string // path prefix ("" all)
	Tag    string
	Limit  int    // 1-1000, default 1000
	Cursor string // opaque, from ListResult.Next
}
type ListResult struct {
	Pages    []Summary
	Next     string // "" at the end
	Warnings []string
}
type PutRequest struct {
	ID          string // "" to create (the backend draws one); set to update
	Path        string // required on create; on update must equal the page's path (use Move)
	Title       string
	Tags        []string
	Extra       map[string]any
	Body        string
	BaseETag    string // "" = no check (the CLI warns)
	CreateOnly  bool   // create: the path must be free (wiki_exists otherwise)
	By          string // "person", or the agent's workspace id: recorded nowhere in the file; for logs
}
type PutResult struct {
	Page     *Page
	Created  bool
	Warnings []string
}
// The CLI reports a write's links with hub.Outgoing after the write (the
// result types stay in package wiki, which imports neither links nor search).

type MoveRequest struct {
	ID, NewPath, BaseETag string
	Rewrite               bool
}
type MoveResult struct {
	Page      *Page
	OldPath   string
	Rewritten []Summary // pages whose links were rewritten
	Warnings  []string
}
type DeleteResult struct {
	Removed  Summary
	Trash    string // trash file name, "" for global
	Warnings []string
}
```

Errors (sentinels in `internal/wiki/errors.go`, matched with `errors.Is`):

| Sentinel | CLI code |
| --- | --- |
| `ErrInvalid` | `wiki_invalid` |
| `ErrNotFound` | `wiki_unknown` |
| `ErrExists` (*ExistsError{ID}) | `wiki_exists` |
| `ErrConflict` (*ConflictError{ETag, Reason}) | `wiki_conflict` |
| `ErrFull` | `wiki_full` |
| `ErrForbidden` (*ForbiddenError{Reason}) | `wiki_forbidden` |
| `ErrUnreachable` (*UnreachableError{Reason, Endpoint}) | `wiki_unreachable` |

`fsstore.Open(scope wiki.Scope, pageDir, metaDir string, opts Options) (*Store, error)`
with `Options{Random io.Reader; Now func() time.Time; Log *slog.Logger; ReadOnly bool; TrashDays int}`.
`ReadOnly` is used for nothing in v1 but the global cache.

## Global HTTP API

Protocol 1. Package `internal/wiki/wikihttp`: JSON types and
`NewHandler(b Backend, opts HandlerOptions) http.Handler`. All bodies JSON
(`application/json`), UTF-8; field names as in the CLI JSON. Every answer
carries `Ws-Wiki-Protocol: 1`. Errors use the environment API envelope:

```json
{"error": {"code": "wiki_unknown", "message": "no page wp-3f9a0c1d2e4b", "details": null}}
```

| Method and path | Request | 2xx answer | Errors |
| --- | --- | --- | --- |
| `GET /v1/wiki/health` | – | `{"protocol":1,"server":"ws <version>","pages":123}` | – |
| `GET /v1/wiki/pages?prefix=&tag=&limit=&cursor=` | – | `{"pages":[summary…],"next":"…"\|null}` (limit 1-500, default 500) | 400 `wiki_invalid` |
| `GET /v1/wiki/pages/{id}` | – | `{"page":{full page with body}}` | 404 `wiki_unknown` |
| `GET /v1/wiki/resolve?path=` | – | `{"page":{summary}}` (path or alias) | 404 |
| `PUT /v1/wiki/pages/{id}` | `{"path","title","tags","frontmatter","body","base_etag":null\|"…","create_only":false}` | 200 `{"page":{…},"created":false,"warnings":[]}` / 201 when created | 400 `wiki_invalid`, 409 `wiki_conflict` (details `{"etag":"…"}`), 409 `wiki_exists` (details `{"id":"…"}`), 413 `wiki_full` |
| `POST /v1/wiki/pages/{id}/move` | `{"path":"new/path","base_etag":…,"rewrite":true}` | `{"page":{…},"old_path":"…","rewritten":[summary…],"warnings":[]}` | 404, 409 |
| `DELETE /v1/wiki/pages/{id}?base_etag=` | – | `{"removed":{summary},"warnings":[]}` | 404, 409 |
| `GET /v1/wiki/search?q=&limit=&sort=` | – | `{"results":[{"page":summary,"score":0.0,"snippet":"…","highlights":[[0,4]]}],"total":0,"warnings":[]}` | 400 `wiki_invalid` (details `{"column":n}`) |
| `GET /v1/wiki/pages/{id}/links` | – | `{"outgoing":[raw link…],"backlinks":[{"page":summary,"kind","text","line"}]}` | 404 |
| `GET /v1/wiki/backlinks?scope=&path=&id=&title=` | – | `{"backlinks":[…]}`: links on the server that point at a page in **another** scope (for the hub) | 400 |
| `GET /v1/wiki/graph?root=&depth=&limit=` | – | graph JSON as in `ws machine wiki graph` | 404 |
| `GET /v1/wiki/changes?since=<RFC3339>&limit=` | – | `{"changes":[{"id","path","etag","updated_at","deleted":false}],"next_since":"…","more":false}` (limit 1-1000, default 1000; deletes are kept 30 days) | 400 |

A page id on create is chosen by the **client** (`wiki.NewID`) and `PUT`
creates it when absent; `create_only` makes an existing path or id
`wiki_exists`. Paths, ids, front matter and sizes are validated by the
server with the same `internal/wiki` rules; the server never trusts the
client. The server's scope is always `global`.

**Auth** (`HandlerOptions`): `Token string` (when set, every request but
`/health` needs `Authorization: Bearer <token>`, compared with
`subtle.ConstantTimeCompare`; else 401 `wiki_forbidden`, reason `auth`).
Mutual TLS is the listener's job (`ws wiki serve --client-ca`). Request
bodies are read through `http.MaxBytesReader` with 2 MiB; a bigger one is
413 `wiki_full`. Unknown JSON fields are 400. Every handler has a 30 s
context deadline.

**Reference server** `ws wiki serve` (hidden, people):

```
ws wiki serve --dir <dir> [--listen 127.0.0.1:8890] [--tls-cert <pem> --tls-key <pem>]
              [--client-ca <pem>] [--token-file <file>]
```

- Without `--tls-cert`, it listens only on a loopback address (else
  `usage`); with it, TLS 1.3 minimum, and with `--client-ca`,
  `tls.RequireAndVerifyClientCert` against that pool (like
  `internal/environment/tlsconfig.go`).
- `--token-file` holds the token (first line, trimmed; mode looser than
  0600 is refused). Logs go to stderr through `slog`. Runs until SIGINT /
  SIGTERM (graceful shutdown, 10 s). Prints one JSON line
  `{"listening":"127.0.0.1:8890","tls":false,"mutual_tls":false}` on stdout
  once it listens.
- Store: `fsstore.Open(global, <dir>/pages, <dir>, …)`; limit 10 000 pages.

## Config

`config.toml` (new table, `internal/config`):

```toml
[wiki.global]
url = "https://wiki.example.com"   # required to enable global; https, or http to a loopback host only
ca_file = ""      # PEM bundle to verify the server; "" = system roots
cert_file = ""    # client certificate for mutual TLS; needs key_file
key_file = ""     # its key; mode looser than 0600 is a warning
timeout = "15s"   # one request; 1s-2m
cache = true      # keep the offline cache
```

- Token: `WIKI_GLOBAL_TOKEN` in the environment, else in `secrets.env`
  (`config.ReadSecrets`). A `token` key in `[wiki.global]` is
  `config_invalid` (as in `[endpoints]`).
- `ws config set wiki.global.url …` etc. work through the existing
  editable-key table (`internal/config/edit.go`).
- Paths in `ca_file`, `cert_file`, `key_file` are absolute or relative to
  `CONFIG_DIR`.
- A bad `[wiki.global]` makes only wiki commands fail (`config_invalid`),
  like `[runner]` (it is checked lazily; other commands ignore it).

```go
// Wiki is [wiki] (ADR 0088).
type Wiki struct {
	Global WikiGlobal `toml:"global" json:"global"`
}
type WikiGlobal struct {
	URL      string `toml:"url" json:"url"`
	CAFile   string `toml:"ca_file" json:"ca_file"`
	CertFile string `toml:"cert_file" json:"cert_file"`
	KeyFile  string `toml:"key_file" json:"key_file"`
	Timeout  string `toml:"timeout" json:"timeout"`
	Cache    *bool  `toml:"cache" json:"cache"`
}
func (w *WikiGlobal) Enabled() bool
func (w *WikiGlobal) Check(configDir string) error // ErrInvalid-style message naming the key
func (w *WikiGlobal) RequestTimeout() time.Duration
```

## Degradation and offline cache

`internal/wiki/global`.

**Client.** `http.Client` with a transport like `envagent`'s API client:
dial 10 s, TLS handshake 10 s, response header 15 s, the request bounded
by `timeout`. TLS 1.3 minimum. `Ws-Wiki-Protocol: 1` sent; an answer
without it or with a higher protocol is `wiki_unreachable` reason
`protocol`. Answers are read through `io.LimitReader` (8 MiB JSON; 2 MiB
for a page) and decoded with unknown fields allowed (newer servers).

**Unreachable reasons** (`details.reason`): `not_configured`, `dial`,
`tls`, `timeout`, `auth` (401/403), `protocol`, `server` (5xx),
`remote_environment` (W13). `details.endpoint` is the URL or `null`.

**Cache** under `CONFIG_DIR/wiki/cache/global/` (only when `cache = true`):

```
cache/global/
  meta.json     {"version":1,"endpoint":"https://…","last_ok_at":…,"last_error_at":…,"last_error":"dial","last_sync_at":…,"since":…}
  pages/<id>.md the page file as the server last sent it (front matter rendered locally with id, title, …)
  index.gob     a search index over pages/ (scope global), rebuilt like a file-backed scope's
  .lock
```

- Every successful `Get` writes the page into the cache; `List`, `Search`
  answers update nothing but `last_ok_at`.
- `ws wiki sync` (people, desktop) pulls `/changes` since `since` (first
  time: everything), fetches changed pages, removes deleted ones, up to the
  cache limits: 20 000 pages and 256 MiB; past them the least recently
  read pages are dropped (`meta.json` keeps no per-page times; the file
  modification time is touched on each cached read).
- When a request fails with an unreachable reason, `meta.json` records it.
  For **60 s after a failure**, cross-scope operations (hub search, list of
  all scopes, backlinks, graph, link resolution) don't dial global: they
  use the cache and say so. Commands naming `--scope global` or a global
  ref always dial.
- Reads served from the cache: page JSON gets `"stale": true`; the command
  adds the warning `global wiki unreachable (<reason>): served from the cache of <last_sync_at or "pages read before">`.
  A page that isn't cached is `wiki_unreachable`.
- Writes never use the cache: `wiki_unreachable`.
- `scopes` reports global's `status`: `ok`, `stale` (cache used), `offline`
  (no cache), `not_configured` (absent from the list instead), with
  `reason` and `cached_at`.

## Conversation references

### Reference syntax

`@wiki:<scope>/<path>` or `@wiki:wp-<12hex>`, optionally `#<heading>`
(regex `reference` above). `wiki.ParseRef(s) (Ref, error)` accepts the
reference with or without `@wiki:`, plus a bare `wp-…`; `wiki.FindRefs(text) []Ref`
returns distinct references in first-seen order, skipping code spans and
fences like link extraction.

```go
type Ref struct {
	Scope    *Scope // nil for an id reference
	Path     string
	ID       string
	Fragment string
}
func (r Ref) String() string // "@wiki:<scope>/<path>" or "@wiki:wp-…"
```

### Prompts

`ws claude` and `ws machine spawn` (both runners) find `@wiki:` references
in the prompt, as they do `@artifact:` (`internal/cli/claude.go`
`artifactHints` is the pattern; add `wikiHints` beside it, called right
after it):

- Each reference is resolved through the hub with the **child's**
  visibility approximated by the caller's (the child doesn't exist yet). A
  reference that resolves nowhere is `wiki_unknown` (exit 3) before
  anything is created. A global reference while global is unreachable is
  allowed with a warning.
- One hint line is appended after a blank line:

  ```
  (Wiki pages @wiki:project:infra/runbooks/deploy, @wiki:wp-3f9a0c1d2e4b: run "ws machine wiki get <ref>" for each, then read the file at the "file" it prints.)
  ```

  `wiki.HintLine(refs []Ref) string`; `wiki.HintMarker = "run \"ws machine wiki get <ref>\""`.
  A prompt that already contains the marker gets no second line.
- After the child starts, each resolved page gets a `cited` record for the
  child's workspace.

### Records

`internal/wiki/convo`, mirroring `internal/artifact/links.go`:

`CONFIG_DIR/wiki/links/<page id>.json`, version 1:

```json
{
  "version": 1,
  "page": {"id": "wp-3f9a0c1d2e4b", "scope": "project:infra", "path": "runbooks/deploy", "title": "Deploy runbook"},
  "links": [
    {"workspace": "orch-1a2b3c4d", "name": "orch", "root": "orch-1a2b3c4d", "environment": null,
     "action": "read", "first_at": "…", "last_at": "…", "count": 3}
  ]
}
```

- Actions `read` (`ws machine wiki get`, the HTTP-free local read) and
  `cited` (prompt references, `ws wiki cite`, `ws wiki scan record`).
  Derived actions in output: `created`/`updated` are **not** tracked (pages
  have no per-writer history).
- One entry per (workspace, action); at most 500 entries, the oldest
  `last_at` dropped. `page` is refreshed on every record.
- Written under `CONFIG_DIR/wiki/links/.lock`, waiting at most 2 s; a
  failure to record is a warning, never a failed command. A corrupt file
  is moved to `<id>.corrupt.json`.
- `convo.ForWorkspace(dir, workspace) ([]PageLinks, error)`: every page
  file mentioning the workspace (for the conversation strip); reads every
  `*.json` in `links/` (bounded by 20 000 files; past it a warning).

### Desktop scan

`state/<id>/wiki-citations.json`: `{"version":1,"transcript":"…","offset":0,"seen":["<message key>\x1f<page id>", …]}`
(newest 4096 kept), as `citations.json`. Commands:

- `ws wiki scan cursors` → `{"cursors":[{"workspace","transcript","offset","updated_at"}],"warnings":[]}`
- `ws wiki scan record -` with stdin (≤ 1 MiB, ≤ 1000 citations, keys
  1-128 bytes):

  ```json
  {"version": 1, "workspace": "orch-1a2b3c4d", "transcript": "/abs/…/x.jsonl", "offset": 4096,
   "citations": [{"key": "msg-uuid", "at": "2026-11-30T12:00:00Z", "refs": ["@wiki:local/notes", "@wiki:wp-3f9a0c1d2e4b"]}]}
  ```

  → `{"offset":4096,"recorded":2,"skipped":0,"failed":0,"warnings":[]}`.
  Refs are resolved with the workspace's visibility (as a person, plus that
  workspace's repos and project); unresolved ones are `skipped`. Global
  refs are resolved from the cache only (never dial during a scan).

## `ws machine wiki` reference

For agents; JSON always; act for the caller (ADR 0046). Every command
prints an object with `warnings` (`[]` when none). `<REF>` is any form
`wiki.ParseRef` accepts, or a bare path (looked up per W9).

```
ws machine wiki get <REF> [--body] [--out <dir>]
ws machine wiki search <QUERY> [--scope <s>]... [--limit <n>] [--sort relevance|updated|title]
ws machine wiki list [--scope <s>]... [--prefix <path>] [--tag <t>] [--limit <n>]
ws machine wiki create <PATH> <FILE|-> [--scope <s>] [--title <t>] [--tag <t>]...
ws machine wiki update <REF> <FILE|-> [--base-etag <e>] [--title <t>] [--tag <t>]... [--keep-tags]
ws machine wiki mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite]
ws machine wiki rm <REF> [--base-etag <e>]
ws machine wiki links <REF>
ws machine wiki graph [--scope <s>]... [--root <REF>] [--depth <1-3>] [--limit <n>]
ws machine wiki check [--scope <s>]... [--fix-ids]
ws machine wiki scopes
ws machine wiki project
ws machine wiki import-outline <PATH> --scope <s> [--prefix <path>] [--map <json>] [--dry-run]   (T22, optional)
```

### get

Copies the page to `<workspace>/.ws-wiki/<scope.DirName()>/<path>.md`
(0700 dirs, 0600 file, temp + rename), or into `--out <dir>` as
`<last segment>.md`; for a **repo** page, `file` is the page's own file in
the checkout and nothing is copied. Records a `read`.

```json
{
  "page": {"id": "wp-3f9a0c1d2e4b", "id_provisional": false, "scope": "project:infra", "path": "runbooks/deploy",
           "ref": "@wiki:project:infra/runbooks/deploy", "title": "Deploy runbook", "tags": ["ops"],
           "aliases": [], "frontmatter": {"owner": "ops"}, "created_at": "…", "updated_at": "…",
           "etag": "sha256:…", "size": 1834, "stale": false, "body": null},
  "file": "/data/ws/workspaces/orch-1a2b3c4d/.ws-wiki/project-infra/runbooks/deploy.md",
  "links": {"outgoing": 4, "broken": 1, "backlinks": 7},
  "warnings": []
}
```

`--body` sets `page.body` to the body text (without front matter).

### search

```json
{
  "query": "deploy tag:ops",
  "results": [
    {"page": {summary}, "score": 1.0, "snippet": "…run the deploy job, then…", "highlights": [[8, 14]]}
  ],
  "total": 1,
  "truncated": false,
  "scopes": [{"scope": "project:infra", "status": "ok"}, {"scope": "global", "status": "stale", "reason": "dial"}],
  "warnings": []
}
```

`score` is the merged, normalized score (W16), 0-1, rounded to 4 places;
0 for filter-only queries. `--scope` repeats; default all visible scopes.

### list

`{"pages":[summary…],"truncated":false,"scopes":[…],"warnings":[]}`,
sorted by scope order then path; `--limit` 1-1000 (default 1000) per call.

### create, update

Input file (`-` = stdin, ≤ 1 MiB) is Markdown, with or without front
matter. Front matter in the input is honoured (title, tags, aliases, extra
keys); its `id`, if any, must be absent on create and equal the page's id
on update (`wiki_invalid` otherwise); `created_at`/`updated_at` in the
input are ignored (the store sets them). `--title` and `--tag` override
the input. `update` replaces the tags only when `--tag` is given
(`--keep-tags` keeps the page's tags even when the input has `tags`).
`create` fails with `wiki_exists` when the path (or an alias) is taken.

```json
{
  "page": {full page, "body": null},
  "created": true,
  "links": {
    "outgoing": 5,
    "broken": [{"text": "[[runbooks/rolback]]", "line": 12, "reason": "not_found"}],
    "unresolved": [{"text": "[[wiki:global/go/testing]]", "line": 14, "reason": "scope_unavailable"}]
  },
  "warnings": ["no --base-etag: the page was overwritten without a conflict check"]
}
```

### mv

`{"page":{full page,"body":null},"old_path":"runbooks/old","rewritten":[summary…],"warnings":[]}`

### rm

`{"removed":{summary},"trash":"wp-3f9a0c1d2e4b-20261130T120000Z.md","warnings":[]}`
(`trash` is `null` for global and repo; a repo page is deleted from the
checkout, git keeps it).

### links

```json
{
  "page": {summary},
  "outgoing": [
    {"kind": "wikilink", "text": "[[runbooks/rollback]]", "line": 3, "fragment": null,
     "status": "ok", "reason": null, "target": {summary}},
    {"kind": "markdown", "text": "[x](../nope.md)", "line": 9, "fragment": null,
     "status": "broken", "reason": "not_found", "target": null}
  ],
  "backlinks": [
    {"page": {summary}, "kind": "reference", "text": "@wiki:project:infra/runbooks/deploy", "line": 2}
  ],
  "warnings": []
}
```

### graph

```json
{
  "nodes": [{"id": "wp-3f9a0c1d2e4b", "scope": "project:infra", "path": "runbooks/deploy", "title": "Deploy runbook",
             "tags": ["ops"], "degree": 3, "missing": false}],
  "edges": [{"from": "wp-3f9a0c1d2e4b", "to": "wp-0a1b2c3d4e5f", "kind": "wikilink", "count": 1}],
  "truncated": false,
  "warnings": []
}
```

### check

```json
{
  "broken": [{"page": {summary}, "text": "[[nope]]", "line": 4, "reason": "not_found"}],
  "unresolved": [{"page": {summary}, "text": "[[wiki:global/x]]", "line": 7, "reason": "scope_unavailable"}],
  "orphans": [{summary}],
  "provisional": [{summary}],
  "fixed_ids": [{summary}],
  "warnings": []
}
```

`fixed_ids` is `[]` without `--fix-ids`.

### scopes

```json
{
  "scopes": [
    {"scope": "repo:github.com/bobcob7/workspaces", "kind": "repo", "writable": true, "status": "ok",
     "pages": 12, "dir": "/data/ws/workspaces/x/workspaces/docs/wiki", "cached_at": null, "reason": null},
    {"scope": "project:infra", "kind": "project", "writable": true, "status": "ok", "pages": 40, "dir": null, "cached_at": null, "reason": null},
    {"scope": "local", "kind": "local", "writable": true, "status": "ok", "pages": 3, "dir": null, "cached_at": null, "reason": null},
    {"scope": "global", "kind": "global", "writable": false, "status": "stale", "pages": 210, "dir": null,
     "cached_at": "2026-11-30T11:00:00Z", "reason": "dial"}
  ],
  "project": {"name": "infra", "source": "inherited", "from": "orch-1a2b3c4d"},
  "warnings": []
}
```

`dir` is shown only for repo scopes (agents may edit those files directly
and commit them). `project` is `null` with no project.

### project

`{"project":{"name":"infra","source":"inherited","from":"orch-1a2b3c4d"},"warnings":[]}`
or `{"project":null,"warnings":[]}`. `source` is one of `set`,
`inherited`, `ancestor`, `cleared` (then `name` is `""`).

### Exit codes (all `ws machine wiki` commands)

| Situation | Code | Exit |
| --- | --- | --- |
| Outside a workspace | `outside_workspace` | 2 |
| Bad flags or arguments | `usage` | 2 |
| A bad path, scope, ref, query, front matter, page over 1 MiB, invalid UTF-8 | `wiki_invalid` | 2 |
| No such page or scope | `wiki_unknown` | 3 |
| `create`/`mv`: the path or an alias is taken | `wiki_exists` | 4 |
| `--base-etag` doesn't match; the scope is locked for over 5 s | `wiki_conflict` | 4 |
| 10 000 pages in the scope; the global cache or server full | `wiki_full` | 4 |
| Another project; a repo outside your workspace | `wiki_forbidden` | 4 |
| Global unreachable (and not cached), or project/local on a remote environment | `wiki_unreachable` | 1 |
| `[wiki.global]` invalid | `config_invalid` | 1 |

## `ws wiki` (hidden; people and the desktop)

Hidden like `ws artifact` (no guide, not in `ws --help` or `ws llm`).
Acts as a person (W8). Every command takes `--workspace <id>` to add that
workspace's repos and project to the visible scopes (`workspace_not_found`
for an unknown id).

```
ws wiki scopes [--workspace <id>]
ws wiki list --scope <s> [--prefix <p>] [--tag <t>] [--limit <n>] [--workspace <id>]
ws wiki show <REF> [--workspace <id>]                         page with body, and conversations
ws wiki put - [--workspace <id>]                              create or update from JSON on stdin
ws wiki mv <REF> <NEW_PATH> [--base-etag <e>] [--no-rewrite] [--workspace <id>]
ws wiki rm <REF> [--base-etag <e>] [--workspace <id>]
ws wiki search <QUERY> [--scope <s>]... [--limit <n>] [--sort …] [--workspace <id>]
ws wiki links <REF> [--workspace <id>]
ws wiki graph [--scope <s>]... [--root <REF>] [--depth <n>] [--limit <n>] [--workspace <id>]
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
ws wiki serve --dir <d> […]
ws wiki import-outline <PATH> --scope <s> [--prefix <p>] [--map <json>] [--dry-run]   (T22)
```

`show`:

```json
{
  "page": {full page with "body": "…"},
  "links": {"outgoing": 4, "broken": 1, "backlinks": 7},
  "conversations": [
    {"workspace": "orch-1a2b3c4d", "name": "orch", "environment": null, "actions": ["read", "cited"],
     "first_at": "…", "last_at": "…", "removed": false}
  ],
  "warnings": []
}
```

`put -` stdin (≤ 1 MiB + 64 KiB):

```json
{"version": 1, "scope": "project:infra", "id": null, "path": "runbooks/deploy", "title": "Deploy runbook",
 "tags": ["ops"], "frontmatter": {"owner": "ops"}, "body": "# Deploy…", "base_etag": null, "create_only": true}
```

→ the `create` output above. `id` set = update (path must match, else
`wiki_invalid` "use mv").

`project list`:

```json
{
  "projects": [{"name": "infra", "description": "", "created_at": "…", "pages": 40,
                "workspaces": [{"id": "orch-1a2b3c4d", "name": "orch", "source": "set"}]}],
  "workspaces": [{"id": "orch-1a2b3c4d", "project": "infra", "source": "set", "from": null},
                 {"id": "t1-impl-9f8e7d6c", "project": "infra", "source": "inherited", "from": "orch-1a2b3c4d"}],
  "warnings": []
}
```

`workspaces` lists every live workspace with its **effective** project
(`project` `null` and `source` `"none"` when it has none).

`project set|clear|unset` → `{"workspace":"…","project":{"name":…,"source":…,"from":…}|null,"warnings":[]}`.

`conversations --workspace <id>` →
`{"pages":[{"page":{summary},"actions":["read"],"first_at":"…","last_at":"…"}],"warnings":[]}`
(newest `last_at` first, at most 200).

`cite` → `{"recorded":2,"skipped":[{"ref":"@wiki:local/x","reason":"not_found"}],"warnings":[]}`
(at most 100 refs).

`sync` → `{"fetched":12,"removed":1,"pages":210,"bytes":123456,"since":"…","warnings":[]}`,
or `wiki_unreachable`.

## Error codes

New in `internal/cli/errors.go` (ADR 0088), declared in the task that first
returns each (see constraints.md C1):

| Code | Exit | Declared in |
| --- | --- | --- |
| `wiki_invalid` | 2 | T9 |
| `wiki_unknown` | 3 | T9 |
| `wiki_forbidden` | 4 | T9 |
| `wiki_unreachable` | 1 | T9 |
| `wiki_exists` | 4 | T10 |
| `wiki_conflict` | 4 | T10 |
| `wiki_full` | 4 | T10 |

`wikiError(err error) error` in `internal/cli/wiki.go` maps the sentinels
(table in Backend interface) to these codes, with details:
`wiki_conflict` `{"etag": "…"|null, "reason": "etag"|"busy"}`,
`wiki_exists` `{"id": "…"}`, `wiki_forbidden` `{"reason": "…"}`,
`wiki_unreachable` `{"reason": "…", "endpoint": "…"|null}`,
`wiki_invalid` from a query `{"column": n}`.

## Desktop

### Tauri / Workspace Online commands

`desktop/src-tauri/src/wiki.rs`, each `#[cfg_attr(feature = "desktop", tauri::command)]`,
appended to `generate_handler!` and `online/dispatch.rs` `COMMANDS` **in
this order** after `artifacts::artifact_cite` (constraints C7). Args are
camelCase in JS. Each runs `ws wiki … --json` through `Runner`; `wiki_put`
pipes JSON on stdin with `ws_json_with_input`.

| # | Command | Args | Runs | Returns |
| --- | --- | --- | --- | --- |
| 1 | `wiki_scopes` | `{workspace?: string}` | `ws wiki scopes [--workspace=w]` | scopes JSON |
| 2 | `wiki_list` | `{scope, prefix?, tag?, workspace?}` | `wiki list --scope=… --limit 1000` | list JSON |
| 3 | `wiki_show` | `{reference, workspace?}` | `wiki show -- <ref>` | show JSON |
| 4 | `wiki_put` | `{page: PutInput, workspace?}` | `wiki put -` (stdin JSON, `version: 1` added) | create/update JSON |
| 5 | `wiki_move` | `{reference, newPath, baseEtag?, rewrite, workspace?}` | `wiki mv` | mv JSON |
| 6 | `wiki_remove` | `{reference, baseEtag?, workspace?}` | `wiki rm` | rm JSON |
| 7 | `wiki_search` | `{query, scopes?: string[], limit?, sort?, workspace?}` | `wiki search -- <q>` | search JSON |
| 8 | `wiki_links` | `{reference, workspace?}` | `wiki links` | links JSON |
| 9 | `wiki_graph` | `{scopes?, root?, depth?, limit?, workspace?}` | `wiki graph` | graph JSON |
| 10 | `wiki_check` | `{scopes?, workspace?}` | `wiki check` | check JSON |
| 11 | `wiki_projects` | `{}` | `wiki project list` | project list JSON |
| 12 | `wiki_project_set` | `{workspace, project: string \| null, mode: "set" \| "clear" \| "unset"}` | `wiki project set|clear|unset` | project JSON |
| 13 | `wiki_conversations` | `{workspace}` | `wiki conversations --workspace=w` | conversations JSON |
| 14 | `wiki_cite` | `{workspace, refs: string[]}` (≤ 100) | `wiki cite --workspace=w -- <refs>` | cite JSON |
| 15 | `wiki_sync` | `{}` | `wiki sync` | sync JSON |

Rust validates before running `ws`: `workspace` with
`artifacts::valid_workspace`; `scope` against
`^(local|global|project:[a-z0-9][a-z0-9-]{0,62}|repo:[^\s]{3,300})$`
(hand-written, no regex crate); `reference` ≤ 512 bytes with no control
characters and not starting `-` (and passed after `--`); `query` ≤ 1024
bytes; `refs` ≤ 100, each ≤ 512 bytes; `page.body` ≤ 1 MiB. Bad input →
the existing `BadArgs` error. The scan (`wiki_citations.rs`) runs beside
`citations::sweep_forever` (desktop feature only), every 30 s, with marker
`@wiki:` and hint marker `run "ws machine wiki get <ref>"`, sending
`ws wiki scan record -`. It reuses `citations.rs`'s transcript walking
(make those helpers `pub(crate)`; no behaviour change there).

### Frontend

`desktop/src/features/wiki/` (CSS modules, MUI where the app already uses
it, Redux Toolkit slice like `artifactsSlice.ts`):

| File | What it does |
| --- | --- |
| `wikiTypes.ts` | TS types for every JSON above (`WikiSummary`, `WikiPage`, `WikiScope`, `WikiSearchResult`, `WikiGraph`, …) |
| `wikiSlice.ts` | state: `scopes`, `scope` (selected), `pagesByScope`, `selected` (ref), `pages` (cache by id), `mode` (`"read" \| "edit" \| "new" \| "graph" \| "search" \| "check"`), `search` (`query`, `scopes`, `results`, `loading`), `warnings`, `error`; thunks `loadScopes`, `loadPages`, `openPage`, `savePage`, `movePage`, `removePage`, `runSearch`, `loadGraph`, `loadCheck`, `syncGlobal`; actions `wikiLinkOpened({id})`, `wikiModeChosen`, `wikiScopeChosen` |
| `WikiActions.tsx` | section actions: New page, Search, Graph, Check, Sync (global only) |
| `WikiList.tsx`, `WikiTree.tsx` | scope picker (chips with the scope kind's icon and full name) and a collapsible tree built from paths (`buildTree(pages)` pure, in `tree.ts`) |
| `WikiPane.tsx` | the detail area: renders by `mode` |
| `WikiPageView.tsx` | header (title, scope chip, path, tags, updated, stale badge), body, then `BacklinksPanel`, `WikiConversations`; actions Edit, Move, Delete, Graph |
| `WikiMarkdown.tsx` | `react-markdown` + `remark-gfm`, `skipHtml`, no `rehype-raw`; `rehypeWikiLinks` turns `[[…]]`, `wiki:` and `@wiki:` into `ws-wiki:<id>` links using the page's resolved outgoing links (unresolved: a span with class `broken`); external links through `open_external` for http/https/mailto only; images not loaded (alt + URL, as artifacts); fenced ```` ```mermaid ```` blocks → `MermaidDiagram` |
| `MermaidDiagram.tsx` | `await import("mermaid")` once; `initialize({startOnLoad: false, securityLevel: "strict", flowchart: {htmlLabels: false}, theme})`; `render(id, code)` → SVG string → `<img alt="Diagram" src="data:image/svg+xml;base64,…">` with `max-width: 100%`; on error shows the code and the message; code over 50 000 characters isn't rendered |
| `wikiLinks.ts` | pure: the three regexes from Links, `refsIn(text)`, `hintLineRefs(text)` |
| `WikiEditor.tsx` | title, path (new pages only; prefilled by `slugify(title)` from `slug.ts`), scope (new pages), tags input, `<textarea>`, live preview (`WikiMarkdown`, debounced 300 ms); Save with `baseEtag`; `wiki_conflict` → a dialog "Changed since you opened it" with Reload / Overwrite; leaving with unsaved changes asks |
| `MovePageDialog.tsx`, `DeletePageDialog.tsx` | move (new path, rewrite checkbox), delete confirm |
| `BacklinksPanel.tsx` | backlinks grouped by scope, outgoing broken links listed under "Broken links" |
| `graphLayout.ts` | pure deterministic force layout: `layout(nodes, edges, {width, height, iterations: 300, seed})` → positions; Fruchterman-Reingold with a seeded PRNG (mulberry32) |
| `WikiGraph.tsx` | SVG of the layout (`viewBox`, `width: 100%`), nodes coloured by scope kind, missing nodes dashed; page graph (root + depth 1-3 control) and whole-wiki graph; zoom in/out/reset buttons; tap/click a node opens it |
| `WikiSearch.tsx` | query input with a syntax help popover (the filters table), scope chips (multi-select), sort select, results with title, scope chip, path, snippet with `<mark>` from `highlights` (rune offsets via `Array.from`), "n results" |
| `WikiCheck.tsx` | broken links (page, text, line, reason) and orphans, each opening the page |
| `ProjectTag.tsx` | in the agent's `EntryPane`: a chip "Project: infra (inherited from orch)"; Edit opens a dialog with an autocomplete of `wiki_projects` names, Set / Clear (no project) / Inherit (unset) |
| `ConversationWiki.tsx` | in `ConversationView` beside `ConversationArtifacts`: "Wiki pages in this conversation" chips from `wiki_conversations`, polled every 15 s; a chip dispatches `wikiLinkOpened` |
| `WikiConversations.tsx` | on a page: the conversations that read or cited it (open the agent) |

Navigation: `Section` gains `"wiki"` after `"artifacts"` (rail label
"Wiki", a book icon in the same stroke style). `wikiLinkOpened` sets
`section = "wiki"` and `narrowPane = "detail"` (add to `linkTypes` in
`uiSlice.ts`), and `wiki/pageSelected` to `pickedTypes`. In-app links:
`ws-wiki:<id>` (`ConversationView` and `LinkedText` render `@wiki:`
references as `WikiRef` chips that dispatch `wikiLinkOpened`; the hint line
becomes a chip row like the artifact hint). `ReplyBox` calls `wiki_cite`
after sending a reply that contains `@wiki:` references, as it does
`artifact_cite`.

**Phone width (≤ 720 px)** — required for every wiki component, checked by
the screenshot child:

- No horizontal page scroll at 360 px and 390 px wide: long paths and
  titles wrap (`overflow-wrap: anywhere`); code blocks and tables scroll
  inside their own box (`overflow-x: auto`, `max-width: 100%`); Mermaid
  images and the graph SVG are `max-width: 100%`.
- Every button, chip, tree row, result row, tab and menu item is at least
  40 px tall (and chips at least 40 px wide) inside `@media (max-width: 720px)`.
- List and detail switch with `narrowPane` like the other sections; the
  editor shows Edit / Preview tabs instead of two columns; the backlinks
  panel stacks below the body.
- Inputs are full width; dialogs fit the viewport.

**Mock**: `desktop/test/tauri-mock.js` (committed, used by the screenshot
child and by Playwright) gains handlers for all 15 commands with sample
data: three scopes (`repo:github.com/acme/app`, `project:infra`, `local`)
plus `global` with status `stale`; at least 8 pages including nested paths,
a page with a Mermaid flowchart, a page with a broken link, an orphan, a
page with 3 backlinks; search results with highlights; a graph of those
pages; projects `infra` and `docs` with an inherited workspace; one
conversation with two wiki pages. Test hooks on `window.__wikiMock`
(`conflictNext()` makes the next `wiki_put` answer `wiki_conflict`).

## Import from Outline

Optional, last (T22). `internal/wiki/outline` and
`ws machine wiki import-outline` / `ws wiki import-outline`.

**Input**: an Outline "Markdown" export, as a `.zip` or an unpacked
directory. Layout: one folder per collection; a document is
`<Title>.md`; its children are in a folder `<Title>/` beside it;
attachments under `uploads/` (ignored). Content may start with `# <Title>`.

**Mapping**:

- Path: `--prefix` + each folder and file name through `wiki.Slugify`
  (collection folder included), `.md` removed; depth over 8 keeps the
  first 7 segments and joins the rest with `-` (warning). Duplicate paths
  get `-2`, `-3`.
- Title: the file name without `.md`; a leading `# <same title>` line is
  removed from the body.
- Front matter: new `id`, `title`, `tags: [outline]`, extra keys
  `outline_path` (the archive path) and, with `--map`, `outline_id`.
- Links: `[text](/doc/<slug>-<urlId>)`, `[text](https://<any host>/doc/<slug>-<urlId>)`
  and the same with `#fragment` become `[[<new path>|text]]` (`#fragment`
  kept). `urlId` is the last 10 characters after the final `-`. With
  `--map <json>` (a JSON array `[{"id","urlId","title"}]`, e.g. from the
  Outline API) the link's `urlId` → title → imported page is exact;
  without it, `<slug>` is compared with `outlineSlug(title)` of every
  imported page (lower-case, runs of non-alphanumerics → `-`, trimmed); a
  unique match wins, else the link is left as is and reported in
  `links.unresolved`.
- Mentions `@[Name](mention://…)` become `@Name`. Attachment links
  (`/api/attachments.redirect?id=…`, `uploads/…`) are kept and reported as
  warnings.
- Existing page at the target path: skipped with reason `exists` (no
  overwrite in v1).

**Hostile input** (E11): see constraints.md C10 (zip-slip, sizes, counts,
symlinks, depth).

Output:

```json
{
  "imported": [{"source": "Agent Handbook/Procedures/Git workflow.md", "page": {summary}}],
  "skipped": [{"source": "uploads/x.png", "reason": "not_markdown"}],
  "links": {"rewritten": 120, "unresolved": [{"source": "…", "text": "[x](/doc/foo-AbCdEf1234)"}]},
  "dry_run": false,
  "warnings": []
}
```

`--dry-run` writes nothing and lists what it would import.

## State layout

New rows for `docs/state.md` (T15 adds them):

| Path | What | Written |
| --- | --- | --- |
| `wiki/local/pages/<path>.md` | local pages | by `ws wiki`/`ws machine wiki` writes, under `wiki/local/.lock` |
| `wiki/local/index.gob`, `.trash/` | derived index; deleted pages for 30 days | by any wiki command that finds it stale; by `rm` |
| `wiki/projects/<name>/project.toml`, `pages/`, `index.gob`, `.trash/`, `.lock` | a project's record and pages | registry by `project set`/`add`, `ws claude --project`; pages as local |
| `wiki/cache/repo/<hash>/index.gob`, `checkout` | derived index of a checkout's `docs/wiki/` | by wiki commands; pruned when the checkout is gone |
| `wiki/cache/global/meta.json`, `pages/<id>.md`, `index.gob` | offline cache of the global wiki | by global reads and `ws wiki sync` |
| `wiki/links/<id>.json` | reads and citations of a page, ≤ 500 entries | by `get`, prompts, `cite`, `scan record`, under `wiki/links/.lock` (2 s wait) |
| `state/<id>/project.toml` | the workspace's project tag | by `ws claude --project`, `ws machine spawn` (inherited), `ws wiki project set|clear|unset`; deleted with `state/<id>/` |
| `state/<id>/wiki-citations.json` | the desktop's wiki scan cursor and seen pairs | by `ws wiki scan record`; deleted with `state/<id>/` |
| `<workspace>/.ws-wiki/<scope>/<path>.md` | a page copied for an agent | by `ws machine wiki get` |
| `<checkout>/docs/wiki/<path>.md` | repo pages | by wiki writes in that scope (0644), committed by the user |
