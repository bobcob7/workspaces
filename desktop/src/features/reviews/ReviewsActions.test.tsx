import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { fakeApi, reviewsView, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchReviews } from "./reviewsSlice";
import { ReviewsActions } from "./ReviewsActions";
import { WatchedReposDialog } from "./WatchedReposDialog";

const renderActions = (view = reviewsView(), api = fakeApi()): ReturnType<typeof testStore> => {
  const store = testStore({ api });
  store.dispatch(fetchReviews.fulfilled(view, "req"));
  renderWithStore(
    <>
      <ReviewsActions />
      <WatchedReposDialog />
    </>,
    store,
  );
  return store;
};

describe("ReviewsActions", () => {
  it("says how many repos are watched and when they were last checked", () => {
    renderActions(reviewsView({ checkedAtMs: Date.now() - 2 * 60_000 }));
    expect(screen.getByText("1 repo watched · Checked 2 min ago")).toBeInTheDocument();
  });

  it("says no repos are watched and offers no Check now", () => {
    renderActions(reviewsView({ repos: reviewsView().repos.map((r) => ({ ...r, watch: false })) }));
    expect(screen.getByText("No repos watched")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Check now" })).not.toBeInTheDocument();
  });

  it("shows Check now as busy while a check runs", () => {
    renderActions(reviewsView({ checking: true }));
    const button = screen.getByRole("button", { name: "Check now" });
    expect(button).toBeDisabled();
    expect(within(button).getByRole("progressbar")).toBeInTheDocument();
    expect(screen.getByText("1 repo watched · Checking…")).toBeInTheDocument();
  });

  it("runs a check when Check now is pressed", async () => {
    const api = fakeApi();
    renderActions(reviewsView(), api);
    await userEvent.click(screen.getByRole("button", { name: "Check now" }));
    expect(api.reviewsCheckNow).toHaveBeenCalled();
  });

  it("opens Watched repos from the ⋯ menu", async () => {
    const api = fakeApi();
    const store = renderActions(reviewsView(), api);
    expect(screen.queryByRole("button", { name: "Watched repos" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Watched repos…" }));
    expect(store.getState().reviews.watchedOpen).toBe(true);
    expect(screen.getByRole("dialog", { name: "Watched repos" })).toBeInTheDocument();
    expect(api.reviewsLoadRepos).toHaveBeenCalled();
  });
});
