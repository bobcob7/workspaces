# Tasks: wiki

Builds [ADR 0088](../../adrs/0088-wiki.md) as specified in
[design.md](design.md). **Read first:** design.md (types, formats,
grammars, JSON, commands; the section each task names) and
[constraints.md](constraints.md) (pinned values `C1`-`C12`, limits, what
the pod can run). Each task names the design sections and constraint rows
it needs; it doesn't need the rest.

## Rules for every task

- **One task per branch**: `feat/wiki-tN`, cut from `feat/wiki` (or from
  the branch the orchestrator names). Push it; don't open a PR.
- **Only the files listed** under the task's "Files". No task edits
  another task's files except where its spec says so (named under "Also
  edits"). If you need another file, stop and say so in the report.
- **No `Co-Authored-By` trailer and no Claude/AI attribution** in commits,
  code, docs or reports. This project rule overrides the built-in
  implementer role. Commit messages: imperative, conventional prefix
  (`feat:`, `fix:`, `test:`, `docs:`), first line ≤ 72 characters.
- **Go** (Handbook › Language Standards › Go; constraints.md C6): no blank
  lines inside function bodies; early returns; small functions; `ctx`
  first; no `init()`, no package-level mutable state; doc comments on
  every exported name, ending with a period; errors wrapped
  `fmt.Errorf("reading %s: %w", …)`; `encoding/json/v2` in
  `internal/wiki/...`, `encoding/json` in `internal/cli`.
- **Tests** (Handbook › Go: Testing / TypeScript: Testing): one test file
  per source file; `Test<Receiver>_<Method>` with `t.Run` per behaviour;
  testify `require`/`assert`; `t.Context()`, `t.TempDir()`; `t.Parallel()`
  only for filesystem, network or process tests; mocks only from moq;
  vitest + Testing Library, queries by role/label/text, user-event.
- **Mutation check (E4, C12)**: before PASS, apply each mutation the task
  lists (and any you think of) to the code under test, run the task's test
  command, confirm a test fails, restore, and report every mutation with
  the test that caught it, plus survivors.
- **Heavy checks one at a time**: `go test -p 2`, `npm test --
  --maxWorkers=2 --testTimeout=60000`, `cargo test -j 2`. Commit and push
  after each file you finish and before the slowest suite. Run `make lint`
  once, last.
- **Never wait on a permission prompt**: if a command is refused, find
  another way or list it under `## Not run here` in your report. If a
  command was killed, say so; never claim it passed. Record PASS if
  everything that could run passed.
- **Never wait with a loop on `pgrep -f <pattern>`** (it matches itself).
  Run long jobs as background commands and wait for the completion notice,
  or `wait` on a PID. Before `ws machine result`, make sure no background
  job of yours is still running.
- **Output JSON**: `snake_case`, RFC 3339 UTC to the second, `null` for no
  value (never a missing field), `[]` for an empty list, `warnings` on
  every top-level object; exactly the shapes in design.md.
- **Node**: desktop tasks need Node 24.12.0 (C1 has the commands).
- Report with `ws machine result <VERDICT> --file <report>`.

## Order

```
T1 ─┬─ T2 ─┐
    ├─ T3 ─┼─ T4 ─┐
    ├─ T5 ────────┴─ T6 ─┬─ T8 ─ T9 ─ T10 ─ T11 ─ T12 ─┬─ T14 ─┬─ T15 (docs)
    └─ T7 ───────────────┘                             │        ├─ T16 ─ T17 ─ T18 ─ T19 ─ T20
                         T6 ─ T13 ─────────────────────┘        ├─ T21 (e2e)
                                                                 └─ T22 (optional, late)
```

| Task | What | Depends on | Parallel | Size | Heavy |
| --- | --- | --- | --- | --- | --- |
| T1 | `internal/wiki` core: scopes, ids, paths, front matter, refs, errors, store types | – | – | | |
| T2 | `internal/wiki/links`: extraction, resolution, rewrite, graph types | T1 | T2 ∥ T3 ∥ T5 ∥ T7 | | |
| T3 | `internal/wiki/search`: tokens and query parser | T1 | T3 ∥ T2 ∥ T5 ∥ T7 | small | |
| T4 | `internal/wiki/search`: index, ranking, snippets, persistence | T2, T3 | – | | |
| T5 | `internal/wiki/fsstore`: files, scan, CRUD, trash; `Paths.Wiki` | T1 | T5 ∥ T2 ∥ T3 ∥ T7 | | |
| T6 | `fsstore`: index upkeep, search, links, backlinks, graph, check, move rewrite | T4, T5 | – | | |
| T7 | `internal/wiki/projects`: tags, inheritance, registry | T1 | T7 ∥ T2 ∥ T3 ∥ T5 | small | |
| T8 | `internal/wiki/hub`: caller scopes, access, cross-scope get/search/links/graph | T6, T7 | T8 ∥ T13 | | |
| T9 | CLI read: error codes (4), `ws machine wiki get/search/list/scopes/project`, hidden `ws wiki` root and read verbs, 6 guides | T8 | T9 ∥ T13 | | heavy |
| T10 | CLI write: codes (3), `create/update/mv/rm/links/graph/check`, `ws wiki put/mv/rm/…`, 7 guides, runner guard | T9 | T10 ∥ T13 | | heavy |
| T11 | Projects in the CLI: `ws wiki project …`, `ws claude --project`, inheritance on spawn | T10 | T11 ∥ T13 | | heavy |
| T12 | References and conversations: `internal/wiki/convo`, prompt hints, reads, `cite`, `scan`, `conversations`, `show` | T11 | T12 ∥ T13 | | heavy |
| T13 | `internal/wiki/wikihttp`: protocol types and server handler | T6 | T13 ∥ T8…T12 | | |
| T14 | Global: client, offline cache, `[wiki.global]`, `ws wiki serve`, `ws wiki sync`, hub wiring | T12, T13 | – | | heavy |
| T15 | Docs: tools pages, state, config layout, README | T14 | T15 ∥ T16 ∥ T21 | | |
| T16 | Desktop backend: `wiki.rs` (15 commands), dispatch, `wiki_citations.rs`, `api.ts` | T14 | T16 ∥ T15 ∥ T21 | | heavy (cargo) |
| T17 | UI 1: **committed Tauri mock**, slice, Wiki section, tree, page view, Markdown + Mermaid | T16 | T17 ∥ T21 | | heavy (vitest) |
| T18 | UI 2: editor with live preview, conflict, move, delete | T17 | T18 ∥ T21 | | heavy (vitest) |
| T19 | UI 3: backlinks panel, page and whole-wiki graph, check view | T18 | T19 ∥ T21 | | heavy (vitest) |
| T20 | UI 4: search, project tagging, conversation links | T19 | T20 ∥ T21 | | heavy (vitest) |
| T21 | e2e: real `ws` with `ws wiki serve` on loopback; `make e2e-wiki` | T14 | T21 ∥ T15…T20 | small | heavy (e2e) |
| T22 | Optional, last: `import-outline` | T14 (run after T20) | – | | heavy |

"Parallel" means the files are disjoint; the orchestrator still runs at
most **one heavy child at a time** (8 GB pod rule). T13 may run beside
any of T8-T12 because it touches only `internal/wiki/wikihttp/`.

---

## T1. `internal/wiki` core

- **Depends on:** nothing. **Constraints:** C6, C11, C12.
- **Design:** Data model, Page files, Page identity, Conversation
  references › Reference syntax, Backend interface (the request/result
  types and the error table).

### Files

Create, each with its `_test.go`: `internal/wiki/wiki.go` (package doc,
limits), `scope.go`, `id.go`, `path.go`, `frontmatter.go`, `page.go`,
`ref.go`, `errors.go`, `store.go` (request/result types). Nothing else.

### Signatures

```go
// wiki.go
const (
	MaxPageBytes        = 1 << 20
	MaxFrontMatterBytes = 8 << 10
	MaxExtraKeys        = 32
	MaxExtraString      = 1024
	MaxListItems        = 64
	MaxTitleRunes       = 200
	MaxTags             = 32
	MaxAliases          = 32
	MaxPathBytes        = 200
	MaxPathSegments     = 8
	MaxSegmentBytes     = 64
	MaxPages            = 10_000
)
// scope.go: ScopeKind, KindRepo/KindProject/KindLocal/KindGlobal, Scope,
func ParseScope(s string) (Scope, error)
func (s Scope) String() string
func (s Scope) DirName() string
func ValidProjectName(name string) bool
func ValidRepoID(id string) bool
// id.go
func NewID(random io.Reader) (string, error)
func ValidID(id string) bool
func ProvisionalID(scope Scope, path string) string
// path.go
func ValidPath(p string) error          // ErrInvalid with the reason
func Slugify(title string) string
func ValidTag(t string) bool
// frontmatter.go
func Parse(scope Scope, path string, data []byte, modTime time.Time) (*Page, error)
func Render(p *Page) []byte
func ETag(data []byte) string           // "sha256:<hex>"
// page.go: Page, Summary, (p *Page) Summary(), (s Summary) Ref()
// ref.go
type Ref struct { Scope *Scope; Path, ID, Fragment string }
func ParseRef(s string) (Ref, error)
func FindRefs(text string) []Ref        // skips fenced code, inline code, HTML comments
func (r Ref) String() string
func HintLine(refs []Ref) string
const HintMarker = `run "ws machine wiki get <ref>"`
func AppendHint(prompt string) (string, []Ref) // no second hint when HintMarker is present
// errors.go: ErrInvalid, ErrNotFound, ErrExists, ErrConflict, ErrFull, ErrForbidden, ErrUnreachable,
// ExistsError{ID}, ConflictError{ETag, Reason}, ForbiddenError{Reason}, UnreachableError{Reason, Endpoint, Err};
// each typed error's Is(target) matches its sentinel; UnreachableError unwraps Err.
// store.go: PageRef, ListOptions, ListResult, PutRequest, PutResult, MoveRequest, MoveResult, DeleteResult
```

`Parse` implements design.md › Page files exactly (YAML via
`go.yaml.in/yaml/v3` into a `yaml.Node`, walked; anchors, aliases and
custom tags → `ErrInvalid`). No front matter → title from the first
`# ` heading, else the last path segment; no `id` → `ProvisionalID`,
`IDProvisional = true`. `FindRefs` skips code with a private
`stripCode(text) string` in `ref.go` that replaces code and HTML comments
with spaces, so offsets and line numbers survive. T2 keeps its own copy in
`links` (deliberate duplication, each tested; `links` must not depend on an
unexported helper of `wiki`).

### Acceptance

- `ParseScope` accepts exactly the four forms; `repo:` needs exactly
  three `/`-separated parts; `String(ParseScope(x)) == x` for valid `x`.
- `Parse(Render(p))` round-trips a page with every field and 3 extra keys
  of each allowed type.
- Every row of design.md's name-rules table has a passing and a failing
  case, including the C11 traversal strings (`../x`, `a/../../x`,
  `/etc/passwd`, `a\b`, `C:x`, `a/./b`, `x.md`).
- Each limit in `wiki.go` is tested at the limit and one past it (front
  matter 8 KiB, 32 extra keys, page 1 MiB, path 200 B, 8 segments).
- `FindRefs` finds `@wiki:local/a`, `@wiki:project:infra/x/y`,
  `@wiki:repo:github.com/o/n/docs-page`, `@wiki:wp-0123456789ab#h`, drops
  trailing `.`/`,`/`)`, dedups, and ignores refs in ```` ``` ```` fences
  and backticks.
- `AppendHint` output equals design.md's hint line byte for byte.

### Verify

```bash
go build ./... && go test -p 2 -count=1 ./internal/wiki/ && make lint
```

**Mutations** (each must fail a test): in `ValidPath` drop the `..`
check; in `ParseScope` accept two repo segments; in `Parse` skip the
anchor refusal; in `FindRefs` stop skipping fenced code; in `Slugify` keep
upper case.

---

## T2. `internal/wiki/links`

- **Depends on:** T1. **Parallel:** T2 ∥ T3 ∥ T5 ∥ T7. **Constraints:**
  C6, C11, C12.
- **Design:** Links (all), Link graph (types only).

### Files

Create with tests: `internal/wiki/links/extract.go`, `resolve.go`,
`rewrite.go`, `graph.go` (types `Graph`, `Node`, `GraphEdge`,
`GraphOptions`, `BacklinkEdge`, `CheckResult` + `BuildGraph`). Nothing
else.

### Signatures

As in design.md › Links (`Kind`, `Raw`, `Extract`, `Table`, `Resolved`,
`Resolve`, status constants) plus:

```go
const MaxLinksPerPage = 2000
func Rewrite(body, pagePath, oldPath, newPath string, scope wiki.Scope) (string, int)

// CheckResult is one scope's check.
type CheckResult struct {
	Broken      []Problem
	Unresolved  []Problem
	Orphans     []wiki.Summary
	Provisional []wiki.Summary
}
type Problem struct {
	Page   wiki.Summary
	Raw    Raw
	Reason string
}

// BuildGraph makes the graph of pages and their resolved links: dedups
// edges per (from, to, kind) with a count, adds missing nodes for broken
// targets, computes degree, applies Root/Depth (BFS both directions) and
// the node limit (highest degree kept, Truncated).
func BuildGraph(pages []wiki.Summary, edges []ResolvedEdge, opts GraphOptions) Graph
type ResolvedEdge struct {
	From     wiki.Summary
	Resolved Resolved
}
```

### Acceptance

- A table test with at least 25 inputs covering every row of design.md's
  syntax table and target classification: labels, fragments, images to
  `.md`, external URLs ignored, `#only` ignored, non-`.md` relative links
  ignored, `../` relative links, `/abs.md`, percent-encoding, `wiki:` with
  each scope kind, `wiki:wp-…`, `@wiki:` refs with trailing punctuation,
  links inside ```` ``` ````, `~~~`, inline code and `<!-- -->` ignored,
  line numbers right after a fenced block.
- 2001 links → 2000 and `truncated`.
- `Resolve`: id > path > alias > title order; ambiguous title → broken
  `ambiguous`; nil table → `unknown`/`scope_unavailable`; `outside_scope`.
- `Rewrite` keeps labels, fragments, relative style, and leaves title
  links, code and other scopes' links alone.
- `BuildGraph`: dedup with count, missing node ids
  `missing:<scope>/<target>`, depth 1 vs 2, limit truncation.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/links/ && make lint
```

**Mutations:** make the fence closer accept a shorter fence; swap path and
alias order in `Resolve`; drop the `..` check for relative links; in
`BuildGraph` don't dedup edges.

---

## T3. `internal/wiki/search`: tokens and query parser — small

- **Depends on:** T1. **Parallel:** T3 ∥ T2 ∥ T5 ∥ T7. **Constraints:**
  C6, C11, C12.
- **Design:** Search › Tokens, Query grammar (filters table: the parser
  only validates values; T4 evaluates them).

### Files

`internal/wiki/search/token.go`, `query.go` and their tests. Nothing else.

### Signatures

```go
func Tokens(s string) []string
func Parse(q string) (Node, error) // errors wrap wiki.ErrInvalid and are *ParseError
type ParseError struct{ Column int; Msg string }
func (e *ParseError) Error() string
func (e *ParseError) Is(target error) bool // wiki.ErrInvalid
// Node, And, Or, Not, Word, Phrase, Filter as in design.md; each has String().
const (
	MaxQueryBytes = 1024
	MaxAtoms      = 64
	MaxDepth      = 16
)
func ParseDateFilter(value string, now time.Time) (op string, at time.Time, err error)
```

Filter value checks at parse time: `updated`/`created` must parse with
`ParseDateFilter` (`YYYY-MM-DD`, RFC 3339, `<n>h|d|w`, with optional
`>`, `<`, `>=`, `<=`; relative values mean `>=` now−n); `is` ∈
`orphan, broken, provisional, stale`; `scope` parses with
`wiki.ParseScope` or is `project`/`repo`; `id` is `wiki.ValidID`;
`tag` is `wiki.ValidTag`; `fm.<key>` key is a valid front-matter key.

### Acceptance

- Precedence: `a b OR c` = `Or(And(a,b), c)`; `-a b` = `And(Not(a), b)`;
  `NOT (a OR b)`; `and`/`or` lower case are words; `foo:bar` → two words.
- `Parse(n.String())` equals `n` for 15+ queries (round-trip table).
- Every error case in design.md has a test with its column.
- Limits at and past `MaxQueryBytes`, `MaxAtoms`, `MaxDepth`.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/search/ && make lint
```

**Mutations:** make `OR` bind tighter than implicit `AND`; accept a
lower-case `or` as operator; drop the depth check.

---

## T4. `internal/wiki/search`: index, ranking, snippets, persistence

- **Depends on:** T2, T3. **Constraints:** C6, C11, C12.
- **Design:** Search › Index, Ranking, Snippets (and the filters table for
  evaluation).

### Files

Create with tests: `internal/wiki/search/index.go`, `rank.go`,
`snippet.go`, `persist.go`. Nothing else.

### Signatures

As in design.md › Index (`Index`, `Doc`, `Posting`, `FileStat`,
`Build`, `Upsert`, `Remove`, `Load`, `Save`, `Search`, `Options`,
`GraphFacts`, `Hit`, `Result`) and `Snippet`. `FileStat{Size int64; ModTime int64; SHA256 string}`.
`ErrStale` (exported sentinel) from `Load` for another version or a decode
error.

### Acceptance

- Ranking tests with a fixed `Now` and hand-computed expectations:
  a title match outranks a body-only match; a rarer term outranks a common
  one; two pages equal but for `updated_at` order by recency; `NOT`
  excludes; phrase `"a b"` matches "a b" and not "b a"; prefix `dep*`
  matches `deploy`; filter-only queries sort by `updated_at` desc; sort
  `title` and `updated`; `total` before the limit.
- Every filter in design.md's table (with a `GraphFacts` fake) has a
  matching and a non-matching page.
- Snippet: window with the most distinct terms; `…` at cut ends; rune
  offsets correct for a text with multibyte runes (`é`, `日本`); Markdown
  flattened.
- `Save`/`Load` round-trip; a version-2 gob → `ErrStale`; random bytes →
  `ErrStale`; `Remove` + `Save` compacts past 10 % tombstones.
- A benchmark-free size test: 2000 generated pages index and search
  under 5 s on the pod (assert loosely; skip with `testing.Short()`).

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/search/ && make lint
```

**Mutations:** set the title weight to 1.0; drop the `+ 0.5` in idf;
remove the recency factor; make snippet highlights byte offsets; skip the
phrase consecutiveness check.

---

## T5. `internal/wiki/fsstore`: files, scan, CRUD, trash

- **Depends on:** T1. **Parallel:** T5 ∥ T2 ∥ T3 ∥ T7. **Constraints:**
  C4 (`Paths.Wiki` only), C6, C11, C12.
- **Design:** Scopes › Page directories, Backend interface (Get, List,
  Put, Move without rewrite, Delete), Decisions W4-W7.

### Files

Create with tests: `internal/wiki/fsstore/store.go`, `files.go`,
`scan.go`, `trash.go`. **Also edits** `internal/config/paths.go` and
`paths_test.go` (add `Wiki`, C4).

### Signatures

```go
type Options struct {
	Random    io.Reader
	Now       func() time.Time
	Log       *slog.Logger
	TrashDays int  // default 30; 0 for none (repo scope)
	FileMode  fs.FileMode // 0600, or 0644 for repo scope
	DirMode   fs.FileMode // 0700, or 0755 for repo scope
	LockWait  time.Duration // default 5 s
}
func Open(scope wiki.Scope, pageDir, metaDir string, opts Options) (*Store, error)
func (s *Store) Scope() wiki.Scope
func (s *Store) Get(ctx context.Context, ref wiki.PageRef) (*wiki.Page, error)
func (s *Store) List(ctx context.Context, opts wiki.ListOptions) (wiki.ListResult, error)
func (s *Store) Put(ctx context.Context, req *wiki.PutRequest) (*wiki.PutResult, error)
func (s *Store) Move(ctx context.Context, req *wiki.MoveRequest) (*wiki.MoveResult, error) // Rewrite ignored until T6
func (s *Store) Delete(ctx context.Context, id, baseETag string) (*wiki.DeleteResult, error)
// scan.go
type scanned struct { page *wiki.Page; stat fileStat }
func (s *Store) scan(ctx context.Context) ([]scanned, []string, error) // pages + warnings
```

T5 must **not** import `internal/wiki/search` (T4 may not have merged):
define `fileStat{size int64; modTime int64; sha256 string}` in
`files.go`; T6 replaces it.

Behaviour (design.md): every file operation through one `*os.Root` on the
page directory (create the directory on first write); symlinks skipped
with a warning and refused on write; atomic temp-file writes; scope lock
via `internal/lockfile` with `LockWait` → `ConflictError{Reason: "busy"}`;
duplicate ids per W4 rule; `Put` sets `created_at`/`updated_at`, draws an
id on create, checks `BaseETag`, `CreateOnly` (path or alias taken →
`ExistsError`), 10 000-page limit → `ErrFull`; `Move` checks the new path
is free, appends the old path to `aliases` (max 32, oldest dropped);
`Delete` moves the file to `<metaDir>/.trash/<id>-<UTC yyyymmddThhmmssZ>.md`
(none when `TrashDays == 0`) and prunes trash older than `TrashDays` on
each write; empty directories removed after move/delete; `.tmp-*`,
dot-files and non-`.md` files skipped; scan depth 8.

### Acceptance

- CRUD round trip with a fixed `Random` and `Now`.
- Conflict: stale `BaseETag` → `ConflictError` with the current etag.
- `CreateOnly` on a taken path and on a taken alias → `ExistsError`.
- Hostile: a symlink file and a symlinked directory inside the page dir
  (pointing inside and outside) are skipped on scan and refused on write;
  `Put` with each C11 traversal path is `ErrInvalid`; nothing is written
  outside `t.TempDir()` (assert the parent dir is unchanged).
- A hand-written file without front matter gets a provisional id and is
  listed; two files with the same id → the later path gets its
  provisional id and a warning.
- Trash pruning by age with an injected `Now`; repo mode (`TrashDays 0`,
  0644) deletes without trash.
- `TestNewPaths` updated.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/fsstore/ ./internal/config/ && make lint
```

**Mutations:** skip the symlink check in scan; ignore `BaseETag`; don't
append the alias on move; write the trash file without the timestamp
(collision) and see a test fail.

---

## T6. `fsstore`: index upkeep, search, links, graph, check, move rewrite

- **Depends on:** T4, T5. **Constraints:** C6, C11, C12.
- **Design:** Scopes (index and lock), Link graph, Search (Options,
  GraphFacts), Backend interface (Search, Outgoing, Backlinks, Table,
  Graph), W5.

### Files

Create with tests: `internal/wiki/fsstore/indexer.go`, `graph.go`.
**Also edits** T5's `store.go`, `scan.go`, `files.go` (and their tests):
switch `fileStat` to `search.FileStat`, add the methods below, make
`Move` honour `Rewrite`.

### Signatures

```go
func (s *Store) Index(ctx context.Context) (*search.Index, []string, error) // load index.gob, re-stat files, upsert changed, remove gone, save when changed (under the lock; if the lock is busy, use the fresh in-memory index without saving)
func (s *Store) Search(ctx context.Context, q search.Node, opts search.Options) (*search.Result, error)
func (s *Store) Outgoing(ctx context.Context, id string) ([]links.Raw, error)
func (s *Store) Backlinks(ctx context.Context, target wiki.Summary) ([]links.BacklinkEdge, error)
func (s *Store) Table(ctx context.Context) (links.Table, error)
func (s *Store) Graph(ctx context.Context, opts links.GraphOptions) (*links.Graph, error)
func (s *Store) Check(ctx context.Context, backlinksFrom func(wiki.Summary) int) (*links.CheckResult, error)
func (s *Store) FixIDs(ctx context.Context) ([]wiki.Summary, error) // writes ids into provisional pages
```

`Search` supplies `GraphFacts` for its own scope and `Body` for phrases and
snippets. `Backlinks` matches by id, path, alias and title within this
scope's stored links whose target scope is `target.Scope` (or unscoped
links when `target.Scope == s.Scope()`). `Check` takes a callback for
cross-scope backlink counts (the hub passes one; tests a fake).

### Acceptance

- Index freshness: edit a page file by hand (new mtime/size) → the next
  `Search` sees the change; delete a file → gone; corrupt `index.gob` →
  rebuilt with no error; a second store on the same dir reads the saved
  index.
- Backlinks via path, alias (after `Move`), id, and title links.
- `Move` with `Rewrite` updates same-scope linking pages (`Rewritten`
  lists them, their etags change) and leaves other scopes' syntax alone.
- `Check`: broken, unresolved (cross-scope target), orphans (excluding
  `index`), provisional; `FixIDs` writes ids and they are stable after.
- `Graph` over 5 pages with a broken link has the missing node.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/fsstore/ && make lint
```

**Mutations:** never re-stat files (always trust `index.gob`); skip alias
matching in `Backlinks`; count `index` as an orphan; skip rewriting in
`Move`.

---

## T7. `internal/wiki/projects` — small

- **Depends on:** T1. **Parallel:** T7 ∥ T2 ∥ T3 ∥ T5. **Constraints:**
  C6, C10 (`workspace.toml` untouched), C12.
- **Design:** Projects and inheritance (all but the CLI bullets).

### Files

`internal/wiki/projects/tag.go`, `registry.go` and tests. Nothing else.

### Signatures

As in design.md (`Tag`, `ReadTag`, `WriteTag`, `RemoveTag`, `Effective`,
`Effective` struct) plus:

```go
type Project struct {
	Name, Description string
	CreatedAt         time.Time
}
func Ensure(wikiDir, name string, now time.Time) (Project, error) // creates projects/<name>/project.toml if missing
func Add(wikiDir, name, description string, now time.Time) (Project, error) // ErrExists when present
func List(wikiDir string) ([]Project, []string, error)               // sorted; bad records → warnings
```

TOML through `github.com/BurntSushi/toml` (as `internal/workspace`),
strict (unknown keys and newer versions → `ErrInvalid`); files 0600 via
temp + rename; `state/<id>/` must already exist for `WriteTag`
(`wiki.ErrNotFound` otherwise).

### Acceptance

- `Effective`: own `set`; own `cleared` stops; no file → parent's;
  grandparent's (`source "ancestor"`, `From` = that workspace); a cycle and
  65 hops stop with none; a parent without `state/` stops; a bad file is
  an error wrapping `ErrInvalid` and no project.
- Round trips for tags and registry; `List` skips a directory with a bad
  record with a warning.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/projects/ && make lint
```

**Mutations:** ignore `cleared`; remove the hop limit (test must time out
quickly: give the test a 5 s context or loop guard assertion); accept an
unknown TOML key.

---

## T8. `internal/wiki/hub`

- **Depends on:** T6, T7. **Parallel:** T8 ∥ T13. **Constraints:** C6,
  C11, C12.
- **Design:** Scopes › Visible scopes, Decisions W8, W9, W13, W16, Link
  graph (cross-scope), Search (cross-scope filters), Backend interface.

### Files

Create with tests: `internal/wiki/hub/interfaces.go` (the `Backend`
interface and a `//go:generate go tool moq -out moq_test.go . Backend`
line), `moq_test.go` (generated), `hub.go`, `caller.go`, `merge.go`.

### Signatures

```go
type Caller struct {
	Person    bool
	Workspace *workspace.Workspace
	Project   string
	Remote    bool
}
type Config struct {
	WikiDir string                  // CONFIG_DIR/wiki
	Global  Backend                 // nil when not configured (T14 sets it)
	GlobalSkip func() bool          // true while within 60 s of a failure (T14); nil = never
	Now     func() time.Time
	Random  io.Reader
	Log     *slog.Logger
}
func New(cfg Config, caller Caller) *Hub
type ScopeStatus struct {
	Scope    wiki.Scope
	Writable bool
	Status   string // "ok", "stale", "offline"
	Reason   string
	Pages    int
	Dir      string // repo scopes only
	CachedAt *time.Time
}
func (h *Hub) Scopes(ctx context.Context) ([]ScopeStatus, []string, error)
func (h *Hub) Backend(ctx context.Context, s wiki.Scope) (Backend, error) // access checks (W8, W13)
func (h *Hub) Resolve(ctx context.Context, ref wiki.Ref) (Backend, *wiki.Page, []string, error) // W9 order; warnings name other matches
func (h *Hub) ResolvePathOrRef(ctx context.Context, arg string) (Backend, *wiki.Page, []string, error) // bare path or any ParseRef form
func (h *Hub) Search(ctx context.Context, q string, scopes []wiki.Scope, opts search.Options) (*search.Result, []ScopeStatus, error)
func (h *Hub) Outgoing(ctx context.Context, p *wiki.Page) ([]links.Resolved, error)
func (h *Hub) Backlinks(ctx context.Context, p *wiki.Page) ([]links.BacklinkEdge, error)
func (h *Hub) Graph(ctx context.Context, scopes []wiki.Scope, opts links.GraphOptions) (*links.Graph, error)
func (h *Hub) Check(ctx context.Context, scopes []wiki.Scope, fixIDs bool) (*links.CheckResult, []wiki.Summary, error)
```

The hub opens file-backed stores with `fsstore.Open` per design.md's
page-directory table (repo: `<ws.Path>/<repo.Path>/docs/wiki`, 0644/0755,
no trash; repo cache dir by the SHA-256 of the checkout path, writing the
`checkout` file; prune stale repo caches on any repo write). Cross-scope
`GraphFacts` for search: built from every visible scope's links. Merge per
W16.

### Acceptance (moq backends and real `fsstore` in `t.TempDir()`)

- Visible scopes and order for: an agent with two repos and a project; an
  agent with no project; a person with `--workspace`; a person seeing all
  projects; global present/absent; `Remote` → project/local refused with
  `UnreachableError{Reason: "remote_environment"}`.
- Access: agent → other project `ForbiddenError{other_project}`; repo not
  in its workspace `{not_in_workspace}`.
- Resolve: bare path found in repo before project; id ref across scopes;
  ambiguous id → first in order plus a warning.
- Search merge: normalisation and tie order (W16); a backend error for
  global → status `offline`, other results kept; `GlobalSkip` true →
  global not called.
- Cross-scope backlinks: a local page linking `[[wiki:project:infra/a]]`
  appears in project page `a`'s backlinks; `Check` counts it (not an
  orphan).

### Verify

```bash
go generate ./internal/wiki/hub/ && go test -p 2 -count=1 ./internal/wiki/hub/ && make lint
```

**Mutations:** put `local` before `project` in the order; skip the
other-project check; don't normalise scores; ignore cross-scope backlinks
in `Check`.

---

## T9. CLI read commands — heavy

- **Depends on:** T8. **Parallel:** T9 ∥ T13. **Constraints:** C2 (T9's 4
  codes), C3, C6, C12.
- **Design:** `ws machine wiki` reference (get, search, list, scopes,
  project, exit codes); `ws wiki` scopes, list, search and show (show
  prints `"conversations": []` until T12); Error codes; W8, W9.

### Files

Create with tests: `internal/cli/wiki.go` (hidden `ws wiki` root,
`wikiError`, the caller → `hub.Caller` builder, JSON types shared by both
command sets), `internal/cli/wiki_read.go` (get/search/list/scopes/show
for people), `internal/cli/machine_wiki.go` (`ws machine wiki` root and
its read commands), guides `internal/cli/guides/ws-machine-wiki.md`,
`ws-machine-wiki-get.md`, `-search.md`, `-list.md`, `-scopes.md`,
`-project.md`. **Also edits** (C2, C3): `errors.go`, `errors_test.go`,
`app.go`, `app_test.go`, `machine.go` (one `AddCommand` entry),
`llm.go` (6 topics), `guides/ws.md` (topic lines, the 4 codes in the
exit table), `guides/ws-machine.md`.

### Behaviour

- `machine wiki` commands build the caller from `a.caller()` (as
  `machineCaller` does): workspace record, `projects.Effective`,
  `a.enrolledAgent()` → `Remote`. `ws wiki` builds `Person: true` plus
  `--workspace`.
- `get`: copy per design.md (`.ws-wiki/…` or `--out`; repo pages not
  copied); `--body`. Reads are **not** recorded yet (T12).
- `machine wiki project` prints the effective project (no setters).
- `ws wiki show <REF>` prints the page with body, `links` counts, and
  `"conversations": []` (T12 fills it).
- `--scope` flags parse with `wiki.ParseScope` (`usage` on error).

### Acceptance

- CLI JSON contract tests (golden-free: decode into the design's shape
  and assert every field, including `null`s and `[]`) for each command,
  with a temp `CONFIG_DIR`, a fake workspace record and pages written
  through `fsstore`.
- Exit codes: `outside_workspace`, `usage`, `wiki_invalid` (bad scope and
  bad query with `details.column`), `wiki_unknown`, `wiki_forbidden`
  (other project), `wiki_unreachable` (enrolled agent: write any
  `environment/agent.toml`, then `--scope local`).
- `TestGuideTopics`, `TestApp_newRootCmd` ("has every command", "keeps
  wiki hidden from help"), `TestErrorCode_*` pass.

### Verify

```bash
go build ./... && go test -p 2 -count=1 -run 'Wiki|Guide|ErrorCode|NewRootCmd|LLM' ./internal/cli/ && go test -p 2 -count=1 ./internal/cli/ && make lint
```

**Mutations:** map `ErrForbidden` to `wiki_unknown`; drop `--workspace`
handling; write the `get` copy outside `.ws-wiki` (use the page path
unvalidated); print `body` without `--body`.

---

## T10. CLI write commands and the runner guard — heavy

- **Depends on:** T9. **Parallel:** T10 ∥ T13. **Constraints:** C2 (3
  codes + ADR 0016 line), C3, C5, C6, C12.
- **Design:** `ws machine wiki` create, update, mv, rm, links, graph,
  check; `ws wiki` put, mv, rm, links, graph, check; W5, W6.

### Files

Create with tests: `internal/cli/wiki_write.go`, guides
`ws-machine-wiki-create.md`, `-update.md`, `-mv.md`, `-rm.md`,
`-links.md`, `-graph.md`, `-check.md`. **Also edits**: `machine_wiki.go`,
`wiki.go` (register the new subcommands), `errors.go`, `errors_test.go`,
`llm.go` (7 topics), `guides/ws.md`, `guides/ws-machine.md` (synopsis),
`internal/agent/tools/guard.go`, `guard_test.go`,
`internal/agent/preamble.md` (+ any golden copy, C5),
`docs/adrs/0066-runner-security-boundaries.md`,
`docs/adrs/0016-output-contract.md`.

### Behaviour

Per design.md. Input files ≤ 1 MiB (`wiki_invalid` past it) from a path
or `-`; front matter in the input honoured with the id rules; `put -`
reads design.md's JSON (≤ 1 MiB + 64 KiB, unknown fields → `usage`); the
"no --base-etag" warning; `links` resolves through `hub.Outgoing` and
`hub.Backlinks`; `create`/`update` report `links.broken` and
`links.unresolved`.

### Acceptance

- JSON contract tests for every command; `wiki_exists` with
  `details.id`; `wiki_conflict` with `details.etag` and `reason`;
  `wiki_full` at 10 000 pages (use a fake backend via `hub` config or a
  test-only constant hook, not 10 000 files); `--no-rewrite`.
- Guard: the C5 cases.
- Agents writing another project → `wiki_forbidden`.

### Verify

```bash
go test -p 2 -count=1 ./internal/agent/... && go test -p 2 -count=1 ./internal/cli/ && make lint
```

**Mutations:** drop the base-etag forwarding; let `update` change the
path; allow bare `ws machine wiki` in the guard; skip the 1 MiB input
check.

---

## T11. Projects in the CLI — heavy

- **Depends on:** T10. **Parallel:** T11 ∥ T13. **Constraints:** C3 (no
  new topics: people commands are hidden), C6, C10, C12.
- **Design:** Projects and inheritance (spawn, `ws claude --project`),
  `ws wiki project …`, W10-W12.

### Files

Create with tests: `internal/cli/wiki_project.go`. **Also edits**:
`wiki.go` (register `project`), `claude.go` + `claude_test.go` (the
`--project` flag; write the tag after the record exists, before the
agent starts, through the same post-create hook spawn uses),
`machine.go` + `machine_test.go` (chain inheritance into `opts.started`
for the claude runner and after the runner start for `--runner ws`;
never for a remote spawn), `internal/cli/guides/ws-claude.md` (add
`--project <name>` to the synopsis and flags: `TestGuideTopics` requires
every local flag of a non-hidden command in its guide). `docs/tools/ws-claude.md`
is T15's.

### Acceptance

- `ws wiki project list|add|set|clear|unset` JSON per design.md; `set`
  creates the registry entry; unknown workspace → `workspace_not_found`;
  bad name → `wiki_invalid`.
- Spawn: a child of a tagged parent gets `source = "inherited"`,
  `from = parent`; a parent without a tag whose grandparent has one → the
  child gets the grandparent's project (inherited from the parent's
  effective value); a failing tag write is a warning in the spawn JSON,
  the spawn succeeds.
- `ws claude --project infra` writes `set`; `--project ""` writes
  `cleared`.

### Verify

```bash
go test -p 2 -count=1 ./internal/cli/ && make lint
```

**Mutations:** write the child's tag from the child's (empty) effective
project instead of the caller's; drop the remote-spawn guard; make
`unset` write `cleared`.

---

## T12. References and conversation records — heavy

- **Depends on:** T11. **Parallel:** T12 ∥ T13. **Constraints:** C3
  (`ws.md` rule bullet), C6, C10, C11, C12.
- **Design:** Conversation references (all), `ws wiki` show,
  conversations, cite, scan.

### Files

Create with tests: `internal/wiki/convo/links.go`, `scan.go`,
`internal/cli/wiki_refs.go`, `internal/cli/wiki_scan.go`. **Also
edits**: `wiki.go` (register `conversations`, `cite`, `scan`),
`wiki_read.go` (`show` fills `conversations`; `machine wiki get` records
a `read`), `claude.go` (`wikiHints` after `artifactHints`, recording
`cited` after start), `machine.go` (the same for spawn, both runners),
`guides/ws.md` (`## Rules for agents`: after the `@artifact:` bullet add
"- `@wiki:<scope>/<path>` or `@wiki:wp-<id>` in a prompt names a wiki
page: run `ws machine wiki get <ref>` and read the `file` it prints.
`get` records that your conversation read it, and naming it in a reply
records a citation.").

### Signatures

```go
// convo
const (MaxLinks = 500; LockWait = 2 * time.Second; MaxScanCitations = 1000; MaxScanKeyBytes = 128; MaxSeen = 4096)
type PageInfo struct{ ID, Scope, Path, Title string }
type NewLink struct{ Workspace, Name, Root, Environment, Action string; At time.Time }
func Record(ctx context.Context, dir string, page PageInfo, links ...NewLink) error
func ForPage(dir, id string) ([]Link, []string, error)
func ForWorkspace(dir, workspace string) ([]PageLinks, []string, error)
type Scan struct{ Workspace, Transcript string; Offset int64; Citations []Citation }
type Citation struct{ Key string; At time.Time; Refs []wiki.Ref }
func RecordScan(ctx context.Context, stateDir, linksDir string, scan *Scan, resolve func(wiki.Ref) (PageInfo, bool)) (ScanResult, error)
func Cursors(stateDir string) ([]Cursor, []string, error)
```

### Acceptance

- `convo` mirrors `internal/artifact/links_test.go` and
  `citations_test.go` cases: one entry per (workspace, action), count and
  times, cap at 500, corrupt file moved aside, lock wait bounded, scan
  dedup by (message key, page id), seen capped at 4096, cursor not moved
  when a write fails, a removed workspace (no `workspace.toml`) refused.
- Prompt: unknown `@wiki:` ref → `wiki_unknown` before any workspace is
  created (assert no `state/` dir); hint line appended once; `cited`
  recorded for the new workspace; a prompt with both `@artifact:` and
  `@wiki:` gets both lines, artifact first.
- `get` records `read`; `show` lists it with `removed`.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/convo/ && go test -p 2 -count=1 ./internal/cli/ && make lint
```

**Mutations:** record `read` under the page path instead of the id; skip
the dedup of seen pairs; append the hint twice; skip the unknown-ref
check.

---

## T13. `internal/wiki/wikihttp`: protocol and server handler

- **Depends on:** T6. **Parallel:** with any of T8-T12 (only this
  directory). **Constraints:** C6, C11, C12.
- **Design:** Global HTTP API (all), Error codes (the HTTP status
  mapping).

### Files

Create with tests: `internal/wiki/wikihttp/interfaces.go` (its own
consumer interface: the `Backend` methods it uses, plus moq line),
`moq_test.go`, `protocol.go` (request/answer structs, `Protocol = 1`,
header name `HeaderProtocol = "Ws-Wiki-Protocol"`, the error envelope
reused from `internal/envproto`), `handler.go`.

### Signatures

```go
type HandlerOptions struct {
	Token   string
	Log     *slog.Logger
	Version string
	Changes ChangeLog // the server's change feed (below)
}
func NewHandler(b Backend, opts HandlerOptions) http.Handler
// ChangeLog records puts, moves and deletes for /changes (kept 30 days).
type ChangeLog interface {
	Since(since time.Time, limit int) ([]Change, bool, time.Time, error)
	Append(c Change) error
}
type Change struct{ ID, Path, ETag string; UpdatedAt time.Time; Deleted bool }
// FileChangeLog is a ChangeLog in <dir>/changes.json (≤ 50 000 entries, older than 30 days dropped).
func NewFileChangeLog(dir string, now func() time.Time) *FileChangeLog
```

Status mapping: `wiki_invalid` 400, `wiki_unknown` 404, `wiki_conflict`
409, `wiki_exists` 409, `wiki_full` 413, `wiki_forbidden` 401 for auth
(else 403), anything else 500 with message "internal error" (logged).

### Acceptance

- `httptest` tests for every route: success shape, each error code and
  status, `Ws-Wiki-Protocol: 1` on every answer, unknown JSON field →
  400, body over 2 MiB → 413, token missing/wrong → 401 (health stays
  open), constant-time compare used (code review), path validation on
  PUT (`../x` → 400), `create_only` → 409 `wiki_exists`, `/changes`
  paging (`more`, `next_since`).

### Verify

```bash
go generate ./internal/wiki/wikihttp/ && go test -p 2 -count=1 ./internal/wiki/wikihttp/ && make lint
```

**Mutations:** skip the token check; drop `MaxBytesReader`; map
`wiki_conflict` to 400; allow unknown fields.

---

## T14. Global: client, cache, config, serve, sync — heavy

- **Depends on:** T12, T13. **Constraints:** C3 (no topics), C4, C6, C11,
  C12.
- **Design:** Config, Degradation and offline cache, Global HTTP API
  (client side), the reference server, W13-W15, `ws wiki sync`.

### Files

Create with tests: `internal/wiki/global/client.go`, `cache.go`,
`backend.go`, `internal/cli/wiki_serve.go` (`ws wiki serve` and
`ws wiki sync`). **Also edits**: `internal/config/config.go`,
`config_test.go`, `edit.go`, `edit_test.go` (C4), `internal/wiki/hub/hub.go`
(+ test: nothing structural — `Config.Global`/`GlobalSkip` already exist;
only if a change is needed), `internal/cli/wiki.go` (build the global
backend from config + `secrets.env` for both command sets),
`docs/config.md` (`### [wiki.global]`).

### Signatures

```go
type ClientOptions struct {
	URL, CAFile, CertFile, KeyFile, Token string
	Timeout                                 time.Duration
	HTTPClient                              *http.Client // tests
}
func NewClient(opts ClientOptions) (*Client, error) // UnreachableError{not_configured|tls} on a bad setup
type Cache struct{ /* CONFIG_DIR/wiki/cache/global */ }
func OpenCache(dir string, now func() time.Time) (*Cache, error)
func (c *Cache) RecentFailure() bool // within 60 s
// Backend is the global scope: the client with the cache behind it.
func NewBackend(c *Client, cache *Cache, log *slog.Logger) *Backend
func (b *Backend) Sync(ctx context.Context) (SyncResult, error)
```

`Backend` implements `hub.Backend`: reads dial, then fall back to the
cache (`Stale = true` + warning); writes dial only. `Table` for link
resolution uses the cache's index (never dials). `ws wiki serve` per
design.md (loopback-only without TLS; `--client-ca` →
`RequireAndVerifyClientCert`; TLS 1.3; token file mode check; prints the
listening line; graceful stop).

### Acceptance

- Client against `httptest.NewTLSServer(wikihttp.NewHandler(fsstore…))`:
  each operation; mutual TLS with a test CA generated in the test (client
  without a cert refused); bearer token; protocol header missing/2 →
  `protocol`; answer over the limit → `protocol`; server stopped →
  `dial`, then reads served stale from the cache, writes refused,
  `RecentFailure` true for 60 s with an injected clock.
- Cache: page files named by validated id only; an invalid server page
  dropped with a warning; LRU eviction by count limit (inject a small
  limit).
- Config: `[wiki.global]` decode, `token` key → `config_invalid`, `ws
  config set wiki.global.url` round trip, Settings pins unchanged (C4).
- `ws wiki serve` refuses `0.0.0.0` without TLS (`usage`); starts on
  `127.0.0.1:0` in a test and answers `/v1/wiki/health`.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/global/ ./internal/config/ && go test -p 2 -count=1 ./internal/cli/ && make lint
```

**Mutations:** serve cache reads without `stale`; let writes fall back to
the cache; skip page re-validation from the server; accept plain `http`
to a non-loopback host.

---

## T15. Docs

- **Depends on:** T14. **Parallel:** T15 ∥ T16 ∥ T21. **Constraints:**
  C4 (layout line), C7.
- **Design:** State layout, `ws wiki`, `ws machine wiki`, Config.

### Files

`docs/tools/ws-wiki.md` (new), `docs/tools/README.md`,
`docs/tools/ws-machine.md`, `docs/tools/ws-claude.md`, `docs/state.md`,
`docs/config.md` (layout only), `README.md`. Docs only.

### Acceptance

Every C7 row done; every command and flag in `ws wiki --help` and `ws
machine wiki --help` (run `./bin/ws` after `make build`) appears in the
docs; the JSON examples are copied from real output of a temp
`WS_CONFIG_DIR`.

### Verify

```bash
make build && WS_CONFIG_DIR=$(mktemp -d) ./bin/ws wiki --help && go test -p 2 -count=1 -run 'Guide|LLM' ./internal/cli/
```

No mutation check (docs only); the verifier and `ws review` cover it.

---

## T16. Desktop backend — heavy (cargo)

- **Depends on:** T14. **Parallel:** T16 ∥ T15 ∥ T21. **Constraints:**
  C1 (Node 24), C8, C9 (`api.ts` row only), C11, C12.
- **Design:** Desktop › Tauri / Workspace Online commands, Desktop scan.

### Files

Create: `desktop/src-tauri/src/wiki.rs`, `desktop/src-tauri/src/wiki_citations.rs`
(tests in-file, as the other modules). **Also edits**:
`desktop/src-tauri/src/lib.rs`, `online/dispatch.rs`, `citations.rs`
(visibility only), `desktop/src/api.ts` (15 wrappers + types from
design.md; `WikiPutInput`, etc.), `desktop/src/api.test.ts` (argument
tests for 3 wrappers).

### Acceptance

- `commands_match_generate_handler` and `every_command_is_handled` pass
  with 111 commands; new test `wiki_commands_reach_ws_with_their_camel_case_args`
  asserts the exact `ws` argument lines for all 15 and `wiki_put`'s stdin
  JSON (with `"version":1`).
- Validators: bad scope, reference starting `-`, query over 1024 bytes,
  101 refs, body over 1 MiB → `BadArgs` without running `ws`.
- `wiki_citations`: finds `@wiki:` refs outside code, skips the hint line,
  builds the scan JSON; unit tests like `citations.rs`'s.

### Verify

```bash
cd desktop/src-tauri && cargo test -j 2 --no-default-features --features online && cargo clippy -j 2 --no-default-features --features online --all-targets -- -D warnings && cargo test -j 2 && cargo clippy -j 2 --all-targets -- -D warnings
cd .. && npm ci && npm run typecheck && npx vitest run src/api.test.ts --maxWorkers=2
```

(Run each cargo command alone; the default-feature build compiles Tauri
and takes a few minutes. If it can't link in the pod, list it under
`## Not run here`.)

**Mutations:** drop one name from `COMMANDS`; skip the `-` check on
`reference`; send `wiki_put` without `version`.

---

## T17. UI 1: mock, section, tree, page view, Mermaid — heavy (vitest)

- **Depends on:** T16. **Parallel:** T17 ∥ T21. **Constraints:** C1, C9,
  C11, C12.
- **Design:** Desktop › Frontend (`wikiTypes`, `wikiSlice`, `WikiActions`,
  `WikiList`, `WikiTree`, `WikiPane` (read mode only; other modes render
  a placeholder `null` until T18-T20), `WikiPageView` (without the
  backlinks and conversations sections), `WikiMarkdown`,
  `MermaidDiagram`, `wikiLinks`, navigation), Mock, Phone width.

### Files

**First: the committed Tauri mock** — edit `desktop/test/tauri-mock.js`
(add the 15 handlers and `window.__wikiMock`, per design.md › Mock).
Create in `desktop/src/features/wiki/`: `wikiTypes.ts`, `wikiSlice.ts`,
`wikiSlice.test.ts`, `tree.ts`, `tree.test.ts`, `wikiLinks.ts`,
`wikiLinks.test.ts`, `rehypeWikiLinks.ts`, `rehypeWikiLinks.test.ts`,
`WikiActions.tsx`, `WikiList.tsx`, `WikiList.test.tsx`, `WikiTree.tsx`,
`WikiTree.test.tsx`, `WikiPane.tsx`, `WikiPageView.tsx`,
`WikiPageView.test.tsx`, `WikiMarkdown.tsx`, `WikiMarkdown.test.tsx`,
`MermaidDiagram.tsx`, `MermaidDiagram.test.tsx`, and a `.module.css` per
component. **Also edits** (C9): `uiSlice.ts`, `Rail.tsx`, `Rail.test.tsx`,
`App.tsx`, `store.ts`, `package.json`, `package-lock.json` (mermaid).

### Acceptance

- Rail shows "Wiki" sixth; ⌘6 Wiki, ⌘7 Stats, ⌘8 Settings (tests
  updated, C9).
- Tree built from paths with nesting, sorted, a page that is also a
  folder (`runbooks` and `runbooks/deploy`); scope chips show the full
  scope name and kind.
- Page view: title, scope chip, path, tags, updated, stale badge;
  `[[…]]`, `wiki:` and `@wiki:` render as in-app links that dispatch
  `wikiLinkOpened`; broken ones render as a span with the `broken` class;
  raw HTML in a page is not rendered (`skipHtml`); an `<img>` in Markdown
  isn't loaded.
- Mermaid: the dynamic import is mocked with `vi.mock("mermaid", …)`;
  the component renders an `<img alt="Diagram">` with a
  `data:image/svg+xml;base64,` src; `initialize` called with
  `securityLevel: "strict"` and `htmlLabels: false`; an error shows the
  code; over 50 000 characters isn't rendered.
- Phone width: CSS has `min-height: 40px` for rows, chips and buttons
  inside `@media (max-width: 720px)`; long paths use
  `overflow-wrap: anywhere`; code blocks and tables have
  `overflow-x: auto` (test the class names; the screenshot child checks
  real layout).
- Loading the app with the mock logs no `tauri-mock: unhandled command`
  for the wiki section (a test that imports the mock in jsdom and calls
  each handler is enough).

### Verify

```bash
cd desktop && npm ci && npm run typecheck && npx vitest run src/features/wiki src/features/rail --maxWorkers=2 --testTimeout=60000 && npm test -- --maxWorkers=2 --testTimeout=60000
```

**Mutations:** drop `skipHtml`; set `securityLevel: "loose"`; make
`buildTree` ignore nesting; route `ws-wiki:` links to `open_external`.

---

## T18. UI 2: editor, conflict, move, delete — heavy (vitest)

- **Depends on:** T17. **Parallel:** T18 ∥ T21. **Constraints:** C1, C9,
  C12.
- **Design:** `WikiEditor`, `MovePageDialog`, `DeletePageDialog`,
  `slug.ts`, W6, W20, Phone width.

### Files

Create: `WikiEditor.tsx`, `WikiEditor.test.tsx`, `slug.ts`,
`slug.test.ts`, `MovePageDialog.tsx`, `MovePageDialog.test.tsx`,
`DeletePageDialog.tsx`, `DeletePageDialog.test.tsx`, CSS modules. **Also
edits**: `WikiPane.tsx` (edit and new modes), `WikiPageView.tsx` (Edit,
Move, Delete actions), `WikiActions.tsx` (New page), `wikiSlice.ts` (+
test) for save/move/remove thunks if T17 left them stubbed.

### Acceptance

- `slugify` matches the Go `Slugify` on a shared table of 10 titles
  (copy the cases from T1's test).
- Typing updates the preview after the debounce (fake timers); Save
  sends `baseEtag`; a `wiki_conflict` answer opens the dialog with Reload
  and Overwrite (Overwrite resends without `baseEtag`); leaving with
  unsaved changes asks for confirmation.
- At phone width (`matchMedia` mocked to match 720 px) the editor shows
  Edit / Preview tabs, not both panes.
- Move dialog validates the path client-side (same rules) and sends
  `rewrite`; delete confirms.

### Verify

```bash
cd desktop && npm run typecheck && npx vitest run src/features/wiki --maxWorkers=2 --testTimeout=60000 && npm test -- --maxWorkers=2 --testTimeout=60000
```

**Mutations:** don't send `baseEtag`; show both panes at phone width;
skip the unsaved-changes prompt.

---

## T19. UI 3: backlinks, graphs, check — heavy (vitest)

- **Depends on:** T18. **Parallel:** T19 ∥ T21. **Constraints:** C1, C9,
  C11, C12.
- **Design:** `BacklinksPanel`, `graphLayout`, `WikiGraph`, `WikiCheck`,
  W19, Link graph (limits), Phone width.

### Files

Create: `BacklinksPanel.tsx` (+ test), `graphLayout.ts` (+ test),
`WikiGraph.tsx` (+ test), `WikiCheck.tsx` (+ test), CSS modules. **Also
edits**: `WikiPane.tsx` (graph and check modes), `WikiPageView.tsx`
(mount `BacklinksPanel`, the page-graph action), `wikiSlice.ts` (+ test).

### Acceptance

- `layout` is deterministic for a seed, keeps every node inside the
  bounds, separates two connected nodes less than two unconnected ones on
  average (assert on a small fixture), and finishes 500 nodes in under
  2 s in jsdom.
- Graph: nodes coloured by scope kind (class names), missing nodes dashed,
  clicking/tapping a node opens it, depth control 1-3 for the page graph,
  zoom buttons ≥ 40 px at phone width, SVG `width: 100%` with a `viewBox`,
  a truncated graph shows "Showing the n most linked pages".
- Backlinks grouped by scope with the linking text and line; broken
  outgoing links listed.
- Check view lists broken links and orphans and opens a page.

### Verify

```bash
cd desktop && npm run typecheck && npx vitest run src/features/wiki --maxWorkers=2 --testTimeout=60000 && npm test -- --maxWorkers=2 --testTimeout=60000
```

**Mutations:** use `Math.random` in `layout`; drop bounds clamping; don't
group backlinks by scope.

---

## T20. UI 4: search, project tagging, conversation links — heavy (vitest)

- **Depends on:** T19. **Parallel:** T20 ∥ T21. **Constraints:** C1, C9,
  C12.
- **Design:** `WikiSearch`, `ProjectTag`, `ConversationWiki`,
  `WikiConversations`, navigation (`@wiki:` chips in `LinkedText`, hint
  chip row, `ReplyBox` → `wiki_cite`), Phone width.

### Files

Create: `WikiSearch.tsx` (+ test), `ProjectTag.tsx` (+ test),
`ConversationWiki.tsx` (+ test), `WikiConversations.tsx` (+ test),
`WikiRef.tsx` (+ test), CSS modules. **Also edits**: `WikiPane.tsx`
(search mode), `WikiPageView.tsx` (mount `WikiConversations`),
`wikiSlice.ts` (+ test), `features/agents/EntryPane.tsx` (mount
`ProjectTag`), `features/conversation/ConversationView.tsx` (mount
`ConversationWiki`; `@wiki:` hint chip row),
`features/artifacts/LinkedText.tsx` (render `WikiRef` for `@wiki:` refs
beside `ArtifactRef`; keep its tests passing and add one),
`features/terminals/ReplyBox.tsx` (+ test: `wiki_cite` after a send with
refs).

### Acceptance

- Search: typing a query and pressing Enter calls `wiki_search` with the
  chosen scopes and sort; results show title, scope chip, path and the
  snippet with `<mark>` at the rune offsets (test with `é` and an emoji
  before the match); a `wiki_invalid` answer shows the message and column;
  the syntax help lists every filter of design.md.
- Project tag: shows the effective project and source ("inherited from
  orch"); Set / Clear / Inherit call `wiki_project_set` with the right
  `mode`; autocomplete lists `wiki_projects` names.
- Conversation strip "Wiki pages in this conversation" polls every 15 s
  (fake timers) and opens a page; at phone width shows at most 2 chips
  plus "+n more".
- A user message with `@wiki:local/notes` renders a chip that opens the
  page; the hint line becomes a chip row.

### Verify

```bash
cd desktop && npm run typecheck && npx vitest run src/features/wiki src/features/conversation src/features/artifacts src/features/terminals src/features/agents --maxWorkers=2 --testTimeout=60000 && npm test -- --maxWorkers=2 --testTimeout=60000
```

**Mutations:** compute highlights with UTF-16 indexes; send
`mode: "clear"` for Inherit; drop the poll interval.

After T20 merges, the orchestrator's **screenshot child** checks, with
`desktop/test/tauri-mock.js`, at 1280×800, 390×844 and 360×740: Wiki
tree, a page with a Mermaid diagram, the editor (both tabs at phone
width), backlinks, page graph, whole graph, search results, check view,
project tag dialog, the conversation strip. Named checks: no horizontal
scroll (`document.documentElement.scrollWidth <= innerWidth`), tap
targets ≥ 40 px (`getBoundingClientRect` of every button, chip, row and
tab in the wiki views), no clipped inputs, no overlapping fields. PNGs in
`desktop/docs/wiki-<view>[-phone].png`.

---

## T21. e2e: `ws` against `ws wiki serve` — small, heavy (e2e)

- **Depends on:** T14. **Parallel:** with any of T15-T20 (only
  `e2e/wiki/` and the `Makefile`). **Constraints:** C1, C10, C12.
- **Design:** Global HTTP API, Degradation and offline cache, `ws machine
  wiki` reference.

### Files

Create: `e2e/wiki/wiki_test.go` (`//go:build e2e`, package `wiki_test`),
`e2e/wiki/harness_test.go`. **Also edits**: `Makefile` (`e2e-wiki`
target and `.PHONY`, C10).

### Scenario (one test function per scenario, `t.Run` steps)

1. Build `ws` (`go build -o $TMP/ws ./cmd/ws`, as `e2e/runner` does or
   reuse its harness pattern; don't import `e2e/runner`).
2. Server: `$TMP/ws wiki serve --dir $SRV --listen 127.0.0.1:0` with a
   generated self-signed cert pair and `--client-ca` + a client cert;
   read the listening line.
3. Client `WS_CONFIG_DIR=$CFG` with `[wiki.global]` pointing at it and
   the client cert; a fake workspace record so `ws machine wiki` runs
   inside a workspace directory (or use the people commands `ws wiki`
   with `--json`).
4. Create a local page and a global page that links to it
   (`[[wiki:local/notes]]` from global is `unknown` on the server side,
   fine) and a local page linking `[[wiki:global/a]]`; search across
   scopes finds both with their scopes; `links` shows the backlink.
5. `ws wiki sync`; stop the server (SIGTERM, wait); `show` the global
   page → `stale: true` and the warning; `put` to global →
   `wiki_unreachable` exit 1; local commands unaffected.

### Verify

```bash
make e2e-wiki && go tool golangci-lint run --build-tags e2e ./e2e/... && go test -count=1 -run '^TestRepository$' ./internal/blanklines/
```

**Mutations:** make the cached read return without `stale`; make the
client skip the client certificate (the server must refuse; the test
must notice).

---

## T22. Optional, last: `import-outline` — heavy

- **Depends on:** T14; run after T20 (it edits `llm.go` and guides).
  **Constraints:** C2 (no new codes), C3 (1 topic), C6, C11, C12.
- **Design:** Import from Outline, W23.

### Files

Create with tests: `internal/wiki/outline/convert.go`, `archive.go`,
`internal/cli/wiki_import.go`, `internal/cli/guides/ws-machine-wiki-import-outline.md`,
test fixtures under `internal/wiki/outline/testdata/` (a small export
directory and the same as `.zip`, built by a test helper rather than
committed binary if you prefer). **Also edits**: `machine_wiki.go`,
`wiki.go` (register), `llm.go` (1 topic), `guides/ws.md`,
`internal/agent/tools/guard.go` + test only if T10's allow-list doesn't
already include `import-outline` (it should).

### Signatures

```go
type Options struct {
	Prefix string
	Map    map[string]MapEntry // urlId -> entry, from --map
	DryRun bool
	Now    func() time.Time
	Random io.Reader
}
type MapEntry struct{ ID, URLID, Title string }
type Source interface { Entries() ([]Entry, error) }  // zip or directory
func OpenSource(path string) (Source, error)          // limits from C11; zip-slip and symlinks skipped
func Convert(src Source, opts Options) (*Plan, error) // pages with rewritten links, skips, warnings
```

### Acceptance

- Fixtures: a collection with nested documents, cross links in both
  relative (`/doc/slug-AbCdEf1234`) and absolute
  (`https://outline.example/doc/…#heading`) forms, a mention, an
  attachment link, a duplicate title, a leading `# Title` line.
- Mapping with and without `--map`; an ambiguous slug is unresolved.
- Hostile archives (C11): `../evil.md`, `/abs.md`, `a\\b.md`, a symlink
  entry, an entry over 1 MiB, more than the entry limit (use a small
  injected limit), total uncompressed over the limit → skipped or
  `wiki_invalid` exactly as C11 says; nothing written outside the scope.
- `--dry-run` writes nothing; an existing path → `skipped` `exists`.

### Verify

```bash
go test -p 2 -count=1 ./internal/wiki/outline/ && go test -p 2 -count=1 ./internal/cli/ && make lint
```

**Mutations:** drop the `..` check on entry names; follow symlink
entries; remove the per-entry size limit; match slugs case-sensitively.
