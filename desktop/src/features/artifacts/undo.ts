import { api, toAppError } from "../../api";
import { registerUndo, type AppThunk, type UndoAction } from "../../ui/undo";
import { noticeShown } from "../ui/uiSlice";

/**
 * Reopens the thread that Resolve closed, for the toast's Undo.
 * `target` is the artifact id and `value` the thread id.
 */
export const reopenThread =
  (undo: UndoAction): AppThunk<Promise<void>> =>
  async (dispatch) => {
    if (undo.value === undefined) {
      return;
    }
    try {
      await api.artifactCommentResolve(undo.target, undo.value, true);
      dispatch(noticeShown({ severity: "success", message: "Thread reopened" }));
    } catch (err: unknown) {
      dispatch(noticeShown({ severity: "error", message: toAppError(err).message }));
    }
  };

registerUndo("reopenThread", reopenThread);
