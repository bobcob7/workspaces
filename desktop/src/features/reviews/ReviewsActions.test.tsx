import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it } from "vitest";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { fakeApi, pullRequest, reviewsView, testStore } from "../../test/fixtures";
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

  const onlyAdded = (): ReturnType<typeof reviewsView> =>
    reviewsView({ repos: [], prs: [pullRequest({ added: true })], checkedAtMs: Date.now() - 2 * 60_000 });

  it("offers Check now for an added pull request with no repo watched", async () => {
    const api = fakeApi();
    renderActions(onlyAdded(), api);
    expect(screen.getByText("No repos watched · Checked 2 min ago")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Check now" }));
    expect(api.reviewsCheckNow).toHaveBeenCalled();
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

  describe("on a phone", () => {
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

    it("offers Check now in ⋯ for an added pull request with no repo watched", async () => {
      onPhone();
      const api = fakeApi();
      renderActions(onlyAdded(), api);
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      await userEvent.click(screen.getByRole("menuitem", { name: "Check now" }));
      expect(api.reviewsCheckNow).toHaveBeenCalled();
    });

    it("keeps Review a pull request… and ⋯ in the header and moves Check now into ⋯", async () => {
      onPhone();
      const api = fakeApi();
      const store = renderActions(reviewsView(), api);
      expect(screen.queryByRole("button", { name: "Check now" })).not.toBeInTheDocument();
      const review = screen.getByRole("button", { name: "Review a pull request…" });
      expect(review).toHaveTextContent("");
      await userEvent.click(review);
      expect(store.getState().reviews.addDialog).not.toBeNull();
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      expect(screen.getByRole("menuitem", { name: "Watched repos…" })).toBeInTheDocument();
      await userEvent.click(screen.getByRole("menuitem", { name: "Check now" }));
      expect(api.reviewsCheckNow).toHaveBeenCalled();
    });
  });
});
