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
    renderWithStore(<WikiPageView page={page()} outgoing={[]} />, testStore());
    expect(screen.getByRole("heading", { name: "Deploy runbook" })).toBeInTheDocument();
    expect(screen.getByText("project:infra")).toBeInTheDocument();
    expect(screen.getByText("runbooks/deploy")).toBeInTheDocument();
    expect(screen.getByRole("list", { name: "Tags" })).toHaveTextContent("ops");
    expect(screen.getByRole("list", { name: "Tags" })).toHaveTextContent("deploy");
  });

  it("shows when the page was updated", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} />, testStore());
    expect(screen.getByText(/^Updated /)).toBeInTheDocument();
  });

  it("marks a stale page", () => {
    renderWithStore(<WikiPageView page={page({ stale: true })} outgoing={[]} />, testStore());
    expect(screen.getByText("stale")).toBeInTheDocument();
  });

  it("does not mark a fresh page as stale", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} />, testStore());
    expect(screen.queryByText("stale")).toBeNull();
  });

  it("shows the body as Markdown", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} />, testStore());
    expect(screen.getByText("Build, push, roll.")).toBeInTheDocument();
  });

  it("switches to edit mode when Edit is pressed", () => {
    const store = testStore();
    renderWithStore(<WikiPageView page={page()} outgoing={[]} />, store);
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(store.getState().wiki.mode).toBe("edit");
  });

  it("opens the move dialog when Move is pressed", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} />, testStore());
    expect(screen.queryByRole("dialog", { name: "Move page" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Move" }));
    expect(screen.getByRole("dialog", { name: "Move page" })).toBeInTheDocument();
  });

  it("opens the delete dialog when Delete is pressed", () => {
    renderWithStore(<WikiPageView page={page()} outgoing={[]} />, testStore());
    expect(screen.queryByRole("dialog", { name: "Delete page?" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(screen.getByRole("dialog", { name: "Delete page?" })).toBeInTheDocument();
  });
});
