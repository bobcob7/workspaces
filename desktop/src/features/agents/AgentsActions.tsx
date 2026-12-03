import { Button, useMediaQuery } from "@mui/material";
import type { JSX } from "react";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { useAppDispatch } from "../../store";
import { OverflowMenu } from "../../ui/OverflowMenu";
import { dialogOpened } from "../ui/uiSlice";
import { restoreAgents } from "./agentsSlice";

/**
 * The Agents section's top-bar actions. Freshness shows in the list itself, not in a spinner (A45).
 * On a phone the header is one row: New agent… stays, the other two move into ⋯ (T38; navigation.md).
 */
export const AgentsActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const phone = useMediaQuery(PHONE_QUERY);
  const restore = (): void => void dispatch(restoreAgents());
  const newShell = (): void => void dispatch(dialogOpened("shell"));
  return (
    <>
      {phone ? (
        <OverflowMenu
          items={[
            { label: "Restore stopped agents", onSelect: restore },
            { label: "New shell…", onSelect: newShell },
          ]}
        />
      ) : (
        <>
          <Button size="small" onClick={restore}>
            Restore stopped agents
          </Button>
          <Button size="small" variant="outlined" onClick={newShell}>
            New shell…
          </Button>
        </>
      )}
      <Button size="small" variant="contained" onClick={() => dispatch(dialogOpened("agent"))}>
        New agent…
      </Button>
    </>
  );
};
