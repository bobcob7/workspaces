import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiActions } from "./WikiActions";
import { syncGlobal, wikiScopeChosen } from "./wikiSlice";

describe("WikiActions", () => {
  it("offers New page… and Search in the top bar", () => {
    renderWithStore(<WikiActions />, testStore());
    for (const name of ["New page…", "Search"]) {
      expect(screen.getByRole("button", { name })).toBeInTheDocument();
    }
  });

  it("puts Graph and Check in More actions", () => {
    const store = testStore();
    renderWithStore(<WikiActions />, store);
    expect(screen.queryByRole("button", { name: "Graph" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Check" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "More actions" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Graph" }));
    expect(store.getState().wiki.mode).toBe("graph");
  });

  it("opens the check from More actions", () => {
    const store = testStore();
    renderWithStore(<WikiActions />, store);
    fireEvent.click(screen.getByRole("button", { name: "More actions" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Check" }));
    expect(store.getState().wiki.mode).toBe("check");
  });

  it("opens the new page editor from New page…", () => {
    const store = testStore();
    renderWithStore(<WikiActions />, store);
    fireEvent.click(screen.getByRole("button", { name: "New page…" }));
    expect(store.getState().wiki.mode).toBe("new");
  });

  it("shows Sync as loading while a global sync runs", () => {
    const store = testStore();
    renderWithStore(<WikiActions />, store);
    act(() => store.dispatch(wikiScopeChosen("global")));
    act(() => store.dispatch(syncGlobal.pending("r", undefined)));
    expect(screen.getByRole("button", { name: "Sync" })).toBeDisabled();
    expect(screen.getByRole("progressbar")).toBeInTheDocument();
  });

  it("chooses a view when its button is pressed", () => {
    const store = testStore();
    renderWithStore(<WikiActions />, store);
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(store.getState().wiki.mode).toBe("search");
  });

  it("offers Sync only for the global scope", () => {
    const store = testStore();
    renderWithStore(<WikiActions />, store);
    expect(screen.queryByRole("button", { name: "Sync" })).toBeNull();
    act(() => store.dispatch(wikiScopeChosen("global")));
    expect(screen.getByRole("button", { name: "Sync" })).toBeInTheDocument();
  });

  it("syncs the global wiki when Sync is pressed", async () => {
    const wikiSync = vi.fn(async () => ({ fetched: 1, removed: 0, pages: 1, bytes: 10, since: "2026-11-29T09:00:00Z", warnings: [] }));
    const store = testStore({ api: fakeApi({ wikiSync }) });
    renderWithStore(<WikiActions />, store);
    act(() => store.dispatch(wikiScopeChosen("global")));
    fireEvent.click(screen.getByRole("button", { name: "Sync" }));
    expect(wikiSync).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(store.getState().ui.toasts.map((toast) => toast.message)).toContain("Synced 1 global pages"));
  });
});
