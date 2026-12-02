import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { WikiSearchHit, WikiSearchResult } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { highlightParts, plainSnippet, snippetParts, syntaxHelp, WikiSearch } from "./WikiSearch";

const hit = (snippet: string, highlights: WikiSearchHit["highlights"], overrides: Partial<WikiSearchHit["page"]> = {}): WikiSearchHit => ({
  page: {
    id: "wp-3f9a0c1d2e4b",
    scope: "project:infra",
    path: "runbooks/deploy",
    ref: "@wiki:project:infra/runbooks/deploy",
    title: "Deploy runbook",
    tags: [],
    updated_at: "2026-11-30T12:00:00Z",
    etag: "e",
    stale: false,
    ...overrides,
  },
  score: 1,
  snippet,
  highlights,
});

const answer = (results: readonly WikiSearchHit[]): WikiSearchResult => ({
  query: "deploy",
  results,
  total: results.length,
  truncated: false,
  scopes: [],
  warnings: [],
});

describe("highlightParts", () => {
  it("marks the runes at the offsets", () => {
    expect(highlightParts("deploy the app", [[0, 6]])).toEqual([
      { text: "deploy", marked: true },
      { text: " the app", marked: false },
    ]);
  });

  it("counts a match after an accented letter and an emoji by runes, not UTF-16 units", () => {
    const snippet = "café 🙂 deploy here";
    const start = Array.from("café 🙂 ").length;
    const marked = highlightParts(snippet, [[start, start + 6]]).find((part) => part.marked);
    expect(marked?.text).toBe("deploy");
  });

  it("returns the whole snippet unmarked with no highlights", () => {
    expect(highlightParts("nothing to mark", [])).toEqual([{ text: "nothing to mark", marked: false }]);
  });
});

describe("WikiSearch", () => {
  it("searches with the typed query when Enter is pressed", async () => {
    const api = fakeApi();
    renderWithStore(<WikiSearch />, testStore({ api }));
    await userEvent.type(screen.getByRole("searchbox", { name: "Search the wiki" }), "deploy{Enter}");
    await waitFor(() => expect(api.wikiSearch).toHaveBeenCalledWith("deploy", null, null, "relevance", null));
  });

  it("searches only the chosen scopes in the chosen order", async () => {
    const api = fakeApi();
    const scope = { scope: "project:infra", kind: "project" as const, status: "ok", reason: null, writable: true, pages: 4, dir: null, cached_at: null };
    const store = testStore({ api, state: { wiki: { ...testStore().getState().wiki, scopes: [scope] } } });
    renderWithStore(<WikiSearch />, store);
    fireEvent.click(screen.getByRole("button", { name: "project:infra" }));
    fireEvent.mouseDown(screen.getByRole("combobox", { name: "Sort" }));
    fireEvent.click(screen.getByRole("option", { name: "Title" }));
    await userEvent.type(screen.getByRole("searchbox", { name: "Search the wiki" }), "deploy{Enter}");
    await waitFor(() => expect(api.wikiSearch).toHaveBeenCalledWith("deploy", ["project:infra"], null, "title", null));
  });

  it("shows each result's title, scope, path and snippet", async () => {
    const api = fakeApi({ wikiSearch: vi.fn(async () => answer([hit("Roll out with deploy.", [[14, 20]])])) });
    renderWithStore(<WikiSearch />, testStore({ api }));
    await userEvent.type(screen.getByRole("searchbox", { name: "Search the wiki" }), "deploy{Enter}");
    const result = await screen.findByRole("button", { name: /Deploy runbook/ });
    expect(result).toHaveTextContent("project:infra");
    expect(result).toHaveTextContent("runbooks/deploy");
    expect(result).toHaveTextContent("Roll out with deploy.");
    expect(screen.getByText("deploy", { selector: "mark" })).toBeInTheDocument();
  });

  it("shows a snippet's wikilinks as their labels, without brackets", async () => {
    const api = fakeApi({ wikiSearch: vi.fn(async () => answer([hit("Go to [[runbooks/rollback|Rollback]] first.", [])])) });
    renderWithStore(<WikiSearch />, testStore({ api }));
    await userEvent.type(screen.getByRole("searchbox", { name: "Search the wiki" }), "deploy{Enter}");
    const result = await screen.findByRole("button", { name: /Deploy runbook/ });
    expect(result).toHaveTextContent("Go to Rollback first.");
    expect(result).not.toHaveTextContent("[[");
  });

  it("drops code fences from a snippet", async () => {
    const api = fakeApi({ wikiSearch: vi.fn(async () => answer([hit("Run:\n```sh\nmake deploy\n```", [])])) });
    renderWithStore(<WikiSearch />, testStore({ api }));
    await userEvent.type(screen.getByRole("searchbox", { name: "Search the wiki" }), "deploy{Enter}");
    const result = await screen.findByRole("button", { name: /Deploy runbook/ });
    expect(result).toHaveTextContent("make deploy");
    expect(result).not.toHaveTextContent("```");
  });

  it("opens a result's page", async () => {
    const api = fakeApi({ wikiSearch: vi.fn(async () => answer([hit("deploy", [[0, 6]])])) });
    const store = testStore({ api });
    renderWithStore(<WikiSearch />, store);
    await userEvent.type(screen.getByRole("searchbox", { name: "Search the wiki" }), "deploy{Enter}");
    fireEvent.click(await screen.findByRole("button", { name: /Deploy runbook/ }));
    expect(store.getState().wiki).toMatchObject({ selected: "wp-3f9a0c1d2e4b", mode: "read" });
  });

  it("says when nothing matches", async () => {
    const api = fakeApi({ wikiSearch: vi.fn(async () => answer([])) });
    renderWithStore(<WikiSearch />, testStore({ api }));
    await userEvent.type(screen.getByRole("searchbox", { name: "Search the wiki" }), "zzz{Enter}");
    expect(await screen.findByText("No pages match.")).toBeInTheDocument();
  });

  it("shows a query error with its column", async () => {
    const api = fakeApi({
      wikiSearch: vi.fn(async () => Promise.reject({ code: "wiki_invalid", message: "unbalanced (", details: { column: 7 } })),
    });
    renderWithStore(<WikiSearch />, testStore({ api }));
    const input = screen.getByRole("searchbox", { name: "Search the wiki" });
    expect(input).not.toHaveAttribute("aria-describedby");
    await userEvent.type(input, "(a{Enter}");
    expect(await screen.findByRole("alert")).toHaveTextContent("unbalanced ( (column 7)");
    expect(input).toHaveAttribute("aria-describedby", "wiki-search-error");
    expect(document.getElementById("wiki-search-error")).toHaveTextContent("unbalanced ( (column 7)");
  });

  it("lists every filter of the query syntax in its help", async () => {
    renderWithStore(<WikiSearch />, testStore());
    fireEvent.click(screen.getByRole("button", { name: "Syntax" }));
    const help = await screen.findByRole("table");
    for (const row of syntaxHelp) {
      expect(help).toHaveTextContent(row.syntax);
    }
    for (const field of ["title:", "path:", "tag:", "scope:", "id:", "links:", "linkedfrom:", "updated:", "created:", "is:", "fm."]) {
      expect(help).toHaveTextContent(field);
    }
  });
});

describe("plainSnippet", () => {
  it.each([
    ["deploy]].", "deploy."],
    ["[Go testing](wiki:global/go/testing)", "Go testing"],
    ["flowchart TD Build -->", "Build"],
    ["see [[runbooks/rollback|Rollback]] now", "see Rollback now"],
    ["## Deploy", "Deploy"],
    ["```bash\nmake deploy", "make deploy"],
    ["Build --> Deploy", "Build Deploy"],
  ])("shows %j as %j", (snippet, shown) => {
    expect(plainSnippet(snippet)).toBe(shown);
  });
});

describe("snippetParts", () => {
  it("keeps the mark on a stray closing wikilink fragment's word", () => {
    expect(snippetParts("deploy]].", [[0, 6]])).toEqual([
      { text: "deploy", marked: true },
      { text: ".", marked: false },
    ]);
  });

  it("marks a whole wikilink display when the highlight falls inside its target", () => {
    expect(snippetParts("see [[runbooks/rollback]] now", [[15, 23]])).toEqual([
      { text: "see ", marked: false },
      { text: "runbooks/rollback", marked: true },
      { text: " now", marked: false },
    ]);
  });
});

describe("WikiSearch syntax help", () => {
  it("opens the syntax table in a popover on desktop", () => {
    renderWithStore(<WikiSearch />, testStore());
    fireEvent.click(screen.getByRole("button", { name: "Syntax" }));
    expect(screen.getByRole("table", { name: "Search syntax" })).toBeInTheDocument();
    expect(screen.getByText("pages containing the word; * matches a prefix")).toBeInTheDocument();
  });

  it("opens the same table in a bottom sheet on phone", () => {
    const restore = window.matchMedia;
    window.matchMedia = ((query: string) => ({
      matches: query === PHONE_QUERY,
      media: query,
      onchange: null,
      addListener: () => undefined,
      removeListener: () => undefined,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      dispatchEvent: () => false,
    })) as unknown as typeof window.matchMedia;
    try {
      renderWithStore(<WikiSearch />, testStore());
      fireEvent.click(screen.getByRole("button", { name: "Syntax" }));
      const sheet = screen.getByRole("dialog", { name: "Search syntax" });
      expect(within(sheet).getByRole("table", { name: "Search syntax" })).toBeInTheDocument();
    } finally {
      window.matchMedia = restore;
    }
  });
});
