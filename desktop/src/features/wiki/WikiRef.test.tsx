import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { WikiPage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiRef } from "./WikiRef";
import { wikiReducer } from "./wikiSlice";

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

/** A store whose wiki has read the page, as the Wiki section does when it lists its scope. */
const storeWithPage = (api = fakeApi()) =>
  testStore({
    api,
    state: { wiki: { ...wikiReducer(undefined, { type: "@@test/init" }), pagesByScope: { local: [page] } } },
  });

describe("WikiRef", () => {
  it("names the chip by the page's title, never by its reference or id", () => {
    renderWithStore(<WikiRef reference="@wiki:local/notes" />, storeWithPage());
    const chip = screen.getByRole("button", { name: "Open wiki page Notes" });
    expect(chip).toBeInTheDocument();
    expect(chip.textContent).not.toMatch(/wp-|@wiki:/);
  });

  it("names a bare-id reference by the same page", () => {
    renderWithStore(<WikiRef reference="@wiki:wp-3f9a0c1d2e4b" />, storeWithPage());
    expect(screen.getByRole("button", { name: "Open wiki page Notes" })).toBeInTheDocument();
  });

  it("names a reference the store doesn't know with a human fallback, not its id", () => {
    renderWithStore(<WikiRef reference="@wiki:wp-deadbeef0000" />, testStore());
    const chip = screen.getByRole("button", { name: "Wiki page not found" });
    expect(chip.textContent).not.toMatch(/wp-|@wiki:/);
    expect(screen.queryByRole("button", { name: /wp-/ })).toBeNull();
  });

  it("opens the page the reference names", async () => {
    const api = fakeApi({
      wikiShow: vi.fn(async () => ({ page, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
      wikiLinks: vi.fn(async () => ({ page: { ...page }, outgoing: [], backlinks: [], warnings: [] })),
    });
    const store = storeWithPage(api);
    renderWithStore(<WikiRef reference="@wiki:local/notes" />, store);
    fireEvent.click(screen.getByRole("button", { name: "Open wiki page Notes" }));
    await waitFor(() => expect(store.getState().wiki.selected).toBe(page.id));
    expect(api.wikiShow).toHaveBeenCalledWith("@wiki:local/notes", null);
    expect(store.getState().ui.section).toBe("wiki");
  });
});
