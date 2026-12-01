import { Button } from "@mui/material";
import type { JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { syncGlobal, wikiModeChosen } from "./wikiSlice";
import type { WikiMode } from "./wikiTypes";
import styles from "./WikiActions.module.css";

const modeActions: readonly { readonly mode: WikiMode; readonly label: string }[] = [
  { mode: "new", label: "New page" },
  { mode: "search", label: "Search" },
  { mode: "graph", label: "Graph" },
  { mode: "check", label: "Check" },
];

/** The Wiki section's top-bar actions: a button per view, and Sync when the global wiki is shown. */
export const WikiActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scope = useAppSelector((s) => s.wiki.scope);
  return (
    <>
      {modeActions.map((action) => (
        <Button key={action.mode} size="small" className={styles.action} onClick={() => dispatch(wikiModeChosen(action.mode))}>
          {action.label}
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
