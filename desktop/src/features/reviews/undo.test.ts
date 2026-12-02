import { describe, expect, it } from "vitest";
import {
  fakeApi,
  pullRequest,
  reviewsView,
  testStore,
} from "../../test/fixtures";
import { fetchReviews } from "./reviewsSlice";
import { undoRestorePr } from "./undo";

describe("restorePr undo", () => {
  it("restores the dismissed pull request it names", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    const pr = pullRequest({ group: "dismissed" });
    store.dispatch(fetchReviews.fulfilled(reviewsView({ prs: [pr] }), "req"));
    await store.dispatch(undoRestorePr({ kind: "restorePr", target: pr.key }));
    expect(api.reviewsRestore).toHaveBeenCalledWith(pr.repo, pr.number);
  });

  it("does nothing when the pull request is no longer in view", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    store.dispatch(
      fetchReviews.fulfilled(reviewsView({ prs: [pullRequest()] }), "req"),
    );
    const result = await store.dispatch(
      undoRestorePr({ kind: "restorePr", target: "github.com/gone/repo#9" }),
    );
    // The guard returns before dispatching: without it the thunk would dispatch a rejected restore.
    expect(result).toBeUndefined();
    expect(api.reviewsRestore).not.toHaveBeenCalled();
  });

  it("does nothing before the reviews have loaded", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    const result = await store.dispatch(
      undoRestorePr({ kind: "restorePr", target: "github.com/gone/repo#9" }),
    );
    // The guard returns before dispatching: without it the thunk would dispatch a rejected restore.
    expect(result).toBeUndefined();
    expect(api.reviewsRestore).not.toHaveBeenCalled();
  });
});
