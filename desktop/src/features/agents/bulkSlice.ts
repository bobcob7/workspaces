import { createSlice, type PayloadAction } from "@reduxjs/toolkit";
import type { AppError, Entry } from "../../api";
import type { RootState } from "../../store";
import { createAppThunk } from "../../thunk";
import type { UndoHandler } from "../../undo";
import { closeTerminal } from "../terminals/terminalsSlice";
import { noticeShown, selected, sectionChosen } from "../ui/uiSlice";
import { fetchEntries } from "./agentsSlice";
import { BULK_CONCURRENCY, runBounded, summarize, type BulkOutcome, type BulkTask } from "./bulk";
import { allSelected, selectionEnded, selectionStarted } from "./selectionSlice";
import { ancestorKeys, parentOf } from "./tree";
import { eligibilityContext, planBulk, type BulkAction, type BulkPlan, type EligibilityContext } from "./selection";

export type BulkItemStatus = "queued" | "running" | "done" | "failed" | "cancelled";

export interface BulkItem {
  readonly key: string;
  readonly name: string;
  readonly status: BulkItemStatus;
  readonly error: AppError | null;
  /** Keys removed with it (remove only). */
  readonly included: readonly string[];
  /** Remove only: false when every descendant went with it, true when it was removed on its own. */
  readonly keepChildren: boolean;
  /** Remove with keepChildren: keys of the direct children that became top-level agents. */
  readonly kept: readonly string[];
}

export interface BulkRun {
  readonly id: string; // "bulk-1", "bulk-2", … from BulkState.nextRunId
  readonly action: BulkAction;
  readonly items: readonly BulkItem[];
  readonly skipped: number;
  readonly stopping: boolean;
  readonly finished: boolean;
}

export interface BulkState {
  readonly run: BulkRun | null;
  /** The remove confirmation is open for these keys (screen order). */
  readonly confirmKeys: readonly string[] | null;
  /** The number the next run's id ends with; per store, so ids are deterministic. */
  readonly nextRunId: number;
}

const initialState: BulkState = { run: null, confirmKeys: null, nextRunId: 1 };

const isUnsettled = (item: BulkItem): boolean => item.status === "queued" || item.status === "running";

const withItem = (run: BulkRun, key: string, change: (item: BulkItem) => BulkItem): BulkRun => ({
  ...run,
  items: run.items.map((item) => (item.key === key ? change(item) : item)),
});

const bulkSlice = createSlice({
  name: "bulk",
  initialState,
  reducers: {
    runStarted: (
      state,
      action: PayloadAction<{
        readonly action: BulkAction;
        readonly items: readonly BulkItem[];
        readonly skipped: number;
      }>,
    ): BulkState => ({
      ...state,
      run: {
        id: `bulk-${state.nextRunId}`,
        action: action.payload.action,
        items: action.payload.items,
        skipped: action.payload.skipped,
        stopping: false,
        finished: false,
      },
      confirmKeys: null,
      nextRunId: state.nextRunId + 1,
    }),
    itemStarted: (state, action: PayloadAction<string>): BulkState =>
      state.run === null ? state : { ...state, run: withItem(state.run, action.payload, (item) => ({ ...item, status: "running" })) },
    itemSettled: (state, action: PayloadAction<BulkOutcome>): BulkState => {
      if (state.run === null) {
        return state;
      }
      const outcome = action.payload;
      return {
        ...state,
        run: withItem(state.run, outcome.key, (item) => ({
          ...item,
          status: outcome.status,
          error: outcome.status === "failed" ? outcome.error : null,
        })),
      };
    },
    /** Stop: no queued item starts; the queued ones are cancelled now, running ones finish. */
    stopRequested: (state): BulkState => {
      if (state.run === null || state.run.finished) {
        return state;
      }
      const run = state.run;
      return {
        ...state,
        run: {
          ...run,
          stopping: true,
          items: run.items.map((item): BulkItem => (item.status === "queued" ? { ...item, status: "cancelled" } : item)),
        },
      };
    },
    runFinished: (state): BulkState => (state.run === null ? state : { ...state, run: { ...state.run, finished: true } }),
    removeConfirmOpened: (state, action: PayloadAction<readonly string[]>): BulkState => ({
      ...state,
      confirmKeys: action.payload,
    }),
    removeConfirmClosed: (state): BulkState => ({ ...state, confirmKeys: null }),
  },
});

export const bulkReducer = bulkSlice.reducer;

export const { runStarted, itemStarted, itemSettled, runFinished, stopRequested, removeConfirmOpened, removeConfirmClosed } =
  bulkSlice.actions;

/** eligibilityContext over the store's state; for thunks only (components use eligibilityContext + useMemo). */
export const eligibilityContextFor = (state: RootState): ((entry: Entry) => EligibilityContext) =>
  eligibilityContext({
    busy: state.agents.busy,
    environments: state.environments.items,
    run: state.bulk.run,
    now: Date.now(),
  });

/**
 * One line per failed item whose fate depends on a handled parent. Resume: its nearest ancestor in the run was resumed.
 * Remove: its direct parent was removed with keepChildren, so only then did it become a top-level agent.
 */
const childNotes = (
  plan: BulkPlan,
  entries: readonly Entry[],
  outcomes: readonly BulkOutcome[],
  names: Readonly<Record<string, string>>,
): string[] => {
  const status = new Map(outcomes.map((o) => [o.key, o.status] as const));
  const keeping = new Set(plan.items.filter((item) => item.keepChildren).map((item) => item.entry.key));
  const notes: string[] = [];
  for (const outcome of outcomes) {
    if (outcome.status !== "failed") {
      continue;
    }
    const child = names[outcome.key] ?? outcome.key;
    if (plan.action === "resume") {
      const parent = ancestorKeys(entries, outcome.key).find((key) => status.has(key));
      if (parent !== undefined && status.get(parent) === "done") {
        notes.push(`${child} failed before its parent ${names[parent] ?? parent} was resumed`);
      }
      continue;
    }
    const entry = entries.find((e) => e.key === outcome.key);
    const parent = entry === undefined ? undefined : parentOf(entries, entry);
    if (parent !== undefined && keeping.has(parent.key) && status.get(parent.key) === "done") {
      notes.push(`${child} could not be removed and is now a top-level agent`);
    }
  }
  return notes;
};

/** Runs a plan: refuses (condition) while a run is unfinished or the plan has no items. */
export const runBulk = createAppThunk<void, { readonly plan: BulkPlan }>(
  "bulk/run",
  async ({ plan }, { extra, dispatch, getState }) => {
    const id = `bulk-${getState().bulk.nextRunId}`;
    const names = Object.fromEntries(plan.items.map((item) => [item.entry.key, item.entry.name]));
    const items: BulkItem[] = plan.items.map((item) => ({
      key: item.entry.key,
      name: item.entry.name,
      status: "queued",
      error: null,
      included: item.included.map((child) => child.key),
      keepChildren: item.keepChildren,
      kept: item.kept.map((child) => child.key),
    }));
    const entries = getState().agents.entries;
    const included = plan.items.reduce((count, item) => count + item.included.length, 0);
    dispatch(runStarted({ action: plan.action, items, skipped: plan.skipped.length }));

    try {
      const tasks: BulkTask[] = plan.items.map(({ entry, keepChildren, dependsOn }) => ({
        key: entry.key,
        dependsOn,
        run:
          plan.action === "resume"
            ? async () => {
                if (entry.workspaceId === null) {
                  throw new Error(`${entry.name} has no workspace to resume`);
                }
                await extra.api.resumeAgent(entry.workspaceId, entry.environment);
              }
            : async () => {
                if (entry.sessionId !== null) {
                  await dispatch(closeTerminal(`attach:${entry.sessionId}`));
                }
                await extra.api.removeEntry(entry.workspaceId, entry.sessionId, keepChildren, entry.environment);
              },
      }));

      const outcomes = await runBounded(tasks, {
        concurrency: BULK_CONCURRENCY[plan.action],
        shouldStop: () => getState().bulk.run?.stopping === true,
        onStart: (key) => dispatch(itemStarted(key)),
        onSettle: (outcome) => dispatch(itemSettled(outcome)),
        onCallbackError: (error) => console.error("bulk run: a callback threw", error),
      });

      if (plan.action === "remove") {
        const removed = new Set<string>();
        for (const outcome of outcomes) {
          if (outcome.status === "done") {
            removed.add(outcome.key);
            for (const item of plan.items) {
              if (item.entry.key === outcome.key) {
                for (const child of item.included) {
                  removed.add(child.key);
                }
              }
            }
          }
        }
        const open = getState().ui.selectedKey;
        if (open !== null && removed.has(open)) {
          dispatch(selected(null));
        }
      }

      dispatch(runFinished());
      const summary = summarize(plan.action, outcomes, names, {
        included,
        skipped: plan.skipped.length,
        notes: childNotes(plan, entries, outcomes, names),
      });
      dispatch(
        noticeShown({
          severity: summary.severity,
          message: summary.message,
          ...(summary.detail === undefined ? {} : { detail: summary.detail }),
          ...(summary.retry ? { action: { label: "Retry", command: { kind: "retryBulk" as const, target: id } } } : {}),
        }),
      );
      void dispatch(fetchEntries());

      const keep = outcomes.filter((o) => o.status === "failed" || o.status === "cancelled").map((o) => o.key);
      if (keep.length > 0) {
        dispatch(allSelected(keep));
      } else {
        dispatch(selectionEnded());
      }
    } catch (err: unknown) {
      // Something outside the tasks threw (a reducer, a listener, the summary). Don't leave the run unfinished.
      const message = `Internal error: ${err instanceof Error ? err.message : String(err)}`;
      const unsettled = (getState().bulk.run?.items ?? []).filter(isUnsettled);
      for (const item of unsettled) {
        dispatch(itemSettled({ key: item.key, status: "failed", error: { code: "internal", message } }));
      }
      dispatch(noticeShown({ severity: "error", message: `${message}. Some agents may not have been ${plan.action === "resume" ? "resumed" : "removed"}.` }));
      void dispatch(fetchEntries());
      const keep = (getState().bulk.run?.items ?? []).filter((item) => item.status === "failed" || item.status === "cancelled");
      dispatch(allSelected(keep.map((item) => item.key)));
    } finally {
      if (getState().bulk.run?.finished !== true) {
        dispatch(runFinished());
      }
    }
  },
  {
    condition: ({ plan }, { getState }) => {
      const run = getState().bulk.run;
      return plan.items.length > 0 && (run === null || run.finished);
    },
  },
);

/** Retry only if the toast's run is still the current one; a resume reruns at once, a remove reopens its confirmation so the person re-confirms. */
export const undoRetryBulk: UndoHandler =
  ({ target }) =>
  (dispatch, getState) => {
    const run = getState().bulk.run;
    if (run === null || run.id !== target) {
      dispatch(noticeShown({ severity: "info", message: "Nothing to retry" }));
      return;
    }
    const keys = run.items.filter((item) => item.status === "failed" || item.status === "cancelled").map((item) => item.key);
    if (run.action === "resume") {
      const plan = planBulk("resume", getState().agents.entries, keys, eligibilityContextFor(getState()));
      void dispatch(runBulk({ plan }));
      return;
    }
    dispatch(sectionChosen("agents"));
    dispatch(selectionStarted(keys));
    dispatch(removeConfirmOpened(keys));
  };
