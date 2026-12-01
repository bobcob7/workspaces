import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { WikiScopeStatus } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { entry } from "../../test/fixtures";
import { WikiList } from "./WikiList";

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

  it("shows a scope that is not ok with its status", async () => {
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

  describe("workspace picker", () => {
    const repo = { id: "github.com/acme/app", path: "app", ref: null, refKind: null };
    const state = () => ({
      agents: { ...testStore().getState().agents, entries: [entry({ key: "a", name: "alpha", workspaceId: "ws-a", repos: [repo] }), entry({ key: "b", name: "beta", workspaceId: "ws-b", repos: [repo] })] },
    });

    it("lists the live workspaces and reads with none at first", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes, project: null, warnings: [] }));
      renderWithStore(<WikiList />, testStore({ api: fakeApi({ wikiScopes, wikiList: vi.fn(async () => listing()) }), state: state() }));
      expect(await screen.findByRole("option", { name: "alpha" })).toBeInTheDocument();
      expect(screen.getByRole("option", { name: "beta" })).toBeInTheDocument();
      await waitFor(() => expect(wikiScopes).toHaveBeenCalledWith(null));
    });

    it("reads the scopes and pages again as the chosen workspace", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes, project: null, warnings: [] }));
      const wikiList = vi.fn(async () => listing());
      renderWithStore(<WikiList />, testStore({ api: fakeApi({ wikiScopes, wikiList }), state: state() }));
      fireEvent.change(await screen.findByRole("combobox", { name: "Workspace" }), { target: { value: "ws-b" } });
      await waitFor(() => expect(wikiScopes).toHaveBeenCalledWith("ws-b"));
      await waitFor(() => expect(wikiList).toHaveBeenCalledWith("repo:github.com/acme/app", null, null, "ws-b"));
    });

    it("goes back to no workspace", async () => {
      const wikiScopes = vi.fn(async () => ({ scopes, project: null, warnings: [] }));
      renderWithStore(<WikiList />, testStore({ api: fakeApi({ wikiScopes, wikiList: vi.fn(async () => listing()) }), state: state() }));
      const picker = await screen.findByRole("combobox", { name: "Workspace" });
      fireEvent.change(picker, { target: { value: "ws-a" } });
      await waitFor(() => expect(wikiScopes).toHaveBeenLastCalledWith("ws-a"));
      fireEvent.change(picker, { target: { value: "" } });
      await waitFor(() => expect(wikiScopes).toHaveBeenLastCalledWith(null));
    });
  });
});
