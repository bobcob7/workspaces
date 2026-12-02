import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { WikiPage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { DeletePageDialog } from "./DeletePageDialog";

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

describe("DeletePageDialog", () => {
  it("names the page before anything is removed", () => {
    const api = fakeApi({ wikiRemove: vi.fn() });
    renderWithStore(<DeletePageDialog page={page} onClose={() => undefined} />, testStore({ api }));
    expect(screen.getByRole("heading", { name: "Delete page Deploy runbook?" })).toBeInTheDocument();
    expect(screen.getByText(/will be removed/)).toBeInTheDocument();
    expect(api.wikiRemove).not.toHaveBeenCalled();
  });

  it("removes the page with its etag once confirmed", async () => {
    const api = fakeApi({
      wikiRemove: vi.fn(async () => ({ removed: { ...page }, trash: "/c/trash/x", warnings: [] })),
    });
    const onClose = vi.fn();
    renderWithStore(<DeletePageDialog page={page} onClose={onClose} />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Delete page" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(api.wikiRemove).toHaveBeenCalledWith(page.id, page.etag, null);
  });

  it("keeps the dialog open and shows why when the removal fails", async () => {
    const api = fakeApi({ wikiRemove: vi.fn(async () => Promise.reject({ code: "wiki_conflict", message: "global is offline", details: {} })) });
    const onClose = vi.fn();
    renderWithStore(<DeletePageDialog page={page} onClose={onClose} />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Delete page" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("global is offline");
    expect(onClose).not.toHaveBeenCalled();
  });
});
