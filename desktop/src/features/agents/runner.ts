import type { ClaudeHeadless, Entry, WsRunner, WsRunnerUsage } from "../../api";

const apiLabels: Readonly<Record<string, string>> = { openai: "OpenAI-compatible" };

/** A token count as the panes show it: 210k, 9.1k, 512. */
export const tokenCount = (count: number): string => {
  if (count >= 10_000) {
    return `${Math.round(count / 1000)}k`;
  }
  if (count >= 1000) {
    return `${(count / 1000).toFixed(1)}k`;
  }
  return String(count);
};

export const tokensLine = (usage: WsRunnerUsage): string =>
  `tokens ${tokenCount(usage.promptTokens)} in · ${tokenCount(usage.completionTokens)} out`;

/** A headless child's turns, tokens and cost for the pane, null without details. */
export const headlessLine = (headless: ClaudeHeadless | null): string | null => {
  if (headless === null) {
    return null;
  }
  const parts: string[] = [];
  if (headless.turns !== null) {
    parts.push(`${headless.turns} ${headless.turns === 1 ? "turn" : "turns"}`);
  }
  if (headless.usage !== null) {
    parts.push(tokensLine(headless.usage));
  }
  if (headless.costUsd !== null && headless.costUsd > 0) {
    parts.push(`$${headless.costUsd.toFixed(2)}`);
  }
  return parts.length > 0 ? parts.join(" · ") : null;
};

export const apiLabel = (api: string): string => apiLabels[api] ?? api;

/** A `ws` runner's step, as the summary line shows it, once it has one. */
export const stepLabel = (run: WsRunner | null): string | null =>
  run?.step != null && run.maxSteps != null ? `step ${run.step}/${run.maxSteps}` : null;

/** The endpoint's name, URL and API, as the tooltip and the pane give them. */
export const endpointLabel = (run: WsRunner): string | null => {
  if (run.endpoint === null) {
    return null;
  }
  const details = [run.url, run.api === null ? null : apiLabel(run.api)].filter(
    (part): part is string => part !== null && part !== "",
  );
  return details.length > 0 ? `${run.endpoint} (${details.join(", ")})` : run.endpoint;
};

/** Whether the ws daemon holds the agent: a `ws` runner or a headless Claude child, not a Claude Code `--bg` session. */
export const isDaemonRunner = (entry: Entry): boolean => entry.runner === "ws" || entry.runner === "claude-headless";

/**
 * What stopping a daemon runner goes through: the local workspace's id, or the
 * reason there is none, as a phrase that follows "<name> has " or "There is ".
 * The stop thunk and the Stop runner menu item both read it, so they never
 * disagree.
 */
export type RunnerStopTarget = { readonly workspaceId: string; readonly blocked?: undefined } | { readonly blocked: string };

export const runnerStopTarget = (entry: Entry): RunnerStopTarget => {
  if (entry.environment !== "local") {
    return { blocked: `no local workspace to stop it through (it runs on ${entry.environment})` };
  }
  return entry.workspaceId === null ? { blocked: "no local workspace to stop it through" } : { workspaceId: entry.workspaceId };
};

/** Why a daemon runner can't be stopped through the local daemon; undefined when it can. */
export const runnerStopBlock = (entry: Entry): string | undefined => runnerStopTarget(entry).blocked;

/**
 * The row's tooltip for an agent's model: a `ws` child's model, alias and
 * endpoint, or a Claude agent's model; undefined when there is no model.
 */
export const modelTooltip = (entry: Entry): string | undefined => {
  if (entry.model === null) {
    return undefined;
  }
  if (entry.runner === "claude-headless") {
    const version = entry.claudeHeadless?.claudeVersion;
    return version ? `${entry.model} · Claude (headless ${version})` : `${entry.model} · Claude (headless)`;
  }
  if (entry.runner !== "ws") {
    return `${entry.model} · Claude Code`;
  }
  const parts = [entry.model];
  if (entry.wsRunner?.modelAlias) {
    parts.push(`alias ${entry.wsRunner.modelAlias}`);
  }
  const endpoint = entry.wsRunner === null ? null : endpointLabel(entry.wsRunner);
  if (endpoint !== null) {
    parts.push(`endpoint ${endpoint}`);
  }
  return parts.join(" · ");
};

/**
 * Whether a daemon-held child is still going, so Stop applies. A headless
 * child stays held while it waits for input or a next message, so only
 * stopped and finished ones are out.
 */
export const isRunnerRunning = (entry: Entry): boolean => {
  if (entry.runner === "claude-headless") {
    return entry.status === "working" || entry.status === "starting" || entry.status === "needsInput" || entry.status === "idle";
  }
  return entry.runner === "ws" && (entry.status === "working" || entry.status === "starting");
};
