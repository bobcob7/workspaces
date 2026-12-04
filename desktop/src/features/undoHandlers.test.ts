import { describe, expect, it } from "vitest";
import type { UndoKind } from "../undo";
import { undoHandler, undoKinds } from "./undoHandlers";

// Every kind of the union, listed once more here so a kind added to UndoKind without a handler fails typecheck
// (the Record in undoHandlers.ts) and a kind dropped from the Record fails this test.
const allKinds: readonly UndoKind[] = [
  "unhide",
  "restorePr",
  "resumeLoop",
  "reopenThread",
  "restoreMemory",
  "restoreOwner",
  "restoreHost",
  "resumeAgent",
  "fetchAll",
  "fetchRepo",
  "syncGlobal",
  "retryBulk",
];

describe("undo handlers", () => {
  it("has a handler for every UndoKind, with no screen imported first", () => {
    expect([...undoKinds()].sort()).toEqual([...allKinds].sort());
    for (const kind of allKinds) {
      expect(typeof undoHandler(kind)).toBe("function");
    }
  });
});
