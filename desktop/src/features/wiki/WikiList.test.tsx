import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { WikiScopeStatus } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { entry } from "../../test/fixtures";
import { WikiList } from "./WikiList";
import { refreshWiki, wikiWorkspaceChosen } from "./wikiSlice";

const scopes: readonly WikiScopeStatus[] = [
  { scope: "repo:github.com/acme/app", kind: "repo", status: "ok", reason: null, writable: true, pages: 3, dir: "/w", cached_at: null },
  { scope: "project:infra", kind: "project", status: "ok", reason: null, writable: true, pages: 4, dir: "/p", cached_at: null },
  { scope: "global", kind: "global", status: "stale", reason: "offline", writable: false, pages: 1, dir: null, cached_at: null },
];

const listing = () => ({ pages: [], truncated: false, scopes: [], warnings: [] });

describe("WikiList", () => {
  it("shows a chip per scope with its full name and kind", async () => {
    const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes, project: null, warnings: [] })), wikiList: vi.fn(async () => listing()) });
    renderWithStore(<WikiList />, testStore({ api }));
    expect(await screen.findByRole("button", { name: "repo:github.com/acme/app Repo" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "project:infra Project" })).toBeInTheDocument();
  });

  it("names a scope that is not ok with its status as a Tag", async () => {
    const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes, project: null, warnings: [] })), wikiList: vi.fn(async () => listing()) });
    renderWithStore(<WikiList />, testStore({ api }));
    expect(await screen.findByRole("button", { name: "global Global stale" })).toBeInTheDocument();
  });

  it("loads the first scope's pages", async () => {
    const wikiList = vi.fn(async () => listing());
    const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes, project: null, warnings: [] })), wikiList });
    renderWithStore(<WikiList />, testStore({ api }));
    await waitFor(() => expect(wikiList).toHaveBeenCalledWith("repo:github.com/acme/app", null, null, null));
  });

  it("marks the chosen scope and loads its pages", async () => {
    const wikiList = vi.fn(async () => listing());
    const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes, project: null, warnings: [] })), wikiList });
    renderWithStore(<WikiList />, testStore({ api }));
    fireEvent.click(await screen.findByRole("button", { name: "project:infra Project" }));
    await waitFor(() => expect(wikiList).toHaveBeenCalledWith("project:infra", null, null, null));
    expect(screen.getByRole("button", { name: "project:infra Project" })).toHaveAttribute("aria-pressed", "true");
  });

  it("marks only the chosen scope's chip as pressed", async () => {
    const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes, project: null, warnings: [] })), wikiList: vi.fn(async () => listing()) });
    renderWithStore(<WikiList />, testStore({ api }));
    const repo = await screen.findByRole("button", { name: "repo:github.com/acme/app Repo" });
    const project = screen.getByRole("button", { name: "project:infra Project" });
    const global = screen.getByRole("button", { name: "global Global stale" });
    expect(repo).toHaveAttribute("aria-pressed", "true");
    expect(project).toHaveAttribute("aria-pressed", "false");
    expect(global).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(global);
    await waitFor(() => expect(global).toHaveAttribute("aria-pressed", "true"));
    expect(repo).toHaveAttribute("aria-pressed", "false");
    expect(project).toHaveAttribute("aria-pressed", "false");
  });

  describe("global unreachable banner", () => {
    const unreachable = (status: WikiScopeStatus["status"]): readonly WikiScopeStatus[] =>
      scopes.map((item) => (item.scope === "global" ? { ...item, status } : item));
    const message = "Global is unreachable. Showing the pages cached on this machine.";

    it("shows when global is chosen and unreachable", async () => {
      const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes: unreachable("unreachable"), project: null, warnings: [] })), wikiList: vi.fn(async () => listing()) });
      renderWithStore(<WikiList />, testStore({ api }));
      fireEvent.click(await screen.findByRole("button", { name: "global Global unreachable" }));
      expect(await screen.findByText(message)).toBeInTheDocument();
    });

    it("stays hidden while another scope is chosen", async () => {
      const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes: unreachable("unreachable"), project: null, warnings: [] })), wikiList: vi.fn(async () => listing()) });
      renderWithStore(<WikiList />, testStore({ api }));
      await screen.findByRole("button", { name: "global Global unreachable" });
      expect(screen.queryByText(message)).not.toBeInTheDocument();
    });

    it("stays hidden when global is chosen and its status is ok", async () => {
      const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes: unreachable("ok"), project: null, warnings: [] })), wikiList: vi.fn(async () => listing()) });
      renderWithStore(<WikiList />, testStore({ api }));
      fireEvent.click(await screen.findByRole("button", { name: "global Global" }));
      await waitFor(() => expect(screen.getByRole("button", { name: "global Global" })).toHaveAttribute("aria-pressed", "true"));
      expect(screen.queryByText(message)).not.toBeInTheDocument();
    });
  });

  it("does not read an invalidated scope twice while a refresh runs", async () => {
    const wikiList = vi.fn(async () => listing());
    const api = fakeApi({ wikiScopes: vi.fn(async () => ({ scopes, project: null, warnings: [] })), wikiList });
    const store = testStore({ api });
    renderWithStore(<WikiList />, store);
    await waitFor(() => expect(wikiList).toHaveBeenCalledTimes(1));
    await act(async () => {
      await store.dispatch(refreshWiki());
    });
    expect(wikiList).toHaveBeenCalledTimes(2);
  });

  describe("workspace picker", () => {
    const repo = { id: "github.com/acme/app", path: "app", ref: null, refKind: null };
    const state = () => ({
      agents: { ...testStore().getState().agents, entries: [entry({ key: "a", name: "alpha", workspaceId: "ws-a", repos: [repo] }), entry({ key: "b", name: "beta", workspaceId: "ws-b", repos: [repo] })] },
    });
    /** Opens the Workspace select and picks an option by name. */
    const pick = (name: string): void => {
      fireEvent.mouseDown(screen.getByRole("combobox", { name: "Workspace" }));
      fireEvent.click(screen.getByRole("option", { name }));
    };

    it("lists the live workspaces and reads as the first one when none was chosen", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes, project: null, warnings: [] }));
      renderWithStore(<WikiList />, testStore({ api: fakeApi({ wikiScopes, wikiList: vi.fn(async () => listing()) }), state: state() }));
      fireEvent.mouseDown(await screen.findByRole("combobox", { name: "Workspace" }));
      expect(screen.getByRole("option", { name: "alpha" })).toBeInTheDocument();
      expect(screen.getByRole("option", { name: "beta" })).toBeInTheDocument();
      fireEvent.keyDown(screen.getByRole("listbox"), { key: "Escape" });
      await waitFor(() => expect(wikiScopes).toHaveBeenCalledWith("ws-a"));
      expect(wikiScopes).not.toHaveBeenCalledWith(null);
      expect(screen.queryByText("Pick a workspace to see repo scopes")).not.toBeInTheDocument();
    });

    it("reads with no workspace, and hints, when None was chosen explicitly", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes, project: null, warnings: [] }));
      const store = testStore({ api: fakeApi({ wikiScopes, wikiList: vi.fn(async () => listing()) }), state: state() });
      store.dispatch(wikiWorkspaceChosen(null));
      renderWithStore(<WikiList />, store);
      await waitFor(() => expect(wikiScopes).toHaveBeenCalledWith(null));
      expect(wikiScopes).not.toHaveBeenCalledWith("ws-a");
      expect(screen.getByText("Pick a workspace to see repo scopes")).toBeInTheDocument();
    });

    it("reads the scopes and pages again as the chosen workspace", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes, project: null, warnings: [] }));
      const wikiList = vi.fn(async () => listing());
      renderWithStore(<WikiList />, testStore({ api: fakeApi({ wikiScopes, wikiList }), state: state() }));
      await screen.findByRole("combobox", { name: "Workspace" });
      pick("beta");
      await waitFor(() => expect(wikiScopes).toHaveBeenCalledWith("ws-b"));
      await waitFor(() => expect(wikiList).toHaveBeenCalledWith("repo:github.com/acme/app", null, null, "ws-b"));
    });

    it("goes back to no workspace", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes, project: null, warnings: [] }));
      renderWithStore(<WikiList />, testStore({ api: fakeApi({ wikiScopes, wikiList: vi.fn(async () => listing()) }), state: state() }));
      await screen.findByRole("combobox", { name: "Workspace" });
      pick("alpha");
      await waitFor(() => expect(wikiScopes).toHaveBeenLastCalledWith("ws-a"));
      pick("None (no repo scopes)");
      await waitFor(() => expect(wikiScopes).toHaveBeenLastCalledWith(null));
    });
  });
});
