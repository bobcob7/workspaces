import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Entry, WsRunner } from "../../api";
import { entry } from "../../test/fixtures";
import { EntryRow } from "./EntryRow";

const wsRun: WsRunner = {
  modelAlias: "qwen9b",
  endpoint: "gpu",
  url: "http://gpu-a.inference.svc:1234",
  api: "openai",
  contextTokens: 65536,
  step: 12,
  maxSteps: 80,
  restarts: 0,
  usage: null,
  mcp: [],
  exit: null,
  endpointChanges: 0,
};

const wsChild = entry({ runner: "ws", model: "qwen/qwen3.5-9b", wsRunner: wsRun, status: "working" });
const claudeAgent = entry({ runner: "claude", model: "sonnet-5-5", status: "working" });

const renderRow = (agent: Entry) => render(<EntryRow entry={agent} />);

/** The row's element tree as tags and class names, which the text doesn't change. */
const shape = (container: HTMLElement): string[] =>
  Array.from(container.querySelectorAll("*")).map((el) => `${el.tagName}.${el.className}`);

describe("EntryRow", () => {
  it("shows a Claude agent's model quietly beside its summary", () => {
    renderRow(claudeAgent);
    expect(screen.getByText("sonnet-5-5")).toBeInTheDocument();
  });

  it("shows a ws child's model whole, and its step as the summary", () => {
    renderRow(wsChild);
    expect(screen.getByText("qwen/qwen3.5-9b")).toBeInTheDocument();
    expect(screen.getByText(/step 12\/80/)).toBeInTheDocument();
  });

  it("names the status in words beside its dot", () => {
    renderRow(entry({ status: "needsInput" }));
    expect(screen.getByRole("img", { name: "Needs input" })).toBeInTheDocument();
    expect(screen.getByText("Needs input", { selector: "span" })).toBeInTheDocument();
  });

  it("names an idle agent Idle", () => {
    renderRow(entry({ status: "idle" }));
    expect(screen.getByText("Idle", { selector: "span" })).toBeInTheDocument();
    expect(screen.queryByText("Waiting")).not.toBeInTheDocument();
  });

  it("renders a ws child and a Claude agent with the same markup, apart from the text", () => {
    const claude = renderRow(claudeAgent);
    const claudeShape = shape(claude.container);
    claude.unmount();
    const ws = renderRow(wsChild);
    expect(shape(ws.container)).toEqual(claudeShape);
  });

  it("shows no model for an agent that hasn't answered yet", () => {
    renderRow(entry({ runner: "claude", model: null }));
    expect(screen.queryByText("sonnet-5-5")).not.toBeInTheDocument();
  });

  it("draws a progress bar of the workspace's steps when it has a rollup", () => {
    renderRow(entry({ name: "fix-login", rollup: { total: 4, done: 1, fraction: 0.25 } }));
    const bar = screen.getByRole("progressbar", { name: "fix-login progress" });
    expect(bar).toHaveAttribute("aria-valuenow", "1");
    expect(bar).toHaveAttribute("aria-valuemax", "4");
    expect(screen.getByText("1/4")).toBeVisible();
  });

  it("draws no progress bar without a rollup", () => {
    renderRow(entry({ rollup: null }));
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
  });

  it("draws a failed entry's progress bar in the error colour", () => {
    renderRow(entry({ name: "t1-review", result: "FAIL", rollup: { total: 1, done: 0, fraction: 0 } }));
    expect(screen.getByRole("progressbar", { name: "t1-review progress" })).toHaveClass("MuiLinearProgress-colorError");
  });

  it("a remote entry shows its environment tag, with no offline or stale tag", () => {
    const { container } = renderRow(entry({ environment: "linux-server" }));
    expect(screen.getByText("linux-server")).toBeInTheDocument();
    expect(screen.queryByText("offline")).not.toBeInTheDocument();
    expect(screen.queryByText("stale")).not.toBeInTheDocument();
    expect(container.querySelector(".muted")).toBeNull();
  });

  it("a local entry has no environment tag", () => {
    renderRow(entry({ environment: "local" }));
    expect(screen.queryByText("local")).not.toBeInTheDocument();
  });

  it("an offline entry is muted and names its state in words", () => {
    const { container } = renderRow(entry({ environment: "linux-server", environmentOnline: false, snapshotStale: true }));
    expect(screen.getByText("offline")).toBeInTheDocument();
    expect(screen.queryByText("stale")).not.toBeInTheDocument();
    expect(container.querySelector(".muted")).not.toBeNull();
  });

  it("a stale entry of an online environment is muted and names stale in words", () => {
    const { container } = renderRow(entry({ environment: "linux-server", snapshotStale: true }));
    expect(screen.getByText("stale")).toBeInTheDocument();
    expect(screen.queryByText("offline")).not.toBeInTheDocument();
    expect(container.querySelector(".muted")).not.toBeNull();
  });

  it("a hidden entry is muted and says hidden", () => {
    const { container } = renderRow(entry({ hidden: true }));
    expect(screen.getByText("hidden")).toBeInTheDocument();
    expect(container.querySelector(".muted")).not.toBeNull();
  });

  it("keeps the last known status of an offline entry", () => {
    renderRow(entry({ environment: "linux-server", environmentOnline: false, detail: "running tests" }));
    expect(screen.getByText(/running tests/)).toBeInTheDocument();
  });

  it("is a button that reports the click when given an onClick", async () => {
    const onClick = vi.fn();
    render(<EntryRow entry={entry({ name: "solo" })} onClick={onClick} />);
    await userEvent.click(screen.getByRole("button", { name: /solo/ }));
    expect(onClick).toHaveBeenCalledOnce();
  });
});

describe("EntryRow started from another environment", () => {
  const renderChild = (overrides: Partial<Entry>, parentName: string | null, parentEnvironment: string | null) =>
    render(
      <EntryRow
        entry={entry({ environment: "linux-server", detail: "Report the private IP", ...overrides })}
        parentName={parentName}
        parentEnvironment={parentEnvironment}
      />,
    );

  it("names the parent and the environment it runs on", () => {
    renderChild({}, "plan-scope", "local");
    expect(screen.getByText("Started by plan-scope on local")).toBeInTheDocument();
  });

  it("names only the parent's environment when the parent isn't listed", () => {
    renderChild({}, null, "local");
    expect(screen.getByText("Started from local")).toBeInTheDocument();
  });

  it("adds no environment to the parent line of a parent on the same environment", () => {
    renderChild({ environment: "local", detail: "Report" }, "plan-scope", null);
    expect(screen.getByText("Started by plan-scope")).toBeInTheDocument();
    expect(screen.queryByText(/ on /)).not.toBeInTheDocument();
  });
});

describe("bulk status", () => {
  it("shows a spinner while its bulk item runs, and failed / not started tags", async () => {
    const { rerender } = render(<EntryRow entry={entry({ name: "fix-login" })} bulkStatus="running" bulkAction="resume" />);
    expect(await screen.findByRole("progressbar", { name: "Resuming fix-login" })).toBeInTheDocument();
    rerender(<EntryRow entry={entry({ name: "fix-login" })} bulkStatus="running" bulkAction="remove" />);
    expect(await screen.findByRole("progressbar", { name: "Removing fix-login" })).toBeInTheDocument();
    rerender(<EntryRow entry={entry({ name: "fix-login" })} bulkStatus="failed" bulkAction="remove" />);
    expect(screen.getByText("failed")).toHaveClass("danger");
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    rerender(<EntryRow entry={entry({ name: "fix-login" })} bulkStatus="cancelled" bulkAction="resume" />);
    expect(screen.getByText("not started")).toBeInTheDocument();
    expect(screen.queryByText("failed")).not.toBeInTheDocument();
  });

  it.each([
    ["done", "resume"],
    ["queued", "remove"],
  ] as const)("shows nothing for a %s bulk item", async (bulkStatus, bulkAction) => {
    const plain = render(<EntryRow entry={entry({ name: "fix-login" })} />);
    const before = shape(plain.container);
    plain.unmount();
    const { container } = render(
      <EntryRow entry={entry({ name: "fix-login" })} bulkStatus={bulkStatus} bulkAction={bulkAction} />,
    );
    // Spinner renders nothing for its first 400 ms, so wait past that before asserting nothing appeared.
    await act(() => new Promise<void>((resolve) => window.setTimeout(resolve, 500)));
    expect(shape(container)).toEqual(before);
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    expect(screen.queryByText("failed")).not.toBeInTheDocument();
    expect(screen.queryByText("not started")).not.toBeInTheDocument();
  });

  it("without bulkStatus nothing changes", () => {
    const plain = render(<EntryRow entry={entry({ name: "fix-login" })} />);
    const before = shape(plain.container);
    plain.unmount();
    const { container } = render(<EntryRow entry={entry({ name: "fix-login" })} bulkStatus={undefined} bulkAction={undefined} />);
    expect(shape(container)).toEqual(before);
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    expect(screen.queryByText("failed")).not.toBeInTheDocument();
    expect(screen.queryByText("not started")).not.toBeInTheDocument();
  });

  it("shows the selection hint under the row, carrying the id the tree item describes itself by", () => {
    render(<EntryRow entry={entry({ name: "fix-login" })} selectionHint="2 of 3 children selected" hintId="hint-1" />);
    const hint = screen.getByText("2 of 3 children selected");
    expect(hint).toHaveAttribute("id", "hint-1");
  });

  it("shows no hint without one", () => {
    render(<EntryRow entry={entry({ name: "fix-login" })} />);
    expect(screen.queryByText(/children selected/)).not.toBeInTheDocument();
  });
});
