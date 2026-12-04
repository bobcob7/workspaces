import { Tooltip } from "@mui/material";
import type { JSX } from "react";
import type { Entry, LoopAttention } from "../../api";
import { age, repoLabel } from "../../format";
import { ArrowReturnIcon } from "../../ui/icons";
import { ListRow } from "../../ui/List";
import { Spinner } from "../../ui/Spinner";
import { StatusDot } from "../../ui/StatusDot";
import { Tag } from "../../ui/Tag";
import type { BulkItemStatus } from "./bulkSlice";
import type { BulkAction } from "./selection";
import { isFailed } from "./progress";
import { stepLabel } from "./runner";
import { dotStatusOf, statusLabels } from "./status";
import { StepProgress } from "./StepProgress";
import styles from "./EntryRow.module.css";

const attentionPrefix: Readonly<Record<LoopAttention, string>> = {
  blocked: "Blocked · ",
  needs_attention: "Needs attention · ",
};

const plainSummary = (entry: Entry): string => {
  if (entry.detail !== null) {
    return entry.detail;
  }
  if (entry.intent !== null) {
    return entry.intent;
  }
  if (entry.repos.length > 0) {
    return entry.repos.map((r) => repoLabel(r.id, r.ref)).join(", ");
  }
  return entry.kind === "agent" && entry.workspaceId === null ? "Not in a workspace" : "Empty workspace";
};

const agentSummary = (entry: Entry): string =>
  (entry.runner === "ws" ? stepLabel(entry.wsRunner) : null) ?? plainSummary(entry);

const summary = (entry: Entry): string => {
  const attention = entry.loopRun?.attention;
  return attention ? attentionPrefix[attention] + agentSummary(entry) : agentSummary(entry);
};

/** "Started by …" for a parent on this environment, and where it runs when it's on another one (ADR 0082). */
const startedBy = (parentName: string | null, parentEnvironment: string | null): string | null => {
  if (parentEnvironment === null) {
    return parentName === null ? null : `Started by ${parentName}`;
  }
  return parentName === null ? `Started from ${parentEnvironment}` : `Started by ${parentName} on ${parentEnvironment}`;
};

export interface EntryRowProps {
  readonly entry: Entry;
  /** Dims the row, as for a context row shown only to reach its matches. */
  readonly muted?: boolean;
  /** The name of the agent it was started from, if that's shown beside it (ADR 0044). */
  readonly parentName?: string | null;
  /** The environment of the agent it was started from, when that's another environment (ADR 0082). */
  readonly parentEnvironment?: string | null;
  /** Makes the row a button; the tree passes none, since its item is clickable. */
  readonly onClick?: () => void;
  /** This row's item in the bulk run, when it has one. */
  readonly bulkStatus?: BulkItemStatus | undefined;
  readonly bulkAction?: BulkAction | undefined;
  /** Selection mode: "3 children selected" under the name; it is also the description of the row's checkbox. */
  readonly selectionHint?: string | null;
  /** The id the tree item's aria-describedby points at; the hint carries it. */
  readonly hintId?: string;
}

/** The bulk mark for a row: a spinner while it runs, a failed or not-started tag; nothing for the other states. */
const bulkMarkOf = (
  name: string,
  status: BulkItemStatus | undefined,
  action: BulkAction | undefined,
): JSX.Element | null => {
  if (status === "running") {
    return <Spinner size={16} label={`${action === "remove" ? "Removing" : "Resuming"} ${name}`} />;
  }
  if (status === "failed") {
    return <Tag tone="danger">failed</Tag>;
  }
  if (status === "cancelled") {
    return <Tag>not started</Tag>;
  }
  return null;
};

/** An agent as a list row: status dot and word, name, environment and state tags, the step line, and its age. The row is clickable through its tree item. */
export const EntryRow = ({
  entry,
  muted = false,
  parentName = null,
  parentEnvironment = null,
  onClick,
  bulkStatus,
  bulkAction,
  selectionHint = null,
  hintId,
}: EntryRowProps): JSX.Element => {
  const offline = !entry.environmentOnline;
  const stale = entry.environmentOnline && entry.snapshotStale;
  const parentLine = startedBy(parentName, parentEnvironment);
  const bulkMark = bulkMarkOf(entry.name, bulkStatus, bulkAction);
  const progress =
    entry.rollup !== null ? (
      <StepProgress
        label={`${entry.name} progress`}
        done={entry.rollup.done}
        total={entry.rollup.total}
        failed={isFailed(entry)}
      />
    ) : null;
  const row = (
    <ListRow
      muted={muted || entry.hidden || offline || stale}
      leading={<StatusDot status={dotStatusOf(entry.status)} label={statusLabels[entry.status]} />}
      primary={
        <span className={styles.primary}>
          <span className={styles.name}>{entry.name}</span>
          {entry.environment !== "local" && <Tag>{entry.environment}</Tag>}
          {offline && (
            <Tooltip title={`${entry.environment} is offline; the last known status is shown`}>
              <span>
                <Tag tone="warning">offline</Tag>
              </span>
            </Tooltip>
          )}
          {stale && (
            <Tooltip title={`${entry.environment} hasn't reported lately; the status may be old`}>
              <span>
                <Tag tone="warning">stale</Tag>
              </span>
            </Tooltip>
          )}
          {entry.hidden && <Tag>hidden</Tag>}
        </span>
      }
      secondary={
        <span className={styles.secondary}>
          {parentLine !== null && (
            <span className={styles.parent}>
              <ArrowReturnIcon />
              {parentLine}
            </span>
          )}
          <span>{statusLabels[entry.status]}</span>
          <span className={styles.summary}>{` · ${summary(entry)}`}</span>
          {entry.model !== null && <span className={styles.model}>{entry.model}</span>}
          {selectionHint !== null && (
            <span id={hintId} className={styles.hint}>
              {selectionHint}
            </span>
          )}
        </span>
      }
      meta={<span className={styles.age}>{age(entry.updatedAt ?? entry.createdAt)}</span>}
      trailing={
        bulkMark !== null ? (
          <>
            {bulkMark}
            {progress}
          </>
        ) : (progress ?? undefined)
      }
    />
  );
  if (onClick === undefined) {
    return row;
  }
  return (
    <button type="button" className={styles.button} onClick={onClick}>
      {row}
    </button>
  );
};
