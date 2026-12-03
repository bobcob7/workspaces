import { createSlice, type PayloadAction } from "@reduxjs/toolkit";
import type { AppError, Entry, RemoteEnvironment } from "../../api";
import type { RootState } from "../../store";
import { createAppThunk } from "../../thunk";
import type { UndoHandler } from "../../undo";
import { closeTerminal } from "../terminals/terminalsSlice";
import { noticeShown, selected, sectionChosen } from "../ui/uiSlice";
import { fetchEntries } from "./agentsSlice";
import { BULK_CONCURRENCY, runBounded, summarize, type BulkOutcome, type BulkTask } from "./bulk";
import { allSelected, selectionEnded, selectionStarted } from "./selectionSlice";
import { planBulk, type BulkAction, type BulkPlan, type EligibilityContext } from "./selection";

export type BulkItemStatus = "queued" | "running" | "done" | "failed" | "cancelled";

export interface BulkItem {
  readonly key: string;
  readonly name: string;
  readonly status: BulkItemStatus;
  readonly error: AppError | null;
  /** Keys removed with it (remove only). */
  readonly included: readonly string[];
}

export interface BulkRun {
  readonly id: string; // "bulk-1", "bulk-2", … from a module counter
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
}

const initialState: BulkState = { run: null, confirmKeys: null };

const isUnsettled = (item: BulkItem): boolean => item.status === "queued" || item.status === "running";

const withItem = (run: BulkRun, key: string, change: (item: BulkItem) => BulkItem): BulkRun => ({
  ...run,
  items: run.items.map((item) => (item.key === key ? change(item) : item)),
});

let runCounter = 0;

const bulkSlice = createSlice({
  name: "bulk",
  initialState,
  reducers: {
    runStarted: (
      state,
      action: PayloadAction<{
        readonly id: string;
        readonly action: BulkAction;
        readonly items: readonly BulkItem[];
        readonly skipped: number;
      }>,
    ): BulkState => ({
      ...state,
      run: {
        id: action.payload.id,
        action: action.payload.action,
        items: action.payload.items,
        skipped: action.payload.skipped,
        stopping: false,
        finished: false,
      },
      confirmKeys: null,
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

/** The pieces eligibility needs, selected separately so components can memoise them. */
export interface EligibilityInputs {
  readonly busy: readonly string[]; // state.agents.busy
  readonly environments: readonly RemoteEnvironment[]; // state.environments.items
  readonly run: BulkRun | null; // state.bulk.run
  readonly now: number; // Date.now()
}

/** environment = environments.find((e) => e.name === entry.environment) for a remote entry, undefined for local;
 *  busy = key in inputs.busy, or a queued/running item of an unfinished run. */
export const eligibilityContext = (inputs: EligibilityInputs): ((entry: Entry) => EligibilityContext) => {
  const unsettled = new Set(
    inputs.run !== null && !inputs.run.finished ? inputs.run.items.filter(isUnsettled).map((item) => item.key) : [],
  );
  return (entry: Entry): EligibilityContext => ({
    environment:
      entry.environment === "local" ? undefined : inputs.environments.find((e) => e.name === entry.environment),
    now: inputs.now,
    busy: inputs.busy.includes(entry.key) || unsettled.has(entry.key),
  });
};

/** eligibilityContext over the store's state; for thunks only (components use eligibilityContext + useMemo). */
export const eligibilityContextFor = (state: RootState): ((entry: Entry) => EligibilityContext) =>
  eligibilityContext({
    busy: state.agents.busy,
    environments: state.environments.items,
    run: state.bulk.run,
    now: Date.now(),
  });

/** Runs a plan: refuses (condition) while a run is unfinished or the plan has no items. */
export const runBulk = createAppThunk<void, { readonly plan: BulkPlan }>(
  "bulk/run",
  async ({ plan }, { extra, dispatch, getState }) => {
    runCounter += 1;
    const id = `bulk-${runCounter}`;
    const names = Object.fromEntries(plan.items.map((item) => [item.entry.key, item.entry.name]));
    const items: BulkItem[] = plan.items.map((item) => ({
      key: item.entry.key,
      name: item.entry.name,
      status: "queued",
      error: null,
      included: item.included.map((child) => child.key),
    }));
    const included = plan.items.reduce((count, item) => count + item.included.length, 0);
    dispatch(runStarted({ id, action: plan.action, items, skipped: plan.skipped.length }));

    const tasks: BulkTask[] = plan.items.map(({ entry }) => ({
      key: entry.key,
      run:
        plan.action === "resume"
          ? () => extra.api.resumeAgent(entry.workspaceId as string, entry.environment)
          : async () => {
              if (entry.sessionId !== null) {
                await dispatch(closeTerminal(`attach:${entry.sessionId}`));
              }
              await extra.api.removeEntry(entry.workspaceId, entry.sessionId, false, entry.environment);
            },
    }));

    const outcomes = await runBounded(tasks, {
      concurrency: BULK_CONCURRENCY[plan.action],
      shouldStop: () => getState().bulk.run?.stopping === true,
      onStart: (key) => dispatch(itemStarted(key)),
      onSettle: (outcome) => dispatch(itemSettled(outcome)),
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
    const summary = summarize(plan.action, outcomes, names, { included, skipped: plan.skipped.length });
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
  },
  {
    condition: ({ plan }, { getState }) => {
      const run = getState().bulk.run;
      return plan.items.length > 0 && (run === null || run.finished);
    },
  },
);

/** Toast Retry for run id `target`. */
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
