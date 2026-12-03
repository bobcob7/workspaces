import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { WikiPage } from "../../api";
import { testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiPageView } from "./WikiPageView";

const page = (overrides: Partial<WikiPage> = {}): WikiPage => ({
  id: "wp-3f9a0c1d2e4b",
  scope: "project:infra",
  path: "runbooks/deploy",
  ref: "@wiki:project:infra/runbooks/deploy",
  title: "Deploy runbook",
  tags: ["ops", "deploy"],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
  id_provisional: false,
  aliases: [],
  frontmatter: null,
  created_at: "2026-11-01T09:00:00Z",
  size: 40,
  body: "Build, push, roll.",
  ...overrides,
});

describe("WikiPageView", () => {
  it("shows the title, scope, path and tags of the page", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, testStore());
    expect(screen.getByRole("heading", { name: "Deploy runbook" })).toBeInTheDocument();
    expect(screen.getByText("project:infra")).toBeInTheDocument();
    expect(screen.getByText("runbooks/deploy")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Tags" })).toHaveTextContent("ops");
    expect(screen.getByRole("list", { name: "Tags" })).toHaveTextContent("deploy");
  });

  it("shows when the page was updated", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, testStore());
    expect(screen.getByText(/^Updated /)).toBeInTheDocument();
  });

  it("marks a stale page", () => {
    renderWithStore(<WikiPageView page={page({ stale: true })} outgoing={[]} backlinks={[]} />, testStore());
    expect(screen.getByText("stale")).toBeInTheDocument();
  });

  it("does not mark a fresh page as stale", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, testStore());
    expect(screen.queryByText("stale")).toBeNull();
  });

  it("shows the body as Markdown", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, testStore());
    expect(screen.getByText("Build, push, roll.")).toBeInTheDocument();
  });

  it("switches to edit mode when Edit is pressed", () => {
    const store = testStore();
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, store);
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(store.getState().wiki.mode).toBe("edit");
  });

  it("opens the move panel under the header when Move… is chosen", async () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, testStore());
    expect(screen.queryByRole("form", { name: "Move page" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "More actions" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Move…" }));
    expect(screen.getByRole("form", { name: "Move page" })).toBeInTheDocument();
  });

  it("opens the delete confirmation when Delete… is chosen", async () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, testStore());
    expect(screen.queryByRole("dialog", { name: "Delete page Deploy runbook?" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "More actions" }));
    fireEvent.click(await screen.findByRole("menuitem", { name: "Delete…" }));
    expect(screen.getByRole("dialog", { name: "Delete page Deploy runbook?" })).toBeInTheDocument();
  });

  it("lists the pages that link to this one", () => {
    const backlink = { page: { ...page(), id: "wp-9", title: "Release" }, kind: "wikilink", text: "[[Deploy runbook]]", line: 4 };
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[backlink]} />, testStore());
    expect(screen.getByRole("region", { name: "Backlinks" })).toHaveTextContent("Release");
  });

  it("opens the graph centred on this page when Graph is pressed", () => {
    const store = testStore();
    renderWithStore(<WikiPageView page={page()} outgoing={[]} backlinks={[]} />, store);
    fireEvent.click(screen.getByRole("button", { name: "Graph" }));
    expect(store.getState().wiki).toMatchObject({ mode: "graph", graphRoot: "wp-3f9a0c1d2e4b" });
  });
});
