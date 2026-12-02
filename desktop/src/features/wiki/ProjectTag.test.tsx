import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ProjectTag, sourceText } from "./ProjectTag";
import styles from "./ProjectTag.module.css";

const scopesWith = (project: { name: string; source: string; from: string | null } | null) =>
  vi.fn(async () => ({ scopes: [], project, warnings: [] }));

const projects = () =>
  vi.fn(async () => ({
    projects: [
      { name: "infra", description: "", created_at: "2026-11-01T09:00:00Z", pages: 4, workspaces: [] },
      { name: "docs", description: "", created_at: "2026-11-10T09:00:00Z", pages: 0, workspaces: [] },
    ],
    workspaces: [],
    warnings: [],
  }));

/** Opens the inline project editor on the chip. */
const openEditor = async (): Promise<void> => {
  fireEvent.click(await screen.findByRole("button", { name: "Edit project" }));
  await screen.findByRole("textbox", { name: "Project name" });
};

describe("sourceText", () => {
  it("names the parent an inherited project came from", () => {
    expect(sourceText({ name: "infra", source: "inherited", from: "orch" })).toBe("inherited from orch");
  });

  it("says a project set here as set", () => {
    expect(sourceText({ name: "infra", source: "set", from: null })).toBe("set");
  });
});

describe("ProjectTag", () => {
  it("shows the effective project and where it came from", async () => {
    const api = fakeApi({ wikiScopes: scopesWith({ name: "infra", source: "inherited", from: "orch" }) });
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    expect(await screen.findByText("Project: infra (inherited from orch)")).toBeInTheDocument();
    expect(api.wikiScopes).toHaveBeenCalledWith("wiki-t20-impl");
  });

  it("says a workspace with no project has none", async () => {
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api: fakeApi({ wikiScopes: scopesWith(null) }) }));
    expect(await screen.findByText("No project")).toBeInTheDocument();
  });

  it("edits the project inline on the chip, not in a dialog", async () => {
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api: fakeApi({ wikiProjects: projects() }) }));
    await openEditor();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("textbox", { name: "Project name" })).toHaveFocus();
  });

  it("offers the known project names as one-tap choices", async () => {
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api: fakeApi({ wikiProjects: projects() }) }));
    await openEditor();
    const names = screen.getByRole("list", { name: "Known project names" });
    expect(within(names).getByRole("button", { name: "Use infra" })).toBeInTheDocument();
    expect(within(names).getByRole("button", { name: "Use docs" })).toBeInTheDocument();
  });

  it("keeps the project name field in the class that sizes it for touch", async () => {
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api: fakeApi({ wikiProjects: projects() }) }));
    await openEditor();
    expect(screen.getByRole("textbox", { name: "Project name" }).closest(`.${styles.projectName ?? ""}`)).not.toBeNull();
  });

  it("sets the typed project on Enter", async () => {
    const api = fakeApi();
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openEditor();
    await userEvent.type(screen.getByRole("textbox", { name: "Project name" }), "docs{Enter}");
    await waitFor(() => expect(api.wikiProjectSet).toHaveBeenCalledWith("wiki-t20-impl", "docs", "set"));
  });

  it("says why an empty project name cannot be set", async () => {
    const api = fakeApi();
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openEditor();
    await userEvent.type(screen.getByRole("textbox", { name: "Project name" }), "{Enter}");
    expect(await screen.findByText("Enter a project name, or use Clear.")).toBeInTheDocument();
    expect(api.wikiProjectSet).not.toHaveBeenCalled();
  });

  it("sets a known project name from its choice", async () => {
    const api = fakeApi({ wikiProjects: projects() });
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openEditor();
    fireEvent.click(screen.getByRole("button", { name: "Use infra" }));
    await waitFor(() => expect(api.wikiProjectSet).toHaveBeenCalledWith("wiki-t20-impl", "infra", "set"));
  });

  it("clears the project to none", async () => {
    const api = fakeApi();
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openEditor();
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    await waitFor(() => expect(api.wikiProjectSet).toHaveBeenCalledWith("wiki-t20-impl", null, "clear"));
  });

  it("inherits the parent's project again", async () => {
    const api = fakeApi();
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openEditor();
    fireEvent.click(screen.getByRole("button", { name: "Inherit" }));
    await waitFor(() => expect(api.wikiProjectSet).toHaveBeenCalledWith("wiki-t20-impl", null, "unset"));
  });

  it("shows why a set failed and keeps the editor open", async () => {
    const api = fakeApi({ wikiProjectSet: vi.fn(async () => Promise.reject({ code: "wiki_invalid", message: "bad project name" })) });
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openEditor();
    await userEvent.type(screen.getByRole("textbox", { name: "Project name" }), "Bad Name{Enter}");
    expect(await screen.findByText("bad project name")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Project name" })).toBeInTheDocument();
  });

  it("shows why Clear failed, under the chip", async () => {
    const api = fakeApi({ wikiProjectSet: vi.fn(async () => Promise.reject({ code: "wiki_invalid", message: "global is offline" })) });
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openEditor();
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("global is offline");
  });
});
