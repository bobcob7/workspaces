import { useCallback, type JSX, type ReactNode } from "react";
import { useAppDispatch } from "../../store";
import { PaneBackContext } from "../../ui/PaneBack";
import { narrowBack } from "./uiSlice";

/** Makes the Back button of every PaneHeader below it return to the section's list. */
export const PaneBackProvider = ({ children }: { readonly children: ReactNode }): JSX.Element => {
  const dispatch = useAppDispatch();
  const back = useCallback(() => void dispatch(narrowBack()), [dispatch]);
  return <PaneBackContext.Provider value={back}>{children}</PaneBackContext.Provider>;
};
