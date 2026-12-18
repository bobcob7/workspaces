import { Alert, Button, CircularProgress, TextField } from "@mui/material";
import { useEffect, useRef, useState, type JSX, type KeyboardEvent } from "react";
import type { AskMark } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { Drawer } from "../../ui/Drawer";
import { CheckIcon } from "../../ui/icons";
import { MarkdownText } from "../conversation/ConversationView";
import { toRows, type Row } from "../conversation/rows";
import { sectionChosen, selected } from "../ui/uiSlice";
import { askDialogClosed, askDraftChanged, askMarked, askModeWarning, isDenial, isReadyReply, sendAskQuestion, type AskDialogState } from "./askSlice";
import { askAboutPr } from "./reviewsSlice";
import styles from "./AskDialog.module.css";

type Marks = Readonly<Partial<Record<AskMark, number>>>;

const sinceStart = (at: number, t0: number): string => `+${Math.max(0, Math.round(at - t0))} ms`;

/** Timing rows for the debug pane: every known mark, workspace marks included, sorted by time. */
const timingRows = (dialog: AskDialogState): readonly (readonly [string, number])[] => {
  const desktop: Marks = { ...dialog.timings?.desktop, ...dialog.marks };
  const rows: [string, number][] = [];
  for (const [name, at] of Object.entries(desktop)) {
    if (at !== undefined) rows.push([name, at]);
  }
  const ws = dialog.timings?.ws;
  if (ws) {
    rows.push(["ws_started", ws.ws_started], ["workspace_ready", ws.workspace_ready], ["session_started", ws.session_started]);
  }
  return rows.sort((a, b) => a[1] - b[1]);
};

const Phase = ({ done, label, detail }: { readonly done: boolean; readonly label: string; readonly detail: JSX.Element | string }): JSX.Element => (
  <li className={styles.phase}>
    <span className={styles.phaseIcon} aria-hidden="true">
      {done ? <CheckIcon /> : <CircularProgress size={16} />}
    </span>
    <span className={styles.phaseText}>
      <span>{label}</span>
      <span className={styles.muted}>{detail}</span>
    </span>
  </li>
);

/** How much of a denial's message the one-line row shows. */
const denialChars = 120;

/** What the dialog shows of the conversation: the answer, the tools used, and the refusals. Thinking and tool results are left out. */
const ConversationRow = ({ row, about, first }: { readonly row: Row; readonly about: string; readonly first: boolean }): JSX.Element | null => {
  if (row.kind === "tool") {
    if (row.result !== null && isDenial(row.result)) {
      return (
        <div className={`${styles.row} ${styles.denied}`}>{`Denied: ${row.use.summary} — ${row.result.text.slice(0, denialChars).replaceAll("\n", " ")}`}</div>
      );
    }
    return (
      <div className={`${styles.row} ${styles.tool}`}>
        <span className={styles.toolName}>{row.use.name}</span> {row.use.summary}
      </div>
    );
  }
  if (row.kind !== "message") return null;
  if (row.item.kind === "user") {
    return first ? (
      <div className={`${styles.row} ${styles.muted}`}>{`Asked Claude about ${about}`}</div>
    ) : (
      <div className={`${styles.row} ${styles.userRow}`}>
        <MarkdownText text={row.item.text} />
      </div>
    );
  }
  if (row.item.kind === "assistant") {
    return (
      <div className={styles.row}>
        <MarkdownText text={row.item.text} />
      </div>
    );
  }
  return null;
};

const isReadyRow = (row: Row | undefined): boolean => row?.kind === "message" && row.item.kind === "assistant" && isReadyReply(row.item.text);

/** The conversation so far, scrolled to the bottom while the reader is there. */
const AskConversation = ({ dialog }: { readonly dialog: AskDialogState }): JSX.Element | null => {
  const session = dialog.started?.session ?? null;
  const items = useAppSelector((s) => (session === null ? undefined : s.conversations.bySession[session]?.items));
  const list = useRef<HTMLDivElement>(null);
  const atBottom = useRef(true);
  useEffect(() => {
    const el = list.current;
    if (el !== null && atBottom.current) el.scrollTop = el.scrollHeight;
  }, [items]);
  if (items === undefined || items.length === 0) return null;
  const rows = toRows(items);
  const firstUser = rows.findIndex((row) => row.kind === "message" && row.item.kind === "user");
  // The startup "ready" reply is the session's first text, before any question: it is the phase's news, not an answer.
  const secondUser = rows.findIndex((row, i) => i > firstUser && row.kind === "message" && row.item.kind === "user");
  const firstText = rows.findIndex((row) => row.kind === "message" && row.item.kind === "assistant");
  const readyReply = firstText !== -1 && (secondUser === -1 || firstText < secondUser) && isReadyRow(rows[firstText]) ? firstText : -1;
  return (
    <div
      ref={list}
      className={styles.conversation}
      role="log"
      aria-label="Conversation"
      onScroll={(e) => {
        const el = e.currentTarget;
        atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
      }}
    >
      {rows.map((row, i) =>
        i === readyReply ? null : (
          <ConversationRow key={row.kind === "tool" ? row.use.id : row.kind === "message" ? row.item.id : i} row={row} about={dialog.about} first={i === firstUser} />
        ),
      )}
    </div>
  );
};

const AskBody = ({ dialog, elapsed }: { readonly dialog: AskDialogState; readonly elapsed: number }): JSX.Element => {
  const dispatch = useAppDispatch();
  const pr = useAppSelector((s) => s.reviews.view?.prs.find((p) => p.key === dialog.prKey));
  const t0 = dialog.marks.t0 ?? 0;
  const ready = dialog.phase === "ready";
  const failed = dialog.phase === "failed";
  const starting = dialog.phase === "starting";
  const ws = dialog.timings?.ws ?? null;
  const firstAnswer = dialog.marks.first_answer ?? dialog.timings?.desktop.first_answer;
  const idleAt = dialog.marks.ready_for_input ?? dialog.timings?.desktop.ready_for_input;
  const idle = idleAt !== undefined;
  const asked = dialog.sent || dialog.held !== null;
  const ipc = dialog.marks.ipc_returned;
  const modeWarning = askModeWarning(dialog);
  const canSend = !failed && !dialog.sending && dialog.draft.trim() !== "";
  const send = (): void => {
    if (!canSend) return;
    void dispatch(sendAskQuestion(dialog.draft));
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>): void => {
    if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
      event.preventDefault();
      send();
    }
  };
  const openConversation = (): void => {
    if (dialog.started === null) return;
    dispatch(sectionChosen("agents"));
    dispatch(selected(dialog.started.id));
    dispatch(askDialogClosed());
  };
  const copyTimings = (): void => {
    void navigator.clipboard.writeText(JSON.stringify(dialog.timings ?? dialog.marks, null, 2)).catch(() => undefined);
  };
  const phases = (
    <>
      {starting || ready ? (
        <Phase
          done={ready}
          label="Creating the workspace and starting Claude"
          detail={ready && ipc !== undefined ? `${Math.max(0, Math.round(ipc - t0))} ms` : `${elapsed} s`}
        />
      ) : null}
      {ready && ws !== null ? (
        <>
          <Phase done label="Workspace ready" detail={`${Math.max(0, Math.round(ws.workspace_ready - ws.ws_started))} ms`} />
          <Phase done label="Claude accepted the session" detail={`${Math.max(0, Math.round(ws.session_started - ws.workspace_ready))} ms`} />
        </>
      ) : null}
      {ready ? (
        <Phase
          done={idle}
          label="Ready for a question (session idle)"
          detail={idleAt !== undefined ? sinceStart(idleAt, t0) : "waiting for Claude"}
        />
      ) : null}
      {ready ? (
        <Phase
          done={firstAnswer !== undefined}
          label="First answer to your question"
          detail={firstAnswer !== undefined ? sinceStart(firstAnswer, t0) : asked ? "waiting for Claude" : "waiting for your question"}
        />
      ) : null}
    </>
  );
  return (
    <div className={styles.form}>
      {modeWarning !== null ? <Alert severity="warning">{modeWarning}</Alert> : null}
      {ready ? (
        <details className={styles.phaseDetails}>
          <summary className={styles.phaseSummary}>Ready for your question</summary>
          <ol className={styles.phases}>{phases}</ol>
        </details>
      ) : (
        <ol className={styles.phases}>{phases}</ol>
      )}
      {ready ? <AskConversation dialog={dialog} /> : null}
      {dialog.error !== null ? <Alert severity="error">{dialog.error.message}</Alert> : null}
      {dialog.followError !== null ? <Alert severity="error">{dialog.followError.message}</Alert> : null}
      <div className={styles.compose}>
      <TextField
        label="Your question"
        multiline
        minRows={3}
        maxRows={8}
        fullWidth
        value={dialog.draft}
        disabled={failed}
        onChange={(e) => dispatch(askDraftChanged(e.target.value))}
        onKeyDown={onKeyDown}
        slotProps={{ inputLabel: { shrink: true } }}
      />
      {starting ? (
        <span className={styles.muted}>Claude is starting; your question is sent as soon as it's ready.</span>
      ) : null}
      <div className={styles.actions}>
        {failed ? (
          <>
            <Button className={styles.tap} onClick={() => dispatch(askDialogClosed())}>
              Close
            </Button>
            <Button
              className={styles.tap}
              variant="contained"
              disabled={pr === undefined}
              onClick={() => {
                if (pr !== undefined) void dispatch(askAboutPr(pr));
              }}
            >
              Try again
            </Button>
          </>
        ) : (
          <>
            {ready ? (
              <Button className={styles.tap} onClick={openConversation}>
                Open conversation
              </Button>
            ) : null}
            <Button className={styles.tap} variant="contained" disabled={!canSend} onClick={send}>
              {starting ? "Send when ready" : "Send"}
            </Button>
          </>
        )}
      </div>
      </div>
      <details className={styles.timings}>
        <summary className={styles.tap}>Timings</summary>
        <ul className={styles.timingList}>
          {timingRows(dialog).map(([name, at]) => (
            <li key={name} className={styles.timingRow}>
              <code>{name}</code>
              <span>{sinceStart(at, t0)}</span>
            </li>
          ))}
        </ul>
        <Button className={styles.tap} onClick={copyTimings}>
          Copy JSON
        </Button>
      </details>
    </div>
  );
};

/** Ask Claude about a pull request: the workspace and session start here, and the question is typed once Claude is ready. */
export const AskDialog = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const dialog = useAppSelector((s) => s.ask.dialog);
  const t0 = dialog?.marks.t0;
  const starting = dialog?.phase === "starting";
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!starting) return;
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [starting]);
  useEffect(() => {
    if (t0 === undefined) return;
    const frame = requestAnimationFrame(() => dispatch(askMarked({ mark: "dialog_painted", at: Date.now() })));
    return () => cancelAnimationFrame(frame);
  }, [dispatch, t0]);
  const elapsed = t0 === undefined ? 0 : Math.max(0, Math.floor((now - t0) / 1000));
  const title = dialog === null ? "Ask Claude" : `Ask Claude about ${dialog.about}`;
  return (
    <Drawer open={dialog !== null && !dialog.hidden} title={title} onClose={() => dispatch(askDialogClosed())}>
      {dialog !== null ? <AskBody dialog={dialog} elapsed={elapsed} /> : null}
    </Drawer>
  );
};
