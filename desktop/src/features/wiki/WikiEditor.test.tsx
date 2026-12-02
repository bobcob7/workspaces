import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { WikiPage, WikiPutResult, WikiScopeStatus } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WikiEditor } from "./WikiEditor";
import { sectionChosen } from "../ui/uiSlice";
import { loadScopes, openPage, wikiModeChosen } from "./wikiSlice";

const page: WikiPage = {
  id: "wp-3f9a0c1d2e4b",
  scope: "project:infra",
  path: "runbooks/deploy",
  ref: "@wiki:project:infra/runbooks/deploy",
  title: "Deploy runbook",
  tags: ["ops"],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "sha256:one",
  stale: false,
  id_provisional: false,
  aliases: [],
  frontmatter: null,
  created_at: "2026-11-01T09:00:00Z",
  size: 40,
  body: "Build, push, roll.",
};

const saved = (overrides: Partial<WikiPutResult["page"]> = {}): WikiPutResult => ({
  page: { ...page, etag: "sha256:two", ...overrides },
  created: false,
  links: { outgoing: 0, broken: [], unresolved: [] },
  warnings: [],
});

const scopeStatus = (name: string, writable: boolean): WikiScopeStatus => ({
  scope: name,
  kind: "local",
  status: "ok",
  reason: null,
  writable,
  pages: 1,
  dir: null,
  cached_at: null,
});

const editorStore = (overrides: Parameters<typeof fakeApi>[0] = {}) => {
  const api = fakeApi({
    wikiPut: vi.fn(async () => saved()),
    wikiShow: vi.fn(async () => ({ page, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
    wikiLinks: vi.fn(async () => ({ page, outgoing: [], backlinks: [], warnings: [] })),
    ...overrides,
  });
  const store = testStore({ api });
  store.dispatch(loadScopes.fulfilled({ workspace: null, scopes: [scopeStatus("local", true), scopeStatus("global", false)], warnings: [] }, "req", undefined));
  return { api, store };
};

const setPhoneWidth = (matches: boolean): (() => void) => {
  const original = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
  return () => {
    window.matchMedia = original;
  };
};

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("WikiEditor", () => {
  it("prefills the path of a new page from its title", async () => {
    const { store } = editorStore();
    renderWithStore(<WikiEditor page={null} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Title" }), "Deploy runbook");
    expect(screen.getByRole("textbox", { name: "Path" })).toHaveValue("deploy-runbook");
  });

  it("keeps a path the writer typed when the title changes", async () => {
    const { store } = editorStore();
    renderWithStore(<WikiEditor page={null} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Path" }), "ops/deploy");
    await userEvent.type(screen.getByRole("textbox", { name: "Title" }), "Deploy");
    expect(screen.getByRole("textbox", { name: "Path" })).toHaveValue("ops/deploy");
  });

  it("offers only writable scopes for a new page", () => {
    const { store } = editorStore();
    renderWithStore(<WikiEditor page={null} />, store);
    fireEvent.mouseDown(screen.getByRole("combobox", { name: "Scope" }));
    expect(screen.getByRole("option", { name: "local" })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "global" })).toBeNull();
  });

  it("updates the preview after the debounce", () => {
    vi.useFakeTimers();
    const { store } = editorStore();
    renderWithStore(<WikiEditor page={page} />, store);
    fireEvent.change(screen.getByRole("textbox", { name: "Body" }), { target: { value: "# Changed" } });
    act(() => vi.advanceTimersByTime(299));
    expect(screen.queryByRole("heading", { name: "Changed" })).toBeNull();
    act(() => vi.advanceTimersByTime(1));
    expect(screen.getByRole("heading", { name: "Changed" })).toBeInTheDocument();
  });

  it("saves an existing page with the etag it was opened at", async () => {
    const { api, store } = editorStore();
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), " Done.");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.wikiPut).toHaveBeenCalledTimes(1));
    expect(api.wikiPut).toHaveBeenCalledWith(expect.objectContaining({ id: page.id, path: page.path, baseEtag: "sha256:one", createOnly: false }), null);
  });

  it("shows Saving while the save is pending, then Saved once it lands", async () => {
    const settle: Array<() => void> = [];
    const { api, store } = editorStore({
      wikiPut: vi.fn(
        () =>
          new Promise<WikiPutResult>((resolve) => {
            settle.push(() => resolve(saved()));
          }),
      ),
    });
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Saving…")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    settle[0]?.();
    expect(await screen.findByText("Saved")).toBeInTheDocument();
    expect(screen.queryByText("Saving…")).not.toBeInTheDocument();
    expect(api.wikiPut).toHaveBeenCalledTimes(1);
  });

  it("shows why a refused save failed, and Retry saves again", async () => {
    const { api, store } = editorStore({
      wikiPut: vi
        .fn()
        .mockRejectedValueOnce({ code: "wiki_io", message: "Disk is full", details: {} })
        .mockResolvedValueOnce(saved()),
    });
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Disk is full")).toBeInTheDocument();
    expect(screen.getByText(/Couldn't save\./)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Saved")).toBeInTheDocument();
    expect(screen.queryByText("Disk is full")).not.toBeInTheDocument();
    expect(api.wikiPut).toHaveBeenCalledTimes(2);
  });

  it("creates a new page without an etag", async () => {
    const { api, store } = editorStore();
    renderWithStore(<WikiEditor page={null} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Title" }), "Ideas");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.wikiPut).toHaveBeenCalledTimes(1));
    expect(api.wikiPut).toHaveBeenCalledWith(expect.objectContaining({ id: null, path: "ideas", scope: "local", baseEtag: null, createOnly: true }), null);
  });

  it("saves a new page into a scope that loads after the editor opens", async () => {
    const api = fakeApi({ wikiPut: vi.fn(async () => saved()) });
    const store = testStore({ api });
    renderWithStore(<WikiEditor page={null} />, store);
    act(() => {
      store.dispatch(loadScopes.fulfilled({ workspace: null, scopes: [scopeStatus("local", true)], warnings: [] }, "req", undefined));
    });
    await userEvent.type(screen.getByRole("textbox", { name: "Title" }), "Ideas");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.wikiPut).toHaveBeenCalledTimes(1));
    expect(api.wikiPut).toHaveBeenCalledWith(expect.objectContaining({ scope: "local" }), null);
  });

  it("does not treat a new page as edited when its scopes load after it opens", async () => {
    const store = testStore({ api: fakeApi() });
    renderWithStore(<WikiEditor page={null} />, store);
    act(() => {
      store.dispatch(loadScopes.fulfilled({ workspace: null, scopes: [scopeStatus("local", true)], warnings: [] }, "req", undefined));
    });
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull();
    expect(store.getState().wiki.mode).toBe("read");
  });

  it("refuses a new page until a scope is known", async () => {
    const store = testStore({ api: fakeApi() });
    renderWithStore(<WikiEditor page={null} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Title" }), "Ideas");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByText("Choose a scope for the page.")).toBeInTheDocument();
  });

  it("does not treat a saved page as edited", async () => {
    const { api, store } = editorStore();
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), " Done.");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.wikiPut).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(store.getState().wiki.selected).toBe(page.id));
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull();
  });

  it("disables Save while the title is empty", async () => {
    const { store } = editorStore();
    renderWithStore(<WikiEditor page={null} />, store);
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("refuses a new page whose path breaks the rules", async () => {
    const { api, store } = editorStore();
    renderWithStore(<WikiEditor page={null} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Title" }), "Ideas");
    fireEvent.change(screen.getByRole("textbox", { name: "Path" }), { target: { value: "Bad/Path" } });
    expect(screen.getByText("The path is lower-case names separated by slashes, with no .md suffix.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(api.wikiPut).not.toHaveBeenCalled();
  });

  it("refuses more tags than a page may carry", () => {
    const { api, store } = editorStore();
    renderWithStore(<WikiEditor page={page} />, store);
    const tags = Array.from({ length: 33 }, (_, index) => `t${index}`).join(", ");
    fireEvent.change(screen.getByRole("textbox", { name: "Tags" }), { target: { value: tags } });
    expect(screen.getByText("A page has at most 32 tags.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(api.wikiPut).not.toHaveBeenCalled();
  });

  it("refuses a tag with a space in it", () => {
    const { store } = editorStore();
    renderWithStore(<WikiEditor page={page} />, store);
    fireEvent.change(screen.getByRole("textbox", { name: "Tags" }), { target: { value: "ops, Bad Tag" } });
    expect(screen.getByText("Tags are lower-case letters, digits, dashes, underscores and slashes.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("opens the conflict dialog when the save is refused as changed", async () => {
    const { store } = editorStore({
      wikiPut: vi.fn(async () => Promise.reject({ code: "wiki_conflict", message: "Changed since you opened it", details: {} })),
    });
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("dialog", { name: "Changed since you opened it" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reload" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Overwrite" })).toBeInTheDocument();
  });

  it("overwrites a changed page by saving without its etag", async () => {
    const { api, store } = editorStore({
      wikiPut: vi
        .fn()
        .mockRejectedValueOnce({ code: "wiki_conflict", message: "Changed since you opened it", details: {} })
        .mockResolvedValueOnce(saved()),
    });
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await userEvent.click(await screen.findByRole("button", { name: "Overwrite" }));
    await waitFor(() => expect(api.wikiPut).toHaveBeenCalledTimes(2));
    expect(api.wikiPut).toHaveBeenLastCalledWith(expect.objectContaining({ baseEtag: null }), null);
  });

  it("reloads the server copy of a changed page", async () => {
    const serverCopy = { ...page, title: "Deploy runbook v2", etag: "sha256:three" };
    const { store } = editorStore({
      wikiPut: vi.fn(async () => Promise.reject({ code: "wiki_conflict", message: "Changed since you opened it", details: {} })),
      wikiShow: vi.fn(async () => ({ page: serverCopy, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
      wikiLinks: vi.fn(async () => ({ page: serverCopy, outgoing: [], backlinks: [], warnings: [] })),
    });
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await userEvent.click(await screen.findByRole("button", { name: "Reload" }));
    expect(await screen.findByRole("textbox", { name: "Title" })).toHaveValue("Deploy runbook v2");
  });

  it("does not ask before leaving once the server copy has been reloaded", async () => {
    const serverCopy = { ...page, title: "Deploy runbook v2", etag: "sha256:three" };
    const { store } = editorStore({
      wikiPut: vi.fn(async () => Promise.reject({ code: "wiki_conflict", message: "Changed since you opened it", details: {} })),
      wikiShow: vi.fn(async () => ({ page: serverCopy, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
      wikiLinks: vi.fn(async () => ({ page: serverCopy, outgoing: [], backlinks: [], warnings: [] })),
    });
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await userEvent.click(await screen.findByRole("button", { name: "Reload" }));
    expect(await screen.findByRole("textbox", { name: "Title" })).toHaveValue("Deploy runbook v2");
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull();
    expect(store.getState().wiki.mode).toBe("read");
  });

  it("shows the scope a new page is saved into when the scope is only the loaded default", () => {
    const { store } = editorStore();
    renderWithStore(<WikiEditor page={null} />, store);
    expect(screen.getByRole("combobox", { name: "Scope" })).toHaveTextContent("local");
  });

  it("asks with a Discard changes dialog before leaving, and stays when kept", async () => {
    const { store } = editorStore();
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), "!");
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    const dialog = await screen.findByRole("dialog", { name: "Discard changes?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Keep editing" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull());
    expect(screen.getByRole("textbox", { name: "Body" })).toHaveValue("Build, push, roll.!");
    expect(store.getState().wiki.mode).toBe("edit");
  });

  it("leaves the editor when the discard is confirmed", async () => {
    const { store } = editorStore();
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), "!");
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await userEvent.click(await screen.findByRole("button", { name: "Discard" }));
    await waitFor(() => expect(store.getState().wiki.mode).toBe("read"));
  });

  it("holds a section change while the draft is dirty, and Keep editing stays on the wiki", async () => {
    const { store } = editorStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), "!");
    act(() => {
      store.dispatch(sectionChosen("agents"));
    });
    const dialog = await screen.findByRole("dialog", { name: "Discard changes?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Keep editing" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull());
    expect(store.getState().ui.section).toBe("wiki");
    expect(screen.getByRole("textbox", { name: "Body" })).toHaveValue("Build, push, roll.!");
  });

  it("changes the section when the held section change is discarded", async () => {
    const { store } = editorStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), "!");
    act(() => {
      store.dispatch(sectionChosen("agents"));
    });
    const dialog = await screen.findByRole("dialog", { name: "Discard changes?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Discard" }));
    await waitFor(() => expect(store.getState().ui.section).toBe("agents"));
    expect(store.getState().wiki.editorDirty).toBe(false);
  });

  it("holds a mode change from the top bar while the draft is dirty", async () => {
    const { store } = editorStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), "!");
    act(() => {
      store.dispatch(wikiModeChosen("graph"));
    });
    const dialog = await screen.findByRole("dialog", { name: "Discard changes?" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Discard" }));
    await waitFor(() => expect(store.getState().wiki.mode).toBe("graph"));
  });

  it("does not ask before a section change when the draft is clean, or when the section is already shown", async () => {
    const { store } = editorStore();
    store.dispatch(sectionChosen("wiki"));
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    act(() => {
      store.dispatch(sectionChosen("wiki"));
    });
    expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull();
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), "!");
    act(() => {
      store.dispatch(sectionChosen("wiki"));
    });
    expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull();
    expect(store.getState().wiki.heldNavigation).toBeNull();
  });

  it("leaves without asking when nothing changed", async () => {
    const { store } = editorStore();
    store.dispatch(wikiModeChosen("edit"));
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog", { name: "Discard changes?" })).toBeNull();
    expect(store.getState().wiki.mode).toBe("read");
  });

  it("saves with Mod+Enter from the body", async () => {
    const { api, store } = editorStore();
    renderWithStore(<WikiEditor page={page} />, store);
    fireEvent.change(screen.getByRole("textbox", { name: "Body" }), { target: { value: "Build twice." } });
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Body" }), { key: "Enter", ctrlKey: true });
    await waitFor(() => expect(api.wikiPut).toHaveBeenCalledTimes(1));
    expect(api.wikiPut).toHaveBeenCalledWith(expect.objectContaining({ body: "Build twice." }), null);
  });

  it("does not save on a plain Enter in the body", () => {
    const { api, store } = editorStore();
    renderWithStore(<WikiEditor page={page} />, store);
    fireEvent.change(screen.getByRole("textbox", { name: "Body" }), { target: { value: "Build twice." } });
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Body" }), { key: "Enter" });
    expect(api.wikiPut).not.toHaveBeenCalled();
  });

  it("keeps the draft when the writer chooses Keep editing on a conflict", async () => {
    const { api, store } = editorStore({
      wikiPut: vi.fn(async () => Promise.reject({ code: "wiki_conflict", message: "Changed since you opened it", details: {} })),
    });
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.type(screen.getByRole("textbox", { name: "Body" }), " Kept.");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    const dialog = await screen.findByRole("dialog", { name: "Changed since you opened it" });
    await userEvent.click(within(dialog).getByRole("button", { name: "Keep editing" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Changed since you opened it" })).toBeNull());
    expect(screen.getByRole("textbox", { name: "Body" })).toHaveValue("Build, push, roll. Kept.");
    expect(api.wikiPut).toHaveBeenCalledTimes(1);
  });

  it("does not close the conflict dialog on Escape", async () => {
    const { store } = editorStore({
      wikiPut: vi.fn(async () => Promise.reject({ code: "wiki_conflict", message: "Changed since you opened it", details: {} })),
    });
    renderWithStore(<WikiEditor page={page} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    const dialog = await screen.findByRole("dialog", { name: "Changed since you opened it" });
    await userEvent.keyboard("{Escape}");
    expect(dialog).toBeInTheDocument();
  });

  it("shows both panes at a wide width", () => {
    const { store } = editorStore();
    const restore = setPhoneWidth(false);
    try {
      renderWithStore(<WikiEditor page={page} />, store);
      expect(screen.getByRole("textbox", { name: "Body" })).toBeInTheDocument();
      expect(screen.getByRole("region", { name: "Preview" })).toBeInTheDocument();
    } finally {
      restore();
    }
  });

  it("resolves the saved page's wikilinks in the preview, as the page view does", () => {
    const linked = { ...page, body: "See [[runbooks/deploy|Deploy]] now." };
    const target = { id: page.id, scope: page.scope, path: page.path, ref: page.ref, title: page.title, tags: [], updated_at: page.updated_at, etag: page.etag, stale: false };
    const { store } = editorStore();
    store.dispatch(
      openPage.fulfilled(
        { page: linked, links: { page: target, outgoing: [{ kind: "wikilink", text: "[[runbooks/deploy|Deploy]]", line: 1, fragment: null, status: "ok", reason: null, target }], backlinks: [], warnings: [] }, conversations: [] },
        "req",
        page.id,
      ),
    );
    const restore = setPhoneWidth(false);
    try {
      renderWithStore(<WikiEditor page={linked} />, store);
      const preview = screen.getByRole("region", { name: "Preview" });
      expect(within(preview).getByRole("link", { name: "Deploy" })).toBeInTheDocument();
      expect(preview).not.toHaveTextContent("[[");
    } finally {
      restore();
    }
  });

  it("shows Edit and Preview tabs at phone width, not both panes", async () => {
    const { store } = editorStore();
    const restore = setPhoneWidth(true);
    try {
      renderWithStore(<WikiEditor page={page} />, store);
      expect(screen.getByRole("textbox", { name: "Body" })).toBeInTheDocument();
      expect(screen.queryByRole("region", { name: "Preview" })).toBeNull();
      await userEvent.click(screen.getByRole("tab", { name: "Preview" }));
      expect(screen.queryByRole("textbox", { name: "Body" })).toBeNull();
      expect(screen.getByRole("region", { name: "Preview" })).toBeInTheDocument();
    } finally {
      restore();
    }
  });
});
