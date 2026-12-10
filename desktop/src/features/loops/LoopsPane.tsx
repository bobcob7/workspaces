import { Button } from "@mui/material";
import { useState, type JSX } from "react";
import { toAppError, type AppError, type Loop, type NewLoop } from "../../api";
import { age, until } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { Banner } from "../../ui/Banner";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { EmptyState } from "../../ui/EmptyState";
import { PaneHeader, type PaneAction } from "../../ui/PaneHeader";
import type { MenuItemSpec } from "../../ui/OverflowMenu";
import { EditIcon, PauseIcon, PlayIcon, TrashIcon } from "../../ui/icons";
import { Tag } from "../../ui/Tag";
import { noticeShown, sectionChosen, selected } from "../ui/uiSlice";
import { Card, CodeBlock } from "./Card";
import { HistoryCard } from "./HistoryCard";
import { MemoryCard } from "./MemoryCard";
import { gateText } from "./gate";
import { loopLabel } from "./formValues";
import { LoopForm } from "./LoopForm";
import {
  addLoop,
  creatingCancelled,
  creatingStarted,
  editLoop,
  editingCancelled,
  editingStarted,
  removeLoop,
  runLoopNow,
  selectLoopBusy,
  selectLoopGroups,
  setLoopPaused,
} from "./loopsSlice";
import styles from "./LoopsPane.module.css";

const nextRun = (loop: Loop): string => {
  if (loop.paused || loop.nextRunAt === null) {
    return "paused";
  }
  return `${new Date(loop.nextRunAt).toLocaleString()} (${until(loop.nextRunAt)})`;
};

const LastRun = ({ loop, disabled }: { readonly loop: Loop; readonly disabled: boolean }): JSX.Element => {
  const dispatch = useAppDispatch();
  const run = loop.lastRun;
  if (run === null) {
    return <>never</>;
  }
  const started = age(run.startedAt);
  if (run.error !== null) {
    return (
      <>
        {started} · {run.error.message}
      </>
    );
  }
  if (run.workspace === null) {
    return <>{started}</>;
  }
  const workspace = run.workspace;
  return (
    <>
      {started} ·{" "}
      <button
        type="button"
        className={styles.link}
        disabled={disabled}
        onClick={() => {
          dispatch(sectionChosen("agents"));
          dispatch(selected(workspace));
        }}
      >
        {workspace}
      </button>
    </>
  );
};

const ScheduleCard = ({ loop, busy }: { readonly loop: Loop; readonly busy: boolean }): JSX.Element => (
  <Card title="Schedule">
    <dl className={styles.rows}>
      <dt>Every</dt>
      <dd>{loop.every}</dd>
      <dt>Next run</dt>
      <dd>{nextRun(loop)}</dd>
      <dt>Last run</dt>
      <dd>
        <LastRun loop={loop} disabled={busy} />
      </dd>
      <dt>Keep</dt>
      <dd>{`${loop.keep} runs' workspaces`}</dd>
    </dl>
  </Card>
);

const PromptCard = ({ loop }: { readonly loop: Loop }): JSX.Element => (
  <Card title="Prompt">
    <CodeBlock label="Prompt" text={loop.prompt} />
  </Card>
);

const ReposCard = ({ loop }: { readonly loop: Loop }): JSX.Element => (
  <Card title="Repos">
    {loop.specs.length === 0 ? (
      <p className={styles.muted}>No repos: each run gets an empty workspace</p>
    ) : (
      <div className={styles.chips}>
        {loop.specs.map((spec) => (
          <Tag key={spec}>{spec}</Tag>
        ))}
      </div>
    )}
  </Card>
);

const AgentCard = ({ loop }: { readonly loop: Loop }): JSX.Element => {
  const ws = loop.runner === "ws";
  const endpoint = loop.endpoint ?? "";
  return (
    <Card title="Agent">
      <dl className={styles.rows}>
        <dt>Runner</dt>
        <dd>{ws ? "ws runner" : loop.runner === "claude-headless" ? "Claude headless" : "Claude Code"}</dd>
        <dt>Model</dt>
        <dd>{loop.model ?? "Default"}</dd>
        {endpoint !== "" && (
          <>
            <dt>Endpoint</dt>
            <dd>{endpoint}</dd>
          </>
        )}
        {!ws && (
          <>
            <dt>Permission mode</dt>
            <dd>{loop.permissionMode ?? "Default"}</dd>
          </>
        )}
        <dt>Runs</dt>
        <dd>{loop.hidden ? "Hidden unless blocked" : "Shown in Agents"}</dd>
      </dl>
    </Card>
  );
};

const GateCard = ({ loop }: { readonly loop: Loop }): JSX.Element => (
  <Card title="Gate script">
    {loop.script === null ? (
      <p className={styles.muted}>No gate script: every due run starts.</p>
    ) : (
      <>
        <CodeBlock label="Gate script" text={loop.script} />
        <dl className={styles.rows}>
          <dt>Timeout</dt>
          <dd>{loop.scriptTimeout ?? "1m"}</dd>
          <dt>Last check</dt>
          <dd>{gateText(loop.lastGate)}</dd>
        </dl>
      </>
    )}
  </Card>
);

const VarsCard = ({ loop }: { readonly loop: Loop }): JSX.Element => {
  const entries = Object.entries(loop.vars).sort(([a], [b]) => a.localeCompare(b));
  return (
    <Card title="Variables">
      {entries.length === 0 ? (
        <p className={styles.muted}>No variables</p>
      ) : (
        <table className={styles.varsTable}>
          <thead>
            <tr>
              <th scope="col">Key</th>
              <th scope="col">Value</th>
            </tr>
          </thead>
          <tbody>
            {entries.map(([key, value]) => (
              <tr key={key}>
                <td className={styles.mono}>{key}</td>
                <td className={styles.mono}>{value}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Card>
  );
};

/** Busy and offline loops keep their actions visible; the reason is the tooltip and the accessible description. */
const BUSY_REASON = "Working…";

/** One loop: its header actions (Run now, Pause or Resume, Edit, and Delete… in ⋯) and a card per setting group. */
const LoopDetail = ({ loop }: { readonly loop: Loop }): JSX.Element => {
  const dispatch = useAppDispatch();
  const unavailable = useAppSelector((s) => selectLoopBusy(s, loop.name, loop.environment));
  const online = useAppSelector((s) => selectLoopGroups(s).find((g) => g.environment === loop.environment)?.online !== false);
  const reason = useAppSelector((s) => selectLoopGroups(s).find((g) => g.environment === loop.environment)?.reason ?? "");
  const busy = unavailable || !online;
  const reasonText = !online ? reason : unavailable ? BUSY_REASON : undefined;
  const label = loopLabel(loop);
  const [confirming, setConfirming] = useState(false);

  const togglePause = async (): Promise<void> => {
    const result = await dispatch(setLoopPaused({ name: loop.name, paused: !loop.paused, environment: loop.environment }));
    if (!setLoopPaused.fulfilled.match(result)) {
      return;
    }
    dispatch(
      loop.paused
        ? noticeShown({ severity: "success", message: `Resumed ${label}` })
        : noticeShown({
            severity: "success",
            message: `Paused ${label}`,
            undo: { kind: "resumeLoop", target: loop.name, value: loop.environment },
          }),
    );
  };

  // A failed delete keeps the dialog open; the message is an Error so the dialog shows it.
  const deleteLoop = async (): Promise<void> => {
    const result = await dispatch(removeLoop({ name: loop.name, environment: loop.environment, confirmed: true }));
    if (removeLoop.rejected.match(result)) {
      throw new Error(toAppError(result.payload ?? result.error).message);
    }
  };

  const actions: readonly PaneAction[] = [
    {
      id: "run",
      label: "Run now",
      icon: <PlayIcon />,
      disabledReason: reasonText,
      onSelect: () => void dispatch(runLoopNow({ name: loop.name, environment: loop.environment })),
    },
    {
      id: "pause",
      label: loop.paused ? "Resume" : "Pause",
      icon: loop.paused ? <PlayIcon /> : <PauseIcon />,
      disabledReason: reasonText,
      onSelect: () => void togglePause(),
    },
    {
      id: "edit",
      label: "Edit",
      icon: <EditIcon />,
      disabledReason: reasonText,
      onSelect: () => dispatch(editingStarted()),
    },
  ];
  const overflow: readonly MenuItemSpec[] = [
    { divider: true },
    {
      label: "Delete…",
      icon: <TrashIcon />,
      danger: true,
      disabledReason: reasonText,
      onSelect: () => setConfirming(true),
    },
  ];

  return (
    <section className={styles.root} aria-label={label}>
      <PaneHeader
        title={label}
        tags={
          <>
            {loop.title.trim() !== "" && <Tag>{loop.name}</Tag>}
            <Tag tone={loop.paused ? "neutral" : "success"}>{loop.paused ? "Paused" : "Active"}</Tag>
            {loop.environment !== "local" && <Tag>{loop.environment}</Tag>}
            {loop.stale && online && <Tag tone="warning">Stale</Tag>}
          </>
        }
        actions={actions}
        overflow={overflow}
      />
      {!online && <Banner severity="warning">{`${reason}. Loops on ${loop.environment} don't run while it is offline; missed runs are skipped, not made up`}</Banner>}
      <div className={styles.body}>
        <ScheduleCard loop={loop} busy={busy} />
        <PromptCard loop={loop} />
        <ReposCard loop={loop} />
        <AgentCard loop={loop} />
        <GateCard loop={loop} />
        <VarsCard loop={loop} />
        {online ? (
          <>
            <MemoryCard loop={loop} />
            <HistoryCard loop={loop} />
          </>
        ) : (
          <Card title="History and memory">
            <p className={styles.muted}>{reason}</p>
          </Card>
        )}
      </div>
      <ConfirmDialog
        open={confirming}
        title={`Delete loop ${label}?`}
        confirmLabel="Delete"
        tone="danger"
        onConfirm={() => deleteLoop()}
        onClose={() => setConfirming(false)}
      >
        Its runs' workspaces stay.
      </ConfirmDialog>
    </section>
  );
};

/** The new-loop form, the loop's edit form, the selected loop, or what Loops is for when there's none. */
export const LoopsPane = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const creating = useAppSelector((s) => s.loops.creating);
  const editing = useAppSelector((s) => s.loops.editing);
  const formError = useAppSelector((s) => s.loops.formError);
  const submitting = useAppSelector((s) => s.loops.submitting);
  const selectedName = useAppSelector((s) => s.loops.selected);
  const selectedEnvironment = useAppSelector((s) => s.loops.selectedEnvironment);
  const loop = useAppSelector((s) => s.loops.byEnvironment[selectedEnvironment]?.items.find((l) => l.name === selectedName));
  // Resolves to the error when the save failed, null when it was saved; the form shows the error and a remote confirm keeps open.
  const save = async (request: NewLoop, action: typeof addLoop | typeof editLoop): Promise<AppError | null> => {
    const result = await dispatch(action(request));
    return action.rejected.match(result) ? (result.payload ?? null) : null;
  };
  if (creating) {
    return (
      <LoopForm
        error={formError}
        submitting={submitting}
        onSubmit={(request) => save(request, addLoop)}
        onCancel={() => dispatch(creatingCancelled())}
      />
    );
  }
  if (loop !== undefined && editing) {
    return (
      <LoopForm
        key={loop.name}
        loop={loop}
        error={formError}
        submitting={submitting}
        onSubmit={(request) => save(request, editLoop)}
        onCancel={() => dispatch(editingCancelled())}
      />
    );
  }
  if (loop !== undefined) {
    return <LoopDetail key={loop.name} loop={loop} />;
  }
  return (
    <div className={styles.empty}>
      <EmptyState title="Select a loop, or add one." action={<Button variant="outlined" onClick={() => dispatch(creatingStarted())}>New loop…</Button>} />
    </div>
  );
};
