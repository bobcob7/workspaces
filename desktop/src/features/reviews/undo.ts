import { registerUndo } from "../../ui/undo";
import { restorePr } from "./reviewsSlice";

// Dismiss's toast Undo: restores the pull request it dismissed. The target is the PR's key.
registerUndo("restorePr", (undo) => (dispatch, getState) => {
  const pr = getState().reviews.view?.prs.find((p) => p.key === undo.target);
  if (pr === undefined) {
    return undefined;
  }
  return dispatch(restorePr(pr));
});
