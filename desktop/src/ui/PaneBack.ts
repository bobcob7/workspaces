import { createContext, useContext } from "react";

/**
 * What a detail pane's Back button does on a phone when the pane gives no onBack: return to the list.
 * The app provides it (features/ui/PaneBackProvider); the default does nothing, so PaneHeader needs no store.
 */
export const PaneBackContext = createContext<() => void>(() => undefined);

export const usePaneBack = (): (() => void) => useContext(PaneBackContext);
