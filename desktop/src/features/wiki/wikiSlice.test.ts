import { lastNotice } from "../ui/uiSlice";
import { describe, expect, it, vi } from "vitest";
import type { WikiCheckResult, WikiGraphResult, WikiLinksResult, WikiPage, WikiPageSummary, WikiPutInput, WikiPutResult, WikiScopeStatus, WikiSearchResult } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { citeWikiPages, loadCheck, loadConversationPages, loadGraph, loadPages, loadProject, loadScopes, movePage, openPage, openReference, pageSelected, refreshWiki, removePage, runSearch, savePage, syncGlobal, setProject, wikiLinkOpened, wikiModeChosen, wikiPageGraphChosen, wikiPagesInvalidated, wikiReducer, wikiScopeChosen, wikiWorkspaceChosen, wikiWorkspaceDefaulted } from "./wikiSlice";
import type { WikiState } from "./wikiSlice";

const scope = (name: string, kind: WikiScopeStatus["kind"]): WikiScopeStatus => ({
  scope: name,
  kind,
  status: "ok",
  reason: null,
  writable: true,
  pages: 1,
  dir: null,
  cached_at: null,
});

const summary = (id: string, path: string): WikiPageSummary => ({
  id,
  scope: "local",
  path,
  ref: `@wiki:local/${path}`,
  title: path,
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
});

const page = (id: string, path: string): WikiPage => ({
  ...summary(id, path),
  id_provisional: false,
  aliases: [],
  frontmatter: null,
  created_at: "2026-11-01T09:00:00Z",
  size: 10,
  body: "# Page",
});

const links = (): WikiLinksResult => ({ page: summary("wp-1", "a"), outgoing: [], backlinks: [], warnings: ["w"] });

const initial = (): WikiState => wikiReducer(undefined, { type: "init" });

describe("wikiSlice", () => {
  it("starts in read mode with nothing selected", () => {
    expect(initial()).toMatchObject({ mode: "read", selected: null, scope: null, scopes: [] });
  });

  it("chooses the first scope when the scopes load and none is chosen", () => {
    const state = wikiReducer(initial(), loadScopes.fulfilled({ workspace: null, scopes: [scope("local", "local"), scope("global", "global")], warnings: [] }, "req", undefined));
    expect(state.scope).toBe("local");
    expect(state.scopes).toHaveLength(2);
  });

  it("keeps the chosen scope when the scopes reload", () => {
    const chosen = wikiReducer(initial(), wikiScopeChosen("global"));
    const state = wikiReducer(chosen, loadScopes.fulfilled({ workspace: null, scopes: [scope("local", "local")], warnings: [] }, "req", undefined));
    expect(state.scope).toBe("global");
  });

  it("stores a scope's pages under that scope", () => {
    const state = wikiReducer(initial(), loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-1", "a")], warnings: ["truncated"] }, "req", "local"));
    expect(state.pagesByScope.local).toEqual([summary("wp-1", "a")]);
    expect(state.warnings).toEqual(["truncated"]);
  });

  it("caches a read page and its links by id", () => {
    const state = wikiReducer(initial(), openPage.fulfilled({ page: page("wp-1", "a"), links: links(), conversations: [] }, "req", "wp-1"));
    expect(state.pages["wp-1"]).toEqual(page("wp-1", "a"));
    expect(state.links["wp-1"]).toEqual(links());
    expect(state.warnings).toEqual(["w"]);
  });

  it("keeps the conversations that used a read page, by id", () => {
    const conversation = { workspace: "orch", name: "orch", environment: null, actions: ["read"], first_at: "2026-11-30T10:00:00Z", last_at: "2026-11-30T11:00:00Z", removed: false };
    const state = wikiReducer(initial(), openPage.fulfilled({ page: page("wp-1", "a"), links: links(), conversations: [conversation] }, "req", "wp-1"));
    expect(state.conversations["wp-1"]).toEqual([conversation]);
  });

  it("forgets a removed page's conversations", () => {
    const shown = { ...initial(), conversations: { "wp-1": [] } };
    const state = wikiReducer(shown, removePage.fulfilled({ removed: summary("wp-1", "a"), trash: null, warnings: [] }, "req", page("wp-1", "a")));
    expect(state.conversations).toEqual({});
  });

  it("keeps the pages a workspace's conversation used, by workspace", () => {
    const row = { page: summary("wp-1", "a"), actions: ["cite"], first_at: "2026-11-30T10:00:00Z", last_at: "2026-11-30T11:00:00Z" };
    const state = wikiReducer(initial(), loadConversationPages.fulfilled({ workspaceId: "fix-1", pages: [row] }, "req", "fix-1"));
    expect(state.conversationPages).toEqual({ "fix-1": [row] });
  });

  it("stores a workspace's project and the registered names", () => {
    const project = { name: "infra", source: "inherited", from: "orch" };
    const state = wikiReducer(initial(), loadProject.fulfilled({ workspaceId: "fix-1", project, names: ["infra", "docs"] }, "req", "fix-1"));
    expect(state.projectByWorkspace).toEqual({ "fix-1": project });
    expect(state.projectNames).toEqual(["infra", "docs"]);
  });

  describe("search", () => {
    const result = (query: string): WikiSearchResult => ({ query, results: [], total: 0, truncated: false, scopes: [], warnings: ["s"] });
    const request = { query: "deploy", scopes: [], sort: "relevance" as const };

    it("starts with no search and none loading", () => {
      expect(initial().search).toEqual({ result: null, loading: false, error: null });
    });

    it("marks a search loading and keeps the last result", () => {
      const done = wikiReducer(initial(), runSearch.fulfilled(result("old"), "req", request));
      const state = wikiReducer(done, runSearch.pending("req2", request));
      expect(state.search).toEqual({ result: result("old"), loading: true, error: null });
    });

    it("stores the answer and its warnings", () => {
      const state = wikiReducer(initial(), runSearch.fulfilled(result("deploy"), "req", request));
      expect(state.search).toEqual({ result: result("deploy"), loading: false, error: null });
      expect(state.warnings).toEqual(["s"]);
    });

    it("keeps a search error with no result", () => {
      const error = { code: "wiki_invalid", message: "unbalanced (", details: { column: 7 } };
      const state = wikiReducer(initial(), runSearch.rejected(null, "req", request, error));
      expect(state.search).toEqual({ result: null, loading: false, error });
    });
  });

  describe("openReference", () => {
    it("opens the page a reference names in read mode", async () => {
    const api = fakeApi({
      wikiShow: vi.fn(async () => ({ page: page("wp-9", "notes"), links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
      wikiLinks: vi.fn(async () => ({ page: summary("wp-9", "notes"), outgoing: [], backlinks: [], warnings: [] })),
    });
    const store = testStore({ api });
    await store.dispatch(openReference("@wiki:local/notes"));
    expect(store.getState().wiki).toMatchObject({ selected: "wp-9", mode: "read" });
  });

  it("says so when the page can't be opened", async () => {
    const failure = { code: "wiki_unknown", message: "no page" };
    const api = fakeApi({ wikiShow: vi.fn(async () => Promise.reject(failure)), wikiLinks: vi.fn(async () => Promise.reject(failure)) });
    const store = testStore({ api });
    await store.dispatch(openReference("@wiki:local/gone"));
    expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "Could not open @wiki:local/gone" });
    expect(store.getState().wiki.selected).toBeNull();
  });
});

  it("shows the page a wiki link names, in read mode", () => {
    const state = wikiReducer({ ...initial(), mode: "search" }, wikiLinkOpened({ id: "wp-9" }));
    expect(state).toMatchObject({ selected: "wp-9", mode: "read" });
  });

  it("shows the page a tree row picked, in read mode", () => {
    const state = wikiReducer({ ...initial(), mode: "edit" }, pageSelected("wp-2"));
    expect(state).toMatchObject({ selected: "wp-2", mode: "read" });
  });

  it("forgets the selected page when the scope changes", () => {
    const selected = wikiReducer(initial(), pageSelected("wp-2"));
    const state = wikiReducer(selected, wikiScopeChosen("project:infra"));
    expect(state).toMatchObject({ scope: "project:infra", selected: null });
  });

  it("chooses a mode", () => {
    expect(wikiReducer(initial(), wikiModeChosen("graph")).mode).toBe("graph");
  });

  it("centres the graph on a page when its graph is chosen", () => {
    const state = wikiReducer(initial(), wikiPageGraphChosen("wp-1"));
    expect(state).toMatchObject({ mode: "graph", graphRoot: "wp-1" });
  });

  it("drops the page centre when a mode is chosen", () => {
    const centred = wikiReducer(initial(), wikiPageGraphChosen("wp-1"));
    expect(wikiReducer(centred, wikiModeChosen("graph"))).toMatchObject({ mode: "graph", graphRoot: null });
  });

  it("stores the graph with the request it answers", () => {
    const result: WikiGraphResult = { nodes: [], edges: [], truncated: false, warnings: ["g"] };
    const state = wikiReducer(initial(), loadGraph.fulfilled(result, "req", { root: "wp-1", depth: 2 }));
    expect(state.graph).toEqual({ root: "wp-1", depth: 2, result });
    expect(state.warnings).toEqual(["g"]);
  });

  it("keeps a failed graph load's error", () => {
    const error = { code: "wiki_unreachable", message: "global is down" };
    const state = wikiReducer(initial(), loadGraph.rejected(null, "req", { root: null, depth: null }, error));
    expect(state.error).toEqual(error);
  });

  it("stores the check", () => {
    const result: WikiCheckResult = { broken: [], unresolved: [], orphans: [], provisional: [], fixed_ids: [], warnings: [] };
    expect(wikiReducer(initial(), loadCheck.fulfilled(result, "req")).check).toEqual(result);
  });

  it("keeps a failed page load's error", () => {
    const error = { code: "wiki_unreachable", message: "global is down" };
    const state = wikiReducer(initial(), openPage.rejected(null, "req", "wp-1", error));
    expect(state.error).toEqual(error);
  });

  it("clears the error when a later load succeeds", () => {
    const failed = wikiReducer(initial(), loadPages.rejected(null, "req", "local", { code: "internal", message: "x" }));
    const state = wikiReducer(failed, loadPages.fulfilled({ workspace: null, scope: "local", pages: [], warnings: [] }, "req", "local"));
    expect(state.error).toBeNull();
  });

  describe("saving, moving and removing", () => {
    const written = (id: string, path: string) => ({ page: page(id, path), links: { outgoing: 0, broken: [], unresolved: [] }, created: false, warnings: ["w"], refreshed: true });
    const shown = (id: string): WikiState => ({ ...initial(), selected: id, mode: "edit", pages: { [id]: page(id, "a") }, pagesByScope: { local: [summary(id, "a")], global: [] } });

    it("shows the saved page in read mode and drops the scope's cached list", () => {
      const state = wikiReducer(shown("wp-1"), savePage.fulfilled(written("wp-1", "a"), "req", inputFor("wp-1")));
      expect(state).toMatchObject({ selected: "wp-1", mode: "read", warnings: ["w"] });
      expect(state.pagesByScope).toEqual({ global: [] });
    });

    it("shows a moved page under its new path", () => {
      const state = wikiReducer(shown("wp-1"), movePage.fulfilled(
        { page: page("wp-1", "moved"), old_path: "a", rewritten: [], warnings: [], refreshed: true },
        "req",
        { page: page("wp-1", "a"), newPath: "moved", rewrite: true },
      ));
      expect(state.pages["wp-1"]?.path).toBe("moved");
      expect(state.pagesByScope).toEqual({ global: [] });
    });

    it("forgets a removed page and clears the selection", () => {
      const state = wikiReducer(
        { ...shown("wp-1"), links: { "wp-1": links() } },
        removePage.fulfilled({ removed: summary("wp-1", "a"), trash: null, warnings: [] }, "req", page("wp-1", "a")),
      );
      expect(state).toMatchObject({ selected: null, mode: "read" });
      expect(state.pages).toEqual({});
      expect(state.links).toEqual({});
      expect(state.pagesByScope).toEqual({ global: [] });
    });
  });
});

const inputFor = (id: string) => ({ scope: "local", id, path: "a", title: "a", tags: [], frontmatter: null, body: "", baseEtag: null, createOnly: false });

describe("wikiSlice failures and races", () => {
  const failure = { code: "wiki_unreachable", message: "global is down" };
  const request = { query: "deploy", scopes: [], sort: "relevance" as const };
  const result = (query: string): WikiSearchResult => ({ query, results: [], total: 0, truncated: false, scopes: [], warnings: [] });
  const putInput: WikiPutInput = { scope: "local", id: "wp-1", path: "a", title: "a", tags: [], frontmatter: null, body: "", baseEtag: null, createOnly: false };
  const written: WikiPutResult = { page: page("wp-1", "a"), created: false, links: { outgoing: 0, broken: [], unresolved: [] }, warnings: [] };

  describe("a write whose page refresh fails", () => {
    const refreshFails = () =>
      testStore({
        api: fakeApi({
          wikiPut: vi.fn(async () => written),
          wikiMove: vi.fn(async () => ({ page: page("wp-1", "moved"), old_path: "a", rewritten: [], warnings: [] })),
          wikiShow: vi.fn(async () => Promise.reject(failure)),
          wikiLinks: vi.fn(async () => Promise.reject(failure)),
        }),
      });

    it("tells the writer the save worked but the view is stale", async () => {
      const store = refreshFails();
      const outcome = await store.dispatch(savePage(putInput));
      expect(outcome.payload).toMatchObject({ refreshed: false });
      expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: expect.stringContaining("reload") });
    });

    it("tells the writer the move worked but the view is stale", async () => {
      const store = refreshFails();
      const outcome = await store.dispatch(movePage({ page: page("wp-1", "a"), newPath: "moved", rewrite: true }));
      expect(outcome.payload).toMatchObject({ refreshed: false });
      expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: expect.stringContaining("reload") });
    });

    it("says nothing when the page reloads after a save", async () => {
      const store = testStore({
        api: fakeApi({
          wikiPut: vi.fn(async () => written),
          wikiShow: vi.fn(async () => ({ page: page("wp-1", "a"), links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
          wikiLinks: vi.fn(async () => ({ page: summary("wp-1", "a"), outgoing: [], backlinks: [], warnings: [] })),
        }),
      });
      const outcome = await store.dispatch(savePage(putInput));
      expect(outcome.payload).toMatchObject({ refreshed: true });
      expect(lastNotice(store.getState())).toBeNull();
    });

    it("tells the writer the project changed but the view is stale", async () => {
      const store = testStore({ api: fakeApi({ wikiScopes: vi.fn(async () => Promise.reject(failure)) }) });
      await store.dispatch(setProject({ workspaceId: "fix-1", project: "infra", mode: "set" }));
      expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: expect.stringContaining("reload") });
    });
  });

  describe("partial failures", () => {
    it("opens a page with no links and a warning when only its links fail", async () => {
      const store = testStore({
        api: fakeApi({
          wikiShow: vi.fn(async () => ({ page: page("wp-1", "a"), links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
          wikiLinks: vi.fn(async () => Promise.reject(failure)),
        }),
      });
      await store.dispatch(openPage("@wiki:local/a"));
      const state = store.getState().wiki;
      expect(state.pages["wp-1"]).toEqual(page("wp-1", "a"));
      expect(state.links["wp-1"]).toMatchObject({ outgoing: [], backlinks: [] });
      expect(state.warnings).toEqual([expect.stringContaining("global is down")]);
      expect(state.error).toBeNull();
    });

    it("shows a project with no names when only the name list fails", async () => {
      const store = testStore({
        api: fakeApi({
          wikiScopes: vi.fn(async () => ({ scopes: [], project: null, warnings: [] })),
          wikiProjects: vi.fn(async () => Promise.reject(failure)),
        }),
      });
      await store.dispatch(loadProject("fix-1"));
      expect(store.getState().wiki).toMatchObject({ projectNames: [], error: null });
      expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "Could not load the project names." });
      expect(store.getState().wiki.projectByWorkspace).toEqual({ "fix-1": null });
    });
  });

  describe("failures that used to vanish", () => {
    it("keeps a failed citation's error", () => {
      const state = wikiReducer(initial(), citeWikiPages.rejected(null, "req", { workspaceId: "fix-1", refs: [] }, failure));
      expect(state.error).toEqual(failure);
    });

    it("keeps a failed conversation read's error", () => {
      const state = wikiReducer(initial(), loadConversationPages.rejected(null, "req", "fix-1", failure));
      expect(state.error).toEqual(failure);
    });

    it("keeps a failed project read's error", () => {
      const state = wikiReducer(initial(), loadProject.rejected(null, "req", "fix-1", failure));
      expect(state.error).toEqual(failure);
    });

    it("returns and keeps the failure when a workspace's scopes cannot be read", async () => {
      const store = testStore({ api: fakeApi({ wikiScopes: vi.fn(async () => Promise.reject(failure)) }) });
      const outcome = await store.dispatch(loadProject("fix-1"));
      expect(loadProject.rejected.match(outcome)).toBe(true);
      expect(outcome.payload).toMatchObject({ code: failure.code, message: failure.message });
      expect(store.getState().wiki.error).toMatchObject({ code: failure.code, message: failure.message });
    });
  });

  describe("superseded responses", () => {
    it("ignores a search answer that a newer search has superseded", () => {
      let state = wikiReducer(initial(), runSearch.pending("a", request));
      state = wikiReducer(state, runSearch.pending("b", request));
      state = wikiReducer(state, runSearch.fulfilled(result("new"), "b", request));
      state = wikiReducer(state, runSearch.fulfilled(result("old"), "a", request));
      expect(state.search.result?.query).toBe("new");
    });

    it("keeps good search results when a superseded search fails", () => {
      let state = wikiReducer(initial(), runSearch.pending("a", request));
      state = wikiReducer(state, runSearch.pending("b", request));
      state = wikiReducer(state, runSearch.fulfilled(result("new"), "b", request));
      state = wikiReducer(state, runSearch.rejected(null, "a", request, failure));
      expect(state.search).toEqual({ result: result("new"), loading: false, error: null });
    });

    it("ignores a graph answer that a newer graph request has superseded", () => {
      let state = wikiReducer(initial(), loadGraph.pending("a", { root: "wp-1", depth: 1 }));
      state = wikiReducer(state, loadGraph.pending("b", { root: "wp-2", depth: 1 }));
      state = wikiReducer(state, loadGraph.fulfilled({ nodes: [], edges: [], truncated: false, warnings: [] }, "b", { root: "wp-2", depth: 1 }));
      state = wikiReducer(state, loadGraph.fulfilled({ nodes: [], edges: [], truncated: false, warnings: [] }, "a", { root: "wp-1", depth: 1 }));
      expect(state.graph?.root).toBe("wp-2");
    });

    it("ignores a page that a newer open has superseded", () => {
      let state = wikiReducer(initial(), openPage.pending("a", "@wiki:local/a"));
      state = wikiReducer(state, openPage.pending("b", "@wiki:local/b"));
      state = wikiReducer(state, openPage.fulfilled({ page: page("wp-2", "b"), links: links(), conversations: [] }, "b", "@wiki:local/b"));
      state = wikiReducer(state, openPage.fulfilled({ page: page("wp-1", "a"), links: links(), conversations: [] }, "a", "@wiki:local/a"));
      expect(state.pages).toHaveProperty("wp-2");
      expect(state.pages).not.toHaveProperty("wp-1");
    });

    it("keeps a good page when a superseded open fails", () => {
      let state = wikiReducer(initial(), openPage.pending("a", "@wiki:local/a"));
      state = wikiReducer(state, openPage.pending("b", "@wiki:local/b"));
      state = wikiReducer(state, openPage.fulfilled({ page: page("wp-2", "b"), links: links(), conversations: [] }, "b", "@wiki:local/b"));
      state = wikiReducer(state, openPage.rejected(null, "a", "@wiki:local/a", failure));
      expect(state.pages).toHaveProperty("wp-2");
      expect(state.error).toBeNull();
    });

    it("does not report the error of a superseded graph load", () => {
      let state = wikiReducer(initial(), loadGraph.pending("a", { root: "wp-1", depth: 1 }));
      state = wikiReducer(state, loadGraph.pending("b", { root: "wp-2", depth: 1 }));
      state = wikiReducer(state, loadGraph.rejected(null, "a", { root: "wp-1", depth: 1 }, failure));
      expect(state.error).toBeNull();
    });

    it("does not report the error of a superseded load of the same scope", () => {
      let state = wikiReducer(initial(), loadPages.pending("a", "local"));
      state = wikiReducer(state, loadPages.pending("b", "local"));
      state = wikiReducer(state, loadPages.rejected(null, "a", "local", failure));
      expect(state.error).toBeNull();
    });

    it("ignores a scope's list that a newer load of the same scope has superseded", () => {
      let state = wikiReducer(initial(), loadPages.pending("a", "local"));
      state = wikiReducer(state, loadPages.pending("b", "local"));
      state = wikiReducer(state, loadPages.pending("c", "global"));
      state = wikiReducer(state, loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-2", "b")], warnings: [] }, "b", "local"));
      state = wikiReducer(state, loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-1", "a")], warnings: [] }, "a", "local"));
      state = wikiReducer(state, loadPages.fulfilled({ workspace: null, scope: "global", pages: [summary("wp-3", "c")], warnings: [] }, "c", "global"));
      expect(state.pagesByScope.local).toEqual([summary("wp-2", "b")]);
      expect(state.pagesByScope.global).toEqual([summary("wp-3", "c")]);
    });
  });

  describe("workspace", () => {
    const wsRef = { scopes: [scope("repo:github.com/o/a", "repo")], project: null, warnings: [] };

    it("starts with no workspace", () => {
      expect(initial().workspace).toBeNull();
    });

    it("drops what was read for the old workspace when another is chosen", () => {
      let state = wikiReducer(initial(), loadScopes.fulfilled({ workspace: null, scopes: [scope("local", "local")], warnings: [] }, "r", undefined));
      state = wikiReducer(state, loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-1", "a")], warnings: [] }, "r", "local"));
      state = wikiReducer(state, pageSelected("wp-1"));
      state = wikiReducer(state, wikiWorkspaceChosen("ws-1"));
      expect(state).toMatchObject({ workspace: "ws-1", scopes: [], scope: null, pagesByScope: {}, selected: null, pages: {}, mode: "read" });
    });

    it("clears the pages, links, graph, check and search read for the old workspace", () => {
      const read: WikiState = {
        ...initial(),
        pages: { "wp-1": page("wp-1", "a") },
        links: { "wp-1": links() },
        graph: { root: null, depth: null, result: { nodes: [], edges: [], truncated: false, warnings: [] } as unknown as WikiGraphResult },
        check: { broken: [], unresolved: [], orphans: [], provisional: [], warnings: [] } as unknown as WikiCheckResult,
        search: { result: { query: "q", results: [], total: 0, truncated: false, scopes: [], warnings: [] } as WikiSearchResult, loading: true, error: null },
      };
      const state = wikiReducer(read, wikiWorkspaceChosen("ws-1"));
      expect(state.pages).toEqual({});
      expect(state.links).toEqual({});
      expect(state.graph).toBeNull();
      expect(state.check).toBeNull();
      expect(state.search).toEqual({ result: null, loading: false, error: null });
    });

    it("defaults to a live workspace when none was chosen", () => {
      const state = wikiReducer(initial(), wikiWorkspaceDefaulted("ws-1"));
      expect(state.workspace).toBe("ws-1");
    });

    it("never overrides an explicit choice of None with the default", () => {
      let state = wikiReducer(initial(), wikiWorkspaceChosen("ws-1"));
      state = wikiReducer(state, wikiWorkspaceChosen(null));
      state = wikiReducer(state, wikiWorkspaceDefaulted("ws-2"));
      expect(state.workspace).toBeNull();
    });

    it("never overrides a chosen workspace, or one a conversation link opened, with the default", () => {
      expect(wikiReducer(wikiReducer(initial(), wikiWorkspaceChosen("ws-1")), wikiWorkspaceDefaulted("ws-2")).workspace).toBe("ws-1");
      expect(wikiReducer(wikiReducer(initial(), wikiLinkOpened({ id: "wp-1", workspaceId: "ws-3" })), wikiWorkspaceDefaulted("ws-2")).workspace).toBe("ws-3");
    });

    it("keeps everything when the same workspace is chosen again", () => {
      let state = wikiReducer(initial(), wikiWorkspaceChosen("ws-1"));
      state = wikiReducer(state, loadScopes.fulfilled({ workspace: "ws-1", scopes: [scope("local", "local")], warnings: [] }, "r", undefined));
      state = wikiReducer(state, wikiWorkspaceChosen("ws-1"));
      expect(state.scopes).toHaveLength(1);
    });

    it("ignores scopes and pages that were read for another workspace", () => {
      const chosen = wikiReducer(initial(), wikiWorkspaceChosen("ws-2"));
      let state = wikiReducer(chosen, loadScopes.fulfilled({ workspace: "ws-1", scopes: [scope("local", "local")], warnings: [] }, "r", undefined));
      state = wikiReducer(state, loadPages.fulfilled({ workspace: "ws-1", scope: "local", pages: [summary("wp-1", "a")], warnings: [] }, "r", "local"));
      expect(state.scopes).toEqual([]);
      expect(state.pagesByScope).toEqual({});
    });

    it("switches to the conversation's workspace when a page is opened from it", () => {
      const state = wikiReducer(initial(), wikiLinkOpened({ id: "wp-1", workspaceId: "ws-1" }));
      expect(state).toMatchObject({ workspace: "ws-1", selected: "wp-1", mode: "read" });
    });

    it("keeps the workspace when a link names none", () => {
      const chosen = wikiReducer(initial(), wikiWorkspaceChosen("ws-1"));
      expect(wikiReducer(chosen, wikiLinkOpened({ id: "wp-1" })).workspace).toBe("ws-1");
    });

    it("reads scopes, pages, a page and its links, search, graph and check as the workspace", async () => {
      const api = fakeApi({
        wikiScopes: vi.fn(async () => wsRef),
        wikiList: vi.fn(async () => ({ pages: [], truncated: false, scopes: [], warnings: [] })),
        wikiShow: vi.fn(async () => ({ page: page("wp-1", "a"), links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
        wikiLinks: vi.fn(async () => links()),
        wikiSearch: vi.fn(async () => ({ query: "q", results: [], total: 0, truncated: false, scopes: [], warnings: [] })),
        wikiGraph: vi.fn(async () => ({ nodes: [], edges: [], truncated: false, warnings: [] }) as unknown as WikiGraphResult),
        wikiCheck: vi.fn(async () => ({ broken: [], unresolved: [], orphans: [], provisional: [], warnings: [] }) as unknown as WikiCheckResult),
      });
      const store = testStore({ api });
      store.dispatch(wikiWorkspaceChosen("ws-1"));
      await store.dispatch(loadScopes());
      await store.dispatch(loadPages("repo:github.com/o/a"));
      await store.dispatch(openPage("wp-1"));
      await store.dispatch(runSearch({ query: "q", scopes: [], sort: "relevance" }));
      await store.dispatch(loadGraph({ root: null, depth: null }));
      await store.dispatch(loadCheck());
      expect(api.wikiScopes).toHaveBeenCalledWith("ws-1");
      expect(api.wikiList).toHaveBeenCalledWith("repo:github.com/o/a", null, null, "ws-1");
      expect(api.wikiShow).toHaveBeenCalledWith("wp-1", "ws-1");
      expect(api.wikiLinks).toHaveBeenCalledWith("wp-1", "ws-1");
      expect(api.wikiSearch).toHaveBeenCalledWith("q", null, null, "relevance", "ws-1");
      expect(api.wikiGraph).toHaveBeenCalledWith(null, null, null, null, "ws-1");
      expect(api.wikiCheck).toHaveBeenCalledWith(null, "ws-1");
    });

    it("writes, moves and removes as the workspace", async () => {
      const p = page("wp-1", "a");
      const api = fakeApi({
        wikiPut: vi.fn(async () => ({ page: p, created: false, warnings: [] }) as unknown as WikiPutResult),
        wikiMove: vi.fn(async () => ({ page: p, rewritten: [], warnings: [] }) as never),
        wikiRemove: vi.fn(async () => ({ removed: p, warnings: [] }) as never),
        wikiShow: vi.fn(async () => ({ page: p, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
        wikiLinks: vi.fn(async () => links()),
      });
      const store = testStore({ api });
      store.dispatch(wikiWorkspaceChosen("ws-1"));
      await store.dispatch(savePage({ scope: "repo:github.com/o/a", path: "a", title: "a", body: "b" } as unknown as WikiPutInput));
      await store.dispatch(movePage({ page: p, newPath: "b", rewrite: false }));
      await store.dispatch(removePage(p));
      expect(api.wikiPut).toHaveBeenCalledWith(expect.anything(), "ws-1");
      expect(api.wikiMove).toHaveBeenCalledWith("wp-1", "b", p.etag, false, "ws-1");
      expect(api.wikiRemove).toHaveBeenCalledWith("wp-1", p.etag, "ws-1");
    });
  });

  describe("syncGlobal toasts", () => {
    it("shows a running toast while the sync is pending, then replaces it with the success toast", async () => {
      let finish: (() => void) | undefined;
      const wikiSync = vi.fn(
        () =>
          new Promise<{ fetched: number; removed: number; pages: number; bytes: number; since: string; warnings: string[] }>((resolve) => {
            finish = () => resolve({ fetched: 3, removed: 0, pages: 3, bytes: 1, since: "", warnings: [] });
          }),
      );
      const store = testStore({ api: fakeApi({ wikiSync }) });
      const done = store.dispatch(syncGlobal());
      expect(store.getState().ui.toasts).toMatchObject([{ severity: "info", message: "Syncing global pages…", key: "wiki-sync" }]);
      finish?.();
      await done;
      const toasts = store.getState().ui.toasts;
      expect(toasts).toHaveLength(1);
      expect(toasts[0]).toMatchObject({ severity: "success", message: "Synced 3 global pages", key: "wiki-sync" });
    });
  });

  describe("refresh", () => {
    const listing = (pages: WikiPageSummary[]) => ({ pages, truncated: false, scopes: [], warnings: [] });

    it("drops every cached list when invalidated, or all but the kept scope", () => {
      let state = wikiReducer(initial(), loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-1", "a")], warnings: [] }, "r", "local"));
      state = wikiReducer(state, loadPages.fulfilled({ workspace: null, scope: "global", pages: [summary("wp-2", "b")], warnings: [] }, "r", "global"));
      expect(Object.keys(wikiReducer(state, wikiPagesInvalidated(undefined)).pagesByScope)).toEqual([]);
      expect(Object.keys(wikiReducer(state, wikiPagesInvalidated("local")).pagesByScope)).toEqual(["local"]);
    });

    it("reads the scopes and the selected scope's pages again, dropping other cached scopes", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes: [scope("local", "local"), scope("global", "global")], project: null, warnings: [] }));
      const wikiList = vi.fn(async () => listing([summary("wp-1", "a"), summary("wp-9", "external")]));
      const store = testStore({ api: fakeApi({ wikiScopes, wikiList }) });
      store.dispatch(loadScopes.fulfilled({ workspace: null, scopes: [scope("local", "local")], warnings: [] }, "r", undefined));
      store.dispatch(loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-1", "a")], warnings: [] }, "r", "local"));
      store.dispatch(loadPages.fulfilled({ workspace: null, scope: "global", pages: [summary("wp-2", "b")], warnings: [] }, "r", "global"));
      await store.dispatch(refreshWiki());
      const wiki = store.getState().wiki;
      expect(wikiScopes).toHaveBeenCalledTimes(1);
      expect(wikiList).toHaveBeenCalledWith("local", null, null, null);
      expect(wiki.scopes).toHaveLength(2);
      expect(wiki.pagesByScope["local"]?.map((item) => item.id)).toEqual(["wp-1", "wp-9"]);
      expect(wiki.pagesByScope["global"]).toBeUndefined();
      expect(wiki.refreshing).toBe(false);
    });

    it("shows loading while the refresh runs", async () => {
      let finish: (() => void) | undefined;
      const wikiScopes = vi.fn(
        () =>
          new Promise<{ scopes: WikiScopeStatus[]; project: null; warnings: string[] }>((resolve) => {
            finish = () => resolve({ scopes: [scope("local", "local")], project: null, warnings: [] });
          }),
      );
      const store = testStore({ api: fakeApi({ wikiScopes, wikiList: vi.fn(async () => listing([])) }) });
      const done = store.dispatch(refreshWiki());
      expect(store.getState().wiki.refreshing).toBe(true);
      finish?.();
      await done;
      expect(store.getState().wiki.refreshing).toBe(false);
    });

    it("keeps the old list and shows the error when the refresh fails", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes: [scope("local", "local")], project: null, warnings: [] }));
      const wikiList = vi.fn(async () => {
        throw new Error("boom");
      });
      const store = testStore({ api: fakeApi({ wikiScopes, wikiList }) });
      store.dispatch(loadScopes.fulfilled({ workspace: null, scopes: [scope("local", "local")], warnings: [] }, "r", undefined));
      store.dispatch(loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-1", "a")], warnings: [] }, "r", "local"));
      store.dispatch(loadPages.fulfilled({ workspace: null, scope: "global", pages: [summary("wp-2", "b")], warnings: [] }, "r", "global"));
      await store.dispatch(refreshWiki());
      const wiki = store.getState().wiki;
      expect(wiki.pagesByScope["local"]?.map((item) => item.id)).toEqual(["wp-1"]);
      expect(wiki.pagesByScope["global"]).toBeDefined();
      expect(wiki.error?.message).toContain("boom");
      expect(wiki.refreshing).toBe(false);
      expect(store.getState().ui.toasts.map((toast) => toast.severity)).toContain("error");
    });

    it("keeps the old list when reading the scopes fails", async () => {
      const wikiScopes = vi.fn(async () => {
        throw new Error("no scopes");
      });
      const wikiList = vi.fn(async () => listing([]));
      const store = testStore({ api: fakeApi({ wikiScopes, wikiList }) });
      store.dispatch(loadScopes.fulfilled({ workspace: null, scopes: [scope("local", "local")], warnings: [] }, "r", undefined));
      store.dispatch(loadPages.fulfilled({ workspace: null, scope: "local", pages: [summary("wp-1", "a")], warnings: [] }, "r", "local"));
      await store.dispatch(refreshWiki());
      expect(wikiList).not.toHaveBeenCalled();
      expect(store.getState().wiki.pagesByScope["local"]).toHaveLength(1);
      expect(store.getState().wiki.error?.message).toContain("no scopes");
    });
  });
});
