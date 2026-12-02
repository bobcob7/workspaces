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

/** The tree's rows by their names, in the order they are on screen. */
const rowNames = (): string[] => screen.getAllByRole("treeitem").map((row) => row.textContent ?? "");

describe("WikiTree", () => {
  it("shows the pages of a folder under it, and the folder is open", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook"), page("wp-2", "runbooks/rollback", "Rollback")]));
    const folder = screen.getByRole("treeitem", { name: "runbooks" });
    expect(folder).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("treeitem", { name: "Deploy runbook" })).toBeInTheDocument();
    expect(screen.getByRole("treeitem", { name: "Rollback" })).toBeInTheDocument();
  });

  it("sorts sibling rows by name", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "zeta", "Zeta"), page("wp-2", "alpha", "Alpha"), page("wp-3", "mid", "Mid")]));
    expect(rowNames()).toEqual(["Alpha", "Mid", "Zeta"]);
  });

  it("hides a folder's pages when ← is pressed on the folder, and shows them again on →", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook")]));
    const folder = screen.getByRole("treeitem", { name: "runbooks" });
    fireEvent.keyDown(folder, { key: "ArrowLeft" });
    expect(screen.getByRole("treeitem", { name: "runbooks" })).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("treeitem", { name: "Deploy runbook" })).toBeNull();
    fireEvent.keyDown(screen.getByRole("treeitem", { name: "runbooks" }), { key: "ArrowRight" });
    expect(screen.getByRole("treeitem", { name: "runbooks" })).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("treeitem", { name: "Deploy runbook" })).toBeInTheDocument();
  });

  it("does not select or open a folder that is not a page", () => {
    const store = storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook")]);
    renderWithStore(<WikiTree />, store);
    fireEvent.click(screen.getByRole("treeitem", { name: "runbooks" }));
    expect(store.getState().wiki.selected).toBeNull();
    expect(screen.getByRole("treeitem", { name: "runbooks" })).toHaveAttribute("aria-expanded", "true");
  });

  it("keeps a page that is also a folder selectable and collapsible", () => {
    const store = storeWith([page("wp-1", "runbooks", "Runbooks"), page("wp-2", "runbooks/deploy", "Deploy runbook")]);
    renderWithStore(<WikiTree />, store);
    const row = screen.getByRole("treeitem", { name: "Runbooks" });
    fireEvent.click(row);
    expect(store.getState().wiki.selected).toBe("wp-1");
    fireEvent.keyDown(row, { key: "ArrowLeft" });
    expect(screen.queryByRole("treeitem", { name: "Deploy runbook" })).toBeNull();
  });

  it("moves between rows with the arrow keys", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "alpha", "Alpha"), page("wp-2", "beta", "Beta")]));
    const alpha = screen.getByRole("treeitem", { name: "Alpha" });
    alpha.focus();
    fireEvent.keyDown(alpha, { key: "ArrowDown" });
    expect(screen.getByRole("treeitem", { name: "Beta" })).toHaveFocus();
  });

  it("shows a picked page in the detail pane", () => {
    const store = storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook")]);
    renderWithStore(<WikiTree />, store);
    fireEvent.click(screen.getByRole("treeitem", { name: "Deploy runbook" }));
    expect(store.getState().wiki.selected).toBe("wp-1");
    expect(store.getState().ui.narrowPane).toBe("detail");
  });

  it("marks the page being shown as the selected row", () => {
    const store = storeWith([page("wp-1", "runbooks/deploy", "Deploy runbook")]);
    renderWithStore(<WikiTree />, store);
    fireEvent.click(screen.getByRole("treeitem", { name: "Deploy runbook" }));
    expect(screen.getByRole("treeitem", { name: "Deploy runbook" })).toHaveAttribute("aria-selected", "true");
  });

  it("shows a skeleton while the pages load", () => {
    const store = testStore();
    store.dispatch(wikiScopeChosen(local));
    renderWithStore(<WikiTree />, store);
    expect(screen.getByRole("status", { name: "Loading pages" })).toBeInTheDocument();
  });

  it("says a scope has no pages yet, and offers New page…", () => {
    const store = storeWith([]);
    renderWithStore(<WikiTree />, store);
    expect(screen.getByText("No pages in this scope yet")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "New page…" }));
    expect(store.getState().wiki.mode).toBe("new");
  });

  it("names the tree by its label", () => {
    renderWithStore(<WikiTree />, storeWith([page("wp-1", "alpha", "Alpha")]));
    expect(within(screen.getByRole("tree", { name: "Pages" })).getByRole("treeitem", { name: "Alpha" })).toBeInTheDocument();
  });
});
