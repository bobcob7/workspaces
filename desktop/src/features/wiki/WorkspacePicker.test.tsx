import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { entry, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WorkspacePicker } from "./WorkspacePicker";
import { wikiWorkspaceChosen } from "./wikiSlice";

describe("WorkspacePicker", () => {
  it("lists None and each live workspace, and chooses one", () => {
    const repo = { id: "r", path: "/w/alpha", ref: null, refKind: null };
    const base = testStore().getState();
    const store = testStore({ state: { agents: { ...base.agents, entries: [entry({ key: "a", name: "alpha", workspaceId: "ws-a", repos: [repo] })] } } });
    renderWithStore(<WorkspacePicker />, store);
    expect(screen.getByRole("option", { name: "None (no repo scopes)" })).toBeInTheDocument();
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "ws-a" } });
    expect(store.getState().wiki.workspace).toBe("ws-a");
    expect(screen.getAllByRole("option")).toHaveLength(2);
  });

  it("keeps a chosen workspace that is no longer live as its own option", () => {
    const store = testStore();
    store.dispatch(wikiWorkspaceChosen("gone-ws"));
    renderWithStore(<WorkspacePicker />, store);
    expect(screen.getByRole("option", { name: "gone-ws" })).toBeInTheDocument();
    expect(screen.getByRole("combobox")).toHaveValue("gone-ws");
  });

  it("maps choosing None back to no workspace", () => {
    const store = testStore();
    store.dispatch(wikiWorkspaceChosen("gone-ws"));
    renderWithStore(<WorkspacePicker />, store);
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "" } });
    expect(store.getState().wiki.workspace).toBeNull();
  });

  it("does not add a stale option when no workspace is chosen", () => {
    renderWithStore(<WorkspacePicker />, testStore());
    expect(screen.getAllByRole("option").filter((o) => (o as HTMLOptionElement).value === "")).toHaveLength(1);
  });
});
