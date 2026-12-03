import { describe, expect, it } from "vitest";
import { BULK_CONCURRENCY, runBounded, summarize, type BulkOutcome, type BulkTask } from "./bulk";

/** A promise a test settles by hand. */
const deferred = (): { promise: Promise<void>; resolve: () => void; reject: (reason: unknown) => void } => {
  let resolve: () => void = () => undefined;
  let reject: (reason: unknown) => void = () => undefined;
  const promise = new Promise<void>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
};

/** Lets every pending continuation run, so the runner starts whatever it can. */
const flush = async (): Promise<void> => {
  for (let i = 0; i < 30; i += 1) {
    await Promise.resolve();
  }
};

const done = (key: string): BulkOutcome => ({ key, status: "done" });
const cancelled = (key: string): BulkOutcome => ({ key, status: "cancelled" });

describe("runBounded", () => {
  it("never runs more than the limit at once", async () => {
    let inflight = 0;
    let peak = 0;
    const gates = Array.from({ length: 6 }, () => deferred());
    const tasks: BulkTask[] = gates.map((gate, i) => ({
      key: `k${i}`,
      run: async () => {
        inflight += 1;
        peak = Math.max(peak, inflight);
        await gate.promise;
        inflight -= 1;
      },
    }));
    const finished = runBounded(tasks, { concurrency: 3 });
    await flush();
    expect(inflight).toBe(3);
    for (const gate of gates) {
      gate.resolve();
      await flush();
    }
    await finished;
    expect(peak).toBe(3);
  });

  it("limit 1 runs one at a time in order", async () => {
    const started: string[] = [];
    let inflight = 0;
    let peak = 0;
    const gates = Array.from({ length: 3 }, () => deferred());
    const tasks: BulkTask[] = gates.map((gate, i) => ({
      key: `k${i}`,
      run: async () => {
        started.push(`k${i}`);
        inflight += 1;
        peak = Math.max(peak, inflight);
        await gate.promise;
        inflight -= 1;
      },
    }));
    const finished = runBounded(tasks, { concurrency: 1 });
    await flush();
    expect(started).toEqual(["k0"]);
    for (const gate of gates) {
      gate.resolve();
      await flush();
    }
    await finished;
    expect(started).toEqual(["k0", "k1", "k2"]);
    expect(peak).toBe(1);
  });

  it("a failure does not stop the others; outcomes keep task order", async () => {
    const slow = deferred();
    const tasks: BulkTask[] = [
      { key: "a", run: () => slow.promise },
      { key: "b", run: () => Promise.reject(new Error("boom")) },
      { key: "c", run: () => Promise.resolve() },
    ];
    const finished = runBounded(tasks, { concurrency: 2 });
    await flush();
    slow.resolve();
    const outcomes = await finished;
    expect(outcomes).toEqual([
      { key: "a", status: "done" },
      { key: "b", status: "failed", error: { code: "internal", message: "boom" } },
      { key: "c", status: "done" },
    ]);
  });

  it("a thrown non-Error becomes an AppError", async () => {
    const outcomes = await runBounded([{ key: "a", run: () => Promise.reject("plain text") }], { concurrency: 1 });
    expect(outcomes).toEqual([{ key: "a", status: "failed", error: { code: "internal", message: "plain text" } }]);
  });

  it("stop: queued tasks are cancelled, running ones finish", async () => {
    const gate = deferred();
    let stopped = false;
    const ran: string[] = [];
    const started: string[] = [];
    const settled: BulkOutcome[] = [];
    const tasks: BulkTask[] = [
      { key: "a", run: async () => { ran.push("a"); await gate.promise; } },
      { key: "b", run: async () => { ran.push("b"); } },
      { key: "c", run: async () => { ran.push("c"); } },
    ];
    const finished = runBounded(tasks, {
      concurrency: 1,
      shouldStop: () => stopped,
      onStart: (key) => started.push(key),
      onSettle: (outcome) => settled.push(outcome),
    });
    await flush();
    stopped = true;
    gate.resolve();
    const outcomes = await finished;
    expect(outcomes).toEqual([done("a"), cancelled("b"), cancelled("c")]);
    expect(ran).toEqual(["a"]);
    expect(started).toEqual(["a"]);
    expect(settled).toEqual([done("a"), cancelled("b"), cancelled("c")]);
  });

  it("concurrency below 1 counts as 1", async () => {
    let inflight = 0;
    let peak = 0;
    const task = (key: string): BulkTask => ({
      key,
      run: async () => {
        inflight += 1;
        peak = Math.max(peak, inflight);
        await Promise.resolve();
        inflight -= 1;
      },
    });
    const outcomes = await runBounded([task("a"), task("b")], { concurrency: 0 });
    expect(outcomes).toEqual([done("a"), done("b")]);
    expect(peak).toBe(1);
  });

  it("onStart and onSettle fire once per task", async () => {
    const started: string[] = [];
    const settled: BulkOutcome[] = [];
    const tasks: BulkTask[] = ["a", "b", "c"].map((key) => ({ key, run: () => Promise.resolve() }));
    await runBounded(tasks, {
      concurrency: 2,
      onStart: (key) => started.push(key),
      onSettle: (outcome) => settled.push(outcome),
    });
    expect([...started].sort()).toEqual(["a", "b", "c"]);
    expect([...settled].sort((x, y) => x.key.localeCompare(y.key))).toEqual([done("a"), done("b"), done("c")]);
  });

  it("BULK_CONCURRENCY is resume 1, remove 3", () => {
    expect(BULK_CONCURRENCY).toEqual({ resume: 1, remove: 3 });
  });
});

describe("summarize", () => {
  it("success messages for resume and remove, with included and skipped", () => {
    expect(summarize("resume", [done("a"), done("b")], {}, { included: 0, skipped: 0 })).toEqual({
      severity: "success",
      message: "Resumed 2 agents",
      retry: false,
    });
    expect(summarize("resume", [done("a"), done("b")], {}, { included: 0, skipped: 1 }).message).toBe(
      "Resumed 2 agents; skipped 1",
    );
    expect(summarize("remove", [done("a")], {}, { included: 1, skipped: 0 }).message).toBe(
      "Removed 1 agent and 1 it started",
    );
    expect(summarize("remove", [done("a"), done("b")], {}, { included: 3, skipped: 2 })).toEqual({
      severity: "success",
      message: "Removed 2 agents and 3 they started; skipped 2",
      retry: false,
    });
  });

  it("failures name the agents, cut to 100 characters, with detail lines", () => {
    const short = summarize(
      "resume",
      [
        { key: "a", status: "failed", error: { code: "internal", message: "x failed" } },
        { key: "b", status: "failed", error: { code: "internal", message: "y failed" } },
        done("c"),
      ],
      { a: "alpha", b: "beta", c: "gamma" },
      { included: 0, skipped: 0 },
    );
    expect(short).toEqual({
      severity: "error",
      message: "Couldn't resume 2 of 3 agents: alpha, beta",
      detail: "alpha: x failed\nbeta: y failed",
      retry: true,
    });

    const names: Record<string, string> = {};
    const outcomes: BulkOutcome[] = [];
    for (let i = 0; i < 10; i += 1) {
      const key = `k${i}`;
      names[key] = `agent-with-a-long-name-${i}-xxxxxxxxxxxxx`;
      outcomes.push({ key, status: "failed", error: { code: "internal", message: `fail ${i}` } });
    }
    const long = summarize("remove", outcomes, names, { included: 0, skipped: 0 });
    expect(long.message.length).toBeLessThanOrEqual(100);
    expect(long.message.startsWith("Couldn't remove 10 of 10 agents: agent-with-a-long-name-0-xxxxxxxxxxxxx")).toBe(true);
    expect(long.message.endsWith(" and 9 more")).toBe(true);
    expect(long.detail?.split("\n")[9]).toBe(`${names.k9}: fail 9`);

    const single = summarize(
      "resume",
      [{ key: "a", status: "failed", error: { code: "internal", message: "nope" } }],
      { a: "z".repeat(150) },
      { included: 0, skipped: 0 },
    );
    expect(single.message.length).toBe(100);
    expect(single.message.endsWith("…")).toBe(true);
  });

  it("stopped without failures is a warning with retry", () => {
    expect(summarize("resume", [done("a"), cancelled("b")], {}, { included: 0, skipped: 0 })).toEqual({
      severity: "warning",
      message: "Stopped after resuming 1 of 2 agents",
      retry: true,
    });
    expect(summarize("remove", [done("a"), cancelled("b")], {}, { included: 0, skipped: 0 }).message).toBe(
      "Stopped after removing 1 of 2 agents",
    );
  });
});
