import { describe, expect, it } from "vitest";
import type { WikiCheckResult, WikiGraphResult, WikiLinksResult, WikiPage, WikiPageSummary, WikiScopeStatus } from "../../api";
import { loadCheck, loadGraph, loadPages, loadScopes, movePage, openPage, pageSelected, removePage, savePage, wikiLinkOpened, wikiModeChosen, wikiPageGraphChosen, wikiReducer, wikiScopeChosen } from "./wikiSlice";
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
    const state = wikiReducer(initial(), loadScopes.fulfilled({ scopes: [scope("local", "local"), scope("global", "global")], warnings: [] }, "req", undefined));
    expect(state.scope).toBe("local");
    expect(state.scopes).toHaveLength(2);
  });

  it("keeps the chosen scope when the scopes reload", () => {
    const chosen = wikiReducer(initial(), wikiScopeChosen("global"));
    const state = wikiReducer(chosen, loadScopes.fulfilled({ scopes: [scope("local", "local")], warnings: [] }, "req", undefined));
    expect(state.scope).toBe("global");
  });

  it("stores a scope's pages under that scope", () => {
    const state = wikiReducer(initial(), loadPages.fulfilled({ scope: "local", pages: [summary("wp-1", "a")], warnings: ["truncated"] }, "req", "local"));
    expect(state.pagesByScope.local).toEqual([summary("wp-1", "a")]);
    expect(state.warnings).toEqual(["truncated"]);
  });

  it("caches a read page and its links by id", () => {
    const state = wikiReducer(initial(), openPage.fulfilled({ page: page("wp-1", "a"), links: links() }, "req", "wp-1"));
    expect(state.pages["wp-1"]).toEqual(page("wp-1", "a"));
    expect(state.links["wp-1"]).toEqual(links());
    expect(state.warnings).toEqual(["w"]);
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
    const state = wikiReducer(failed, loadPages.fulfilled({ scope: "local", pages: [], warnings: [] }, "req", "local"));
    expect(state.error).toBeNull();
  });

  describe("saving, moving and removing", () => {
    const written = (id: string, path: string) => ({ page: page(id, path), links: { outgoing: 0, broken: [], unresolved: [] }, created: false, warnings: ["w"] });
    const shown = (id: string): WikiState => ({ ...initial(), selected: id, mode: "edit", pages: { [id]: page(id, "a") }, pagesByScope: { local: [summary(id, "a")], global: [] } });

    it("shows the saved page in read mode and drops the scope's cached list", () => {
      const state = wikiReducer(shown("wp-1"), savePage.fulfilled(written("wp-1", "a"), "req", inputFor("wp-1")));
      expect(state).toMatchObject({ selected: "wp-1", mode: "read", warnings: ["w"] });
      expect(state.pagesByScope).toEqual({ global: [] });
    });

    it("shows a moved page under its new path", () => {
      const state = wikiReducer(shown("wp-1"), movePage.fulfilled(
        { page: page("wp-1", "moved"), old_path: "a", rewritten: [], warnings: [] },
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
