import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { WikiPage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiRef } from "./WikiRef";

const page: WikiPage = {
  id: "wp-3f9a0c1d2e4b",
  scope: "local",
  path: "notes",
  ref: "@wiki:local/notes",
  title: "Notes",
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
  id_provisional: false,
  aliases: [],
  frontmatter: null,
  created_at: "2026-11-01T09:00:00Z",
  size: 4,
  body: "Notes",
};

describe("WikiRef", () => {
  it("shows the reference as the text said it", () => {
    renderWithStore(<WikiRef reference="@wiki:local/notes" />, testStore());
    expect(screen.getByRole("button", { name: "@wiki:local/notes" })).toBeInTheDocument();
  });

  it("opens the page the reference names", async () => {
    const api = fakeApi({
      wikiShow: vi.fn(async () => ({ page, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
      wikiLinks: vi.fn(async () => ({ page: { ...page }, outgoing: [], backlinks: [], warnings: [] })),
    });
    const store = testStore({ api });
    renderWithStore(<WikiRef reference="@wiki:local/notes" />, store);
    fireEvent.click(screen.getByRole("button", { name: "@wiki:local/notes" }));
    await waitFor(() => expect(store.getState().wiki.selected).toBe(page.id));
    expect(api.wikiShow).toHaveBeenCalledWith("@wiki:local/notes", null);
    expect(store.getState().ui.section).toBe("wiki");
  });
});
