import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { WikiPage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { MovePageDialog } from "./MovePageDialog";

const page: WikiPage = {
  id: "wp-3f9a0c1d2e4b",
  scope: "project:infra",
  path: "runbooks/deploy",
  ref: "@wiki:project:infra/runbooks/deploy",
  title: "Deploy runbook",
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "sha256:one",
  stale: false,
  id_provisional: false,
  aliases: [],
  frontmatter: null,
  created_at: "2026-11-01T09:00:00Z",
  size: 40,
  body: "Build.",
};

const moved = {
  page: { ...page, path: "ops/deploy" },
  old_path: page.path,
  rewritten: [],
  warnings: [],
};

describe("MovePageDialog", () => {
  it("rejects a path that breaks the path rules before sending", async () => {
    const api = fakeApi({ wikiMove: vi.fn(async () => moved) });
    renderWithStore(<MovePageDialog page={page} onClose={() => undefined} />, testStore({ api }));
    const path = screen.getByRole("textbox", { name: "New path" });
    await userEvent.clear(path);
    await userEvent.type(path, "Ops/Deploy");
    expect(screen.getByText("Lower-case names separated by slashes, with no .md suffix.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Move" }));
    expect(api.wikiMove).not.toHaveBeenCalled();
  });

  it("does not move a page to the path it already has, and says so", async () => {
    const api = fakeApi({ wikiMove: vi.fn(async () => moved) });
    renderWithStore(<MovePageDialog page={page} onClose={() => undefined} />, testStore({ api }));
    expect(screen.getByText("Enter a different path to move the page.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Move" }));
    expect(api.wikiMove).not.toHaveBeenCalled();
  });

  it("shows the server's refusal in the panel and keeps the new path", async () => {
    const api = fakeApi({ wikiMove: vi.fn(async () => Promise.reject({ code: "wiki_conflict", message: "A page already exists at ops/deploy." })) });
    const onClose = vi.fn();
    renderWithStore(<MovePageDialog page={page} onClose={onClose} />, testStore({ api }));
    const path = screen.getByRole("textbox", { name: "New path" });
    await userEvent.clear(path);
    await userEvent.type(path, "ops/deploy");
    await userEvent.click(screen.getByRole("button", { name: "Move" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("A page already exists at ops/deploy.");
    expect(onClose).not.toHaveBeenCalled();
    expect(path).toHaveValue("ops/deploy");
  });

  it("moves the page to the new path and rewrites links by default", async () => {
    const api = fakeApi({ wikiMove: vi.fn(async () => moved), wikiShow: vi.fn(async () => Promise.reject({ code: "wiki_unknown", message: "no" })) });
    const onClose = vi.fn();
    renderWithStore(<MovePageDialog page={page} onClose={onClose} />, testStore({ api }));
    const path = screen.getByRole("textbox", { name: "New path" });
    await userEvent.clear(path);
    await userEvent.type(path, "ops/deploy");
    await userEvent.click(screen.getByRole("button", { name: "Move" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(api.wikiMove).toHaveBeenCalledWith(page.id, "ops/deploy", page.etag, true, null);
  });

  it("sends no rewrite when the box is cleared", async () => {
    const api = fakeApi({ wikiMove: vi.fn(async () => moved), wikiShow: vi.fn(async () => Promise.reject({ code: "wiki_unknown", message: "no" })) });
    renderWithStore(<MovePageDialog page={page} onClose={() => undefined} />, testStore({ api }));
    await userEvent.click(screen.getByRole("checkbox", { name: "Rewrite links to the old path" }));
    const path = screen.getByRole("textbox", { name: "New path" });
    await userEvent.clear(path);
    await userEvent.type(path, "ops/deploy");
    await userEvent.click(screen.getByRole("button", { name: "Move" }));
    await waitFor(() => expect(api.wikiMove).toHaveBeenCalled());
    expect(api.wikiMove).toHaveBeenCalledWith(page.id, "ops/deploy", page.etag, false, null);
  });
});
