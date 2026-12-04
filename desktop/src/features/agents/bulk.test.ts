import { describe, expect, it, vi } from "vitest";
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

  it("a NaN concurrency counts as 1", async () => {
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
    const outcomes = await runBounded([task("a"), task("b"), task("c")], { concurrency: Number.NaN });
    expect(outcomes).toEqual([done("a"), done("b"), done("c")]);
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

describe("runBounded callbacks that throw", () => {
  it("settles every task, keeps the limit and the dependency order, and starts nothing after it resolves", async () => {
    const order: string[] = [];
    let inflight = 0;
    let peak = 0;
    let settleCalls = 0;
    const gates = { a: deferred(), b: deferred(), c: deferred(), d: deferred() };
    const mk = (key: keyof typeof gates, dependsOn?: string[]): BulkTask => ({
      key,
      dependsOn,
      run: async () => {
        order.push(`start:${key}`);
        inflight += 1;
        peak = Math.max(peak, inflight);
        await gates[key].promise;
        inflight -= 1;
        order.push(`end:${key}`);
      },
    });
    const errors: unknown[] = [];
    const settledKeys: string[] = [];
    const finished = runBounded([mk("a"), mk("b"), mk("c", ["a"]), mk("d")], {
      concurrency: 2,
      onSettle: (outcome) => {
        settleCalls += 1;
        settledKeys.push(outcome.key);
        if (settleCalls === 1) {
          throw new Error("listener blew up");
        }
      },
      onCallbackError: (err) => errors.push(err),
    });
    const result = vi.fn();
    void finished.then(result, result);
    await flush();
    gates.a.resolve();
    await flush();
    expect(result).not.toHaveBeenCalled();
    expect(order.indexOf("start:c")).toBeGreaterThan(order.indexOf("end:a"));
    for (const key of ["b", "c", "d"] as const) {
      gates[key].resolve();
      await flush();
    }
    const outcomes = await finished;
    expect(outcomes.map((o) => o.status)).toEqual(["done", "done", "done", "done"]);
    expect(settledKeys.sort()).toEqual(["a", "b", "c", "d"]);
    expect(peak).toBeLessThanOrEqual(2);
    expect(errors).toHaveLength(1);
    const startsAtResolve = order.filter((entry) => entry.startsWith("start:")).length;
    await flush();
    expect(order.filter((entry) => entry.startsWith("start:")).length).toBe(startsAtResolve);
    expect(startsAtResolve).toBe(4);
  });

  it("a throwing onStart does not reject the run or skip the task", async () => {
    const ran: string[] = [];
    const outcomes = await runBounded(
      [1, 2].map((n) => ({ key: `k${n}`, run: async () => void ran.push(`k${n}`) })),
      {
        concurrency: 1,
        onStart: () => {
          throw new Error("boom");
        },
      },
    );
    expect(ran).toEqual(["k1", "k2"]);
    expect(outcomes.map((o) => o.status)).toEqual(["done", "done"]);
  });

  it("a throwing onSettle for a cancelled task does not reject the run", async () => {
    const outcomes = await runBounded(
      [1, 2].map((n) => ({ key: `k${n}`, run: async () => undefined })),
      {
        concurrency: 1,
        shouldStop: () => true,
        onSettle: () => {
          throw new Error("boom");
        },
      },
    );
    expect(outcomes).toEqual([cancelled("k1"), cancelled("k2")]);
  });

  it("a throwing onCallbackError does not reject the run either", async () => {
    const outcomes = await runBounded([{ key: "k", run: async () => undefined }], {
      concurrency: 1,
      onStart: () => {
        throw new Error("boom");
      },
      onCallbackError: () => {
        throw new Error("recorder boom");
      },
    });
    expect(outcomes).toEqual([done("k")]);
  });

  it("a throwing shouldStop does not reject the run", async () => {
    const outcomes = await runBounded([{ key: "k", run: async () => undefined }], {
      concurrency: 1,
      shouldStop: () => {
        throw new Error("boom");
      },
    });
    expect(outcomes).toEqual([done("k")]);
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

  it("a successful remove that started nothing has no started clause", () => {
    expect(summarize("remove", [done("a"), done("b")], {}, { included: 0, skipped: 0 })).toEqual({
      severity: "success",
      message: "Removed 2 agents",
      retry: false,
    });
    expect(summarize("remove", [done("a")], {}, { included: 0, skipped: 0 }).message).toBe("Removed 1 agent");
  });

  it("failed names that fit with the prefix in exactly 100 characters stay whole", () => {
    // prefix "Couldn't remove 2 of 2 agents: " (31) + 30 + ", " (2) + 37 = 100: no "and k more".
    const result = summarize(
      "remove",
      [
        { key: "a", status: "failed", error: { code: "internal", message: "x" } },
        { key: "b", status: "failed", error: { code: "internal", message: "y" } },
      ],
      { a: "a".repeat(30), b: "b".repeat(37) },
      { included: 0, skipped: 0 },
    );
    expect(result.message).toBe(`Couldn't remove 2 of 2 agents: ${"a".repeat(30)}, ${"b".repeat(37)}`);
    expect(result.message.length).toBe(100);
  });

  it("failed names that fit with the prefix in 101 characters are cut to at most 100", () => {
    // Same prefix (31); the joined names are 70 characters, one over the 69 left, so the second name is cut.
    const result = summarize(
      "remove",
      [
        { key: "a", status: "failed", error: { code: "internal", message: "x" } },
        { key: "b", status: "failed", error: { code: "internal", message: "y" } },
      ],
      { a: "a".repeat(30), b: "b".repeat(38) },
      { included: 0, skipped: 0 },
    );
    expect(result.message).toBe(`Couldn't remove 2 of 2 agents: ${"a".repeat(30)} and 1 more`);
    expect(result.message.length).toBeLessThanOrEqual(100);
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

  it("summarize: when the first name alone is too long, it is cut and says how many more", () => {
    const result = summarize(
      "resume",
      [
        { key: "a", status: "failed", error: { code: "internal", message: "x" } },
        { key: "b", status: "failed", error: { code: "internal", message: "y" } },
      ],
      { a: "z".repeat(150), b: "beta" },
      { included: 0, skipped: 0 },
    );
    // prefix "Couldn't resume 2 of 2 agents: " (31) + 57 name characters + "…" + " and 1 more" (11) = 100
    expect(result.message).toBe(`Couldn't resume 2 of 2 agents: ${"z".repeat(57)}… and 1 more`);
    expect(result.message.length).toBe(100);
  });

  it("summarize: the cut lands exactly on the 100-character limit, and one character over is cut before the name", () => {
    // prefix "Couldn't remove 4 of 4 agents: " (31); budget 69.
    const exact = summarize(
      "remove",
      ["a", "b", "c", "d"].map((key) => ({ key, status: "failed" as const, error: { code: "internal", message: key } })),
      { a: "a".repeat(30), b: "b".repeat(26), c: "c", d: "d".repeat(10) },
      { included: 0, skipped: 0 },
    );
    // "a…, b…" is 58 characters; with " and 2 more" (11) it is exactly 69, so it fits.
    expect(exact.message).toBe(`Couldn't remove 4 of 4 agents: ${"a".repeat(30)}, ${"b".repeat(26)} and 2 more`);
    expect(exact.message.length).toBe(100);

    const over = summarize(
      "remove",
      ["a", "b", "c", "d"].map((key) => ({ key, status: "failed" as const, error: { code: "internal", message: key } })),
      { a: "a".repeat(30), b: "b".repeat(27), c: "c", d: "d".repeat(10) },
      { included: 0, skipped: 0 },
    );
    // "a…, b…" would be 59 characters, 70 with the tail: one over the budget, so the second name is cut.
    expect(over.message).toBe(`Couldn't remove 4 of 4 agents: ${"a".repeat(30)} and 3 more`);
    expect(over.message.length).toBeLessThanOrEqual(100);
  });

  it("a single resumed agent is singular, and included keys do not change a resume", () => {
    expect(summarize("resume", [done("a")], {}, { included: 0, skipped: 0 }).message).toBe("Resumed 1 agent");
    expect(summarize("resume", [done("a")], {}, { included: 2, skipped: 0 }).message).toBe("Resumed 1 agent");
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

describe("runBounded with dependencies", () => {
  it("a parent never starts before the tasks it depends on settle, even with free slots", async () => {
    const gates = { c1: deferred(), c2: deferred(), p: deferred(), other: deferred() };
    const started: string[] = [];
    const task = (key: keyof typeof gates, dependsOn?: readonly string[]): BulkTask => ({
      key,
      ...(dependsOn === undefined ? {} : { dependsOn }),
      run: () => {
        started.push(key);
        return gates[key].promise;
      },
    });
    const result = runBounded([task("c1"), task("c2"), task("p", ["c1", "c2"]), task("other")], { concurrency: 3 });
    await flush();
    expect(started).toEqual(["c1", "c2", "other"]);

    gates.c1.resolve();
    await flush();
    expect(started).toEqual(["c1", "c2", "other"]);

    gates.c2.resolve();
    await flush();
    expect(started).toEqual(["c1", "c2", "other", "p"]);

    gates.p.resolve();
    gates.other.resolve();
    expect((await result).map((o) => o.status)).toEqual(["done", "done", "done", "done"]);
  });

  it("a failed dependency still lets its parent run, and outcomes stay in task order", async () => {
    const started: string[] = [];
    const tasks: BulkTask[] = [
      {
        key: "child",
        run: async () => {
          started.push("child");
          throw new Error("no");
        },
      },
      {
        key: "parent",
        dependsOn: ["child"],
        run: async () => {
          started.push("parent");
        },
      },
    ];
    const outcomes = await runBounded(tasks, { concurrency: 3 });
    expect(started).toEqual(["child", "parent"]);
    expect(outcomes.map((o) => [o.key, o.status])).toEqual([
      ["child", "failed"],
      ["parent", "done"],
    ]);
  });

  it("among ready tasks the list order decides", async () => {
    const started: string[] = [];
    const gate = deferred();
    const tasks: BulkTask[] = [
      { key: "a", run: () => gate.promise },
      { key: "b", dependsOn: ["a"], run: async () => void started.push("b") },
      { key: "c", dependsOn: ["a"], run: async () => void started.push("c") },
    ];
    const result = runBounded(tasks, { concurrency: 1 });
    await flush();
    gate.resolve();
    await result;
    expect(started).toEqual(["b", "c"]);
  });

  it("Stop cancels the waiting parent without running it", async () => {
    const gate = deferred();
    let stop = false;
    const parent = vi.fn(async () => undefined);
    const tasks: BulkTask[] = [
      { key: "child", run: () => gate.promise },
      { key: "parent", dependsOn: ["child"], run: parent },
    ];
    const result = runBounded(tasks, { concurrency: 3, shouldStop: () => stop });
    await flush();
    stop = true;
    gate.resolve();
    expect(await result).toEqual([done("child"), cancelled("parent")]);
    expect(parent).not.toHaveBeenCalled();
  });

  it("an unknown or own dependency is ignored, so nothing deadlocks", async () => {
    const tasks: BulkTask[] = [
      { key: "a", dependsOn: ["ghost", "a"], run: async () => undefined },
      { key: "b", dependsOn: ["ghost"], run: async () => undefined },
    ];
    expect(await runBounded(tasks, { concurrency: 1 })).toEqual([done("a"), done("b")]);
  });

  it("a task that depends on itself starts at once, beside a running one", async () => {
    const gate = deferred();
    const started: string[] = [];
    const tasks: BulkTask[] = [
      { key: "a", run: () => (started.push("a"), gate.promise) },
      { key: "b", dependsOn: ["b"], run: async () => void started.push("b") },
    ];
    const result = runBounded(tasks, { concurrency: 3 });
    await flush();
    expect(started).toEqual(["a", "b"]);
    gate.resolve();
    await result;
  });

  it("a task with an unknown dependency starts at once, beside a running one", async () => {
    const gate = deferred();
    const started: string[] = [];
    const tasks: BulkTask[] = [
      { key: "a", run: () => (started.push("a"), gate.promise) },
      { key: "b", dependsOn: ["ghost"], run: async () => void started.push("b") },
    ];
    const result = runBounded(tasks, { concurrency: 3 });
    await flush();
    expect(started).toEqual(["a", "b"]);
    gate.resolve();
    await result;
  });

  it("a dependency cycle does not deadlock", async () => {
    const tasks: BulkTask[] = [
      { key: "a", dependsOn: ["b"], run: async () => undefined },
      { key: "b", dependsOn: ["a"], run: async () => undefined },
    ];
    expect(await runBounded(tasks, { concurrency: 3 })).toEqual([done("a"), done("b")]);
  });

  it("an empty list settles at once", async () => {
    expect(await runBounded([], { concurrency: 3 })).toEqual([]);
  });
});

describe("summarize notes", () => {
  it("adds the notes after the failure lines in the detail", () => {
    const outcomes: BulkOutcome[] = [
      { key: "c", status: "failed", error: { code: "x", message: "boom" } },
      done("p"),
    ];
    const summary = summarize("resume", outcomes, { c: "c", p: "p" }, {
      included: 0,
      skipped: 0,
      notes: ["c failed before its parent p was resumed"],
    });
    expect(summary.detail).toBe("c: boom\nc failed before its parent p was resumed");
    expect(summary.message).toBe("Couldn't resume 1 of 2 agents: c");
  });
});
