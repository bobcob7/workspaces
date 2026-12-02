import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { WikiPageSummary } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiTree } from "./WikiTree";
import { loadPages, wikiScopeChosen } from "./wikiSlice";
import type { AppStore } from "../../store";

const local = "local";

const page = (id: string, path: string, title: string): WikiPageSummary => ({
  id,
  scope: local,
  path,
  ref: `@wiki:local/${path}`,
  title,
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
});

const storeWith = (pages: readonly WikiPageSummary[]): AppStore => {
  const store = testStore({ api: fakeApi({ wikiList: vi.fn(async () => ({ pages, truncated: false, scopes: [], warnings: [] })) }) });
  store.dispatch(wikiScopeChosen(local));
  store.dispatch(loadPages.fulfilled({ workspace: null, scope: local, pages, warnings: [] }, "req", local));
  return store;
};

const rowNames = (): string[] => screen.getAllByRole("button").map((button) => button.textContent);

describe("WikiTree", () => {
  it("shows the pages of a folder under it", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook"), page("wp-2", "runbooks/rollback", "Rollback")]));
    const folder = screen.getByRole("button", { name: "runbooks" });
    expect(folder).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: "Deploy runbook" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Rollback" })).toBeInTheDocument();
  });

  it("sorts sibling rows by name", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "zeta", "Zeta"), page("wp-2", "alpha", "Alpha"), page("wp-3", "mid", "Mid")]));
    expect(rowNames()).toEqual(["Alpha", "Mid", "Zeta"]);
  });

  it("hides a folder's pages when its toggle is pressed", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook")]));
    fireEvent.click(screen.getByRole("button", { name: "runbooks" }));
    expect(screen.getByRole("button", { name: "runbooks" })).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: "Deploy runbook" })).toBeNull();
  });

  it("keeps a page that is also a folder selectable and collapsible", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "runbooks", "Runbooks"), page("wp-2", "runbooks/deploy", "Deploy runbook")]));
    const row = screen.getByRole("button", { name: "Runbooks" }).parentElement;
    expect(row).not.toBeNull();
    fireEvent.click(within(row ?? document.body).getByRole("button", { name: "Toggle runbooks" }));
    expect(screen.queryByRole("button", { name: "Deploy runbook" })).toBeNull();
  });

  it("shows a picked page in the detail pane", () => {
    const store = storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook")]);
    renderWithStore(<WikiTree />, store);
    fireEvent.click(screen.getByRole("button", { name: "Deploy runbook" }));
    expect(store.getState().wiki.selected).toBe("wp-1");
    expect(store.getState().ui.narrowPane).toBe("detail");
  });

  it("marks the page being shown as the current page", () => {
    const store = storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook")]);
    renderWithStore(<WikiTree />, store);
    fireEvent.click(screen.getByRole("button", { name: "Deploy runbook" }));
    expect(screen.getByRole("button", { name: "Deploy runbook" })).toHaveAttribute("aria-current", "page");
  });

  it("says the pages are loading before they arrive", () => {
    const store = testStore();
    store.dispatch(wikiScopeChosen(local));
    renderWithStore(<WikiTree />, store);
    expect(screen.getByText("Loading pages...")).toBeInTheDocument();
  });

  it("says a scope has no pages yet", () => {
    renderWithStore(<WikiTree />, storeWith([]));
    expect(screen.getByText("No pages in this scope yet.")).toBeInTheDocument();
  });
});
