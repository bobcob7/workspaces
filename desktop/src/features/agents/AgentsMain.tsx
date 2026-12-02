import { Button } from "@mui/material";
import type { JSX } from "react";
import { TerminalView } from "../terminals/TerminalView";
import { closeTerminal } from "../terminals/terminalsSlice";
import { dialogOpened, selected } from "../ui/uiSlice";
import { useAppDispatch, useAppSelector } from "../../store";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { PaneHeader } from "../../ui/PaneHeader";
import { EntryPane } from "./EntryPane";
import { fetchEntries } from "./agentsSlice";
import styles from "./AgentsMain.module.css";

/**
 * A shell terminal with no agent in the list: one ws list doesn't show
 * yet, or whose agent went when the shell exited. selectedKey is the
 * terminal's key or, once linked, its agent's id.
 */
const OrphanShell = ({ selectedKey }: { readonly selectedKey: string }): JSX.Element => {
  const dispatch = useAppDispatch();
  const terminal = useAppSelector((s) =>
    s.terminals.items.find((t) => t.key === selectedKey || (t.spec.kind === "shell" && t.workspaceId === selectedKey)),
  );
  if (terminal === undefined) {
    return <div className={styles.empty}>Select an agent.</div>;
  }
  const exited = terminal.state === "exited";
  return (
    <section className={styles.orphan} aria-label={terminal.title}>
      <PaneHeader
        title={terminal.title}
        status={exited ? "Shell exited; workspace removed" : "Shell"}
        actions={[]}
        overflow={
          exited
            ? [
                {
                  label: "Close",
                  onSelect: () => {
                    void dispatch(closeTerminal(terminal.key));
                    dispatch(selected(null));
                  },
                },
              ]
            : []
        }
      />
      <TerminalView terminalKey={terminal.key} generation={terminal.generation} />
    </section>
  );
};

/** The Agents section's detail pane: the picked agent, a shell terminal, or the empty and error states. */
export const AgentsMain = (): JSX.Element => {
  const dispatch = useAppDispatch();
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
        <ErrorState
          title="Couldn't load agents"
          detail={error.message}
          onRetry={() => void dispatch(fetchEntries())}
        >
          {error.code === "ws_missing" ? "Install ws (make build in this repo) and put it on your PATH." : undefined}
        </ErrorState>
      </div>
    );
  }
  return (
    <div className={styles.empty}>
      <EmptyState
        title="Select an agent"
        action={
          <Button size="small" variant="contained" onClick={() => dispatch(dialogOpened("agent"))}>
            New agent…
          </Button>
        }
      />
    </div>
  );
};
