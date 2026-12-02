import { Button } from "@mui/material";
import type { JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { syncGlobal, wikiModeChosen } from "./wikiSlice";
import { wikiModeViews } from "./wikiTypes";
import styles from "./WikiActions.module.css";

/** The Wiki section's top-bar actions: a button per view, and Sync when the global wiki is shown. */
export const WikiActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scope = useAppSelector((s) => s.wiki.scope);
  return (
    <>
      {wikiModeViews.map((view) => (
        <Button key={view.mode} size="small" className={styles.action} onClick={() => dispatch(wikiModeChosen(view.mode))}>
          {view.label}
        </Button>
      ))}
      {scope === "global" && (
        <Button size="small" variant="contained" className={styles.action} onClick={() => dispatch(syncGlobal())}>
          Sync
        </Button>
      )}
    </>
  );
};
