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

const openDialog = async (): Promise<void> => {
  fireEvent.click(await screen.findByRole("button", { name: "Edit project" }));
  await screen.findByRole("dialog", { name: "Wiki project" });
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

  it("lists the project names for the autocomplete", async () => {
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api: fakeApi({ wikiProjects: projects() }) }));
    await openDialog();
    await userEvent.click(screen.getByRole("combobox", { name: "Project name" }));
    const listbox = await screen.findByRole("listbox");
    expect(within(listbox).getByRole("option", { name: "infra" })).toBeInTheDocument();
    expect(within(listbox).getByRole("option", { name: "docs" })).toBeInTheDocument();
  });

  it("gives the project name field the class that sizes it for touch", async () => {
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api: fakeApi({ wikiProjects: projects() }) }));
    await openDialog();
    expect(screen.getByRole("combobox", { name: "Project name" }).closest(".MuiFormControl-root")).toHaveClass(styles.projectName ?? "");
  });

  it("sets the typed project", async () => {
    const api = fakeApi();
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openDialog();
    await userEvent.type(screen.getByRole("combobox", { name: "Project name" }), "docs");
    fireEvent.click(screen.getByRole("button", { name: "Set" }));
    await waitFor(() => expect(api.wikiProjectSet).toHaveBeenCalledWith("wiki-t20-impl", "docs", "set"));
  });

  it("clears the project to none", async () => {
    const api = fakeApi();
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openDialog();
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    await waitFor(() => expect(api.wikiProjectSet).toHaveBeenCalledWith("wiki-t20-impl", null, "clear"));
  });

  it("inherits the parent's project again", async () => {
    const api = fakeApi();
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openDialog();
    fireEvent.click(screen.getByRole("button", { name: "Inherit" }));
    await waitFor(() => expect(api.wikiProjectSet).toHaveBeenCalledWith("wiki-t20-impl", null, "unset"));
  });

  it("shows why a change failed and keeps the dialog open", async () => {
    const api = fakeApi({ wikiProjectSet: vi.fn(async () => Promise.reject({ code: "wiki_invalid", message: "bad project name" })) });
    renderWithStore(<ProjectTag workspaceId="wiki-t20-impl" />, testStore({ api }));
    await openDialog();
    await userEvent.type(screen.getByRole("combobox", { name: "Project name" }), "Bad Name");
    fireEvent.click(screen.getByRole("button", { name: "Set" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("bad project name");
    expect(screen.getByRole("dialog", { name: "Wiki project" })).toBeInTheDocument();
  });
});
