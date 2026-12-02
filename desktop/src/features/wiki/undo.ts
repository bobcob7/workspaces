import { registerUndo } from "../../ui/undo";
import { syncGlobal } from "./wikiSlice";

// The failed global sync toast's Retry: runs the sync again. The target is the scope, "global".
registerUndo("syncGlobal", () => (dispatch) => dispatch(syncGlobal()));
