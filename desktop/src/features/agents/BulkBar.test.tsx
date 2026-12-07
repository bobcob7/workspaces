import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { entry } from "../../test/fixtures";
import type { BulkRun } from "./bulkSlice";
import { BulkBar, type BulkBarProps } from "./BulkBar";
import { eligibilityContext, planBulk, type BulkPlan } from "./selection";

const contextFor = eligibilityContext({ busy: [], environments: [], run: null, now: 0 });

const stopped = (key: string, name: string) => entry({ key, name, status: "stopped", workspaceId: key });
const running = (key: string, name: string) => entry({ key, name, status: "working", workspaceId: key });
const shell = (key: string, name: string) =>
  entry({ key, name, kind: "shell", status: "stopped", workspaceId: null, sessionId: null });

const entries = [stopped("a", "agent-a"), stopped("b", "agent-b"), running("c", "agent-c"), shell("s", "shell-s")];

// Not inlined into new URL(): Vite rewrites that pattern as an asset URL.
const testFile = import.meta.url;
const barCss = (): string => readFileSync(join(fileURLToPath(new URL("./", testFile)), "BulkBar.module.css"), "utf8");

const plansFor = (keys: readonly string[]): { resumePlan: BulkPlan; removePlan: BulkPlan } => ({
  resumePlan: planBulk("resume", entries, keys, contextFor),
  removePlan: planBulk("remove", entries, keys, contextFor),
});

const renderBar = (overrides: Partial<BulkBarProps> & { readonly keys?: readonly string[] } = {}): BulkBarProps => {
  const { keys = [], ...rest } = overrides;
  const props: BulkBarProps = {
    selectedCount: keys.length,
    selectedAgents: [],
    onToggleSelected: vi.fn(),
    ...plansFor(keys),
    run: null,
    onResume: vi.fn(),
    onRemove: vi.fn(),
    onStop: vi.fn(),
    ...rest,
  };
  render(<BulkBar {...props} />);
  return props;
};

const runWith = (overrides: Partial<BulkRun>): BulkRun => ({
  id: "bulk-1",
  action: "resume",
  items: [],
  skipped: 0,
  stopping: false,
  finished: false,
  ...overrides,
});

describe("BulkBar", () => {
  it("counts eligible agents in the button labels", () => {
    renderBar({ keys: ["a", "b", "c", "s"] });
    expect(screen.getByRole("button", { name: "Resume 2" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Remove 3…" })).toBeEnabled();
  });

  it("nothing selected: both disabled with a visible reason linked by aria-describedby", () => {
    renderBar();
    const resume = screen.getByRole("button", { name: "Resume" });
    const remove = screen.getByRole("button", { name: "Remove…" });
    expect(resume).toBeDisabled();
    expect(remove).toBeDisabled();
    expect(resume).toHaveAccessibleDescription("Select agents to resume or remove them.");
    expect(remove).toHaveAccessibleDescription("Select agents to resume or remove them.");
  });

  it("none eligible: the action is disabled with its reason and the skipped list", async () => {
    renderBar({ keys: ["s"] });
    const resume = screen.getByRole("button", { name: "Resume" });
    expect(resume).toBeDisabled();
    expect(resume).toHaveAccessibleDescription("None of the selected agents can be resumed.");
    expect(screen.getByText("None of the selected agents can be resumed.")).toBeVisible();
    const remove = screen.getByRole("button", { name: "Remove…" });
    expect(remove).toBeDisabled();
    expect(remove).toHaveAccessibleDescription("None of the selected agents can be removed.");
    expect(screen.getByText("None of the selected agents can be removed.")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: /Can't be resumed/ }));
    expect(within(screen.getByRole("list")).getByText("shell-s — A shell can't be resumed")).toBeVisible();
  });

  it("lists skipped agents with reasons in a disclosure", async () => {
    renderBar({ keys: ["a", "c"] });
    expect(screen.getByRole("button", { name: "Resume 1" })).toBeEnabled();
    await userEvent.click(screen.getByRole("button", { name: /Can't be resumed/ }));
    expect(within(screen.getByRole("list")).getByText("agent-c — Already running")).toBeVisible();
  });

  it("running: progress, count and Stop; no action buttons", () => {
    renderBar({
      keys: ["a", "b"],
      run: runWith({
        items: [
          { key: "a", name: "agent-a", status: "done", error: null, included: [], keepChildren: false, kept: [] },
          { key: "b", name: "agent-b", status: "running", error: null, included: [], keepChildren: false, kept: [] },
        ],
      }),
    });
    expect(screen.getByText("Resuming… 1 of 2 · agent-b")).toBeVisible();
    const progress = screen.getByRole("progressbar", { name: "Bulk progress" });
    expect(progress).toHaveAttribute("aria-valuenow", "1");
    expect(progress).toHaveAttribute("aria-valuemax", "2");
    expect(screen.getByRole("button", { name: "Stop" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /^Resume/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Remove/ })).not.toBeInTheDocument();
  });

  it("Stop calls onStop; stopping disables it", async () => {
    const onStop = vi.fn();
    renderBar({ onStop, run: runWith({ items: [{ key: "a", name: "agent-a", status: "running", error: null, included: [], keepChildren: false, kept: [] }] }) });
    const stop = screen.getByRole("button", { name: "Stop" });
    expect(within(stop).queryByRole("progressbar")).not.toBeInTheDocument();
    await userEvent.click(stop);
    expect(onStop).toHaveBeenCalledTimes(1);
  });

  it("Stop is disabled and shows a busy indicator once stopping", () => {
    renderBar({ run: runWith({ stopping: true, items: [{ key: "a", name: "agent-a", status: "running", error: null, included: [], keepChildren: false, kept: [] }] }) });
    const stop = screen.getByRole("button", { name: "Stop" });
    expect(stop).toBeDisabled();
    expect(within(stop).getByRole("progressbar")).toBeInTheDocument();
  });

  it("running a remove says Removing and counts settled items", () => {
    renderBar({
      keys: ["a", "b"],
      run: runWith({
        action: "remove",
        items: [
          { key: "a", name: "agent-a", status: "done", error: null, included: [], keepChildren: false, kept: [] },
          { key: "b", name: "agent-b", status: "running", error: null, included: [], keepChildren: false, kept: [] },
        ],
      }),
    });
    expect(screen.getByText("Removing… 1 of 2")).toBeVisible();
    expect(screen.queryByText(/^Resuming/)).not.toBeInTheDocument();
  });

  it("counts failed and cancelled items as settled, in the count and the bar", () => {
    renderBar({
      run: runWith({
        items: [
          { key: "a", name: "agent-a", status: "done", error: null, included: [], keepChildren: false, kept: [] },
          { key: "b", name: "agent-b", status: "failed", error: { code: "internal", message: "boom" }, included: [], keepChildren: false, kept: [] },
          { key: "c", name: "agent-c", status: "cancelled", error: null, included: [], keepChildren: false, kept: [] },
          { key: "s", name: "shell-s", status: "running", error: null, included: [], keepChildren: false, kept: [] },
        ],
      }),
    });
    expect(screen.getByText("Resuming… 3 of 4 · shell-s")).toBeVisible();
    expect(screen.getByRole("progressbar", { name: "Bulk progress" })).toHaveAttribute("aria-valuenow", "3");
    expect(screen.getByRole("progressbar", { name: "Bulk progress" })).toHaveAttribute("aria-valuemax", "4");
  });

  it("lists agents that can't be removed with their reasons", async () => {
    renderBar({ keys: ["s"] });
    await userEvent.click(screen.getByRole("button", { name: /Can't be removed/ }));
    expect(within(screen.getByRole("list")).getByText("shell-s — A shell is closed from its pane, not removed")).toBeVisible();
  });

  it("shows no skipped disclosure when nothing is skipped", () => {
    renderBar({ keys: ["a", "b"] });
    expect(screen.getByRole("button", { name: "Resume 2" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Remove 2…" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /Can't be (resumed|removed)/ })).not.toBeInTheDocument();
  });
});

describe("BulkBar layout hooks", () => {
  it("publishes its height as --bulk-bar-height and removes it on unmount", () => {
    const spy = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(123);
    try {
      renderBar();
      expect(document.documentElement.style.getPropertyValue("--bulk-bar-height")).toBe("123px");
      cleanup();
      expect(document.documentElement.style.getPropertyValue("--bulk-bar-height")).toBe("");
    } finally {
      spy.mockRestore();
    }
  });

  it("publishes the height while a run is in progress and removes it on unmount", () => {
    const spy = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(96);
    try {
      renderBar({
        keys: ["a"],
        run: runWith({ items: [{ key: "a", name: "agent-a", status: "running", error: null, included: [], keepChildren: false, kept: [] }] }),
      });
      expect(screen.getByRole("region", { name: "Bulk actions" })).toBeVisible();
      expect(document.documentElement.style.getPropertyValue("--bulk-bar-height")).toBe("96px");
      cleanup();
      expect(document.documentElement.style.getPropertyValue("--bulk-bar-height")).toBe("");
    } finally {
      spy.mockRestore();
    }
  });

  it("re-publishes the height when the bar resizes and stops observing on unmount", () => {
    const observers: { observe: ReturnType<typeof vi.fn>; disconnect: ReturnType<typeof vi.fn>; callback: () => void }[] = [];
    class FakeResizeObserver {
      readonly observe = vi.fn();
      readonly disconnect = vi.fn();
      readonly callback: () => void;
      constructor(callback: () => void) {
        this.callback = callback;
        observers.push(this);
      }
    }
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const spy = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(100);
    try {
      renderBar();
      const observer = observers[0];
      if (observer === undefined) {
        throw new Error("BulkBar did not create a ResizeObserver");
      }
      expect(observer.observe).toHaveBeenCalledWith(screen.getByRole("region", { name: "Bulk actions" }));
      spy.mockReturnValue(140);
      observer.callback();
      expect(document.documentElement.style.getPropertyValue("--bulk-bar-height")).toBe("140px");
      cleanup();
      expect(observer.disconnect).toHaveBeenCalledOnce();
      expect(document.documentElement.style.getPropertyValue("--bulk-bar-height")).toBe("");
    } finally {
      spy.mockRestore();
      vi.unstubAllGlobals();
    }
  });

  it("the skipped lists sit in a capped scroll area", () => {
    renderBar({ keys: ["a", "b", "c", "s"] });
    const area = screen.getByRole("button", { name: /Can't be resumed/ }).closest('[class*="skipped"]');
    expect(area).not.toBeNull();
    const css = barCss();
    const rule = /\.skipped\s*\{([^}]*)\}/.exec(css)?.[1] ?? "";
    expect(rule).toMatch(/max-height:/);
    expect(rule).toMatch(/overflow-y:\s*auto|overflow:\s*auto/);
  });
  describe("Selected agents panel", () => {
    const agents = [
      { key: "p", name: "boss", parentName: null, shown: true },
      { key: "c", name: "kid", parentName: "boss", shown: false },
    ];

    it("is closed by default, with the count, and lists a checked checkbox per agent", async () => {
      renderBar({ keys: ["a"], selectedAgents: agents });
      const toggle = screen.getByRole("button", { name: /Selected agents/ });
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(toggle).toHaveTextContent("2");
      await userEvent.click(toggle);
      expect(screen.getByRole("checkbox", { name: "boss" })).toBeChecked();
      expect(screen.getByRole("checkbox", { name: "kid" })).toBeChecked();
    });

    it("marks the child with under {parent} and not shown, and the root with neither", async () => {
      renderBar({ keys: ["a"], selectedAgents: agents });
      await userEvent.click(screen.getByRole("button", { name: /Selected agents/ }));
      const [root, child] = within(screen.getByRole("list", { name: "Selected agents" })).getAllByRole("listitem");
      expect(root).not.toHaveTextContent("under");
      expect(root).not.toHaveTextContent("not shown");
      expect(child).toHaveTextContent("under boss");
      expect(child).toHaveTextContent("not shown");
    });

    it("stacks the name and its muted notes in one wrapper beside the checkbox", async () => {
      renderBar({ keys: ["a"], selectedAgents: agents });
      await userEvent.click(screen.getByRole("button", { name: /Selected agents/ }));
      const child = within(screen.getByRole("list", { name: "Selected agents" })).getAllByRole("listitem")[1] as HTMLElement;
      const wrapper = screen.getByText("kid").parentElement as HTMLElement;
      expect(wrapper).not.toBe(child);
      expect(wrapper.parentElement).toBe(child);
      expect(within(wrapper).getByText("under boss")).toBeInTheDocument();
      expect(within(wrapper).getByText("not shown")).toBeInTheDocument();
    });

    it("unchecking an item reports its key", async () => {
      const props = renderBar({ keys: ["a"], selectedAgents: agents });
      await userEvent.click(screen.getByRole("button", { name: /Selected agents/ }));
      await userEvent.click(screen.getByRole("checkbox", { name: "kid" }));
      expect(props.onToggleSelected).toHaveBeenCalledWith("c");
    });

    it("is absent when nothing is selected", () => {
      renderBar({ selectedAgents: [] });
      expect(screen.queryByRole("button", { name: /Selected agents/ })).not.toBeInTheDocument();
    });

    it("keeps every tap target at the phone minimum and scrolls inside the bar", () => {
      const css = barCss();
      expect(css).toMatch(/\.selectedItem \{[^}]*min-height: var\(--hit-target-min\)/);
      expect(css).toMatch(/\.selectedCheck \{[^}]*min-height: var\(--hit-target-min\)/);
      expect(css).toMatch(/\.selectedList \{[^}]*overflow-y: auto/);
    });
  });

  it("a resume names the item being resumed; a remove does not", () => {
    const item = (key: string, name: string, status: "done" | "running") => ({ key, name, status, error: null, included: [], keepChildren: false, kept: [] });
    const { unmount } = render(
      <BulkBar {...{ ...plansFor([]), selectedCount: 0, selectedAgents: [], onToggleSelected: vi.fn(), onResume: vi.fn(), onRemove: vi.fn(), onStop: vi.fn() }} run={runWith({ items: [item("a", "agent-a", "done"), item("b", "agent-b", "running")] })} />,
    );
    expect(screen.getByText("Resuming… 1 of 2 · agent-b")).toBeVisible();
    unmount();
    renderBar({ run: runWith({ action: "remove", items: [item("a", "agent-a", "done"), item("b", "agent-b", "running")] }) });
    expect(screen.getByText("Removing… 1 of 2")).toBeVisible();
  });
});
