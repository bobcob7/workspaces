import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Entry } from "../../api";
import { entry, feedItem, fakeApi, fakeHost, remoteEnvironment, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { clock } from "../environments/environments";
import { undoHandler } from "../undoHandlers";
import { agentViewChosen } from "../ui/uiSlice";
import { mailBatchApplied, mailKey } from "../mail/mailSlice";
import { fetchEntries } from "./agentsSlice";
import { EntryPane } from "./EntryPane";

vi.mock("../terminals/TerminalView", () => ({
  TerminalView: ({ terminalKey }: { readonly terminalKey: string }) => <div data-testid="terminal">{terminalKey}</div>,
}));

const shellWorkspace = entry({
  key: "this-is-a-test-d8efb24f",
  kind: "shell",
  name: "This is a Test",
  workspaceId: "this-is-a-test-d8efb24f",
  sessionId: null,
  path: "/w/this-is-a-test-d8efb24f",
  status: "running",
});

/** Opens the pane's More actions menu and returns one of its items. */
const moreItem = async (name: string): Promise<HTMLElement> => {
  await userEvent.click(screen.getByRole("button", { name: "More actions" }));
  return screen.getByRole("menuitem", { name });
};

/** The names of the More actions items, or none when the pane has no menu; the menu is closed again. */
const menuNames = async (): Promise<string[]> => {
  if (screen.queryByRole("button", { name: "More actions" }) === null) return [];
  await userEvent.click(screen.getByRole("button", { name: "More actions" }));
  const names = screen.queryAllByRole("menuitem").map((item) => item.textContent ?? "");
  await userEvent.keyboard("{Escape}");
  return names;
};

/** A disabled action is aria-disabled, and names its reason through aria-describedby. */
const expectDisabledBy = (element: HTMLElement, reason: string): void => {
  expect(element).toHaveAttribute("aria-disabled", "true");
  const id = element.getAttribute("aria-describedby");
  expect(id).not.toBeNull();
  expect(document.getElementById(id ?? "")).toHaveTextContent(reason);
};

describe("EntryPane", () => {
  it("shows the workspace's display name", () => {
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    expect(screen.getByRole("heading", { name: "This is a Test" })).toBeInTheDocument();
  });

  it("renames the workspace without touching its directory", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore({ api }));
    await userEvent.click(await moreItem("Rename…"));
    const field = screen.getByLabelText("Name");
    expect(field).toHaveValue("This is a Test");
    expect(screen.getByText("The directory stays this-is-a-test-d8efb24f.")).toBeInTheDocument();
    await userEvent.clear(field);
    await userEvent.type(field, "Login-fix{Enter}");
    await vi.waitFor(() => expect(api.renameWorkspace).toHaveBeenCalledWith("this-is-a-test-d8efb24f", "Login-fix", "local"));
    expect(screen.queryByLabelText("Name")).not.toBeInTheDocument();
  });

  it("doesn't rename to an empty name, and keeps the field open with the reason", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore({ api }));
    await userEvent.click(await moreItem("Rename…"));
    await userEvent.clear(screen.getByLabelText("Name"));
    await userEvent.type(screen.getByLabelText("Name"), "{Enter}");
    expect(await screen.findByText("Name can't be empty")).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toBeInTheDocument();
    expect(api.renameWorkspace).not.toHaveBeenCalled();
  });

  it("keeps the rename open with the error for a name with spaces", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore({ api }));
    await userEvent.click(await moreItem("Rename…"));
    await userEvent.type(screen.getByLabelText("Name"), "{Enter}");
    expect(await screen.findByText("Name can't contain spaces")).toBeInTheDocument();
    expect(api.renameWorkspace).not.toHaveBeenCalled();
  });

  it("offers no rename for a directory ws doesn't know", () => {
    const unknown = entry({ key: "path:/w/stray", kind: "unknown", workspaceId: null, sessionId: null, name: "stray" });
    renderWithStore(<EntryPane entry={unknown} />, testStore());
    expect(screen.queryByRole("button", { name: "More actions" })).not.toBeInTheDocument();
  });

  it("hides a visible workspace with ws hide", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore({ api }));
    expect(screen.queryByText("Hidden")).not.toBeInTheDocument();
    await userEvent.click(await moreItem("Hide"));
    expect(api.setWorkspaceHidden).toHaveBeenCalledWith("this-is-a-test-d8efb24f", true, "local");
  });

  it("marks a hidden workspace and unhides it", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={{ ...shellWorkspace, hidden: true }} />, testStore({ api }));
    expect(screen.getByText("Hidden")).toBeInTheDocument();
    await userEvent.click(await moreItem("Unhide"));
    expect(api.setWorkspaceHidden).toHaveBeenCalledWith("this-is-a-test-d8efb24f", false, "local");
  });

  it("offers no Hide outside a workspace", async () => {
    const session = entry({ key: "session:abc", workspaceId: null, sessionId: "abc" });
    renderWithStore(<EntryPane entry={session} />, testStore());
    expect(await menuNames()).not.toContain("Hide");
  });

  it("shows a blocked loop run's state and no Hide button", async () => {
    const run = entry({ ...shellWorkspace, hidden: false, loopRun: { loop: "deps-bump", attention: "blocked" } });
    renderWithStore(<EntryPane entry={run} />, testStore());
    expect(screen.getByText("Blocked")).toBeInTheDocument();
    expect(screen.getByText("Loop deps-bump")).toBeInTheDocument();
    expect(await menuNames()).not.toContain("Hide");
    expect(await menuNames()).not.toContain("Unhide");
  });

  it("shows a loop run that needs attention without a Hide button", async () => {
    const run = entry({ ...shellWorkspace, loopRun: { loop: "status-check", attention: "needs_attention" } });
    renderWithStore(<EntryPane entry={run} />, testStore());
    expect(screen.getByText("Needs attention")).toBeInTheDocument();
    expect(await menuNames()).not.toContain("Hide");
  });

  it("shows a loop run that needs no attention with the usual Hide button", async () => {
    renderWithStore(<EntryPane entry={{ ...shellWorkspace, loopRun: { loop: "deps-bump", attention: null } }} />, testStore());
    expect(screen.getByText("Loop deps-bump")).toBeInTheDocument();
    expect(screen.queryByText("Blocked")).not.toBeInTheDocument();
    expect(await menuNames()).toContain("Hide");
  });

  describe("a workspace with children", () => {
    const root = entry({ key: "root", workspaceId: "root", name: "fix-login", path: "/w/root", status: "working" });
    const child = entry({ key: "c", workspaceId: "c", name: "login-tests", parentId: "root", status: "working" });
    const review = entry({
      key: "r",
      workspaceId: "r",
      name: "review-51",
      parentId: "root",
      hidden: true,
      status: "idle",
      review: { repo: "github.com/o/r", ref: "abc", requester: "root", profiles: [], pr: null },
    });
    const grandchild = entry({ key: "g", workspaceId: "g", name: "deep", parentId: "c" });
    const loaded = (api = fakeApi()): ReturnType<typeof testStore> => {
      const store = testStore({ api });
      store.dispatch(fetchEntries.fulfilled({ entries: [root, child, review, grandchild], warnings: [] }, "req"));
      return store;
    };

    it("lists its children, which open on click", async () => {
      const store = loaded();
      renderWithStore(<EntryPane entry={root} />, store);
      const card = screen.getByRole("region", { name: "Started from this workspace" });
      expect(within(card).getByText("login-tests")).toBeInTheDocument();
      expect(within(card).getByText("review-51")).toBeInTheDocument();
      expect(within(card).getByText("hidden")).toBeInTheDocument();
      expect(within(card).queryByText("deep")).not.toBeInTheDocument();
      await userEvent.click(within(card).getAllByRole("button", { name: "Open" })[0]!);
      expect(store.getState().ui.selectedKey).toBe("c");
    });

    it("links a child to its parent", async () => {
      const store = loaded();
      renderWithStore(<EntryPane entry={child} />, store);
      await userEvent.click(screen.getByRole("button", { name: "fix-login" }));
      expect(store.getState().ui.selectedKey).toBe("root");
    });

    it("asks before removing everything it started, and removes them with it", async () => {
      const api = fakeApi();
      renderWithStore(<EntryPane entry={root} />, loaded(api));
      await userEvent.click(await moreItem("Remove…"));
      const dialog = screen.getByRole("dialog");
      expect(within(dialog).getByText("Remove fix-login and 3 agents it started?")).toBeInTheDocument();
      expect(within(dialog).getByText(/its findings are kept/)).toBeInTheDocument();
      await userEvent.click(within(dialog).getByRole("button", { name: "Remove 4 agents" }));
      expect(api.removeEntry).toHaveBeenCalledWith("root", "e8cdf5d8", false, "local");
    });

    it("can keep what it started", async () => {
      const api = fakeApi();
      renderWithStore(<EntryPane entry={root} />, loaded(api));
      await userEvent.click(await moreItem("Remove…"));
      const dialog = screen.getByRole("dialog");
      await userEvent.click(within(dialog).getByRole("checkbox", { name: /Keep the agents it started/ }));
      await userEvent.click(within(dialog).getByRole("button", { name: "Remove 1 agent" }));
      expect(api.removeEntry).toHaveBeenCalledWith("root", "e8cdf5d8", true, "local");
    });

    it("has no children card without children", () => {
      renderWithStore(<EntryPane entry={grandchild} />, loaded());
      expect(screen.queryByRole("region", { name: "Started from this workspace" })).not.toBeInTheDocument();
    });
  });
});

describe("EntryPane details", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("starts expanded, with the path shown", () => {
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    expect(screen.getByRole("button", { name: "Details" })).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: shellWorkspace.path })).toBeInTheDocument();
  });

  it("collapses to the title row, hiding the path and the details", async () => {
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Details" }));
    const toggle = screen.getByRole("button", { name: "Details" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: shellWorkspace.path })).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "This is a Test" })).toBeInTheDocument();
  });

  it("expands again from the title row", async () => {
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Details" }));
    await userEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(screen.getByRole("button", { name: "Details" })).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: shellWorkspace.path })).toBeInTheDocument();
  });

  it("remembers a collapsed choice for the next pane", async () => {
    const first = renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Details" }));
    first.unmount();
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    expect(screen.getByRole("button", { name: "Details" })).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: shellWorkspace.path })).not.toBeInTheDocument();
  });

  it("hides the children card while collapsed and shows it again when expanded", async () => {
    const root = entry({ key: "root", workspaceId: "root", name: "fix-login", path: "/w/root", status: "working" });
    const child = entry({ key: "c", workspaceId: "c", name: "login-tests", parentId: "root", status: "working" });
    const store = testStore();
    store.dispatch(fetchEntries.fulfilled({ entries: [root, child], warnings: [] }, "req"));
    renderWithStore(<EntryPane entry={root} />, store);
    expect(screen.getByRole("region", { name: "Started from this workspace" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(screen.queryByRole("region", { name: "Started from this workspace" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(screen.getByRole("region", { name: "Started from this workspace" })).toBeInTheDocument();
  });

  it("resizes the details against the conversation with a splitter that remembers its height", async () => {
    const first = renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    const splitter = screen.getByRole("separator", { name: "Resize details" });
    expect(splitter).toHaveAttribute("aria-orientation", "horizontal");
    const before = Number(splitter.getAttribute("aria-valuenow"));
    splitter.focus();
    await userEvent.keyboard("{ArrowDown}");
    expect(Number(splitter.getAttribute("aria-valuenow"))).toBeGreaterThan(before);
    first.unmount();
    expect(window.localStorage.getItem("ws.layout.agentDetailsHeight")).not.toBeNull();
  });

  it("has no splitter while the details are collapsed", async () => {
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(screen.queryByRole("separator", { name: "Resize details" })).not.toBeInTheDocument();
  });

  it("shows why an agent is stale as text in the details, not only in a tooltip", () => {
    renderWithStore(<EntryPane entry={{ ...shellWorkspace, stale: true }} />, testStore());
    expect(screen.getByText("Started before the daemon; ws restart gives it the new environment")).toBeVisible();
  });

  it("states the hidden and loop-run meaning as text in the details", () => {
    renderWithStore(
      <EntryPane entry={{ ...shellWorkspace, hidden: true, loopRun: { loop: "deps-bump", attention: "blocked" } }} />,
      testStore(),
    );
    expect(screen.getByText("Left out of the Agents list's groups and the waiting count; Unhide shows it")).toBeVisible();
    expect(screen.getByText("A run of loop deps-bump; shown until it's resolved")).toBeVisible();
  });

  it("offers no desktop toggle on a phone, which keeps its Details button", () => {
    const original = window.matchMedia;
    window.matchMedia = ((query: string) => ({
      matches: true,
      media: query,
      onchange: null,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      addListener: () => undefined,
      removeListener: () => undefined,
      dispatchEvent: () => false,
    })) as typeof window.matchMedia;
    try {
      renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
      expect(screen.getAllByRole("button", { name: "Details" })).toHaveLength(1);
      expect(screen.getByRole("button", { name: "Details" })).toHaveAttribute("aria-expanded", "false");
      expect(screen.queryByRole("separator")).not.toBeInTheDocument();
    } finally {
      window.matchMedia = original;
    }
  });
});

describe("EntryPane repo chips", () => {
  it("renders one repo at two refs without duplicate keys", () => {
    const error = vi.spyOn(console, "error").mockImplementation(() => undefined);
    try {
      const twoRefs = entry({
        key: "fix-login",
        repos: [
          { id: "github.com/bobcob7/buff-bear", path: "main", ref: "main", refKind: "branch" },
          { id: "github.com/bobcob7/buff-bear", path: "v1", ref: "v1", refKind: "tag" },
        ],
      });
      renderWithStore(<EntryPane entry={twoRefs} />, testStore());
      expect(screen.getAllByText(/buff-bear@main/).length).toBeGreaterThan(0);
      expect(screen.getAllByText(/buff-bear@v1/).length).toBeGreaterThan(0);
      const keyWarnings = error.mock.calls.filter((call) => String(call[0]).includes("same key"));
      expect(keyWarnings).toEqual([]);
    } finally {
      error.mockRestore();
    }
  });
});

describe("EntryPane opening a workspace", () => {
  const oneRepo = entry({
    key: "fix-login",
    repos: [{ id: "github.com/bobcob7/buff-bear", path: "buff-bear", ref: "main", refKind: "branch" }],
  });

  it("opens the workspace folder in the file manager", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={entry()} />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Open folder" }));
    expect(api.workspaceOpen).toHaveBeenCalledWith("fileManager", "/w/fix-login", []);
  });

  it("opens a one-repo workspace's repo in the editor", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={oneRepo} />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    const item = screen.getByRole("menuitem", { name: "Open in editor" });
    await userEvent.click(item);
    expect(api.workspaceOpen).toHaveBeenCalledWith("editor", "/w/fix-login", ["buff-bear"]);
  });

  it("opens a root-repo workspace's folder in the editor", async () => {
    const api = fakeApi();
    const rootRepo = entry({
      key: "fix-login",
      repos: [{ id: "github.com/bobcob7/buff-bear", path: ".", ref: "main", refKind: "branch" }],
    });
    renderWithStore(<EntryPane entry={rootRepo} />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Open in editor" }));
    expect(api.workspaceOpen).toHaveBeenCalledWith("editor", "/w/fix-login", ["."]);
  });

  it("disables the open actions while the workspace is pending", async () => {
    renderWithStore(<EntryPane entry={entry({ kind: "pending" })} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    for (const name of ["Open in editor", "Open folder", "Open terminal"]) {
      expect(screen.getByRole("menuitem", { name })).toHaveAttribute("aria-disabled", "true");
    }
  });

  it("the path link opens through the file manager setting", async () => {
    const api = fakeApi({ openExternal: vi.fn(async () => undefined) });
    renderWithStore(<EntryPane entry={entry()} />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "/w/fix-login" }));
    expect(api.workspaceOpen).toHaveBeenCalledWith("fileManager", "/w/fix-login", []);
    expect(api.openExternal).not.toHaveBeenCalled();
  });

  describe("on a phone", () => {
    const original = window.matchMedia;
    beforeEach(() => {
      window.matchMedia = ((query: string) => ({
        matches: true,
        media: query,
        onchange: null,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        addListener: () => undefined,
        removeListener: () => undefined,
        dispatchEvent: () => false,
      })) as typeof window.matchMedia;
    });
    afterEach(() => {
      window.matchMedia = original;
    });

    it("moves the actions into a menu", async () => {
      const api = fakeApi();
      renderWithStore(<EntryPane entry={shellWorkspace} />, testStore({ api }));
      expect(screen.queryByRole("menuitem", { name: "Rename…" })).not.toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      await userEvent.click(screen.getByRole("menuitem", { name: "Hide" }));
      expect(api.setWorkspaceHidden).toHaveBeenCalledWith("this-is-a-test-d8efb24f", true, "local");
    });

    it("keeps the Open menu in the header and lists the rest in More actions", async () => {
      renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      const items = screen.getAllByRole("menuitem").map((item) => item.textContent);
      expect(items).toEqual(["Rename…", "Hide"]);
    });

    it("keeps the path behind a collapsed details toggle", async () => {
      renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
      const toggle = screen.getByRole("button", { name: "Details" });
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      await userEvent.click(toggle);
      expect(toggle).toHaveAttribute("aria-expanded", "true");
    });

    it("shows the status word on a phone too", () => {
      renderWithStore(<EntryPane entry={{ ...shellWorkspace, status: "needsInput" }} />, testStore());
      expect(screen.getByText("Needs input")).toBeInTheDocument();
    });
  });
});

describe("EntryPane's Open menu", () => {
  it("lists the three open actions in order", async () => {
    renderWithStore(<EntryPane entry={entry()} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual([
      "Open in editor",
      "Open folder",
      "Open terminal",
    ]);
  });

  it("opens a shell in the workspace directory and shows it", async () => {
    const terminals = fakeHost();
    const store = testStore({ terminals });
    renderWithStore(<EntryPane entry={shellWorkspace} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Open terminal" }));
    expect(terminals.open).toHaveBeenCalledWith(
      "dir:this-is-a-test-d8efb24f",
      { kind: "dir", cwd: "/w/this-is-a-test-d8efb24f" },
      expect.any(Function),
    );
    expect(store.getState().ui.agentView).toBe("shell");
    expect(screen.getByTestId("terminal")).toHaveTextContent("dir:this-is-a-test-d8efb24f");
  });

  it("switches to an open shell instead of opening another", async () => {
    const terminals = fakeHost();
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore({ terminals }));
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Open terminal" }));
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Open terminal" }));
    expect(terminals.open).toHaveBeenCalledTimes(1);
  });

  it("offers only Open terminal in the web app", async () => {
    Reflect.deleteProperty(window, "__TAURI_INTERNALS__");
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Open terminal"]);
  });
});

describe("EntryPane for a ws runner child", () => {
  const wsRun = {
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
  const wsChild = entry({
    key: "t1-impl-d8efb24f",
    name: "t1-impl",
    workspaceId: "t1-impl-d8efb24f",
    sessionId: "rn-3f2a9c1e",
    path: "/w/t1-impl-d8efb24f",
    status: "working",
    runner: "ws",
    model: "qwen/qwen3.5-9b",
    wsRunner: wsRun,
  });

  it("shows its model beside the title, with its endpoint in the tooltip", () => {
    renderWithStore(<EntryPane entry={wsChild} />, testStore());
    expect(screen.getByText("qwen/qwen3.5-9b")).toBeInTheDocument();
  });

  it("offers no Attach, Resume or view toggle", () => {
    renderWithStore(<EntryPane entry={wsChild} />, testStore());
    expect(screen.queryByRole("button", { name: "Attach" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Resume" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tablist", { name: "View" })).not.toBeInTheDocument();
  });

  it("stops a working runner once, through its workspace, and leaves Claude's stop alone", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={wsChild} />, testStore({ api }));
    await userEvent.click(await moreItem("Stop runner"));
    expect(api.runnerStop).toHaveBeenCalledTimes(1);
    expect(api.runnerStop).toHaveBeenCalledWith("t1-impl-d8efb24f");
    expect(api.stopAgent).not.toHaveBeenCalled();
  });

  it("offers no Stop once the runner is idle", async () => {
    renderWithStore(<EntryPane entry={{ ...wsChild, status: "idle" }} />, testStore());
    expect(await menuNames()).not.toContain("Stop runner");
  });

  it("shows the run's endpoint and progress in its Run card", () => {
    renderWithStore(<EntryPane entry={wsChild} />, testStore());
    const run = screen.getByRole("region", { name: "Run" });
    expect(within(run).getByText("gpu (http://gpu-a.inference.svc:1234, OpenAI-compatible)")).toBeInTheDocument();
    expect(within(run).getByText("step 12 of 80")).toBeInTheDocument();
  });
});

describe("EntryPane for a claude-headless child", () => {
  const headless = entry({
    key: "h1-impl-aa11bb22",
    name: "h1-impl",
    workspaceId: "h1-impl-aa11bb22",
    sessionId: "5d0c7a1e-0000-4000-8000-000000000001",
    path: "/w/h1-impl-aa11bb22",
    status: "working",
    runner: "claude-headless",
    model: "sonnet-5-5",
    wsRunner: null,
  });

  it("offers no Attach, Resume or view toggle, and says why", () => {
    renderWithStore(<EntryPane entry={headless} />, testStore());
    expect(screen.queryByRole("button", { name: "Attach" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Resume" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tablist", { name: "View" })).not.toBeInTheDocument();
    expect(screen.queryByText(/terminal view of a headless/i)).not.toBeInTheDocument();
    expect(screen.getByText("Talk to it in the Conversation tab's message box; there is no terminal for it.")).toBeInTheDocument();
  });

  it("badges the messages that wait for an answer", () => {
    renderWithStore(<EntryPane entry={{ ...headless, openMessages: 2 }} />, testStore());
    expect(screen.getByLabelText("2 open messages")).toBeInTheDocument();
  });

  it("badges from the watched mail when the slice has it, over the listing's count", () => {
    const store = testStore();
    store.dispatch(
      mailBatchApplied({
        key: mailKey(headless.workspaceId ?? ""),
        nextSeq: 2,
        messages: [
          { id: "q1", seq: 1, thread: "q1", replyTo: null, kind: "question", from: { kind: "agent", workspace: "w", environment: "" }, to: { kind: "person", workspace: "", environment: "" }, subject: "", body: "?", data: null, options: [], decision: null, state: "delivered", createdAt: "2026-12-08T10:00:00Z", expiresAt: null },
          { id: "q2", seq: 2, thread: "q2", replyTo: null, kind: "question", from: { kind: "agent", workspace: "w", environment: "" }, to: { kind: "person", workspace: "", environment: "" }, subject: "", body: "?", data: null, options: [], decision: null, state: "answered", createdAt: "2026-12-08T10:00:00Z", expiresAt: null },
        ],
      }),
    );
    renderWithStore(<EntryPane entry={{ ...headless, openMessages: 5 }} />, store);
    expect(screen.getByLabelText("1 open message")).toBeInTheDocument();
  });

  it("shows no badge without open messages", () => {
    renderWithStore(<EntryPane entry={headless} />, testStore());
    expect(screen.queryByLabelText(/open message/)).not.toBeInTheDocument();
  });

  it("shows no open-messages badge for a --bg agent", () => {
    renderWithStore(<EntryPane entry={{ ...headless, runner: "claude", openMessages: 3 }} />, testStore());
    expect(screen.queryByText("3 open")).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/open message/)).not.toBeInTheDocument();
  });

  it("shows no conversation, message box or mail read for a remote runner", async () => {
    const api = fakeApi();
    const remoteRunner = { ...headless, key: "env:linux-server:h1", environment: "linux-server", environmentOnline: true };
    const store = testStore({
      api,
      state: {
        environments: { items: [remoteEnvironment()], loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice: "local" },
      },
    });
    renderWithStore(<EntryPane entry={remoteRunner} />, store);
    await screen.findByText(remoteRunner.name);
    expect(screen.queryByRole("log", { name: "Conversation" })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Message" })).not.toBeInTheDocument();
    expect(api.mailList).not.toHaveBeenCalled();
    expect(api.readTranscript).not.toHaveBeenCalled();
  });

  it("has a message box in the conversation and no terminal", async () => {
    renderWithStore(<EntryPane entry={headless} />, testStore());
    expect(await screen.findByRole("textbox", { name: "Message" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^attach$|terminal|hand.?off/i })).not.toBeInTheDocument();
  });

  it("stops through the daemon runner stop, once, and leaves Claude's stop alone", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={headless} />, testStore({ api }));
    await userEvent.click(await moreItem("Stop runner"));
    expect(api.runnerStop).toHaveBeenCalledTimes(1);
    expect(api.runnerStop).toHaveBeenCalledWith("h1-impl-aa11bb22");
    expect(api.stopAgent).not.toHaveBeenCalled();
  });

  it("disables Stop runner, with the reason, when there is no workspace to stop it through", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={{ ...headless, workspaceId: null }} />, testStore({ api }));
    expectDisabledBy(await moreItem("Stop runner"), "There is no local workspace to stop it through");
    expect(api.runnerStop).not.toHaveBeenCalled();
  });

  it("reads its conversation from the workspace's runner transcript", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={headless} />, testStore({ api }));
    await vi.waitFor(() => expect(api.readTranscript).toHaveBeenCalled());
    expect(api.readTranscript).toHaveBeenCalledWith("5d0c7a1e-0000-4000-8000-000000000001", 0, "h1-impl-aa11bb22");
  });

  it("offers no Stop once it has stopped", async () => {
    renderWithStore(<EntryPane entry={{ ...headless, status: "stopped" }} />, testStore());
    expect(await menuNames()).not.toContain("Stop runner");
  });
});

describe("EntryPane for an agent that needs input", () => {
  it.each([
    { runner: "" as const, terminal: true },
    { runner: "claude" as const, terminal: true },
    { runner: "claude-headless" as const, terminal: false },
    { runner: "ws" as const, terminal: false },
  ])("points to a terminal only when a $runner agent has one", async ({ runner, terminal }) => {
    const readTranscript = vi.fn(async () => ({ items: [], next: 0, reset: false, dropped: 0, found: true, permissionMode: "" }));
    const store = testStore({ api: fakeApi({ readTranscript }) });
    store.dispatch(agentViewChosen("conversation"));
    renderWithStore(<EntryPane entry={entry({ runner, status: "needsInput" })} />, store);
    expect(await screen.findByText("This agent needs input.")).toBeInTheDocument();
    expect(screen.queryByText(/shows only in the terminal/) !== null).toBe(terminal);
    if (!terminal) {
      expect(screen.queryByRole("button", { name: "Attach" })).not.toBeInTheDocument();
    }
  });
});

describe("EntryPane for a remote entry", () => {
  const remoteAgent = entry({
    key: "env:linux-server:fix-login",
    environment: "linux-server",
    workspaceId: "fix-login",
    sessionId: "s1",
    path: "/home/ci/ws/fix-login",
    status: "working",
  });
  const storeFor = (
    options: { api?: ReturnType<typeof fakeApi>; host?: ReturnType<typeof fakeHost>; env?: ReturnType<typeof remoteEnvironment>; entries?: ReturnType<typeof entry>[] } = {},
  ): ReturnType<typeof testStore> => {
    const store = testStore({
      api: options.api,
      terminals: options.host,
      state: {
        environments: {
          items: [options.env ?? remoteEnvironment()],
          loadedAt: Date.now(),
          error: null,
          latestRequestId: null,
          warnings: [],
          lastChoice: "local",
        },
      },
    });
    store.dispatch(fetchEntries.fulfilled({ entries: options.entries ?? [remoteAgent], warnings: [] }, "req"));
    return store;
  };
  const offlineEnv = remoteEnvironment({ status: "offline", lastSeen: "2026-11-23T14:02:00Z" });
  const offlineAgent = { ...remoteAgent, environmentOnline: false };

  it("a remote agent's actions are disabled with the reason when offline", () => {
    const host = fakeHost();
    renderWithStore(<EntryPane entry={offlineAgent} />, storeFor({ env: offlineEnv, host }));
    const reason = `linux-server is offline (last seen ${clock("2026-11-23T14:02:00Z", Date.now())})`;
    for (const button of screen.getAllByRole("button", { name: "Attach" })) expectDisabledBy(button, reason);
    expectDisabledBy(screen.getByRole("button", { name: "Stop" }), reason);
    expect(screen.getByText("offline")).toBeInTheDocument();
    expect(host.open).not.toHaveBeenCalled();
  });

  it("says the offline terminal isn't attached, and its Attach names the same reason", () => {
    renderWithStore(<EntryPane entry={offlineAgent} />, storeFor({ env: offlineEnv }));
    const empty = screen.getByRole("heading", { name: "Not attached" }).parentElement;
    expect(empty).not.toBeNull();
    const reason = `linux-server is offline (last seen ${clock("2026-11-23T14:02:00Z", Date.now())})`;
    expectDisabledBy(within(empty as HTMLElement).getByRole("button", { name: "Attach" }), reason);
  });

  it("shows exactly one contained button in the header, the Attach primary", () => {
    const { container } = renderWithStore(<EntryPane entry={offlineAgent} />, storeFor({ env: offlineEnv, host: fakeHost() }));
    const contained = container.querySelector("header")?.querySelectorAll(".MuiButton-contained") ?? [];
    expect(contained).toHaveLength(1);
    expect(contained[0]).toHaveTextContent("Attach");
  });

  it("an offline remote agent's menu items are disabled with the same reason", async () => {
    const reason = `linux-server is offline (last seen ${clock("2026-11-23T14:02:00Z", Date.now())})`;
    renderWithStore(<EntryPane entry={offlineAgent} />, storeFor({ env: offlineEnv }));
    expectDisabledBy(await moreItem("Rename…"), reason);
  });

  it("a stale remote agent of an online environment keeps its actions", async () => {
    renderWithStore(<EntryPane entry={{ ...remoteAgent, snapshotStale: true }} />, storeFor());
    expect(screen.getByText("stale")).toBeInTheDocument();
    for (const name of ["Rename…", "Hide", "Remove…"]) {
      const item = await moreItem(name);
      expect(item).not.toHaveAttribute("aria-disabled", "true");
      await userEvent.keyboard("{Escape}");
    }
  });

  it("states that an environment is offline or stale as text on the pane", () => {
    const first = renderWithStore(<EntryPane entry={offlineAgent} />, storeFor({ env: offlineEnv }));
    expect(screen.getByText("linux-server is offline; the last known status is shown")).toBeVisible();
    first.unmount();
    renderWithStore(<EntryPane entry={{ ...remoteAgent, snapshotStale: true }} />, storeFor());
    expect(screen.getByText("linux-server hasn't reported lately; the status may be old")).toBeVisible();
  });

  it("Open folder is disabled for a remote entry", async () => {
    renderWithStore(<EntryPane entry={remoteAgent} />, storeFor());
    await userEvent.click(screen.getByRole("button", { name: "Open" }));
    const folder = screen.getByRole("menuitem", { name: "Open folder" });
    expect(folder).toHaveAttribute("aria-disabled", "true");
    expectDisabledBy(folder, "The files are on linux-server");
    expect(screen.getByRole("menuitem", { name: "Open in editor" })).toHaveAttribute("aria-disabled", "true");
    expect(screen.queryByRole("menuitem", { name: "Open terminal" })).not.toBeInTheDocument();
  });

  it("doesn't make the path a file-manager link", () => {
    renderWithStore(<EntryPane entry={remoteAgent} />, storeFor());
    expect(screen.getByText("/home/ci/ws/fix-login").tagName).toBe("SPAN");
  });

  it("the conversation of a remote agent shows the note and opens the terminal", async () => {
    const host = fakeHost();
    renderWithStore(<EntryPane entry={remoteAgent} />, storeFor({ host }));
    expect(
      screen.getByText("The conversation of an agent on linux-server isn't shown here yet. Use Terminal."),
    ).toBeInTheDocument();
    expect(host.open).toHaveBeenCalledWith(
      "attach:s1",
      { kind: "attach", sessionId: "s1", cwd: "/home/ci/ws/fix-login", environment: "linux-server", workspaceId: "fix-login" },
      expect.any(Function),
    );
    expect(await screen.findByTestId("terminal")).toHaveTextContent("attach:s1");
    expect(screen.getByRole("tab", { name: "Conversation" })).toBeDisabled();
  });

  it("attaches a local agent without an environment", () => {
    const host = fakeHost();
    renderWithStore(<EntryPane entry={entry({ sessionId: "s2", path: "/w/x" })} />, testStore({ terminals: host }));
    expect(host.open).toHaveBeenCalledWith("attach:s2", { kind: "attach", sessionId: "s2", cwd: "/w/x" }, expect.any(Function));
  });

  it("disables the reply box while the agent's terminal is still opening", async () => {
    const host = fakeHost();
    let finish: () => void = () => undefined;
    host.open = vi.fn(() => new Promise<void>((resolve) => (finish = resolve)));
    renderWithStore(<EntryPane entry={entry({ sessionId: "s2", path: "/w/x" })} />, testStore({ terminals: host }));
    expect(screen.getByRole("textbox", { name: "Message" })).toBeDisabled();
    finish();
    await vi.waitFor(() => expect(screen.getByRole("textbox", { name: "Message" })).toBeEnabled());
  });

  it("Stop on a remote agent passes its environment", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={remoteAgent} />, storeFor({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    await vi.waitFor(() => expect(api.stopAgent).toHaveBeenCalledWith("s1", "fix-login", "linux-server"));
  });

  it("Stop on a remote ws runner is disabled with its reason", async () => {
    const runner = { ...remoteAgent, runner: "ws" as const, sessionId: "rn-1", status: "working" as const };
    const api = fakeApi();
    renderWithStore(<EntryPane entry={runner} />, storeFor({ api }));
    expectDisabledBy(await moreItem("Stop runner"), "Stopping a ws runner on linux-server isn't supported yet");
    expect(api.runnerStop).not.toHaveBeenCalled();
  });

  it("a remote child says it runs on its parent's environment", () => {
    const parent = { ...remoteAgent, key: "env:linux-server:parent", workspaceId: "parent", name: "parent", sessionId: "p1" };
    const child = { ...remoteAgent, parentId: "parent" };
    renderWithStore(<EntryPane entry={child} />, storeFor({ entries: [parent, child] }));
    expect(screen.getByText("Runs on linux-server, like its parent")).toBeInTheDocument();
  });

  it("a local child doesn't say it runs on another environment", () => {
    const parent = entry({ key: "p", workspaceId: "p", name: "parent" });
    const child = entry({ key: "c", workspaceId: "c", name: "kid", parentId: "p" });
    renderWithStore(<EntryPane entry={child} />, storeFor({ entries: [parent, child] }));
    expect(screen.queryByText(/like its parent/)).not.toBeInTheDocument();
  });

  it("a remote entry without a parent says nothing about one", () => {
    renderWithStore(<EntryPane entry={remoteAgent} />, storeFor());
    expect(screen.queryByText(/like its parent/)).not.toBeInTheDocument();
  });

  it("shows the environments an agent may start children on, with their states", () => {
    const scoped = entry({
      key: "plan-scope",
      workspaceId: "plan-scope",
      name: "plan-scope",
      scope: [
        { id: "local", name: "local", state: "online", current: true },
        { id: "env_b20d", name: "win-rig", state: "offline", current: false },
      ],
    });
    renderWithStore(<EntryPane entry={scoped} />, storeFor({ entries: [scoped] }));
    const list = screen.getByRole("list", { name: "Environments it may start children on" });
    expect(within(list).getByText("win-rig · offline")).toBeInTheDocument();
  });

  it("shows no scope for an entry whose scope is null", () => {
    renderWithStore(<EntryPane entry={entry({ scope: null })} />, storeFor());
    expect(screen.queryByRole("list", { name: "Environments it may start children on" })).not.toBeInTheDocument();
  });

  it("a cross-environment child names its parent and environment, and links to the parent", async () => {
    const parent = entry({ key: "plan-scope", workspaceId: "plan-scope", name: "plan-scope" });
    const child = { ...remoteAgent, key: "env:win-rig:ip-win", environment: "win-rig", workspaceId: "ip-win", name: "ip-win", scopeParent: { environment: "local", workspaceId: "plan-scope" } };
    const store = storeFor({ entries: [parent, child] });
    renderWithStore(<EntryPane entry={child} />, store);
    expect(screen.getByText("Started on win-rig from plan-scope on local")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "plan-scope" }));
    expect(store.getState().ui.selectedKey).toBe("plan-scope");
  });

  it("a cross-environment child whose parent isn't listed names the parent's id, with no link", () => {
    const child = { ...remoteAgent, environment: "win-rig", workspaceId: "ip-win", name: "ip-win", scopeParent: { environment: "local", workspaceId: "plan-x" } };
    renderWithStore(<EntryPane entry={child} />, storeFor({ entries: [child] }));
    expect(screen.getByText("Started from plan-x on local")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "plan-x" })).not.toBeInTheDocument();
  });

  it("a remote agent never reads its transcript, even when the persisted view is shell", async () => {
    const api = fakeApi();
    const host = fakeHost();
    const store = storeFor({ api, host });
    store.dispatch(agentViewChosen("shell"));
    renderWithStore(<EntryPane entry={remoteAgent} />, store);
    expect(await screen.findByTestId("terminal")).toHaveTextContent("attach:s1");
    expect(api.readTranscript).not.toHaveBeenCalled();
  });

  it("a remote child doesn't claim a local parent with the same id", () => {
    const parent = entry({ key: "parent", workspaceId: "parent", name: "parent" });
    const child = { ...remoteAgent, parentId: "parent" };
    renderWithStore(<EntryPane entry={child} />, storeFor({ entries: [parent, child] }));
    expect(screen.queryByText(/like its parent/)).not.toBeInTheDocument();
  });

  describe("on a phone", () => {
    const original = window.matchMedia;
    beforeEach(() => {
      window.matchMedia = ((query: string) => ({
        matches: true,
        media: query,
        onchange: null,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        addListener: () => undefined,
        removeListener: () => undefined,
        dispatchEvent: () => false,
      })) as typeof window.matchMedia;
    });
    afterEach(() => {
      window.matchMedia = original;
    });

    it("disables Stop of a remote ws runner in the menu with its reason", async () => {
      const runner = { ...remoteAgent, runner: "ws" as const, sessionId: "rn-1", status: "working" as const };
      const api = fakeApi();
      renderWithStore(<EntryPane entry={runner} />, storeFor({ api }));
      expectDisabledBy(await moreItem("Stop runner"), "Stopping a ws runner on linux-server isn't supported yet");
      expect(api.runnerStop).not.toHaveBeenCalled();
    });

    it("disables every menu action of an offline remote entry with the offline reason", async () => {
      renderWithStore(<EntryPane entry={offlineAgent} />, storeFor({ env: offlineEnv }));
      const reason = `linux-server is offline (last seen ${clock("2026-11-23T14:02:00Z", Date.now())})`;
      for (const button of screen.getAllByRole("button", { name: "Attach" })) expectDisabledBy(button, reason);
      for (const name of ["Rename…", "Hide", "Remove…"]) {
        expectDisabledBy(await moreItem(name), reason);
        await userEvent.keyboard("{Escape}");
      }
    });
  });

  it("shows the environment badge in the header of a remote entry only", () => {
    const remoteView = renderWithStore(<EntryPane entry={remoteAgent} />, storeFor());
    expect(screen.getByText("linux-server")).toBeInTheDocument();
    remoteView.unmount();
    renderWithStore(<EntryPane entry={entry()} />, testStore());
    expect(screen.queryByText("linux-server")).not.toBeInTheDocument();
  });
});

describe("EntryPane removing a parent with cross-environment children", () => {
  const planScope = entry({ key: "plan-scope", workspaceId: "plan-scope", name: "plan-scope", path: "/w/plan-scope", status: "working" });
  const scopedChild = (name: string, environment: string): Entry =>
    entry({
      key: `env:${environment}:${name}`,
      environment,
      workspaceId: name,
      name,
      path: `/home/ci/ws/${name}`,
      sessionId: null,
      scopeParent: { environment: "local", workspaceId: "plan-scope" },
    });
  const ipLinux = scopedChild("ip-linux", "linux-server");
  const ipWin = scopedChild("ip-win", "win-rig");
  const ipProbe = {
    ...scopedChild("ip-probe", "win-rig"),
    scopeParent: { environment: "linux-server", workspaceId: "ip-linux" },
  };
  const ipNote = entry({ key: "env:win-rig:ip-note", environment: "win-rig", workspaceId: "ip-note", name: "ip-note", parentId: "ip-win", sessionId: null, path: "/home/ci/ws/ip-note" });
  const loaded = (api = fakeApi()): ReturnType<typeof testStore> => {
    const store = testStore({ api });
    store.dispatch(fetchEntries.fulfilled({ entries: [planScope, ipLinux, ipWin, ipProbe, ipNote], warnings: [] }, "req"));
    return store;
  };

  it("names the other environments its children are on, and that the controller removes them", async () => {
    renderWithStore(<EntryPane entry={planScope} />, loaded());
    await userEvent.click(await moreItem("Remove…"));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText(/Workspaces on other environments \(linux-server, win-rig\) are removed by the controller/)).toBeInTheDocument();
  });

  it("keeps only same-environment children, and counts every swept cross-environment descendant when kept", async () => {
    const api = fakeApi();
    renderWithStore(<EntryPane entry={planScope} />, loaded(api));
    await userEvent.click(await moreItem("Remove…"));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByRole("checkbox", { name: /Keep the agents it started/ }));
    expect(within(dialog).getByRole("button", { name: "Remove 4 agents" })).toBeInTheDocument();
    expect(within(dialog).queryByText(/remote.*top-level/)).not.toBeInTheDocument();
    const rowOf = (name: string): HTMLElement => within(dialog).getByText(name).closest("li")!;
    expect(rowOf("ip-linux").className).not.toMatch(/kept/);
    expect(rowOf("ip-win").className).not.toMatch(/kept/);
    expect(rowOf("ip-probe").className).not.toMatch(/kept/);
    expect(rowOf("ip-note").className).toMatch(/kept/);
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove 4 agents" }));
    expect(api.removeEntry).toHaveBeenCalledWith("plan-scope", "e8cdf5d8", true, "local");
  });
});

describe("EntryPane actions and their feedback", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("hides with a toast whose Undo unhides the workspace", async () => {
    const api = fakeApi();
    const store = testStore({ api });
    store.dispatch(fetchEntries.fulfilled({ entries: [shellWorkspace], warnings: [] }, "req"));
    renderWithStore(<EntryPane entry={shellWorkspace} />, store);
    await userEvent.click(await moreItem("Hide"));
    await vi.waitFor(() =>
      expect(store.getState().ui.toasts).toContainEqual(
        expect.objectContaining({
          message: "Hid This is a Test",
          undo: { kind: "unhide", target: "this-is-a-test-d8efb24f" },
        }),
      ),
    );
    const undo = undoHandler("unhide");
    expect(undo).toBeDefined();
    // The hide refetched the list; the handler looks the workspace up by its key, so the list holds it again.
    store.dispatch(fetchEntries.fulfilled({ entries: [{ ...shellWorkspace, hidden: true }], warnings: [] }, "req2"));
    store.dispatch(undo!({ kind: "unhide", target: "this-is-a-test-d8efb24f" }));
    await vi.waitFor(() => expect(api.setWorkspaceHidden).toHaveBeenCalledWith("this-is-a-test-d8efb24f", false, "local"));
  });

  it("stops an agent with a toast that offers Resume", async () => {
    const working = entry({ key: "w", workspaceId: "w", sessionId: "s1", name: "fix-login", path: "/w/w", status: "working" });
    const store = testStore();
    renderWithStore(<EntryPane entry={working} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    await vi.waitFor(() =>
      expect(store.getState().ui.toasts).toContainEqual(
        expect.objectContaining({
          message: "Stopped fix-login",
          action: { label: "Resume", command: { kind: "resumeAgent", target: "w" } },
        }),
      ),
    );
  });

  it("keeps the remove dialog open with the failure when removal fails", async () => {
    const api = fakeApi({ removeEntry: vi.fn(async () => Promise.reject(new Error("ws rm failed"))) });
    const agent = entry({ key: "a", workspaceId: "a", sessionId: "s1", name: "fix-login", path: "/w/a", status: "idle" });
    renderWithStore(<EntryPane entry={agent} />, testStore({ api }));
    await userEvent.click(await moreItem("Remove…"));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    expect(await within(dialog).findByText("ws rm failed")).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(api.removeEntry).toHaveBeenCalledWith("a", "s1", false, "local");
  });

  it("switches the view from the View tabs", async () => {
    const agent = entry({ key: "t", workspaceId: "t", sessionId: "s2", name: "docs-pass", path: "/w/t", status: "idle" });
    const store = testStore();
    renderWithStore(<EntryPane entry={agent} />, store);
    await userEvent.click(screen.getByRole("tab", { name: "Terminal" }));
    expect(store.getState().ui.agentView).toBe("terminal");
    expect(screen.getByRole("tab", { name: "Terminal" })).toHaveAttribute("aria-selected", "true");
  });

  it("lists the overflow items in order, with a divider before Remove", async () => {
    renderWithStore(<EntryPane entry={entry()} />, testStore({ terminals: fakeHost() }));
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    const menu = screen.getByRole("menu");
    const rows = Array.from(menu.querySelectorAll("li, hr")).map((row) => (row.tagName === "HR" ? "divider" : row.textContent));
    expect(rows).toEqual(["Detach", "Rename…", "Hide", "divider", "Remove…"]);
  });

  it("lists Stop runner above the divider for a running ws runner", async () => {
    const runner = entry({ key: "rn", workspaceId: "rn", name: "t1-impl", sessionId: "rn-1", runner: "ws", status: "working" });
    renderWithStore(<EntryPane entry={runner} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    const menu = screen.getByRole("menu");
    const rows = Array.from(menu.querySelectorAll("li, hr")).map((row) => (row.tagName === "HR" ? "divider" : row.textContent));
    expect(rows).toEqual(["Rename…", "Hide", "Stop runner", "divider", "Remove…"]);
  });

  it("keeps the rename open with the API's message when the rename fails", async () => {
    const api = fakeApi({ renameWorkspace: vi.fn(async () => Promise.reject(new Error("Name is taken"))) });
    renderWithStore(<EntryPane entry={shellWorkspace} />, testStore({ api }));
    await userEvent.click(await moreItem("Rename…"));
    await userEvent.clear(screen.getByLabelText("Name"));
    await userEvent.type(screen.getByLabelText("Name"), "Login-fix{Enter}");
    expect(await screen.findByText("Name is taken")).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toBeInTheDocument();
    expect(api.renameWorkspace).toHaveBeenCalledWith("this-is-a-test-d8efb24f", "Login-fix", "local");
  });

  it("keeps the remove dialog open and disabled until the removal finishes", async () => {
    let finish: () => void = () => undefined;
    const api = fakeApi({ removeEntry: vi.fn(() => new Promise<void>((resolve) => (finish = resolve))) });
    const agent = entry({ key: "a", workspaceId: "a", sessionId: "s1", name: "fix-login", path: "/w/a", status: "idle" });
    renderWithStore(<EntryPane entry={agent} />, testStore({ api }));
    await userEvent.click(await moreItem("Remove…"));
    const dialog = screen.getByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove" }));
    expect(within(dialog).getByRole("button", { name: "Remove" })).toBeDisabled();
    expect(within(dialog).getByRole("button", { name: "Cancel" })).toBeDisabled();
    expect(api.removeEntry).toHaveBeenCalledTimes(1);
    finish();
    await vi.waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });
});

describe("EntryPane's terminal tab when the agent isn't attached", () => {
  it("shows Not attached with Resume for a stopped agent, and doesn't attach it", async () => {
    const host = fakeHost();
    const stopped = entry({ key: "a", kind: "agent", workspaceId: "a", sessionId: "s1", name: "fix-login", path: "/w/a", status: "stopped" });
    renderWithStore(<EntryPane entry={stopped} />, testStore({ terminals: host }));
    await userEvent.click(screen.getByRole("tab", { name: "Terminal" }));
    const empty = screen.getByRole("heading", { name: "Not attached" }).parentElement as HTMLElement;
    expect(within(empty).getByText("Resume attaches to it and restarts it.")).toBeInTheDocument();
    expect(within(empty).getByRole("button", { name: "Resume" })).toBeEnabled();
    expect(host.open).not.toHaveBeenCalled();
  });
});

describe("EntryPane's waiting banner and dialog", () => {
  const local = entry({
    key: "fix-login",
    kind: "agent",
    name: "fix-login",
    workspaceId: "fix-login",
    sessionId: "s1",
    path: "/w/fix-login",
    status: "working",
  });
  const inbox = {
    items: [feedItem({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA1", workspace: "fix-login", title: "Merge now?" })],
    status: "ready" as const,
    selected: null,
    drafts: {},
    loaded: true,
    loading: false,
    refreshQueued: false,
    error: null,
    whole: {},
  };

  it("shows the waiting banner above a local agent's open question", async () => {
    renderWithStore(<EntryPane entry={local} />, testStore({ state: { inbox } }));
    expect(await screen.findByText("Waiting for answer")).toBeInTheDocument();
  });

  it("shows no waiting banner for a remote agent", async () => {
    const remote = { ...local, key: "env:linux-server:fix-login", environment: "linux-server" };
    const store = testStore({
      state: {
        inbox,
        environments: { items: [remoteEnvironment()], loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice: "local" },
      },
    });
    renderWithStore(<EntryPane entry={remote} />, store);
    await screen.findByText(remote.name);
    expect(screen.queryByText("Waiting for answer")).not.toBeInTheDocument();
  });

  it.each(["conversation", "terminal"] as const)("disables the reply box and says why while Claude shows a dialog, in the %s view", async (view) => {
    const store = testStore({ state: { inbox } });
    store.dispatch(agentViewChosen(view));
    // The reply box needs a terminal, which the terminal view gets by attaching.
    renderWithStore(<EntryPane entry={{ ...local, dialog: "Allow write to a file?" }} />, store);
    expect(await screen.findByText("Claude is showing a dialog. Answer it in the terminal.")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Message" })).toBeDisabled();
  });
});
