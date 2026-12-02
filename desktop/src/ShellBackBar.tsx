import { Button, useMediaQuery } from "@mui/material";
import type { JSX } from "react";
import { narrowBack } from "./features/ui/uiSlice";
import { PHONE_QUERY } from "./styles/breakpoints";
import { ArrowLeftIcon } from "./ui/icons";
import { useAppDispatch, useAppSelector } from "./store";
import styles from "./ShellBackBar.module.css";

/**
 * The phone's Back to the list, for a detail pane that has no PaneHeader (a PaneHeader brings its own Back).
 * Removed with the rest of the fallback chrome in T35.
 */
export const ShellBackBar = ({ headerMounted }: { readonly headerMounted: boolean }): JSX.Element | null => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const narrowPane = useAppSelector((s) => s.ui.narrowPane);
  if (!phone || narrowPane !== "detail" || headerMounted) {
    return null;
  }
  return (
    <div className={styles.backBar}>
      <Button className={styles.back} startIcon={<ArrowLeftIcon />} onClick={() => dispatch(narrowBack())}>
        Back
      </Button>
    </div>
  );
};
