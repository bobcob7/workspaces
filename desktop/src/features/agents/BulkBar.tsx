import { Button, Checkbox, LinearProgress } from "@mui/material";
import { useLayoutEffect, useRef, type JSX, type RefObject } from "react";
import { DisabledReason } from "../../ui/DisabledReason";
import { Disclosure } from "../../ui/Disclosure";
import type { BulkItemStatus, BulkRun } from "./bulkSlice";
import type { BulkPlan, SkippedItem } from "./selection";
import styles from "./BulkBar.module.css";

const SELECT_FIRST = "Select agents to resume or remove them.";
const NONE_RESUMABLE = "None of the selected agents can be resumed.";
const NONE_REMOVABLE = "None of the selected agents can be removed.";

const settledStatuses: ReadonlySet<BulkItemStatus> = new Set<BulkItemStatus>(["done", "failed", "cancelled"]);

const SkippedList = ({ id, title, skipped }: { readonly id: string; readonly title: string; readonly skipped: readonly SkippedItem[] }): JSX.Element | null =>
  skipped.length === 0 ? null : (
    <Disclosure id={id} level="row" title={title} count={skipped.length}>
      <ul className={styles.list}>
        {skipped.map(({ entry, reason }) => (
          <li key={entry.key}>{`${entry.name} — ${reason}`}</li>
        ))}
      </ul>
    </Disclosure>
  );

/** Publishes the bar's height as --bulk-bar-height so the phone toast stack can sit above it. */
const useBarHeightVariable = (): RefObject<HTMLElement | null> => {
  const ref = useRef<HTMLElement | null>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    const root = document.documentElement;
    if (el === null) {
      return undefined;
    }
    const publish = (): void => root.style.setProperty("--bulk-bar-height", `${el.offsetHeight}px`);
    publish();
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(publish);
    observer?.observe(el);
    return () => {
      observer?.disconnect();
      root.style.removeProperty("--bulk-bar-height");
    };
  });
  return ref;
};

/** One selected agent in the Selected agents panel. */
export interface SelectedAgent {
  readonly key: string;
  readonly name: string;
  /** The agent it was started from, when it has one. */
  readonly parentName: string | null;
  /** Its row is on screen. */
  readonly shown: boolean;
}

export interface BulkBarProps {
  readonly selectedCount: number;
  /** Every selected agent in tree order, for the Selected agents panel. */
  readonly selectedAgents: readonly SelectedAgent[];
  /** Unchecking an agent in the panel: removes it and its descendants. */
  readonly onToggleSelected: (key: string) => void;
  readonly resumePlan: BulkPlan;
  readonly removePlan: BulkPlan;
  /** Shows progress while !run.finished. */
  readonly run: BulkRun | null;
  readonly onResume: () => void;
  /** Opens the confirmation. */
  readonly onRemove: () => void;
  readonly onStop: () => void;
}

/** The bulk actions for the selected agents, or the progress of a run; sticky at the bottom of the list column. */
export const BulkBar = ({ selectedCount, selectedAgents, onToggleSelected, resumePlan, removePlan, run, onResume, onRemove, onStop }: BulkBarProps): JSX.Element => {
  const barRef = useBarHeightVariable();
  if (run !== null && !run.finished) {
    const n = run.items.length;
    const settled = run.items.filter((item) => settledStatuses.has(item.status)).length;
    const verb = run.action === "remove" ? "Removing" : "Resuming";
    const current = run.action === "resume" ? run.items.find((item) => item.status === "running") : undefined;
    return (
      <section ref={barRef} aria-label="Bulk actions" className={styles.bar}>
        <div className={styles.progress}>
          <p className={styles.status}>{current === undefined ? `${verb}… ${settled} of ${n}` : `${verb}… ${settled} of ${n} · ${current.name}`}</p>
          <LinearProgress
            variant="determinate"
            value={n === 0 ? 0 : (settled / n) * 100}
            aria-label="Bulk progress"
          />
        </div>
        <div className={styles.actions}>
          <Button className={styles.action} loading={run.stopping} disabled={run.stopping} onClick={onStop}>
            Stop
          </Button>
        </div>
      </section>
    );
  }

  const r = resumePlan.items.length;
  const t = removePlan.total;
  const nothingSelected = selectedCount === 0;
  const resumeDisabled = nothingSelected || r === 0;
  const removeDisabled = nothingSelected || t === 0;
  // With nothing selected, one reason covers both buttons; otherwise each disabled button has its own.
  const reasonFor = (none: boolean, id: string): string | undefined => (nothingSelected ? "bulk-reason-select" : none ? id : undefined);

  return (
    <section ref={barRef} aria-label="Bulk actions" className={styles.bar}>
      <div className={styles.actions}>
        <Button
          className={styles.action}
          disabled={resumeDisabled}
          aria-describedby={reasonFor(r === 0, "bulk-reason-resume")}
          onClick={onResume}
        >
          {r === 0 ? "Resume" : `Resume ${r}`}
        </Button>
        <Button
          className={styles.action}
          variant="outlined"
          color="error"
          disabled={removeDisabled}
          aria-describedby={reasonFor(t === 0, "bulk-reason-remove")}
          onClick={onRemove}
        >
          {t === 0 ? "Remove…" : `Remove ${t}…`}
        </Button>
      </div>
      {selectedAgents.length === 0 ? null : (
        <Disclosure id="bulk-selected" level="row" title="Selected agents" count={selectedAgents.length}>
          <ul className={styles.selectedList} aria-label="Selected agents">
            {selectedAgents.map(({ key, name, parentName, shown }) => (
              <li key={key} className={styles.selectedItem}>
                <Checkbox
                  size="small"
                  className={styles.selectedCheck}
                  checked
                  onChange={() => onToggleSelected(key)}
                  slotProps={{ input: { "aria-label": name } }}
                />
                <span className={styles.selectedText}>
                  <span>{name}</span>
                  {parentName === null ? null : <span className={styles.muted}>{`under ${parentName}`}</span>}
                  {shown ? null : <span className={styles.muted}>not shown</span>}
                </span>
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
      {nothingSelected ? <DisabledReason id="bulk-reason-select">{SELECT_FIRST}</DisabledReason> : null}
      {nothingSelected || r !== 0 ? null : <DisabledReason id="bulk-reason-resume">{NONE_RESUMABLE}</DisabledReason>}
      {nothingSelected || t !== 0 ? null : <DisabledReason id="bulk-reason-remove">{NONE_REMOVABLE}</DisabledReason>}
      {resumePlan.skipped.length === 0 && removePlan.skipped.length === 0 ? null : (
        <div className={styles.skipped}>
          <SkippedList id="bulk-skipped-resume" title="Can't be resumed" skipped={resumePlan.skipped} />
          <SkippedList id="bulk-skipped-remove" title="Can't be removed" skipped={removePlan.skipped} />
        </div>
      )}
    </section>
  );
};
