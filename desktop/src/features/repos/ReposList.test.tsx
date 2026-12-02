import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { CachedRepo } from "../../api";
import { cachedRepo, fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ReposList } from "./ReposList";
import { addOpened } from "./reposSlice";

const repos = [
  cachedRepo({ id: "github.com/bobcob7/buff-bear", branches: 14 }),
  cachedRepo({ id: "github.com/bobcob7/api" }),
  cachedRepo({ id: "github.com/rust-lang/cargo", sizeBytes: 412_000_000 }),
];

const renderList = (list: readonly CachedRepo[] = repos) => {
  const api = fakeApi({ cacheList: vi.fn(async () => ({ repos: list, warnings: [] })) });
  const store = testStore({ api });
  renderWithStore(<ReposList />, store);
  return { api, store };
};

describe("ReposList", () => {
  it("reads the cache when shown", async () => {
    const { api } = renderList();
    await screen.findByText("buff-bear");
    expect(api.cacheList).toHaveBeenCalledTimes(1);
  });

  it("groups repos under their host/owner", async () => {
    renderList();
    const group = await screen.findByRole("group", { name: "github.com/rust-lang" });
    expect(within(group).getByText("cargo")).toBeInTheDocument();
  });

  it("summarizes each repo", async () => {
    renderList();
    expect(await screen.findByText("main · 14 branches")).toBeInTheDocument();
  });

  it("filters by id", async () => {
    renderList();
    await screen.findByText("buff-bear");
    await userEvent.type(screen.getByRole("searchbox", { name: "Filter repos" }), "rust");
    await waitFor(() => expect(screen.queryByText("buff-bear")).not.toBeInTheDocument());
  });

  it("selects a repo and reads its refs", async () => {
    const { api, store } = renderList();
    await userEvent.click(await screen.findByRole("option", { name: /buff-bear/ }));
    expect(store.getState().repos.selectedId).toBe("github.com/bobcob7/buff-bear");
    expect(api.cacheRefs).toHaveBeenCalledWith("github.com/bobcob7/buff-bear");
  });

  it("moves down the list with the arrow key", async () => {
    const { store } = renderList();
    const api = await screen.findByRole("option", { name: /api/ });
    await userEvent.click(api);
    fireEvent.keyDown(api, { key: "ArrowDown" });
    expect(store.getState().repos.selectedId).toBe("github.com/bobcob7/buff-bear");
  });

  it("says so when the cache is empty and offers Add repo…", async () => {
    const { store } = renderList([]);
    expect(await screen.findByText("No cached repos yet")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Add repo…" }));
    expect(store.getState().repos.addOpen).toBe(true);
  });

  it("says when no repo matches the filter, and Clear shows them all again", async () => {
    const { store } = renderList();
    await screen.findByText("buff-bear");
    await userEvent.type(screen.getByRole("searchbox", { name: "Filter repos" }), "zzz");
    expect(await screen.findByText("No repo matches “zzz”")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(store.getState().repos.filter).toBe("");
    expect(await screen.findByText("buff-bear")).toBeInTheDocument();
  });

  it("opens the Add repo panel at the top of the list", async () => {
    const { store } = renderList();
    await screen.findByText("buff-bear");
    store.dispatch(addOpened());
    expect(await screen.findByRole("form", { name: "Add a repo to the cache" })).toBeInTheDocument();
  });
});
