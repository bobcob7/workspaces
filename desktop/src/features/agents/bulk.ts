import { toAppError, type AppError } from "../../api";
import { plural, type BulkAction } from "./selection";

/** How many tasks run at once: resume is serial (ws restore holds one respawn lock), remove runs three at a time. */
export const BULK_CONCURRENCY: Readonly<Record<BulkAction, number>> = { resume: 1, remove: 3 };

export interface BulkTask {
  readonly key: string;
  readonly run: () => Promise<unknown>;
}

export type BulkOutcome =
  | { readonly key: string; readonly status: "done" }
  | { readonly key: string; readonly status: "failed"; readonly error: AppError }
  | { readonly key: string; readonly status: "cancelled" };

export interface BulkRunOptions {
  /** At least 1; lower values count as 1. */
  readonly concurrency: number;
  /** Checked before each task starts; true settles the rest as cancelled. */
  readonly shouldStop?: () => boolean;
  readonly onStart?: (key: string) => void;
  readonly onSettle?: (outcome: BulkOutcome) => void;
}

const settle = async (task: BulkTask, options: BulkRunOptions): Promise<BulkOutcome> => {
  if (options.shouldStop?.() === true) {
    const cancelled: BulkOutcome = { key: task.key, status: "cancelled" };
    options.onSettle?.(cancelled);
    return cancelled;
  }
  options.onStart?.(task.key);
  let outcome: BulkOutcome;
  try {
    await task.run();
    outcome = { key: task.key, status: "done" };
  } catch (err: unknown) {
    outcome = { key: task.key, status: "failed", error: toAppError(err) };
  }
  options.onSettle?.(outcome);
  return outcome;
};

/** Runs at most `concurrency` tasks at once; never rejects; outcomes in task order. */
export const runBounded = async (
  tasks: readonly BulkTask[],
  options: BulkRunOptions,
): Promise<readonly BulkOutcome[]> => {
  const limit = Number.isNaN(options.concurrency) ? 1 : Math.max(1, Math.floor(options.concurrency));
  const outcomes: BulkOutcome[] = new Array<BulkOutcome>(tasks.length);
  let next = 0;
  const worker = async (): Promise<void> => {
    while (next < tasks.length) {
      const index = next;
      next += 1;
      const task = tasks[index];
      if (task !== undefined) {
        outcomes[index] = await settle(task, options);
      }
    }
  };
  await Promise.all(Array.from({ length: Math.min(limit, tasks.length) }, () => worker()));
  return outcomes;
};

export interface BulkSummary {
  readonly severity: "success" | "warning" | "error";
  readonly message: string;
  readonly detail?: string;
  /** True when Retry applies (failed or cancelled items). */
  readonly retry: boolean;
}

const MESSAGE_LIMIT = 100;

/** Joins names with ", " and cuts the list so that prefix + list is at most 100 characters, ending " and {k} more". */
const listNames = (prefix: string, names: readonly string[]): string => {
  const whole = names.join(", ");
  if (prefix.length + whole.length <= MESSAGE_LIMIT) {
    return whole;
  }
  const budget = MESSAGE_LIMIT - prefix.length;
  let shown = 0;
  let text = "";
  for (const name of names) {
    const candidate = shown === 0 ? name : `${text}, ${name}`;
    const more = names.length - shown - 1;
    const tail = more > 0 ? ` and ${more} more` : "";
    if (candidate.length + tail.length > budget) {
      break;
    }
    text = candidate;
    shown += 1;
  }
  if (shown === 0) {
    // Even the first name does not fit whole: cut it, then say how many more there are.
    const first = names[0] ?? "";
    const tail = names.length > 1 ? ` and ${names.length - 1} more` : "";
    const room = Math.max(0, budget - tail.length - 1);
    return `${first.slice(0, room)}…${tail}`;
  }
  const remaining = names.length - shown;
  return remaining > 0 ? `${text} and ${remaining} more` : text;
};

/** The result toast: an error naming the failures, a warning when stopped, else "Resumed N agents; skipped S". names maps key → display name. */
export const summarize = (
  action: BulkAction,
  outcomes: readonly BulkOutcome[],
  names: Readonly<Record<string, string>>,
  extra: { readonly included: number; readonly skipped: number },
): BulkSummary => {
  const n = outcomes.length;
  const done = outcomes.filter((o) => o.status === "done").length;
  const failed = outcomes.filter((o): o is Extract<BulkOutcome, { status: "failed" }> => o.status === "failed");
  const cancelled = outcomes.filter((o) => o.status === "cancelled").length;
  const verb = action === "resume" ? "resuming" : "removing";

  if (failed.length > 0) {
    const failedNames = failed.map((o) => names[o.key] ?? o.key);
    const prefix = action === "resume" ? `Couldn't resume ${failed.length} of ${n} agents: ` : `Couldn't remove ${failed.length} of ${n} agents: `;
    return {
      severity: "error",
      message: `${prefix}${listNames(prefix, failedNames)}`,
      detail: failed.map((o) => `${names[o.key] ?? o.key}: ${o.error.message}`).join("\n"),
      retry: true,
    };
  }

  if (cancelled > 0) {
    return {
      severity: "warning",
      message: `Stopped after ${verb} ${done} of ${n} agents`,
      retry: true,
    };
  }

  let message = action === "resume" ? `Resumed ${plural(n, "agent")}` : `Removed ${plural(n, "agent")}`;
  if (action === "remove" && extra.included > 0) {
    message += ` and ${extra.included} ${n === 1 ? "it" : "they"} started`;
  }
  if (extra.skipped > 0) {
    message += `; skipped ${extra.skipped}`;
  }
  return { severity: "success", message, retry: false };
};
