import { registerUndo } from "../../ui/undo";
import { setLoopPaused } from "./loopsSlice";

// Undo of "Paused <loop>": resume the same loop on the same environment.
registerUndo("resumeLoop", (undo) => setLoopPaused({ name: undo.target, paused: false, environment: undo.value ?? "local" }));
