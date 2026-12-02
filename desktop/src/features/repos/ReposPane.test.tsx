import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Api } from "../../api";
import { cachedRepo, entry, fakeApi, repoRef, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "../agents/agentsSlice";
import { lastNotice } from "../ui/uiSlice";
import { ReposPane } from "./ReposPane";
import { fetchRepos, selectRepo } from "./reposSlice";

const id = "github.com/bobcob7/buff-bear";

const refs = [
  repoRef({ name: "main", subject: "Merge pull request #39" }),
  repoRef({ name: "feat/rate-limit", subject: "Add a token bucket per client IP", author: "alice" }),
  repoRef({ name: "v1.0.0", kind: "tag", subject: "Release 1.0" }),
];

const fixLogin = entry({
  key: "fix-login",
  name: "fix-login",
  repos: [{ id, path: "/w/fix-login/buff-bear", ref: "feat/rate-limit", refKind: "branch" }],
});

const renderPane = async (overrides: Partial<Api> = {}) => {
  const api = fakeApi({
    cacheList: vi.fn(async () => ({ repos: [cachedRepo({ id })], warnings: [] })),
    cacheRefs: vi.fn(async () => ({ id, defaultBranch: "main", refs })),
    ...overrides,
  });
  const store = testStore({ api });
  store.dispatch(fetchRepos.fulfilled({ repos: [cachedRepo({ id })], warnings: [] }, "r"));
  store.dispatch(fetchEntries.fulfilled({ entries: [fixLogin], warnings: [] }, "r"));
  await store.dispatch(selectRepo(id));
  renderWithStore(<ReposPane />, store);
  return { api, store };
};

describe("ReposPane", () => {
  it("titles the repo with its owner muted", async () => {
    await renderPane();
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("github.com/bobcob7/buff-bear");
  });

  it("shows the upstream, default branch, and size", async () => {
    await renderPane();
    expect(screen.getByText("https://github.com/bobcob7/buff-bear.git")).toBeInTheDocument();
    expect(screen.getByText("18.4 MB")).toBeInTheDocument();
  });

  it("lists branches with the default first and marked", async () => {
    await renderPane();
    const rows = within(screen.getByRole("table", { name: "Branches" })).getAllByRole("row");
    expect(rows[1]).toHaveTextContent("maindefault");
  });

  it("shows the workspaces on a branch", async () => {
    await renderPane();
    const row = screen.getByRole("row", { name: /feat\/rate-limit/ });
    expect(within(row).getByText("fix-login")).toBeInTheDocument();
  });

  it("opens a workspace chip in Agents", async () => {
    const { store } = await renderPane();
    const row = screen.getByRole("row", { name: /feat\/rate-limit/ });
    await userEvent.click(within(row).getByText("fix-login"));
    expect(store.getState().ui).toMatchObject({ section: "agents", selectedKey: "fix-login" });
  });

  it("starts an agent on a branch", async () => {
    const { store } = await renderPane();
    await userEvent.click(screen.getByRole("button", { name: "New agent here on feat/rate-limit" }));
    expect(store.getState().ui).toMatchObject({ dialog: "agent", dialogSpecs: [`${id}@feat/rate-limit`] });
  });

  it("starts a shell on the repo from the header", async () => {
    const { store } = await renderPane();
    await userEvent.click(screen.getByRole("button", { name: "New shell…" }));
    expect(store.getState().ui).toMatchObject({ dialog: "shell", dialogSpecs: [id] });
  });

  it("lists tags on the Tags tab", async () => {
    await renderPane();
    await userEvent.click(screen.getByRole("tab", { name: /Tags/ }));
    expect(within(screen.getByRole("table", { name: "Tags" })).getByText("v1.0.0")).toBeInTheDocument();
  });

  it("filters branches by name", async () => {
    await renderPane();
    await userEvent.type(screen.getByRole("searchbox", { name: "Filter branches" }), "rate");
    await waitFor(() => expect(screen.queryByText("Merge pull request #39")).not.toBeInTheDocument());
  });

  it("lists the repo's workspaces on the Workspaces tab", async () => {
    await renderPane();
    await userEvent.click(screen.getByRole("tab", { name: /Workspaces/ }));
    expect(within(screen.getByRole("list", { name: "Workspaces" })).getByText("fix-login")).toBeInTheDocument();
  });

  it("fetches the repo", async () => {
    const { api } = await renderPane();
    await userEvent.click(screen.getByRole("button", { name: "Fetch" }));
    expect(api.cacheFetch).toHaveBeenCalledWith([id], false);
  });

  it("shows a failed fetch above the tabs", async () => {
    await renderPane({
      cacheFetch: vi.fn(async () => [{ id, error: { code: "fetch_failed", message: "could not resolve host" } }]),
    });
    await userEvent.click(screen.getByRole("button", { name: "Fetch" }));
    expect(await screen.findByText(/could not resolve host/)).toBeInTheDocument();
  });

  it("raises an error toast with Retry when Fetch fails", async () => {
    const { store } = await renderPane({
      cacheFetch: vi.fn(async () => [{ id, error: { code: "fetch_failed", message: "could not resolve host" } }]),
    });
    await userEvent.click(screen.getByRole("button", { name: "Fetch" }));
    await waitFor(() =>
      expect(lastNotice(store.getState())).toMatchObject({
        severity: "error",
        action: { label: "Retry", command: { kind: "fetchRepo", target: id } },
      }),
    );
  });

  it("says which workspaces keep working before removing", async () => {
    await renderPane();
    await chooseFromMore("Remove…");
    expect(screen.getByRole("dialog")).toHaveTextContent("Its 1 workspace, fix-login, keeps working");
  });

  it("removes the repo once confirmed", async () => {
    const { api } = await renderPane();
    await chooseFromMore("Remove…");
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove" }));
    expect(api.cacheRemove).toHaveBeenCalledWith(id);
  });

  it("keeps the remove dialog open and busy until the remove finishes", async () => {
    await renderPane({ cacheRemove: vi.fn(() => new Promise<never>(() => undefined)) });
    await chooseFromMore("Remove…");
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByRole("button", { name: "Cancel" })).toBeDisabled();
    expect(within(dialog).getByRole("button", { name: "Remove" })).toBeDisabled();
  });

  it("keeps Copy cache path in the ⋯ menu", async () => {
    await renderPane();
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    expect(screen.getByRole("menuitem", { name: /Copy cache path/ })).toBeInTheDocument();
  });

  it("copies the cache path and says so", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    const { store } = await renderPane();
    const path = store.getState().repos.repos.find((r) => r.id === id)?.path;
    expect(path).toBeDefined();
    await userEvent.click(screen.getByRole("button", { name: "Copy cache path" }));
    expect(writeText).toHaveBeenCalledWith(path);
    expect(lastNotice(store.getState())).toEqual({ severity: "info", message: "Copied the cache path" });
  });

  it("holds Fetch in its loading state while the fetch runs", async () => {
    await renderPane({ cacheFetch: vi.fn(() => new Promise<never>(() => undefined)) });
    await userEvent.click(screen.getByRole("button", { name: "Fetch" }));
    expect(await screen.findByRole("button", { name: "Fetch" })).toBeDisabled();
  });

  it("wires each tab to the panel it shows", async () => {
    await renderPane();
    const tabs = screen.getAllByRole("tab");
    expect(tabs).toHaveLength(3);
    const branches = screen.getByRole("tab", { name: /Branches/ });
    expect(branches).toHaveAttribute("aria-controls", "repo-panel-branches");
    expect(branches).toHaveAttribute("aria-selected", "true");
    expect(document.getElementById("repo-panel-branches")).toHaveAttribute("role", "tabpanel");
  });

  it("keeps each branch's actions in its row, without hover", async () => {
    await renderPane();
    const row = screen.getByRole("row", { name: /feat\/rate-limit/ });
    expect(within(row).getByRole("button", { name: "New agent here on feat/rate-limit" })).toBeVisible();
    expect(within(row).getByRole("button", { name: "New shell here on feat/rate-limit" })).toBeVisible();
  });

  it("says so when the repo has no tags", async () => {
    await renderPane({ cacheRefs: vi.fn(async () => ({ id, defaultBranch: "main", refs: [refs[0]!] })) });
    await userEvent.click(screen.getByRole("tab", { name: /Tags/ }));
    expect(screen.getByText("No tags.")).toBeInTheDocument();
  });
});

/** Opens the ⋯ menu and chooses the item. */
const chooseFromMore = async (label: string): Promise<void> => {
  await userEvent.click(screen.getByRole("button", { name: "More actions" }));
  await userEvent.click(screen.getByRole("menuitem", { name: label }));
};

describe("ReposPane empty states", () => {
  it("teaches what the section is for when the cache is empty", async () => {
    const store = testStore();
    store.dispatch(fetchRepos.fulfilled({ repos: [], warnings: [] }, "r"));
    renderWithStore(<ReposPane />, store);
    await userEvent.click(screen.getByRole("button", { name: "Add repo…" }));
    expect(store.getState().repos.addOpen).toBe(true);
  });

  it("shows ws failing as an alert", () => {
    const store = testStore();
    store.dispatch(fetchRepos.rejected(null, "r", undefined, { code: "ws_missing", message: "`ws` isn't on PATH" }));
    renderWithStore(<ReposPane />, store);
    expect(screen.getByRole("alert")).toHaveTextContent("Install ws");
  });
});
