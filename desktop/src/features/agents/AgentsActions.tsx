import { Button } from "@mui/material";
import type { JSX } from "react";
import { useAppDispatch } from "../../store";
import { dialogOpened } from "../ui/uiSlice";
import { restoreAgents } from "./agentsSlice";

/** The Agents section's top-bar actions. Freshness shows in the list itself, not in a spinner (A45). */
export const AgentsActions = (): JSX.Element => {
  const dispatch = useAppDispatch();
  return (
    <>
      <Button size="small" onClick={() => void dispatch(restoreAgents())}>
        Restore stopped agents
      </Button>
      <Button size="small" variant="outlined" onClick={() => dispatch(dialogOpened("shell"))}>
        New shell…
      </Button>
      <Button size="small" variant="contained" onClick={() => dispatch(dialogOpened("agent"))}>
        New agent…
      </Button>
    </>
  );
};
