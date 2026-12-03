import type { UndoHandler, UndoKind } from "../undo";
import { reopenThread } from "./artifacts/undo";
import { undoRetryBulk } from "./agents/bulkSlice";
import { undoResumeAgent, undoUnhide } from "./agents/undo";
import { undoResumeLoop } from "./loops/undo";
import { undoRestoreMemory } from "./loops/loopDataSlice";
import { undoFetchAll, undoFetchRepo } from "./repos/reposSlice";
import { undoRestorePr } from "./reviews/undo";
import { undoRestoreHost, undoRestoreOwner } from "./settings/undo";
import { undoSyncGlobal } from "./wiki/undo";

/**
 * The thunk that reverts each kind of action, in one place. A Record over UndoKind, so adding a kind
 * without a handler (or a handler without a kind) is a type error, and nothing depends on which
 * screen's module was imported first.
 */
const handlers: Readonly<Record<UndoKind, UndoHandler>> = {
  unhide: undoUnhide,
  restorePr: undoRestorePr,
  resumeLoop: undoResumeLoop,
  reopenThread,
  restoreMemory: undoRestoreMemory,
  restoreOwner: undoRestoreOwner,
  restoreHost: undoRestoreHost,
  resumeAgent: undoResumeAgent,
  fetchAll: undoFetchAll,
  fetchRepo: undoFetchRepo,
  syncGlobal: undoSyncGlobal,
  retryBulk: undoRetryBulk,
};

/** The handler for a kind. */
export const undoHandler = (kind: UndoKind): UndoHandler => handlers[kind];

/** Every kind that has a handler, for the test that none is missing. */
export const undoKinds = (): readonly UndoKind[] => Object.keys(handlers) as UndoKind[];
