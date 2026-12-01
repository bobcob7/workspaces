import { act, fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiActions } from "./WikiActions";
import { wikiScopeChosen } from "./wikiSlice";

describe("WikiActions", () => {
  it("offers New page, Search, Graph and Check", () => {
    renderWithStore(<WikiActions />, testStore());
    for (const name of ["New page", "Search", "Graph", "Check"]) {
      expect(screen.getByRole("button", { name })).toBeInTheDocument();
    }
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
  });
});
