import type { ChangeEvent, JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { liveWorkspaces } from "./liveWorkspaces";
import { wikiWorkspaceChosen } from "./wikiSlice";
import styles from "./WorkspacePicker.module.css";

const none = "";

/**
 * Picks the workspace the wiki reads as. Repo scopes (a checkout's docs/wiki,
 * uncommitted pages included) exist only for a workspace, so with none picked
 * the repo scopes are not listed.
 */
export const WorkspacePicker = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const entries = useAppSelector((s) => s.agents.entries);
  const workspace = useAppSelector((s) => s.wiki.workspace);
  const live = liveWorkspaces(entries);
  const known = workspace === null || live.some((item) => item.id === workspace);
  const change = (event: ChangeEvent<HTMLSelectElement>): void => {
    dispatch(wikiWorkspaceChosen(event.target.value === none ? null : event.target.value));
  };
  return (
    <label className={styles.picker}>
      <span className={styles.label}>Workspace</span>
      <select className={styles.select} value={workspace ?? none} onChange={change}>
        <option value={none}>None (no repo scopes)</option>
        {!known && <option value={workspace ?? none}>{workspace}</option>}
        {live.map((item) => (
          <option key={item.id} value={item.id}>
            {item.name}
          </option>
        ))}
      </select>
    </label>
  );
};
