import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Api, ReviewsView } from "../../api";
import { entry, fakeApi, pullRequest, reviewRun, reviewsView, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ToastHostContainer } from "../ui/ToastHostContainer";
import { fetchEntries } from "../agents/agentsSlice";
import { AskDialog } from "./AskDialog";
import { StartReviewDialog } from "./StartReviewDialog";
import { fetchReviews, reviewSelected } from "./reviewsSlice";
import { ReviewsPane } from "./ReviewsPane";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(async () => undefined),
  Channel: class {},
}));

const renderPane = (view: ReviewsView, api: Api = fakeApi()): ReturnType<typeof testStore> => {
  const store = testStore({ api });
  store.dispatch(fetchReviews.fulfilled(view, "req"));
  const first = view.prs[0];
  if (first !== undefined) {
    store.dispatch(reviewSelected(first.key));
  }
  renderWithStore(<ReviewsPane />, store);
  return store;
};

const unwatched = (view: ReviewsView): ReviewsView => ({
  ...view,
  repos: view.repos.map((r) => ({ ...r, watch: false })),
  prs: [],
});

describe("ReviewsPane", () => {
  it("says a removed review's agent is gone, with no agent actions", () => {
    renderPane(reviewsView({ prs: [pullRequest({ group: "reviewed", reviews: [reviewRun({ removed: true, sessionId: null })] })] }));
    expect(screen.getByText("agent removed after finishing")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Open agent" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Remove" })).not.toBeInTheDocument();
  });

  it("plans again when the pull request's environment changes", async () => {
    const api = fakeApi();
    const store = renderPane(reviewsView({ prs: [pullRequest()] }), api);
    await waitFor(() => expect(api.reviewsPlan).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42, "local"));
    act(() => {
      store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [pullRequest({ environment: "linux-server" })] }), "req2"));
    });
    await waitFor(() => expect(api.reviewsPlan).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42, "linux-server"));
  });

  it("offers to choose repos when none are watched", async () => {
    const store = renderPane(unwatched(reviewsView()));
    await userEvent.click(screen.getByRole("button", { name: "Choose repos to watch" }));
    expect(store.getState().reviews.watchedOpen).toBe(true);
  });

  it("says what to run when gh isn't signed in", () => {
    const error = { code: "gh_auth", message: "gh isn't signed in. Run gh auth login in a terminal, then Check now." };
    renderPane({ ...unwatched(reviewsView()), error });
    expect(screen.getByText("gh auth login").tagName).toBe("CODE");
  });

  it("says when watched repos have no open pull requests", () => {
    renderPane(reviewsView({ prs: [] }));
    expect(screen.getByText(/No open pull requests in 1 watched repo\./)).toBeInTheDocument();
  });

  it("shows a pull request's description as markdown", () => {
    renderPane(reviewsView());
    expect(screen.getByText("token bucket").tagName).toBe("STRONG");
  });

  it("shows the merge status in the header", () => {
    renderPane(reviewsView());
    expect(screen.getByText("Ready to merge")).toBeInTheDocument();
  });

  it("opens Forgejo pull requests on Forgejo", () => {
    renderPane(reviewsView({ prs: [pullRequest({ forge: "forgejo", repo: "git.example.com/team/svc" })] }));
    expect(screen.getByRole("button", { name: "Open on Forgejo" })).toBeInTheDocument();
  });

  it("shows the command a review will run", async () => {
    renderPane(reviewsView());
    expect(await screen.findByText("ws review start --pr 42 github.com/bobcob7/buff-bear")).toBeInTheDocument();
  });

  it("starts a review with Review", async () => {
    const api = fakeApi();
    renderPane(reviewsView(), api);
    await userEvent.click(screen.getByRole("button", { name: "Review" }));
    expect(api.reviewsStart).toHaveBeenCalled();
  });

  it("opens the edit dialog with Edit before starting", async () => {
    const store = renderPane(reviewsView());
    await userEvent.click(screen.getByRole("button", { name: "Edit before starting" }));
    expect(store.getState().reviews.startDialog?.key).toBe("github.com/bobcob7/buff-bear#42");
  });

  it("restores a dismissed pull request", async () => {
    const api = fakeApi();
    renderPane(reviewsView({ prs: [pullRequest({ group: "dismissed" })] }), api);
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Restore" }));
    expect(api.reviewsRestore).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42);
  });

  it("names the commits pushed since an out-of-date review and offers Review again", () => {
    const pr = pullRequest({
      group: "reviewed",
      outOfDate: true,
      reviews: [reviewRun({ sha: "a41c9f2d0b6d4a2f9e8c7b6a5d4c3b2a1f0e9d8c" })],
      newCommits: { count: 2, subjects: ["Evict on logout", "Cap the cache"] },
    });
    renderPane(reviewsView({ prs: [pr] }));
    expect(screen.getByRole("status")).toHaveTextContent(
      'alice pushed 2 commits after this review: "Evict on logout" and "Cap the cache". These decisions stay with a41c9f2; Review again reviews 3f2a9c1 from scratch.',
    );
    // The header's primary and the strip's own action are both named Review again.
    expect(screen.getAllByRole("button", { name: "Review again" })).toHaveLength(2);
  });

  it("shows a finished review's result", () => {
    renderPane(reviewsView({ prs: [pullRequest({ group: "reviewed", reviews: [reviewRun()] })] }));
    expect(screen.getByText("Two problems worth fixing before merge, one nit.")).toBeInTheDocument();
  });

  it("labels an auto-started review", () => {
    renderPane(reviewsView({ prs: [pullRequest({ group: "reviewed", reviews: [reviewRun({ auto: true })] })] }));
    expect(screen.getByText("auto")).toBeInTheDocument();
  });

  it("opens the review agent in Agents", async () => {
    const store = renderPane(reviewsView({ prs: [pullRequest({ group: "reviewed", reviews: [reviewRun()] })] }));
    await userEvent.click(await screen.findByRole("tab", { name: "Review agent" }));
    await userEvent.click(screen.getByRole("button", { name: "Open agent" }));
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().ui.selectedKey).toBe("review-buff-bear-42-3f2a9c1");
  });

  it("removes a review after confirming", async () => {
    const api = fakeApi();
    const store = renderPane(reviewsView({ prs: [pullRequest({ group: "reviewed", reviews: [reviewRun()] })] }), api);
    const workspace = entry({ key: "review-buff-bear-42-3f2a9c1", workspaceId: "review-buff-bear-42-3f2a9c1" });
    store.dispatch(fetchEntries.fulfilled({ entries: [workspace], warnings: [] }, "req"));
    await userEvent.click(await screen.findByRole("tab", { name: "Review agent" }));
    await userEvent.click(screen.getByRole("button", { name: "Remove" }));
    await userEvent.click(screen.getAllByRole("button", { name: "Remove" }).at(-1) as HTMLElement);
    expect(api.removeEntry).toHaveBeenCalledWith("review-buff-bear-42-3f2a9c1", "e8cdf5d8", false, "local");
  });

  it("asks Claude about the pull request", async () => {
    const api = fakeApi();
    renderPane(reviewsView(), api);
    await userEvent.click(screen.getByRole("button", { name: "Ask Claude" }));
    expect(api.reviewsAsk).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42);
  });

  it("opens the Ask dialog at once and leaves the Ask Claude button enabled", async () => {
    const view = reviewsView({ prs: [pullRequest()] });
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<never>(() => undefined)) });
    const store = testStore({ api });
    store.dispatch(fetchReviews.fulfilled(view, "req"));
    store.dispatch(reviewSelected(view.prs[0]?.key ?? null));
    renderWithStore(
      <>
        <ReviewsPane />
        <AskDialog />
      </>,
      store,
    );
    await userEvent.click(screen.getByRole("button", { name: "Ask Claude" }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Ask Claude", hidden: true })).toBeEnabled();
  });

  it("shows the starting Ask again instead of starting a second one", async () => {
    const view = reviewsView({ prs: [pullRequest()] });
    const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<never>(() => undefined)) });
    const store = testStore({ api });
    store.dispatch(fetchReviews.fulfilled(view, "req"));
    store.dispatch(reviewSelected(view.prs[0]?.key ?? null));
    renderWithStore(
      <>
        <ReviewsPane />
        <AskDialog />
      </>,
      store,
    );
    await userEvent.click(screen.getByRole("button", { name: "Ask Claude" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: "Ask Claude" }));
    expect(api.reviewsAsk).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("offers Ask Claude on a dismissed pull request too", () => {
    renderPane(reviewsView({ prs: [pullRequest({ group: "dismissed" })] }));
    expect(screen.getByRole("button", { name: "Ask Claude" })).toBeInTheDocument();
  });

  it("disables Ask Claude with the reason as its tooltip when the preflight says unsupported", async () => {
    const api = fakeApi({ askPreflight: vi.fn(async () => ({ claudeVersion: "2.0.1", supported: false, reason: "Claude Code 2.0.1 is too old for Ask" })) });
    renderPane(reviewsView({ prs: [pullRequest()] }), api);
    await waitFor(() => expect(screen.getByRole("button", { name: "Ask Claude" })).toHaveAttribute("aria-disabled", "true"));
    await userEvent.click(screen.getByRole("button", { name: "Ask Claude" }));
    expect(api.reviewsAsk).not.toHaveBeenCalled();
    await userEvent.hover(screen.getByRole("button", { name: "Ask Claude" }));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("Claude Code 2.0.1 is too old for Ask");
  });

  it("keeps Ask Claude enabled while the preflight is unknown", async () => {
    const api = fakeApi({ askPreflight: vi.fn(() => Promise.reject({ code: "x", message: "no" })) });
    const store = renderPane(reviewsView({ prs: [pullRequest()] }), api);
    await waitFor(() => expect(api.askPreflight).toHaveBeenCalledTimes(1));
    expect(store.getState().reviews.preflight).toBeNull();
    expect(screen.getByRole("button", { name: "Ask Claude" })).not.toHaveAttribute("aria-disabled");
  });

  it("keeps one contained button in the header and moves the rest to the More actions menu", async () => {
    renderPane(reviewsView({ prs: [pullRequest({ group: "reviewing", reviews: [reviewRun({ status: "working" })] })] }));
    const header = screen.getByRole("heading", { level: 1 }).closest("header") as HTMLElement;
    const contained = header.querySelectorAll(".MuiButton-contained");
    expect(contained).toHaveLength(1);
    expect(contained[0]).toHaveTextContent("Review");
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    expect(screen.getByRole("menuitem", { name: "Review with options…" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "Dismiss" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "Open agent" })).toBeInTheDocument();
  });

  it("lists the review's tabs as a tablist", () => {
    renderPane(reviewsView({ prs: [pullRequest({ group: "reviewed", reviews: [reviewRun()] })] }));
    const tabs = within(screen.getByRole("tablist", { name: "Pull request view" })).getAllByRole("tab");
    expect(tabs.map((tab) => tab.textContent)).toEqual(["Description", "Review agent"]);
    expect(screen.getByRole("tab", { name: "Review agent" })).toHaveAttribute("aria-selected", "true");
  });

  it("explains why Review is off while a review runs", () => {
    renderPane(reviewsView({ prs: [pullRequest({ group: "reviewing", reviews: [reviewRun({ status: "working" })] })] }));
    expect(screen.getByRole("button", { name: "Review" })).toHaveAttribute("aria-disabled", "true");
    expect(
      screen.getByText("Review is running. Open the agent to follow it, or wait for it to finish.", { selector: "p" }),
    ).toBeInTheDocument();
  });

  it("keeps the start drawer open on Esc while the review is starting", async () => {
    const api = fakeApi();
    api.reviewsStart = vi.fn(() => new Promise<never>(() => undefined));
    // The start drawer is mounted by App, beside the pane.
    const store = testStore({ api });
    store.dispatch(fetchReviews.fulfilled(reviewsView(), "req"));
    store.dispatch(reviewSelected("github.com/bobcob7/buff-bear#42"));
    renderWithStore(
      <>
        <ReviewsPane />
        <StartReviewDialog />
      </>,
      store,
    );
    await userEvent.click(screen.getByRole("button", { name: "Edit before starting" }));
    await userEvent.click(await screen.findByRole("button", { name: "Start review" }));
    await screen.findByRole("button", { name: "Starting…" });
    // The disabled Start button has lost focus; focus a field inside the drawer so Esc reaches it.
    await userEvent.click(screen.getByLabelText("Workspace name"));
    await userEvent.keyboard("{Escape}");
    // The store is the synchronous check; the DOM would still hold a closing drawer for its exit transition.
    expect(store.getState().reviews.startDialog).not.toBeNull();
    expect(screen.getByRole("dialog", { name: /Review bobcob7\/buff-bear#42/ })).toBeInTheDocument();
  });

  it("asks before removing a review agent, and removes it only on confirm", async () => {
    const api = fakeApi();
    const store = renderPane(reviewsView({ prs: [pullRequest({ group: "reviewed", reviews: [reviewRun()] })] }), api);
    const workspace = entry({ key: "review-buff-bear-42-3f2a9c1", workspaceId: "review-buff-bear-42-3f2a9c1" });
    store.dispatch(fetchEntries.fulfilled({ entries: [workspace], warnings: [] }, "req"));
    await userEvent.click(await screen.findByRole("tab", { name: "Review agent" }));
    await userEvent.click(screen.getByRole("button", { name: "Remove" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText("Remove review agent review-buff-bear-42-3f2a9c1?")).toBeInTheDocument();
    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(api.removeEntry).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: "Remove" }));
    const again = await screen.findByRole("dialog");
    await userEvent.click(within(again).getByRole("button", { name: "Remove" }));
    expect(api.removeEntry).toHaveBeenCalledWith("review-buff-bear-42-3f2a9c1", "e8cdf5d8", false, "local");
  });

  it("dismisses a pull request with a toast whose Undo restores it", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    store.dispatch(fetchReviews.fulfilled(reviewsView(), "req"));
    store.dispatch(reviewSelected("github.com/bobcob7/buff-bear#42"));
    renderWithStore(
      <>
        <ReviewsPane />
        <ToastHostContainer />
      </>,
      store,
    );
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Dismiss" }));
    expect(api.reviewsDismiss).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42, expect.any(String));
    // The live region and the visible toast both carry the message.
    expect((await screen.findAllByText("Dismissed bobcob7/buff-bear#42")).length).toBeGreaterThan(0);
    await userEvent.click(screen.getByRole("button", { name: "Undo" }));
    await waitFor(() => expect(api.reviewsRestore).toHaveBeenCalledWith("github.com/bobcob7/buff-bear", 42));
  });
});
