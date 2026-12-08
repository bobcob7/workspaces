import { describe, expect, it } from "vitest";
import type { WsRunner } from "../../api";
import { entry } from "../../test/fixtures";
import { headlessLine, isDaemonRunner, isRunnerRunning, modelTooltip, runnerStopBlock, runnerStopTarget, stepLabel, tokenCount, tokensLine } from "./runner";

const run: WsRunner = {
  modelAlias: "qwen9b",
  endpoint: "gpu",
  url: "http://gpu-a.inference.svc:1234",
  api: "openai",
  contextTokens: 65536,
  step: 12,
  maxSteps: 80,
  restarts: 0,
  usage: { requests: 12, promptTokens: 210344, completionTokens: 9120 },
  mcp: [],
  exit: null,
  endpointChanges: 0,
};

describe("tokenCount", () => {
  it("rounds large counts to whole thousands and keeps one decimal below ten thousand", () => {
    expect([tokenCount(210344), tokenCount(9120), tokenCount(1000), tokenCount(512)]).toEqual(["210k", "9.1k", "1.0k", "512"]);
  });
});

describe("tokensLine", () => {
  it("shows prompt tokens in and completion tokens out", () => {
    expect(tokensLine({ requests: 12, promptTokens: 210344, completionTokens: 9120 })).toBe("tokens 210k in · 9.1k out");
  });
});

describe("stepLabel", () => {
  it("shows the step of a runner with a step count", () => {
    expect(stepLabel(run)).toBe("step 12/80");
  });

  it("shows nothing before the runner reports a step", () => {
    expect(stepLabel({ ...run, step: null })).toBeNull();
    expect(stepLabel(null)).toBeNull();
  });
});

describe("modelTooltip", () => {
  it("gives a ws child its model, alias and endpoint with the URL and API", () => {
    const child = entry({ runner: "ws", model: "qwen/qwen3.5-9b", wsRunner: run });
    expect(modelTooltip(child)).toBe(
      "qwen/qwen3.5-9b · alias qwen9b · endpoint gpu (http://gpu-a.inference.svc:1234, OpenAI-compatible)",
    );
  });

  it("gives a headless child its model and claude release", () => {
    const headless = { claudeVersion: "2.1.337", model: "sonnet", configDir: null, turns: 3, profileTokens: 0, usage: null, costUsd: null };
    expect(modelTooltip(entry({ runner: "claude-headless", model: "sonnet-5-5", claudeHeadless: headless }))).toBe(
      "sonnet-5-5 · Claude (headless 2.1.337)",
    );
    expect(modelTooltip(entry({ runner: "claude-headless", model: "sonnet-5-5" }))).toBe("sonnet-5-5 · Claude (headless)");
  });

  it("gives a Claude agent its model and Claude Code", () => {
    expect(modelTooltip(entry({ runner: "claude", model: "sonnet-5-5" }))).toBe("sonnet-5-5 · Claude Code");
  });

  it("gives nothing for an agent without a model", () => {
    expect(modelTooltip(entry({ runner: "claude", model: null }))).toBeUndefined();
  });
});

describe("headlessLine", () => {
  const headless = {
    claudeVersion: "2.1.337",
    model: null,
    configDir: null,
    turns: 3,
    profileTokens: 6100,
    usage: { requests: 3, promptTokens: 90_000, completionTokens: 1200 },
    costUsd: 0.254,
  };

  it("gives the turns, tokens and cost", () => {
    expect(headlessLine(headless)).toBe("3 turns · tokens 90k in · 1.2k out · $0.25");
  });

  it("leaves out what the child hasn't reported", () => {
    expect(headlessLine({ ...headless, turns: 1, usage: null, costUsd: null })).toBe("1 turn");
    expect(headlessLine(null)).toBeNull();
  });
});

describe("isRunnerRunning", () => {
  it.each([
    ["working", true],
    ["starting", true],
    ["idle", false],
    ["stopped", false],
  ] as const)("is %s for a ws child: %s", (status, expected) => {
    expect(isRunnerRunning(entry({ runner: "ws", status }))).toBe(expected);
  });

  it("is false for a Claude agent", () => {
    expect(isRunnerRunning(entry({ runner: "claude", status: "working" }))).toBe(false);
  });
});

describe("isDaemonRunner", () => {
  it.each([
    ["ws", true],
    ["claude-headless", true],
    ["claude", false],
    ["", false],
  ] as const)("is %s: %s", (runner, expected) => {
    expect(isDaemonRunner(entry({ runner }))).toBe(expected);
  });
});

describe("a claude-headless child", () => {
  it.each([
    ["working", true],
    ["starting", true],
    ["needsInput", true],
    ["idle", true],
    ["stopped", false],
    ["done", false],
  ] as const)("is %s, so Stop applies: %s", (status, expected) => {
    expect(isRunnerRunning(entry({ runner: "claude-headless", status }))).toBe(expected);
  });

  it("names its model with the daemon, not Claude Code's --bg", () => {
    expect(modelTooltip(entry({ runner: "claude-headless", model: "sonnet-5-5" }))).toBe("sonnet-5-5 · Claude (headless)");
  });
});

describe("runnerStopBlock", () => {
  it.each([
    { name: "a local runner with a workspace", e: { environment: "local", workspaceId: "t1" }, want: undefined },
    { name: "a local runner without a workspace", e: { environment: "local", workspaceId: null }, want: "no local workspace to stop it through" },
    { name: "a remote runner with a workspace", e: { environment: "linux-server", workspaceId: "t1" }, want: "no local workspace to stop it through (it runs on linux-server)" },
    { name: "a remote runner without a workspace", e: { environment: "linux-server", workspaceId: null }, want: "no local workspace to stop it through (it runs on linux-server)" },
  ])("$name", ({ e, want }) => {
    expect(runnerStopBlock(entry({ runner: "ws", ...e }))).toBe(want);
  });
});

describe("runnerStopTarget", () => {
  it.each([
    { name: "a local runner with a workspace", e: { environment: "local", workspaceId: "t1" }, want: { workspaceId: "t1" } },
    { name: "a local runner without a workspace", e: { environment: "local", workspaceId: null }, want: { blocked: "no local workspace to stop it through" } },
    { name: "a remote runner", e: { environment: "linux-server", workspaceId: "t1" }, want: { blocked: "no local workspace to stop it through (it runs on linux-server)" } },
  ])("$name", ({ e, want }) => {
    expect(runnerStopTarget(entry({ runner: "ws", ...e }))).toEqual(want);
  });
});
