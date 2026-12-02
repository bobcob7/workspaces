import type { UndoHandler } from "../../undo";
import { syncGlobal } from "./wikiSlice";

// The failed global sync toast's Retry: runs the sync again. The target is the scope, "global".
export const undoSyncGlobal: UndoHandler = () => (dispatch) => dispatch(syncGlobal());
