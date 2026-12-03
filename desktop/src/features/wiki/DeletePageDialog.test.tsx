import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { WikiPage, WikiRemoveResult } from "../../api";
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

  it("shows the confirm as busy and ignores a second click while the removal is pending", async () => {
    const settle: Array<() => void> = [];
    const api = fakeApi({
      wikiRemove: vi.fn(
        () =>
          new Promise<WikiRemoveResult>((resolve) => {
            settle.push(() => resolve({ removed: { ...page }, trash: "/c/trash/x", warnings: [] }));
          }),
      ),
    });
    const onClose = vi.fn();
    renderWithStore(<DeletePageDialog page={page} onClose={onClose} />, testStore({ api }));
    const confirm = screen.getByRole("button", { name: "Delete page" });
    await userEvent.click(confirm);
    await waitFor(() => expect(api.wikiRemove).toHaveBeenCalledTimes(1));
    expect(confirm).toBeDisabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    // A disabled button takes no clicks: fireEvent reaches it even though userEvent refuses a pointer-events: none element.
    fireEvent.click(confirm);
    expect(api.wikiRemove).toHaveBeenCalledTimes(1);
    expect(onClose).not.toHaveBeenCalled();
    settle[0]?.();
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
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
