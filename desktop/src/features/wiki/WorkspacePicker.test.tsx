import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { entry, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WorkspacePicker } from "./WorkspacePicker";
import { wikiWorkspaceChosen } from "./wikiSlice";

/** Opens the MUI select; its options are listed only while it is open. */
const open = (): void => {
  fireEvent.mouseDown(screen.getByRole("combobox", { name: "Workspace" }));
};

const alpha = { id: "r", path: "/w/alpha", ref: null, refKind: null };

describe("WorkspacePicker", () => {
  it("lists None and each live workspace, and chooses one", () => {
    const base = testStore().getState();
    const store = testStore({ state: { agents: { ...base.agents, entries: [entry({ key: "a", name: "alpha", workspaceId: "ws-a", repos: [alpha] })] } } });
    renderWithStore(<WorkspacePicker />, store);
    open();
    expect(screen.getByRole("option", { name: "None (no repo scopes)" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("option", { name: "alpha" }));
    expect(store.getState().wiki.workspace).toBe("ws-a");
    open();
    expect(screen.getAllByRole("option")).toHaveLength(2);
  });

  it("is a labelled MUI select, not a native select", () => {
    renderWithStore(<WorkspacePicker />, testStore());
    const picker = screen.getByRole("combobox", { name: "Workspace" });
    expect(picker.tagName).not.toBe("SELECT");
  });

  it("keeps a chosen workspace that is no longer live as its own option", () => {
    const store = testStore();
    store.dispatch(wikiWorkspaceChosen("gone-ws"));
    renderWithStore(<WorkspacePicker />, store);
    expect(screen.getByRole("combobox", { name: "Workspace" })).toHaveTextContent("gone-ws");
    open();
    expect(screen.getByRole("option", { name: "gone-ws" })).toBeInTheDocument();
  });

  it("maps choosing None back to no workspace", () => {
    const store = testStore();
    store.dispatch(wikiWorkspaceChosen("gone-ws"));
    renderWithStore(<WorkspacePicker />, store);
    open();
    fireEvent.click(screen.getByRole("option", { name: "None (no repo scopes)" }));
    expect(store.getState().wiki.workspace).toBeNull();
  });

  it("does not add a stale option when no workspace is chosen", () => {
    renderWithStore(<WorkspacePicker />, testStore());
    open();
    expect(screen.getAllByRole("option")).toHaveLength(1);
  });
});
