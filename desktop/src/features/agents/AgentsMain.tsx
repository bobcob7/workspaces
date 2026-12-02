import { Alert, Button } from "@mui/material";
import type { JSX } from "react";
import { TerminalView } from "../terminals/TerminalView";
import { closeTerminal } from "../terminals/terminalsSlice";
import { selected } from "../ui/uiSlice";
import { useAppDispatch, useAppSelector } from "../../store";
import { EntryPane } from "./EntryPane";
import styles from "./AgentsMain.module.css";

/**
 * A shell terminal with no workspace in the list: one ws list doesn't show
 * yet, or whose workspace went when the shell exited. selectedKey is the
 * terminal's key or, once linked, its workspace's id.
 */
const OrphanShell = ({ selectedKey }: { readonly selectedKey: string }): JSX.Element => {
  const dispatch = useAppDispatch();
  const terminal = useAppSelector((s) =>
    s.terminals.items.find((t) => t.key === selectedKey || (t.spec.kind === "shell" && t.workspaceId === selectedKey)),
  );
  if (terminal === undefined) {
    return <div className={styles.empty}>Select a workspace.</div>;
  }
  return (
    <section className={styles.orphan} aria-label={terminal.title}>
      <header className={styles.orphanHeader}>
        <h1>{terminal.title}</h1>
        <span className={styles.muted}>{terminal.state === "exited" ? "shell exited; workspace removed" : "shell"}</span>
        <span className={styles.spacer} />
        {terminal.state === "exited" && (
          <Button
            size="small"
            onClick={() => {
              void dispatch(closeTerminal(terminal.key));
              dispatch(selected(null));
            }}
          >
            Close
          </Button>
        )}
      </header>
      <TerminalView terminalKey={terminal.key} generation={terminal.generation} />
    </section>
  );
};

/** The Agents section's detail pane: the picked workspace, a shell terminal, or the empty and error states. */
export const AgentsMain = (): JSX.Element => {
  const selectedKey = useAppSelector((s) => s.ui.selectedKey);
  const entry = useAppSelector((s) => s.agents.entries.find((e) => e.key === selectedKey));
  const error = useAppSelector((s) => s.agents.error);
  if (entry !== undefined) {
    return <EntryPane key={entry.key} entry={entry} />;
  }
  if (selectedKey !== null) {
    return <OrphanShell selectedKey={selectedKey} />;
  }
  if (error !== null) {
    return (
      <div className={styles.empty}>
        <Alert severity="error">
          {error.message}
          {error.code === "ws_missing" && <div>Install ws (make build in this repo) and put it on your PATH.</div>}
        </Alert>
      </div>
    );
  }
  return <div className={styles.empty}>Select a workspace, or start a new agent.</div>;
};
