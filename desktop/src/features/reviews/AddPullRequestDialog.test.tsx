import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AddedUrl, Api, PullRequest, RemoteEnvironment } from "../../api";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { fakeApi, pullRequest, remoteEnvironment, reviewRun, reviewsView, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { lastNotice } from "../ui/uiSlice";
import { ToastHostContainer } from "../ui/ToastHostContainer";
import { AddPullRequestDialog } from "./AddPullRequestDialog";
import { ReviewsActions } from "./ReviewsActions";
import { ReviewsList } from "./ReviewsList";
import { ReviewsPane } from "./ReviewsPane";
import { addDialogOpened, authorFiltered, fetchReviews, filterChanged, reviewSelected } from "./reviewsSlice";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(async () => undefined),
  Channel: class {},
}));

const url = "https://github.com/octo/widgets/pull/7";
const added = (overrides: Partial<PullRequest> = {}): PullRequest =>
  pullRequest({ key: "k7", repo: "github.com/octo/widgets", number: 7, title: "Add a widget registry", added: true, ...overrides });

const answer = (pr: PullRequest): AddedUrl => ({
  key: pr.key,
  state: pr.state,
  view: reviewsView({ repos: [], prs: [pr] }),
});

const apiFor = (pr: PullRequest, overrides: Partial<Api> = {}): Api =>
  fakeApi({ reviewsAddUrl: vi.fn(async () => answer(pr)), ...overrides });

const open = (api: Api, items: readonly RemoteEnvironment[] = [], lastChoice = "local"): ReturnType<typeof testStore> => {
  const store = testStore({
    api,
    state: { environments: { items, loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice } },
  });
  store.dispatch(fetchReviews.fulfilled(reviewsView({ repos: [], prs: [] }), "req"));
  store.dispatch(addDialogOpened());
  renderWithStore(<AddPullRequestDialog />, store);
  return store;
};

const field = (): HTMLElement => screen.getByRole("textbox", { name: "Pull request URL" });
const press = async (name: string): Promise<void> => userEvent.click(screen.getByRole("button", { name }));
const submit = async (name = "Review"): Promise<void> => {
  await userEvent.type(field(), url);
  await press(name);
};

describe("AddPullRequestDialog", () => {
  it("focuses the field and says where the URL may come from", () => {
    open(fakeApi());
    expect(screen.getByRole("dialog", { name: "Review a pull request" })).toBeInTheDocument();
    expect(field()).toHaveFocus();
    expect(field()).toHaveAttribute("placeholder", "https://github.com/owner/repo/pull/123");
    expect(field()).toHaveAccessibleDescription("From GitHub or Forgejo. The host must be listed in Settings › Forges.");
  });

  it("asks for a URL when submitted empty", async () => {
    const api = fakeApi();
    open(api);
    await press("Review");
    expect(field()).toHaveAccessibleDescription("Paste a pull request URL");
    expect(api.reviewsAddUrl).not.toHaveBeenCalled();
  });

  it("adds an open pull request, selects it and starts a review", async () => {
    const api = apiFor(added());
    const store = open(api);
    await userEvent.type(field(), `${url}{Enter}`);
    await waitFor(() => expect(api.reviewsStart).toHaveBeenCalled());
    expect(api.reviewsAddUrl).toHaveBeenCalledWith(url, "local");
    expect(api.reviewsPlan).toHaveBeenCalledWith("github.com/octo/widgets", 7, "local");
    expect(store.getState().reviews.selectedKey).toBe("k7");
    expect(store.getState().reviews.addDialog).toBeNull();
  });

  it("starts a review of the new head when an older commit was reviewed", async () => {
    const api = apiFor(added({ group: "reviewed", outOfDate: true, reviews: [reviewRun()] }));
    open(api);
    await submit();
    await waitFor(() => expect(api.reviewsStart).toHaveBeenCalled());
  });

  it.each([
    [added({ group: "reviewing" }), "octo/widgets#7 is already being reviewed"],
    [added({ group: "reviewed" }), "octo/widgets#7 is already reviewed at this commit"],
    [added({ state: "merged" }), "octo/widgets#7 is merged, so no review was started"],
    [added({ state: "closed" }), "octo/widgets#7 is closed, so no review was started"],
  ])("selects it and only says why nothing starts", async (pr, message) => {
    const api = apiFor(pr);
    const store = open(api);
    await submit();
    await waitFor(() => expect(lastNotice(store.getState())).toEqual({ severity: "info", message }));
    expect(store.getState().reviews.selectedKey).toBe("k7");
    expect(api.reviewsStart).not.toHaveBeenCalled();
  });

  it("selects a pull request of a watched repo without adding it", async () => {
    const api = apiFor(added({ added: false, group: "reviewing" }));
    const store = open(api);
    await submit();
    await waitFor(() => expect(store.getState().reviews.selectedKey).toBe("k7"));
    expect(store.getState().reviews.view?.prs.map((p) => p.added)).toEqual([false]);
  });

  it.each(["open", "merged", "closed"] as const)("opens the options for a %s pull request", async (state) => {
    const api = apiFor(added({ state }));
    const store = open(api);
    await submit("Review with options…");
    await waitFor(() => expect(store.getState().reviews.startDialog?.key).toBe("k7"));
    expect(api.reviewsStart).not.toHaveBeenCalled();
  });

  it("clears the search and filters that could hide the row", async () => {
    const store = open(apiFor(added()));
    store.dispatch(filterChanged("nothing"));
    store.dispatch(authorFiltered("carol"));
    await submit();
    await waitFor(() => expect(store.getState().reviews.addDialog).toBeNull());
    expect(store.getState().reviews.filter).toBe("");
    expect(store.getState().reviews.filters.author).toBeNull();
  });

  it("shows a failure inline and keeps the text", async () => {
    const api = fakeApi({ reviewsAddUrl: vi.fn(async () => Promise.reject({ code: "pr_url_invalid", message: "not a pull request URL" })) });
    open(api);
    await submit();
    expect(await screen.findByRole("alert")).toHaveTextContent("not a pull request URL");
    expect(field()).toHaveValue(url);
    expect(field()).toHaveAccessibleDescription(/not a pull request URL/);
    expect(screen.queryByRole("button", { name: "Open Settings › Forges" })).not.toBeInTheDocument();
  });

  it("links an unconfigured host to Settings › Forges", async () => {
    const api = fakeApi({ reviewsAddUrl: vi.fn(async () => Promise.reject({ code: "host_not_configured", message: "not configured" })) });
    const store = open(api);
    await submit();
    await userEvent.click(await screen.findByRole("button", { name: "Open Settings › Forges" }));
    expect(store.getState().ui.section).toBe("settings");
    expect(store.getState().settings.group).toBe("forges");
  });

  it("does nothing on a second submit while busy", async () => {
    const api = fakeApi({ reviewsAddUrl: vi.fn(() => new Promise<AddedUrl>(() => undefined)) });
    open(api);
    await userEvent.type(field(), `${url}{Enter}{Enter}`);
    expect(api.reviewsAddUrl).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
  });

  it("adds the pull request on the chosen environment", async () => {
    const api = apiFor(added({ environment: "linux-server" }));
    open(api, [remoteEnvironment()], "linux-server");
    await submit();
    await waitFor(() => expect(api.reviewsAddUrl).toHaveBeenCalledWith(url, "linux-server"));
  });

  it.each([
    ["linux-server", "local"],
    ["local", "linux-server"],
  ])("plans on the picked %s for a watched repo that reviews on %s", async (picked, watched) => {
    const pr = added({ added: false, environment: watched });
    const api = fakeApi({
      reviewsAddUrl: vi.fn(async () => ({ key: pr.key, state: pr.state, view: reviewsView({ prs: [pr] }) })),
    });
    open(api, [remoteEnvironment()], picked);
    await submit();
    await waitFor(() => expect(api.reviewsStart).toHaveBeenCalled());
    expect(api.reviewsPlan).toHaveBeenCalledWith("github.com/octo/widgets", 7, picked);
  });

  it("opens the options on the picked environment", async () => {
    const api = apiFor(added({ added: false, environment: "local" }));
    open(api, [remoteEnvironment()], "linux-server");
    await submit("Review with options…");
    await waitFor(() => expect(api.reviewsPlan).toHaveBeenCalledWith("github.com/octo/widgets", 7, "linux-server"));
  });

  it("keeps the pull request's environment when there is none to pick", async () => {
    const api = apiFor(added({ added: false, environment: "linux-server" }));
    open(api);
    await submit();
    await waitFor(() => expect(api.reviewsPlan).toHaveBeenCalledWith("github.com/octo/widgets", 7, "linux-server"));
  });

  it("never sends an offline environment, and says it isn't using it", async () => {
    const api = apiFor(added());
    open(api, [remoteEnvironment({ status: "offline" })], "linux-server");
    expect(screen.getByText("linux-server is offline; using local")).toBeInTheDocument();
    await submit();
    await waitFor(() => expect(api.reviewsAddUrl).toHaveBeenCalledWith(url, "local"));
  });

  it("starts a review of a watched repo's pull request that has none", async () => {
    const pr = added({ added: false });
    const api = fakeApi({
      reviewsAddUrl: vi.fn(async () => ({ key: pr.key, state: pr.state, view: reviewsView({ prs: [pr] }) })),
    });
    open(api);
    await submit();
    await waitFor(() => expect(api.reviewsStart).toHaveBeenCalled());
  });

  it("blocks an environment without claude, with the reason", () => {
    const hello = { wsVersion: "0.9.0", os: "linux", arch: "amd64", claude: "missing" as const, claudeVersion: null, certNotAfter: "" };
    open(fakeApi(), [remoteEnvironment({ hello })], "linux-server");
    expect(screen.getByRole("alert")).toHaveTextContent("claude isn't installed on linux-server");
    expect(screen.getByRole("button", { name: "Review" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Review with options…" })).toBeDisabled();
  });
});

describe("added pull requests", () => {
  const show = (pr: PullRequest, api: Api = fakeApi()): ReturnType<typeof testStore> => {
    const store = testStore({ api });
    store.dispatch(fetchReviews.fulfilled(reviewsView({ repos: [], prs: [pr] }), "req"));
    store.dispatch(reviewSelected(pr.key));
    renderWithStore(
      <>
        <ReviewsActions />
        <ReviewsList />
        <ReviewsPane />
        <AddPullRequestDialog />
        <ToastHostContainer />
      </>,
      store,
    );
    return store;
  };

  it("lists and describes one with no watched repos", () => {
    show(added({ state: "merged", checkError: "rate limited" }));
    const row = screen.getByRole("option", { name: /Add a widget registry/ });
    expect(within(row).getByText("Added by URL")).toBeInTheDocument();
    expect(within(row).getByText("Merged")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: /Watch a repo/ })).not.toBeInTheDocument();
    expect(screen.getByText("From a repo you don't watch: its Claude settings and hooks aren't loaded.")).toBeInTheDocument();
    expect(screen.getByText("Couldn't refresh this pull request: rate limited")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Review" })).toBeInTheDocument();
    expect(screen.getByText(/^No repos watched ·/)).toBeInTheDocument();
  });

  it("tags a closed one", () => {
    show(added({ state: "closed" }));
    expect(within(screen.getByRole("option", { name: /widget/ })).getByText("Closed")).toBeInTheDocument();
  });

  it("opens the drawer from the top bar", async () => {
    const store = show(added());
    await press("Review a pull request…");
    expect(store.getState().reviews.addDialog).not.toBeNull();
  });

  it("offers the button in both empty states", () => {
    const store = testStore();
    store.dispatch(fetchReviews.fulfilled(reviewsView({ repos: [], prs: [] }), "req"));
    renderWithStore(
      <>
        <ReviewsList />
        <ReviewsPane />
      </>,
      store,
    );
    expect(screen.getAllByRole("button", { name: "Review a pull request…" })).toHaveLength(2);
  });

  const note = "From a repo you don't watch: its Claude settings and hooks aren't loaded.";

  it.each([
    ["a merged one added from a watched repo", true, added({ state: "merged", repo: "github.com/bobcob7/buff-bear" })],
    ["one listed by a watched repo", true, added({ added: false, repo: "github.com/bobcob7/buff-bear" })],
    ["one that wasn't added", false, added({ added: false })],
  ])("doesn't claim isolation for %s", (_, watch, pr) => {
    const store = testStore();
    const view = reviewsView();
    const repos = view.repos.map((r) => ({ ...r, watch }));
    store.dispatch(fetchReviews.fulfilled({ ...view, repos, prs: [pr] }, "req"));
    store.dispatch(reviewSelected(pr.key));
    renderWithStore(<ReviewsPane />, store);
    expect(screen.queryByText(note)).not.toBeInTheDocument();
  });

  it("claims isolation for an added one whose repo is listed but not watched", () => {
    const pr = added({ repo: "github.com/bobcob7/buff-bear" });
    const store = testStore();
    const view = reviewsView();
    store.dispatch(fetchReviews.fulfilled({ ...view, repos: view.repos.map((r) => ({ ...r, watch: false })), prs: [pr] }, "req"));
    store.dispatch(reviewSelected(pr.key));
    renderWithStore(<ReviewsPane />, store);
    expect(screen.getByText(note)).toBeInTheDocument();
  });

  it("opens the drawer from the empty list of watched repos", async () => {
    const store = testStore();
    store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [] }), "req"));
    renderWithStore(<ReviewsList />, store);
    await press("Review a pull request…");
    expect(store.getState().reviews.addDialog).not.toBeNull();
  });

  it("undoes a dismissal", async () => {
    const pr = added();
    const view = (group: PullRequest["group"]) => reviewsView({ repos: [], prs: [{ ...pr, group }] });
    const api = fakeApi({
      reviewsDismiss: vi.fn(async () => view("dismissed")),
      reviewsRestore: vi.fn(async () => view("toReview")),
    });
    show(pr, api);
    await userEvent.click(within(screen.getByRole("region", { name: "octo/widgets#7" })).getByRole("button", { name: "More actions" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Dismiss" }));
    await userEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(api.reviewsRestore).toHaveBeenCalledWith("github.com/octo/widgets", 7);
  });
});

describe("an added pull request on a phone", () => {
  const original = window.matchMedia;
  const onPhone = (): void => {
    window.matchMedia = ((query: string) => ({
      matches: query === PHONE_QUERY,
      media: query,
      onchange: null,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      addListener: () => undefined,
      removeListener: () => undefined,
      dispatchEvent: () => false,
    })) as typeof window.matchMedia;
  };
  afterEach(() => {
    window.matchMedia = original;
  });

  it("still shows the tags and the isolation note, which the phone header hides", () => {
    onPhone();
    const pr = added({ state: "merged" });
    const store = testStore();
    store.dispatch(fetchReviews.fulfilled(reviewsView({ repos: [], prs: [pr] }), "req"));
    store.dispatch(reviewSelected(pr.key));
    renderWithStore(<ReviewsPane />, store);
    const header = screen.getByRole("banner");
    for (const text of ["Added by URL", "Merged", /its Claude settings and hooks aren't loaded/]) {
      expect(header).not.toContainElement(screen.getByText(text));
    }
  });
});
