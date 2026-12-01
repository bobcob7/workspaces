import { describe, expect, it, vi } from "vitest";
import "../../../test/tauri-mock.js";

type Handler = (args: Record<string, unknown>) => unknown;

interface TauriMock {
  readonly handlers: Readonly<Record<string, Handler | undefined>>;
}

interface WikiMockHooks {
  readonly conflictNext: () => void;
}

const mockWindow = window as unknown as { readonly __TAURI_MOCK__: TauriMock; readonly __wikiMock: WikiMockHooks };

const wikiCommands: Readonly<Record<string, Record<string, unknown>>> = {
  wiki_scopes: { workspace: null },
  wiki_list: { scope: "project:infra", prefix: null, tag: null, workspace: null },
  wiki_show: { reference: "wp-3f9a0c1d2e4b", workspace: null },
  wiki_put: {
    page: { scope: "local", id: null, path: "fresh", title: "Fresh", tags: [], frontmatter: null, body: "# Fresh", baseEtag: null, createOnly: true },
    workspace: null,
  },
  wiki_move: { reference: "wp-1ca1ca110002", newPath: "glossary-2", baseEtag: null, rewrite: false, workspace: null },
  wiki_remove: { reference: "wp-1ca1ca110001", baseEtag: null, workspace: null },
  wiki_search: { query: "deploy", scopes: null, limit: null, sort: null, workspace: null },
  wiki_links: { reference: "wp-3f9a0c1d2e4b", workspace: null },
  wiki_graph: { scopes: null, root: null, depth: null, limit: null, workspace: null },
  wiki_check: { scopes: null, workspace: null },
  wiki_projects: {},
  wiki_project_set: { workspace: "orch", project: "docs", mode: "set" },
  wiki_conversations: { workspace: "orch" },
  wiki_cite: { workspace: "orch", refs: ["@wiki:wp-3f9a0c1d2e4b"] },
  wiki_sync: {},
};

describe("tauri-mock wiki handlers", () => {
  it("answers every wiki command without an unhandled-command warning", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const handlers = mockWindow.__TAURI_MOCK__.handlers;
    for (const [command, args] of Object.entries(wikiCommands)) {
      const handler = handlers[command];
      expect(handler, command).toBeTypeOf("function");
      await handler?.(args);
    }
    expect(warn.mock.calls.filter((call) => String(call[0]).includes("unhandled command"))).toEqual([]);
    warn.mockRestore();
  });

  it("answers the next wiki_put with wiki_conflict after conflictNext", async () => {
    mockWindow.__wikiMock.conflictNext();
    const put = mockWindow.__TAURI_MOCK__.handlers.wiki_put;
    expect(() => put?.({ page: { scope: "local", id: null, path: "x", title: "X", tags: [], frontmatter: null, body: "", baseEtag: null, createOnly: true }, workspace: null })).toThrow();
  });
});

describe("wiki_scopes mock workspace handling", () => {
  const scopesOf = (workspace: string | null): readonly string[] =>
    (mockWindow.__TAURI_MOCK__.handlers.wiki_scopes!({ workspace }) as { scopes: { kind: string }[] }).scopes.map((s) => s.kind);

  it("lists no repo scope without a workspace, as the hub does", () => {
    expect(scopesOf(null)).not.toContain("repo");
  });

  it("lists the repo scope when a workspace is named", () => {
    expect(scopesOf("fix-login-d8efb24f")).toContain("repo");
  });
});
