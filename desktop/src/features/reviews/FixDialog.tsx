import { Alert, Button, CircularProgress, Radio, TextField } from "@mui/material";
import { useState, type JSX, type ReactNode } from "react";
import type { FixPlan, FixTarget } from "../../api";
import { Drawer } from "../../ui/Drawer";
import { Kbd } from "../../ui/Kbd";
import { useShortcut } from "../../ui/shortcuts";
import { useAppDispatch, useAppSelector } from "../../store";
import { dotStatusOf, statusLabels } from "../agents/status";
import { StatusDot } from "../../ui/StatusDot";
import { fixDialogClosed, sendFix } from "./actionsSlice";
import styles from "./ActionDialogs.module.css";

const plural = (count: number, word: string): string => `${count} ${word}${count === 1 ? "" : "s"}`;

interface TargetProps {
  readonly value: FixTarget;
  readonly chosen: boolean;
  readonly disabled: boolean;
  readonly label: string;
  readonly onChoose: (target: FixTarget) => void;
  readonly children: ReactNode;
}

const TargetOption = ({ value, chosen, disabled, label, onChoose, children }: TargetProps): JSX.Element => (
  <label className={styles.target} data-chosen={chosen} aria-disabled={disabled}>
    <Radio
      size="small"
      checked={chosen}
      disabled={disabled}
      onChange={() => onChoose(value)}
      slotProps={{ input: { "aria-label": label } }}
    />
    <span className={styles.targetText}>{children}</span>
  </label>
);

const messageFor = (plan: FixPlan, target: FixTarget): string =>
  target === "requester" ? plan.requesterMessage : plan.agentMessage;

interface FormProps {
  readonly plan: FixPlan;
  readonly title: string;
}

const Form = ({ plan, title }: FormProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const dialog = useAppSelector((s) => s.actions.fix);
  const repo = dialog?.repo;
  // A new fix agent follows the repo's CLAUDE.md and runs its code, so only a watched repo gets one.
  const watched = useAppSelector((s) => s.reviews.view?.repos.some((r) => r.id === repo && r.watch) === true);
  const requester = plan.requester;
  const initial: FixTarget = !watched && requester !== null ? "requester" : plan.target;
  const [picked, setTarget] = useState<FixTarget>(initial);
  const [message, setMessage] = useState(messageFor(plan, initial));
  // Nothing is selected rather than a choice that is disabled.
  const target = !watched && (picked === "agent" || requester?.available !== true) ? null : picked;
  const sending = dialog?.sending ?? false;
  const canSend = !sending && target !== null && message.trim() !== "" && !(target === "requester" && requester?.available !== true);
  const choose = (next: FixTarget): void => {
    // An edited message stays; an untouched one follows the target.
    if (message === messageFor(plan, picked)) {
      setMessage(messageFor(plan, next));
    }
    setTarget(next);
  };
  const send = (): void => {
    if (dialog !== null && target !== null) {
      void dispatch(sendFix({ prKey: dialog.prKey, repo: dialog.repo, ref: dialog.ref, plan, target, message }));
    }
  };
  // Mod+Enter sends, as the button does (A17); it does nothing while the button is disabled.
  useShortcut("Mod+Enter", () => {
    if (canSend) {
      send();
    }
  });
  const sendLabel = target === "requester" && requester !== null ? `Send to ${requester.workspaceId}` : "Start fix agent";
  return (
    <Drawer
      open
      title={title}
      width="wide"
      busy={sending}
      onClose={() => dispatch(fixDialogClosed())}
      footer={
        <>
          <Button onClick={() => dispatch(fixDialogClosed())} disabled={sending}>
            Cancel
          </Button>
          <Button variant="contained" onClick={send} disabled={!canSend} loading={sending}>
            {sendLabel}
            <span className={styles.hint} aria-hidden="true">
              <Kbd keys="Mod+Enter" />
            </span>
          </Button>
        </>
      }
    >
      <div className={styles.content}>
        {requester !== null && (
          <TargetOption
            value="requester"
            chosen={target === "requester"}
            disabled={!requester.available}
            label={`Send to ${requester.workspaceId}`}
            onChoose={choose}
          >
            <span className={styles.targetName}>
              Send to {requester.workspaceId}
              {requester.status !== null && (
                <StatusDot status={dotStatusOf(requester.status)} label={statusLabels[requester.status]} showLabel />
              )}
              {requester.reason !== null && <span className={styles.muted}>{requester.reason}</span>}
            </span>
            <span className={styles.muted}>
              The agent that requested this review. It reads your decisions with{" "}
              <code className={styles.mono}>ws review report --decided fix</code>.
            </span>
          </TargetOption>
        )}
        <TargetOption value="agent" chosen={target === "agent"} disabled={!watched} label="Start a fix agent" onChoose={choose}>
          <span className={styles.targetName}>Start a fix agent</span>
          <span className={styles.command}>{plan.agent.command}</span>
          {plan.agent.branch !== null && (
            <span className={styles.muted}>
              The pull request comes from a fork, so the agent starts at the reviewed commit and pushes{" "}
              <code className={styles.mono}>{plan.agent.branch}</code> to origin.
            </span>
          )}
        </TargetOption>
        {!watched && (
          <Alert severity="info">
            Fix agents aren't started for a repo you don't watch: the agent would follow its CLAUDE.md and run its code. Watch the repo to
            start one.
          </Alert>
        )}
        {dialog?.environment !== undefined && dialog.environment !== "local" && (
          <span className={styles.muted}>The fix agent runs on this machine</span>
        )}
        <TextField
          label="Message"
          multiline
          minRows={6}
          maxRows={16}
          value={message}
          onChange={(e) => setMessage(e.target.value)}
          slotProps={{ htmlInput: { className: styles.mono } }}
        />
        {dialog?.error != null && <Alert severity="error">{dialog.error.message}</Alert>}
      </div>
    </Drawer>
  );
};

/** Fix N…: whom to send the findings decided fix to, and the short message (report.md). */
export const FixDialog = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const dialog = useAppSelector((s) => s.actions.fix);
  const count = dialog?.plan?.findings.length;
  const title = count === undefined ? "Fix findings" : `Fix ${plural(count, "finding")}`;
  if (dialog?.plan) {
    return <Form key={`${dialog.prKey}@${dialog.ref}`} plan={dialog.plan} title={title} />;
  }
  return (
    <Drawer
      open={dialog !== null}
      title={title}
      width="wide"
      busy={dialog?.sending === true}
      onClose={() => dispatch(fixDialogClosed())}
    >
      <div className={styles.loading}>
        {dialog?.error != null ? (
          <Alert severity="error">{dialog.error.message}</Alert>
        ) : (
          <CircularProgress size={20} aria-label="Reading the review" />
        )}
      </div>
    </Drawer>
  );
};
