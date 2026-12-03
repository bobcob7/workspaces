import type { UndoHandler } from "../../undo";
import { setLoopPaused } from "./loopsSlice";

// Undo of "Paused <loop>": resume the same loop on the same environment.
export const undoResumeLoop: UndoHandler = (undo) =>
  setLoopPaused({ name: undo.target, paused: false, environment: undo.value ?? "local" });
