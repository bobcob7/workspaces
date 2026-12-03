import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it } from "vitest";
import type { ReviewsView } from "../../api";
import { hostView, pullRequest, reviewsView, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchReviews } from "./reviewsSlice";
import { ReviewsList } from "./ReviewsList";

const renderList = (view: ReviewsView): ReturnType<typeof testStore> => {
  const store = testStore();
  store.dispatch(fetchReviews.fulfilled(view, "req"));
  renderWithStore(<ReviewsList />, store);
  return store;
};

afterEach(() => {
  localStorage.clear();
});

const twoGroups = (): ReviewsView =>
  reviewsView({
    prs: [
      pullRequest(),
      pullRequest({ key: "k17", number: 17, title: "Paginate the audit log", author: { login: "carol" }, requested: false }),
      pullRequest({ key: "k40", number: 40, title: "WIP: try sqlc", group: "dismissed", isDraft: true }),
    ],
  });

const choose = async (field: string, option: string): Promise<void> => {
  await userEvent.click(screen.getByRole("combobox", { name: new RegExp(field) }));
  await userEvent.click(screen.getByRole("option", { name: option }));
};

describe("ReviewsList", () => {
  it("lists pull requests under To review with their summary", () => {
    renderList(twoGroups());
    const group = screen.getByRole("group", { name: "To review" });
    expect(within(group).getByText("#42 Add rate limiting to login")).toBeInTheDocument();
    expect(within(group).getByText("buff-bear · alice · review requested")).toBeInTheDocument();
  });

  it("shows the state word as visible text in each row", async () => {
    renderList(twoGroups());
    const group = screen.getByRole("group", { name: "To review" });
    expect(within(group).getAllByText("To review").length).toBeGreaterThan(0);
    await userEvent.click(screen.getByRole("button", { name: /Dismissed/ }));
    const dismissed = screen.getByRole("option", { name: /WIP: try sqlc/ });
    expect(within(dismissed).getByText("Dismissed")).toBeInTheDocument();
  });

  it("collapses Dismissed until it's opened", async () => {
    renderList(twoGroups());
    const toggle = screen.getByRole("button", { name: /Dismissed/ });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("option", { name: /WIP: try sqlc/ })).not.toBeInTheDocument();
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("option", { name: /WIP: try sqlc/ })).toBeInTheDocument();
  });

  it("remembers whether Dismissed is open", async () => {
    const { unmount } = renderWithStore(<ReviewsList />, storeWithView(twoGroups()));
    await userEvent.click(screen.getByRole("button", { name: /Dismissed/ }));
    expect(localStorage.getItem("ws.disclosure.reviews-dismissed")).toBe("true");
    unmount();
    renderWithStore(<ReviewsList />, storeWithView(twoGroups()));
    expect(screen.getByRole("button", { name: /Dismissed/ })).toHaveAttribute("aria-expanded", "true");
  });

  it("searches pull requests by author", async () => {
    renderList(twoGroups());
    await userEvent.type(screen.getByLabelText("Filter pull requests"), "carol");
    await waitFor(() => expect(screen.queryByText("#42 Add rate limiting to login")).not.toBeInTheDocument());
    expect(screen.getByText("#17 Paginate the audit log")).toBeInTheDocument();
  });

  it("filters by author", async () => {
    renderList(twoGroups());
    await choose("Author", "carol");
    expect(screen.queryByText("#42 Add rate limiting to login")).not.toBeInTheDocument();
    expect(screen.getByText("#17 Paginate the audit log")).toBeInTheDocument();
  });

  it("filters to pull requests requested from me", async () => {
    renderList(twoGroups());
    await choose("Involves", "Review requested from me");
    expect(screen.getByText("#42 Add rate limiting to login")).toBeInTheDocument();
    expect(screen.queryByText("#17 Paginate the audit log")).not.toBeInTheDocument();
  });

  it("filters by merge status", async () => {
    const view = twoGroups();
    const failing = {
      ...view,
      prs: view.prs.map((pr) =>
        pr.key === "k17" ? { ...pr, merge: { status: "failing" as const, reasons: ["failing" as const], checks: { total: 2, passed: 1, failed: 1, pending: 0 } } } : pr,
      ),
    };
    renderList(failing);
    await choose("Merge status", "Checks failing");
    expect(screen.getByText("#17 Paginate the audit log")).toBeInTheDocument();
    expect(screen.queryByText("#42 Add rate limiting to login")).not.toBeInTheDocument();
  });

  it("Clear filters resets every filter", async () => {
    renderList(twoGroups());
    await choose("Author", "carol");
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(screen.getByText("#42 Add rate limiting to login")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Clear filters" })).not.toBeInTheDocument();
  });

  it("says which hosts have no login when filtering by me", async () => {
    renderList(reviewsView({ hosts: [hostView({ host: "github.com", login: null })] }));
    await choose("Involves", "Me: mine or requested");
    expect(screen.getByRole("status")).toHaveTextContent("Mine and requested don't include github.com: no login there.");
  });

  it("shows a merge badge on each row", () => {
    renderList(twoGroups());
    const row = screen.getByRole("option", { name: /#42 Add rate limiting/ });
    expect(within(row).getByText("Ready to merge")).toBeInTheDocument();
  });

  it("lists host errors above the groups", () => {
    const error = { code: "forge_unknown", message: "gitlab.example.com isn't a GitHub or Forgejo host. Choose its forge in Settings › Forges." };
    renderList(reviewsView({ hosts: [hostView({ host: "gitlab.example.com", error })] }));
    expect(screen.getByRole("status")).toHaveTextContent("gitlab.example.com: gitlab.example.com isn't a GitHub or Forgejo host.");
  });

  it("selects a pull request when clicked", async () => {
    const store = renderList(twoGroups());
    await userEvent.click(screen.getByText("#17 Paginate the audit log"));
    expect(store.getState().reviews.selectedKey).toBe("k17");
  });

  it("moves the selection with the arrow keys", async () => {
    const store = renderList(twoGroups());
    await userEvent.click(screen.getByText("#42 Add rate limiting to login"));
    await userEvent.keyboard("{ArrowDown}");
    expect(store.getState().reviews.selectedKey).toBe("k17");
  });

  it("shows a warning row for a repo whose check failed", () => {
    const view = reviewsView();
    const failing = { ...view, repos: view.repos.map((r, i) => (i === 0 ? { ...r, error: "gh: HTTP 404" } : r)) };
    renderList(failing);
    expect(screen.getByRole("status")).toHaveTextContent("buff-bear: gh: HTTP 404");
  });

  it("says so when watched repos have no open pull requests", () => {
    renderList(reviewsView({ prs: [] }));
    expect(screen.getByText("No open pull requests in 1 watched repo")).toBeInTheDocument();
  });

  it("asks to watch a repo when none is watched", () => {
    const view = reviewsView({ prs: [], repos: reviewsView().repos.map((r) => ({ ...r, watch: false })) });
    renderList(view);
    expect(screen.getByText("Watch a repo to see its pull requests")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Watched repos…" })).toBeInTheDocument();
  });

  it("opens Watched repos from the empty state", async () => {
    const view = reviewsView({ prs: [], repos: reviewsView().repos.map((r) => ({ ...r, watch: false })) });
    const store = renderList(view);
    await userEvent.click(screen.getByRole("button", { name: "Watched repos…" }));
    expect(store.getState().reviews.watchedOpen).toBe(true);
  });

  it("says no pull requests match, and Clear filters brings them back", async () => {
    renderList(twoGroups());
    await choose("Involves", "Opened by me");
    expect(screen.getByText("No pull requests match")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(screen.getByRole("option", { name: /#42 Add rate limiting/ })).toBeInTheDocument();
  });

  it("shows the list error with Retry", () => {
    const store = testStore();
    store.dispatch(fetchReviews.rejected(new Error("boom"), "req", undefined, { code: "internal", message: "reviews: connection refused" }));
    renderWithStore(<ReviewsList />, store);
    expect(screen.getByText("Couldn't load pull requests.")).toBeInTheDocument();
    expect(screen.getByText("reviews: connection refused")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });

  it("shows a spinner until the first load", () => {
    renderWithStore(<ReviewsList />, testStore());
    expect(screen.getByRole("progressbar", { name: "Loading pull requests" })).toBeInTheDocument();
  });
});

const storeWithView = (view: ReviewsView): ReturnType<typeof testStore> => {
  const store = testStore();
  store.dispatch(fetchReviews.fulfilled(view, "req"));
  return store;
};
