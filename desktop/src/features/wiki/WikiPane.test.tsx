import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { WikiPage } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { WikiPane } from "./WikiPane";
import { pageSelected, wikiModeChosen } from "./wikiSlice";

/** Makes matchMedia answer the phone query as `phone` (jsdom has no matchMedia; restored after each test). */
const stubPhone = (phone: boolean): void => {
  window.matchMedia = ((query: string) => ({
    matches: phone && query === PHONE_QUERY,
    media: query,
    onchange: null,
    addListener: () => undefined,
    removeListener: () => undefined,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
};

const page: WikiPage = {
  id: "wp-3f9a0c1d2e4b",
  scope: "project:infra",
  path: "runbooks/deploy",
  ref: "@wiki:project:infra/runbooks/deploy",
  title: "Deploy runbook",
  tags: ["ops"],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
  id_provisional: false,
  aliases: [],
  frontmatter: null,
  created_at: "2026-11-01T09:00:00Z",
  size: 40,
  body: "Build, push, roll.",
};

const shownApi = () =>
  fakeApi({
    wikiShow: vi.fn(async () => ({ page, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
    wikiLinks: vi.fn(async () => ({ page: { ...page }, outgoing: [], backlinks: [], warnings: [] })),
  });

describe("WikiPane", () => {
  it("shows the picked page", async () => {
    const store = testStore({ api: shownApi() });
    renderWithStore(<WikiPane />, store);
    store.dispatch(pageSelected(page.id));
    expect(await screen.findByRole("heading", { name: "Deploy runbook" })).toBeInTheDocument();
  });

  it("reads a picked page it has not shown yet", async () => {
    const api = shownApi();
    const store = testStore({ api });
    renderWithStore(<WikiPane />, store);
    store.dispatch(pageSelected(page.id));
    await waitFor(() => expect(api.wikiShow).toHaveBeenCalledWith(page.id, null));
  });

  it("shows the page's warnings as banners", async () => {
    const api = fakeApi({
      wikiShow: vi.fn(async () => ({ page, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [], warnings: [] })),
      wikiLinks: vi.fn(async () => ({ page: { ...page }, outgoing: [], backlinks: [], warnings: ["Backlinks may be stale."] })),
    });
    const store = testStore({ api });
    renderWithStore(<WikiPane />, store);
    store.dispatch(pageSelected(page.id));
    expect(await screen.findByText("Backlinks may be stale.")).toBeInTheDocument();
  });

  it("says why a page did not open", async () => {
    const failure = { code: "wiki_unreachable", message: "global is offline" };
    const api = fakeApi({ wikiShow: vi.fn(async () => Promise.reject(failure)), wikiLinks: vi.fn(async () => Promise.reject(failure)) });
    const store = testStore({ api });
    renderWithStore(<WikiPane />, store);
    store.dispatch(pageSelected("wp-9"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Couldn't load the page");
    expect(screen.getByText("global is offline")).toBeInTheDocument();
  });

  it("edits the shown page in edit mode", async () => {
    const store = testStore({ api: shownApi() });
    renderWithStore(<WikiPane />, store);
    store.dispatch(pageSelected(page.id));
    await screen.findByRole("heading", { name: "Deploy runbook" });
    act(() => store.dispatch(wikiModeChosen("edit")));
    expect(await screen.findByRole("region", { name: "Edit Deploy runbook" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Body" })).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Path" })).toBeNull();
  });

  it("shows the editor with a Path field in new mode", () => {
    const store = testStore();
    renderWithStore(<WikiPane />, store);
    act(() => store.dispatch(wikiModeChosen("new")));
    expect(screen.getByRole("region", { name: "New page" })).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Path" })).toBeInTheDocument();
  });

  it("shows the whole-wiki graph in graph mode", async () => {
    const store = testStore();
    renderWithStore(<WikiPane />, store);
    act(() => store.dispatch(wikiModeChosen("graph")));
    expect(await screen.findByRole("heading", { name: "Whole-wiki graph" })).toBeInTheDocument();
  });

  it("shows the check in check mode", async () => {
    const store = testStore();
    renderWithStore(<WikiPane />, store);
    act(() => store.dispatch(wikiModeChosen("check")));
    expect(await screen.findByText("No broken links.")).toBeInTheDocument();
  });

  it("shows the search in search mode", () => {
    const store = testStore();
    renderWithStore(<WikiPane />, store);
    act(() => store.dispatch(wikiModeChosen("search")));
    expect(screen.getByRole("region", { name: "Search" })).toBeInTheDocument();
  });

  it("lists the conversations that used the shown page", async () => {
    const conversation = { workspace: "fix-login", name: "fix-login", environment: null, actions: ["read"], first_at: "2026-11-30T10:00:00Z", last_at: "2026-11-30T11:00:00Z", removed: false };
    const api = fakeApi({
      wikiShow: vi.fn(async () => ({ page, links: { outgoing: 0, broken: 0, backlinks: 0 }, conversations: [conversation], warnings: [] })),
      wikiLinks: vi.fn(async () => ({ page: { ...page }, outgoing: [], backlinks: [], warnings: [] })),
    });
    const store = testStore({ api });
    renderWithStore(<WikiPane />, store);
    store.dispatch(pageSelected(page.id));
    expect(await screen.findByRole("region", { name: "Conversations" })).toBeInTheDocument();
  });
});

describe("WikiPane mode tabs", () => {
  const views = ["New page", "Search", "Graph", "Check"];
  let restore: typeof window.matchMedia | undefined;

  beforeEach(() => {
    restore = window.matchMedia;
  });

  afterEach(() => {
    window.matchMedia = restore as typeof window.matchMedia;
  });

  it("offers the four mode views as tabs on phone, above an open mode view", async () => {
    stubPhone(true);
    const store = testStore({ api: shownApi() });
    renderWithStore(<WikiPane />, store);
    store.dispatch(wikiModeChosen("graph"));
    const tabs = await screen.findByRole("tablist", { name: "Wiki views" });
    expect(within(tabs).getAllByRole("tab").map((tab) => tab.textContent)).toEqual(views);
    expect(within(tabs).getByRole("tab", { name: "Graph" })).toHaveAttribute("aria-selected", "true");
  });

  it("switches to another mode view without going Back", async () => {
    stubPhone(true);
    const store = testStore({ api: shownApi() });
    renderWithStore(<WikiPane />, store);
    store.dispatch(wikiModeChosen("graph"));
    const tabs = await screen.findByRole("tablist", { name: "Wiki views" });
    fireEvent.click(within(tabs).getByRole("tab", { name: "Check" }));
    expect(store.getState().wiki.mode).toBe("check");
  });

  it("shows no mode tabs on a page", async () => {
    stubPhone(true);
    const store = testStore({ api: shownApi() });
    renderWithStore(<WikiPane />, store);
    store.dispatch(pageSelected(page.id));
    await screen.findByRole("heading", { name: "Deploy runbook" });
    expect(screen.queryByRole("tablist", { name: "Wiki views" })).toBeNull();
  });

  it("leaves the top bar to offer the views on desktop", async () => {
    stubPhone(false);
    const store = testStore();
    renderWithStore(<WikiPane />, store);
    act(() => store.dispatch(wikiModeChosen("graph")));
    expect(await screen.findByRole("region", { name: "Graph" })).toBeInTheDocument();
    expect(screen.queryByRole("tablist", { name: "Wiki views" })).toBeNull();
  });
});
