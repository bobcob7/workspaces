import { lastNotice, sectionChosen } from "../ui/uiSlice";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, head, pullRequest, reviewPlan, reviewsView, testStore } from "../../test/fixtures";
import {
  askAboutPr,
  authorFiltered,
  dismissPr,
  fetchReviews,
  filtersCleared,
  involvesFiltered,
  mergeFiltered,
  openStartDialog,
  reviewsReducer,
  fetchPlan,
  selectReviewEnvironment,
  setHosts,
  setWatch,
  startReview,
  type ReviewsState,
  fetchAskPreflight,
} from "./reviewsSlice";
import { noFilters } from "./groups";
import { askDialogClosed, askDialogOpened, askDraftChanged, askQuestionHeld } from "./askSlice";
import type { AskStarted } from "../../api";

const initial = (): ReviewsState => reviewsReducer(undefined, { type: "init" });

describe("reviewsReducer", () => {
  it("stores the view when a fetch succeeds", () => {
    const view = reviewsView();
    expect(reviewsReducer(initial(), fetchReviews.fulfilled(view, "req")).view).toEqual(view);
  });

  it("keeps the last view when a fetch fails", () => {
    const loaded = reviewsReducer(initial(), fetchReviews.fulfilled(reviewsView(), "r1"));
    const state = reviewsReducer(loaded, fetchReviews.rejected(null, "r2", undefined, { code: "internal", message: "x" }));
    expect(state.view).not.toBeNull();
    expect(state.error?.message).toBe("x");
  });
});

describe("thunks", () => {
  it("dismisses at the pull request's head commit", async () => {
    const api = fakeApi();
    await testStore({ api }).dispatch(dismissPr(pullRequest()));
    expect(api.reviewsDismiss).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42, head);
  });

  it("starts a review with the default plan and selects the pull request", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    await store.dispatch(startReview({ pr: pullRequest() }));
    expect(api.reviewsStart).toHaveBeenCalledWith(reviewPlan());
    expect(store.getState().reviews.selectedKey).toBe("github.com/bobcob7/buff-bear#42");
  });

  it("refreshes agents after starting so the review shows", async () => {
    const api = fakeApi();
    await testStore({ api }).dispatch(startReview({ pr: pullRequest() }));
    expect(api.listEntries).toHaveBeenCalled();
  });

  it("treats an existing review as already started, not an error", async () => {
    const api = fakeApi({ reviewsStart: vi.fn(async () => ({ id: "review-buff-bear-42-3f2a9c1", already: true, context: true })) });
    const store = testStore({ api });
    await store.dispatch(startReview({ pr: pullRequest() }));
    expect(lastNotice(store.getState())).toEqual({ severity: "info", message: "review-buff-bear-42-3f2a9c1 is already reviewing it" });
  });

  it("shows a failed one-click review as a notice", async () => {
    const api = fakeApi({ reviewsStart: vi.fn(async () => Promise.reject({ code: "claude_untrusted", message: "not trusted" })) });
    const store = testStore({ api });
    await store.dispatch(startReview({ pr: pullRequest() }));
    expect(lastNotice(store.getState())?.message).toBe("not trusted");
  });

  it("keeps the edit dialog open with the error when starting fails", async () => {
    const api = fakeApi({ reviewsStart: vi.fn(async () => Promise.reject({ code: "claude_untrusted", message: "not trusted" })) });
    const store = testStore({ api });
    await store.dispatch(openStartDialog(pullRequest()));
    await store.dispatch(startReview({ pr: pullRequest(), plan: reviewPlan() }));
    expect(store.getState().reviews.startDialog?.error?.message).toBe("not trusted");
  });

  it("closes the edit dialog once the review starts", async () => {
    const store = testStore();
    await store.dispatch(openStartDialog(pullRequest()));
    await store.dispatch(startReview({ pr: pullRequest(), plan: reviewPlan() }));
    expect(store.getState().reviews.startDialog).toBeNull();
  });
});

describe("askAboutPr", () => {
  it("starts the agent without moving to Agents", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    const before = store.getState().ui;
    const pending = store.dispatch(askAboutPr(pullRequest()));
    store.dispatch(askDialogClosed());
    await pending;
    expect(api.reviewsAsk).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42);
    expect(api.listEntries).toHaveBeenCalled();
    expect(store.getState().ui.section).toBe(before.section);
    expect(store.getState().ui.selectedKey).toBe(before.selectedKey);
    expect(lastNotice(store.getState())).toEqual({
      severity: "success",
      message: "Started ask-buff-bear-42-3f2a9c1-0a1b2c3d to answer questions about bobcob7/buff-bear#42",
    });
  });

  it("says when the agent already exists", async () => {
    const api = fakeApi({
      reviewsAsk: vi.fn(async () => ({ id: "ask-buff-bear-42-3f2a9c1-0a1b2c3d", session: null, path: "/w/a", already: true, context: true })),
    });
    const store = testStore({ api });
    const pending = store.dispatch(askAboutPr(pullRequest()));
    store.dispatch(askDialogClosed());
    await pending;
    expect(lastNotice(store.getState())).toEqual({
      severity: "info",
      message: "ask-buff-bear-42-3f2a9c1-0a1b2c3d already answers questions about bobcob7/buff-bear#42",
    });
  });

  it("shows a failure and stops holding the pull request", async () => {
    const api = fakeApi({ reviewsAsk: vi.fn(async () => Promise.reject({ code: "pr_not_found", message: "gone" })) });
    const store = testStore({ api });
    const pending = store.dispatch(askAboutPr(pullRequest()));
    store.dispatch(askDialogOpened({ prKey: "other#1", about: "o/r#1", t0: 1 }));
    await pending;
    expect(lastNotice(store.getState())).toEqual({ severity: "error", message: "gone" });
    expect(store.getState().reviews.asking).toEqual([]);
  });

  it("shows no toast while the Ask dialog shows the result", async () => {
    const store = testStore({ api: fakeApi() });
    await store.dispatch(askAboutPr(pullRequest()));
    expect(lastNotice(store.getState())).toBeNull();
    expect(store.getState().ask.dialog?.phase).toBe("ready");
  });

  it("shows the failure only in the dialog while it is open", async () => {
    const api = fakeApi({ reviewsAsk: vi.fn(async () => Promise.reject({ code: "ws_timeout", message: "slow" })) });
    const store = testStore({ api });
    await store.dispatch(askAboutPr(pullRequest()));
    expect(lastNotice(store.getState())).toBeNull();
    expect(store.getState().ask.dialog?.error?.message).toBe("slow");
  });

  it("keeps the typed question when Try again starts the same pull request", async () => {
    const api = fakeApi({
      reviewsAsk: vi.fn().mockRejectedValueOnce({ code: "ws_timeout", message: "slow" }).mockImplementationOnce(() => new Promise<AskStarted>(() => undefined)),
    });
    const store = testStore({ api });
    const pending = store.dispatch(askAboutPr(pullRequest()));
    store.dispatch(askDraftChanged("what changed?"));
    await pending;
    expect(store.getState().ask.dialog?.phase).toBe("failed");
    void store.dispatch(askAboutPr(pullRequest()));
    expect(store.getState().ask.dialog?.phase).toBe("starting");
    expect(store.getState().ask.dialog?.draft).toBe("what changed?");
  });

  it("ignores a stale start that resolves after Ask A, Ask B, Ask A", async () => {
    vi.useFakeTimers();
    const resolvers: ((value: AskStarted) => void)[] = [];
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>((resolve) => resolvers.push(resolve))) });
    const store = testStore({ api });
    const first = store.dispatch(askAboutPr(pullRequest()));
    await vi.advanceTimersByTimeAsync(5);
    store.dispatch(askDialogOpened({ prKey: "other#1", about: "o/r#1", t0: Date.now() }));
    await vi.advanceTimersByTimeAsync(5);
    const second = store.dispatch(askAboutPr(pullRequest()));
    expect(api.reviewsAsk).toHaveBeenCalledTimes(2);
    resolvers[0]?.({ id: "stale", session: null, path: "/w/a", already: false, context: true });
    await first;
    expect(store.getState().ask.dialog?.phase).toBe("starting");
    expect(store.getState().ask.dialog?.started).toBeNull();
    resolvers[1]?.({ id: "fresh", session: null, path: "/w/b", already: false, context: true });
    await second;
    expect(store.getState().ask.dialog?.started?.id).toBe("fresh");
  });

  it("does not start a second Ask while the first is starting", async () => {
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>(() => undefined)) });
    const store = testStore({ api });
    void store.dispatch(askAboutPr(pullRequest()));
    store.dispatch(askDraftChanged("half a question"));
    store.dispatch(askQuestionHeld("held text"));
    await store.dispatch(askAboutPr(pullRequest()));
    expect(api.reviewsAsk).toHaveBeenCalledTimes(1);
    expect(store.getState().ask.dialog?.phase).toBe("starting");
    expect(store.getState().ask.dialog?.draft).toBe("half a question");
    expect(store.getState().ask.dialog?.held).toBe("held text");
  });

  it("skips a held question when the agent has no session", async () => {
    let resolveStart: (value: AskStarted) => void = () => undefined;
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>((resolve) => (resolveStart = resolve))) });
    const store = testStore({ api });
    store.dispatch(sectionChosen("reviews"));
    const pending = store.dispatch(askAboutPr(pullRequest()));
    store.dispatch(askQuestionHeld("held text"));
    resolveStart({ id: "ask-buff-bear-42-3f2a9c1-0a1b2c3d", session: null, path: "/w/a", already: true, context: true });
    await pending;
    expect(store.getState().ask.dialog?.phase).toBe("ready");
    expect(store.getState().ask.dialog?.error).toBeNull();
    expect(api.askSend).not.toHaveBeenCalled();
    expect(store.getState().ui.section).toBe("reviews");
  });

  it("keeps the Ask preflight, and leaves it unknown when the check fails", async () => {
    const store = testStore({
      api: fakeApi({ askPreflight: vi.fn(async () => ({ claudeVersion: "2.0.1", supported: false, reason: "Claude Code is too old" })) }),
    });
    await store.dispatch(fetchAskPreflight());
    expect(store.getState().reviews.preflight).toEqual({ claudeVersion: "2.0.1", supported: false, reason: "Claude Code is too old" });
    const unknown = testStore({ api: fakeApi({ askPreflight: vi.fn(() => Promise.reject({ code: "x", message: "no" })) }) });
    await unknown.dispatch(fetchAskPreflight());
    expect(unknown.getState().reviews.preflight).toBeNull();
  });

  it("holds the pull request while it starts", () => {
    const state = reviewsReducer(initial(), askAboutPr.pending("req", pullRequest()));
    expect(state.asking).toContain("github.com/bobcob7/buff-bear#42");
  });
});

describe("filter reducers", () => {
  it("starts with no filters", () => {
    expect(initial().filters).toEqual(noFilters);
  });

  it("sets the author, involves, and merge filters", () => {
    let state = reviewsReducer(initial(), authorFiltered("alice"));
    state = reviewsReducer(state, involvesFiltered("requested"));
    state = reviewsReducer(state, mergeFiltered("failing"));
    expect(state.filters).toEqual({ author: "alice", involves: "requested", merge: "failing" });
  });

  it("clears the author and merge filters with null", () => {
    const set = reviewsReducer(reviewsReducer(initial(), authorFiltered("alice")), mergeFiltered("failing"));
    const state = reviewsReducer(reviewsReducer(set, authorFiltered(null)), mergeFiltered(null));
    expect(state.filters).toEqual(noFilters);
  });

  it("clears every filter", () => {
    const set = reviewsReducer(reviewsReducer(initial(), authorFiltered("alice")), involvesFiltered("mine"));
    expect(reviewsReducer(set, filtersCleared()).filters).toEqual(noFilters);
  });
});

describe("setHosts", () => {
  it("stores the returned view", async () => {
    const view = reviewsView({ checkedAtMs: 42 });
    const api = fakeApi({ reviewsSetHosts: vi.fn(async () => view) });
    const store = testStore({ api });
    const hosts = [{ name: "git.example.com", kind: "forgejo" as const }];
    await store.dispatch(setHosts(hosts));
    expect(api.reviewsSetHosts).toHaveBeenCalledWith(hosts);
    expect(store.getState().reviews.view).toEqual(view);
  });
});

describe("review environments", () => {
  const repoId = "github.com/bobcob7/buff-bear";
  const remoteView = reviewsView({
    repos: [{ id: repoId, github: true, forge: "github", watch: true, autoReview: false, environment: "linux-server", open: 1, checkedAtMs: 1, error: null }],
  });
  const remoteStore = (api = fakeApi()): ReturnType<typeof testStore> =>
    testStore({ api, state: { reviews: { ...initial(), view: remoteView } } });

  it("selectReviewEnvironment names the environment a repo is watched on", () => {
    const store = remoteStore();
    expect(selectReviewEnvironment(store.getState(), repoId)).toBe("linux-server");
  });

  it("selectReviewEnvironment is local for a repo with no environment", () => {
    const store = testStore({ state: { reviews: { ...initial(), view: reviewsView() } } });
    expect(selectReviewEnvironment(store.getState(), repoId)).toBe("local");
  });

  it("selectReviewEnvironment is local for an unknown repo and before the view loads", () => {
    expect(selectReviewEnvironment(testStore().getState(), repoId)).toBe("local");
    expect(selectReviewEnvironment(remoteStore().getState(), "other/repo")).toBe("local");
  });

  it("sets a watch on an environment", async () => {
    const api = fakeApi();
    await testStore({ api }).dispatch(setWatch({ repo: repoId, watch: true, autoReview: false, environment: "linux-server" }));
    expect(api.reviewsSetWatch).toHaveBeenCalledWith(repoId, true, false, "linux-server");
  });

  it("sets a watch on local by default", async () => {
    const api = fakeApi();
    await testStore({ api }).dispatch(setWatch({ repo: repoId, watch: true, autoReview: false }));
    expect(api.reviewsSetWatch).toHaveBeenCalledWith(repoId, true, false, "local");
  });

  it("plans a review on the environment its repo is watched on", async () => {
    const api = fakeApi();
    await remoteStore(api).dispatch(fetchPlan(pullRequest({ environment: "linux-server" })));
    expect(api.reviewsPlan).toHaveBeenCalledWith(repoId, 42, "linux-server");
  });

  it("opens the start dialog with a plan from the repo's environment", async () => {
    const api = fakeApi();
    await remoteStore(api).dispatch(openStartDialog(pullRequest({ environment: "linux-server" })));
    expect(api.reviewsPlan).toHaveBeenCalledWith(repoId, 42, "linux-server");
  });

  it("starts a remote review from a plan made on its environment", async () => {
    const api = fakeApi();
    await remoteStore(api).dispatch(startReview({ pr: pullRequest({ environment: "linux-server" }) }));
    expect(api.reviewsPlan).toHaveBeenCalledWith(repoId, 42, "linux-server");
  });

  it("quick-starts a remote review without bypassPermissions", async () => {
    const api = fakeApi({ reviewsPlan: vi.fn(async () => reviewPlan({ permissionMode: "bypassPermissions", environment: "linux-server" })) });
    await remoteStore(api).dispatch(startReview({ pr: pullRequest({ environment: "linux-server" }) }));
    expect(api.reviewsStart).toHaveBeenCalledWith(reviewPlan({ permissionMode: "", environment: "linux-server" }));
  });

  it("keeps the planned permission mode of a remote quick start", async () => {
    const api = fakeApi({ reviewsPlan: vi.fn(async () => reviewPlan({ permissionMode: "plan", environment: "linux-server" })) });
    await remoteStore(api).dispatch(startReview({ pr: pullRequest({ environment: "linux-server" }) }));
    expect(api.reviewsStart).toHaveBeenCalledWith(reviewPlan({ permissionMode: "plan", environment: "linux-server" }));
  });

  it("keeps bypassPermissions on a local quick start", async () => {
    const api = fakeApi({ reviewsPlan: vi.fn(async () => reviewPlan({ permissionMode: "bypassPermissions" })) });
    await testStore({ api, state: { reviews: { ...initial(), view: reviewsView() } } }).dispatch(startReview({ pr: pullRequest() }));
    expect(api.reviewsStart).toHaveBeenCalledWith(reviewPlan({ permissionMode: "bypassPermissions" }));
  });
});

describe("startReview for an isolated plan", () => {
  it("drops bypassPermissions from a quick start", async () => {
    const api = fakeApi({ reviewsPlan: vi.fn(async () => reviewPlan({ isolated: true, permissionMode: "bypassPermissions" })) });
    await testStore({ api }).dispatch(startReview({ pr: pullRequest() }));
    expect(api.reviewsStart).toHaveBeenCalledWith(reviewPlan({ isolated: true, permissionMode: "" }));
  });
});
