import { Button } from "@mui/material";
import type { JSX } from "react";
import { OverflowMenu } from "../../ui/OverflowMenu";
import { useAppDispatch, useAppSelector } from "../../store";
import "./undo";
import { syncGlobal, wikiModeChosen } from "./wikiSlice";
import styles from "./WikiActions.module.css";

/**
 * The Wiki section's top bar: New page… is the one primary, Search is outlined, Sync shows for the global scope,
 * and Graph and Check sit in More actions on both widths (navigation.md, Wiki (top bar)).
 */
export const WikiActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const scope = useAppSelector((s) => s.wiki.scope);
  const syncing = useAppSelector((s) => s.wiki.syncing);
  return (
    <>
      {scope === "global" && (
        <Button
          variant="outlined"
          size="small"
          className={styles.action}
          loading={syncing}
          onClick={() => dispatch(syncGlobal())}
        >
          Sync
        </Button>
      )}
      <Button variant="outlined" size="small" className={styles.action} onClick={() => dispatch(wikiModeChosen("search"))}>
        Search
      </Button>
      <Button variant="contained" size="small" className={styles.action} onClick={() => dispatch(wikiModeChosen("new"))}>
        New page…
      </Button>
      <OverflowMenu
        items={[
          { label: "Graph", onSelect: () => dispatch(wikiModeChosen("graph")) },
          { label: "Check", onSelect: () => dispatch(wikiModeChosen("check")) },
        ]}
      />
    </>
  );
};
