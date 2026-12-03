import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { WikiCheckResult, WikiPageSummary } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiCheck } from "./WikiCheck";

const page = (id: string, title: string): WikiPageSummary => ({
  id,
  scope: "local",
  path: title.toLowerCase(),
  ref: `@wiki:local/${title.toLowerCase()}`,
  title,
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
});

const result = (overrides: Partial<WikiCheckResult> = {}): WikiCheckResult => ({
  broken: [],
  unresolved: [],
  orphans: [],
  provisional: [],
  fixed_ids: [],
  warnings: [],
  ...overrides,
});

const checkedApi = (value: WikiCheckResult) => fakeApi({ wikiCheck: vi.fn(async () => value) });

describe("WikiCheck", () => {
  it("loads the check when it opens", async () => {
    const api = checkedApi(result());
    renderWithStore(<WikiCheck />, testStore({ api }));
    await waitFor(() => expect(api.wikiCheck).toHaveBeenCalledWith(null, null));
  });

  it("lists each broken link with its page, text, line and reason", async () => {
    const value = result({ broken: [{ page: page("wp-1", "Release"), text: "[[Missing]]", line: 3, reason: "not_found" }] });
    renderWithStore(<WikiCheck />, testStore({ api: checkedApi(value) }));
    expect(await screen.findByRole("button", { name: "Release" })).toBeInTheDocument();
    expect(screen.getByText("[[Missing]]")).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "3" })).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "not_found" })).toBeInTheDocument();
  });

  it("says so when there are no broken links", async () => {
    renderWithStore(<WikiCheck />, testStore({ api: checkedApi(result()) }));
    expect(await screen.findByText("No broken links.")).toBeInTheDocument();
  });

  it("lists orphan pages", async () => {
    const value = result({ orphans: [page("wp-2", "Ideas")] });
    renderWithStore(<WikiCheck />, testStore({ api: checkedApi(value) }));
    expect(await screen.findByRole("button", { name: "Ideas" })).toBeInTheDocument();
  });

  it("says so when there are no orphan pages", async () => {
    renderWithStore(<WikiCheck />, testStore({ api: checkedApi(result()) }));
    expect(await screen.findByText("No orphan pages.")).toBeInTheDocument();
  });

  it("opens a page when its title is pressed", async () => {
    const store = testStore({ api: checkedApi(result({ orphans: [page("wp-2", "Ideas")] })) });
    renderWithStore(<WikiCheck />, store);
    fireEvent.click(await screen.findByRole("button", { name: "Ideas" }));
    expect(store.getState().wiki.selected).toBe("wp-2");
  });

  it("opens the page of a broken link when its title is pressed", async () => {
    const store = testStore({ api: checkedApi(result({ broken: [{ page: page("wp-1", "Release"), text: "[[Missing]]", line: 3, reason: "not_found" }] })) });
    renderWithStore(<WikiCheck />, store);
    fireEvent.click(await screen.findByRole("button", { name: "Release" }));
    expect(store.getState().wiki.selected).toBe("wp-1");
  });

  it("says why the check failed", async () => {
    const failure = { code: "wiki_unreachable", message: "global is offline" };
    renderWithStore(<WikiCheck />, testStore({ api: fakeApi({ wikiCheck: vi.fn(async () => Promise.reject(failure)) }) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("global is offline");
  });
});
