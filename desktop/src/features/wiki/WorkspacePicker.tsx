import { MenuItem, TextField } from "@mui/material";
import { useEffect, type ChangeEvent, type JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { liveWorkspaces } from "./liveWorkspaces";
import { wikiWorkspaceChosen, wikiWorkspaceDefaulted } from "./wikiSlice";
import styles from "./WorkspacePicker.module.css";

const none = "";

/**
 * Picks the workspace the wiki reads as. Repo scopes (a checkout's docs/wiki,
 * uncommitted pages included) exist only for a workspace, so with none picked
 * the repo scopes are not listed. With none chosen yet it reads as the first
 * live workspace; an explicit choice, None included, is kept.
 */
export const WorkspacePicker = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const entries = useAppSelector((s) => s.agents.entries);
  const workspace = useAppSelector((s) => s.wiki.workspace);
  const chosen = useAppSelector((s) => s.wiki.workspaceChosen);
  const live = liveWorkspaces(entries);
  const first = live[0]?.id;
  useEffect(() => {
    if (!chosen && first !== undefined) {
      dispatch(wikiWorkspaceDefaulted(first));
    }
  }, [dispatch, chosen, first]);
  const known = workspace === null || live.some((item) => item.id === workspace);
  const change = (event: ChangeEvent<HTMLInputElement>): void => {
    dispatch(wikiWorkspaceChosen(event.target.value === none ? null : event.target.value));
  };
  return (
    <TextField select size="small" fullWidth label="Workspace" value={workspace ?? none} onChange={change} helperText={workspace === null ? "Pick a workspace to see repo scopes" : undefined} className={styles.picker}>
      <MenuItem value={none}>None (no repo scopes)</MenuItem>
      {!known && <MenuItem value={workspace ?? none}>{workspace}</MenuItem>}
      {live.map((item) => (
        <MenuItem key={item.id} value={item.id}>
          {item.name}
        </MenuItem>
      ))}
    </TextField>
  );
};
