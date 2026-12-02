import { Button } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import type { Loop, LoopHistoryRun } from "../../api";
import { asError } from "../../errors";
import { age } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { Tag, type Tone } from "../../ui/Tag";
import { selected, sectionChosen } from "../ui/uiSlice";
import { Card } from "./Card";
import { formatDuration, runSummary, statusColor, statusLabel } from "./history";
import { clearLoopHistory, fetchLoopHistory, historyFetchLimit, loopKey, runClosed } from "./loopDataSlice";
import { runLoopNow, selectLoopBusy } from "./loopsSlice";
import { loopLabel } from "./formValues";
import { RunDialog } from "./RunDialog";
import styles from "./HistoryCard.module.css";

/** Runs shown per page of a loop's history. */
export const historyPageSize = 10;

const dash = "–";

const toneOf = (color: ReturnType<typeof statusColor>): Tone => {
  switch (color) {
    case "success":
      return "success";
    case "error":
      return "danger";
    case "info":
      return "info";
    case "warning":
      return "warning";
    case "default":
      return "neutral";
  }
};

/** The agent a run left behind: a button that shows it, or its removed name, or a dash. */
const AgentCell = ({ run, disabled }: { readonly run: LoopHistoryRun; readonly disabled: boolean }): JSX.Element => {
  const dispatch = useAppDispatch();
  if (run.workspace === null) {
    return <span className={styles.muted}>{dash}</span>;
  }
  const workspace = run.workspace;
  if (!run.workspaceExists) {
    return <span className={styles.muted}>{workspace} (removed)</span>;
  }
  return (
    <Button
      size="small"
      disabled={disabled}
      onClick={() => {
        dispatch(sectionChosen("agents"));
        dispatch(selected(workspace));
      }}
    >
      Open {workspace}
    </Button>
  );
};

/** The loop's runs, newest first, a page at a time, each opening its details in a drawer, with the history's own actions. */
export const HistoryCard = ({ loop }: { readonly loop: Loop }): JSX.Element => {
  const dispatch = useAppDispatch();
  const data = useAppSelector((s) => s.loopData);
  const busy = useAppSelector((s) => selectLoopBusy(s, loop.name, loop.environment));
  const [openSeq, setOpenSeq] = useState<number | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [page, setPage] = useState(0);
  const lastStarted = loop.lastRun?.startedAt ?? null;
  const held = data.loop === loopKey(loop.name, loop.environment);
  const history = held ? data.history : null;
  const error = held ? data.historyError : null;

  useEffect(() => {
    setPage(0);
  }, [loop.name]);

  useEffect(() => {
    void dispatch(fetchLoopHistory({ name: loop.name, limit: historyFetchLimit, environment: loop.environment }));
  }, [dispatch, loop.name, loop.environment, lastStarted]);

  const refresh = (): void => {
    void dispatch(fetchLoopHistory({ name: loop.name, limit: historyFetchLimit, environment: loop.environment }));
  };

  const runs = history?.runs ?? [];
  const pages = Math.max(1, Math.ceil(runs.length / historyPageSize));
  const current = Math.min(page, pages - 1);
  const shown = runs.slice(current * historyPageSize, (current + 1) * historyPageSize);

  const columns: readonly DataTableColumn<LoopHistoryRun>[] = [
    {
      key: "run",
      header: "Run",
      render: (run) => (
        <Button size="small" aria-label={`Run details: Run ${run.seq}`} onClick={() => setOpenSeq(run.seq)}>
          Run {run.seq}
        </Button>
      ),
    },
    { key: "status", header: "Status", render: (run) => <Tag tone={toneOf(statusColor(run.status))}>{statusLabel(run)}</Tag> },
    { key: "started", header: "Started", render: (run) => `${new Date(run.startedAt).toLocaleString()} · ${age(run.startedAt)}` },
    { key: "duration", header: "Duration", render: (run) => formatDuration(run.durationSeconds) },
    { key: "result", header: "Result", render: (run) => runSummary(run) || dash },
    { key: "agent", header: "Agent", render: (run) => <AgentCell run={run} disabled={busy} /> },
  ];

  return (
    <Card title="History">
      <div className={styles.content}>
        <div className={styles.toolbar}>
          <Button size="small" onClick={refresh}>
            Refresh
          </Button>
          <Button size="small" color="error" disabled={busy} onClick={() => setConfirming(true)}>
            Clear history…
          </Button>
        </div>
        {error !== null && (
          <ErrorState title="Couldn't load history." onRetry={refresh}>
            {error.message}
          </ErrorState>
        )}
        {history !== null && runs.length === 0 && error === null && (
          <EmptyState
            title="No runs yet"
            action={
              <Button variant="outlined" disabled={busy} onClick={() => void dispatch(runLoopNow({ name: loop.name, environment: loop.environment }))}>
                Run now
              </Button>
            }
          />
        )}
        {runs.length > 0 && <DataTable label="Run history" columns={columns} rows={shown} rowKey={(run) => `${run.seq}`} />}
        {pages > 1 && (
          <nav aria-label="History pages" className={styles.pager}>
            <Button size="small" disabled={current === 0} onClick={() => setPage(current - 1)}>
              Previous
            </Button>
            <span className={styles.muted}>
              Page {current + 1} of {pages} · {runs.length} runs
            </span>
            <Button size="small" disabled={current >= pages - 1} onClick={() => setPage(current + 1)}>
              Next
            </Button>
          </nav>
        )}
      </div>
      {openSeq !== null && (
        <RunDialog
          name={loop.name}
          environment={loop.environment}
          seq={openSeq}
          onClose={() => {
            dispatch(runClosed());
            setOpenSeq(null);
          }}
        />
      )}
      <ConfirmDialog
        open={confirming}
        title={`Clear the history of ${loopLabel(loop)}?`}
        confirmLabel="Clear history"
        tone="danger"
        onClose={() => setConfirming(false)}
        onConfirm={async () => {
          const result = await dispatch(clearLoopHistory({ name: loop.name, environment: loop.environment, confirmed: true }));
          if (!clearLoopHistory.fulfilled.match(result)) {
            throw asError(result.payload ?? result.error);
          }
        }}
      >
        Saved reports are deleted too.
      </ConfirmDialog>
    </Card>
  );
};
