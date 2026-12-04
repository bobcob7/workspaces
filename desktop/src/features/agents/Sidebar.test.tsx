import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { entry, fakeApi, remoteEnvironment, testStore, treeEntries } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { selected } from "../ui/uiSlice";
import { environmentFilterChanged, fetchEntries, nodeToggled } from "./agentsSlice";
import { removeConfirmOpened } from "./bulkSlice";
import { Sidebar } from "./Sidebar";
import { selectionPruned, selectionStarted } from "./selectionSlice";

const loadedStore = (entries: Parameters<typeof entry>[0][]): ReturnType<typeof testStore> => {
  const store = testStore();
  store.dispatch(fetchEntries.fulfilled({ entries: entries.map(entry), warnings: [] }, "req"));
  return store;
};

const loadedTree = (): ReturnType<typeof testStore> => {
  const store = testStore();
  store.dispatch(fetchEntries.fulfilled({ entries: [...treeEntries()], warnings: [] }, "req"));
  return store;
};

const chips = (): HTMLElement => screen.getByRole("group", { name: "Environment" });

const tree = (): HTMLElement => screen.getByRole("region", { name: "All agents" });

const row = (name: string): HTMLElement => screen.getByRole("treeitem", { name: new RegExp(name) });

/** Opens a parent the way a keyboard user does: select it, then → expands it. */
const expand = async (name: string): Promise<void> => {
  await userEvent.click(row(name));
  await userEvent.keyboard("{ArrowRight}");
};

const chooseStatus = async (label: string): Promise<void> => {
  await userEvent.click(screen.getByRole("combobox", { name: "Status" }));
  await userEvent.click(screen.getByRole("option", { name: label }));
};

describe("Sidebar", () => {
  it("lists an agent that needs input under Needs input", () => {
    const store = loadedStore([{ key: "a", name: "agent-a", status: "needsInput" }]);
    renderWithStore(<Sidebar />, store);
    const group = screen.getByRole("region", { name: "Needs input" });
    expect(within(group).getByText("agent-a")).toBeInTheDocument();
  });

  it("puts the filters above Needs input, since they apply to the whole list", () => {
    const store = loadedStore([{ key: "a", name: "agent-a", status: "needsInput" }]);
    renderWithStore(<Sidebar />, store);
    const filters = screen.getByRole("search", { name: "Filter agents" });
    const group = screen.getByRole("region", { name: "Needs input" });
    expect(filters.compareDocumentPosition(group) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("shows what the agent is doing", () => {
    const store = loadedStore([{ key: "a", detail: "running tests" }]);
    renderWithStore(<Sidebar />, store);
    expect(screen.getByText(/running tests/)).toBeInTheDocument();
  });

  it("selects an entry when clicked", async () => {
    const store = loadedStore([{ key: "a", name: "agent-a" }]);
    renderWithStore(<Sidebar />, store);
    await userEvent.click(row("agent-a"));
    expect(store.getState().ui.selectedKey).toBe("a");
  });

  it("moves the selection to the next agent with ↓", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await userEvent.click(row("orchestrate"));
    const before = store.getState().ui.selectedKey;
    await userEvent.keyboard("{ArrowDown}");
    expect(store.getState().ui.selectedKey).not.toBe(before);
    expect(store.getState().ui.selectedKey).not.toBeNull();
  });

  it("says so when there are no agents, and offers New agent…", () => {
    renderWithStore(<Sidebar />, loadedStore([]));
    expect(screen.getByText("No agents yet")).toBeInTheDocument();
    expect(screen.getByText("Start an agent or a shell in a new workspace.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "New agent…" })).toBeInTheDocument();
  });

  it("shows a loading skeleton before the first load", () => {
    renderWithStore(<Sidebar />, testStore());
    expect(screen.getByRole("status", { name: "Loading agents" })).toBeInTheDocument();
    expect(screen.queryByText("No agents yet")).not.toBeInTheDocument();
  });

  it("isn't empty when every agent is hidden", () => {
    renderWithStore(<Sidebar />, loadedStore([{ key: "r", hidden: true }]));
    expect(screen.queryByText("No agents yet")).not.toBeInTheDocument();
  });

  it("says every agent is hidden when all are and none are shown, and offers Show hidden", async () => {
    const store = loadedStore([{ key: "r", hidden: true }]);
    renderWithStore(<Sidebar />, store);
    expect(screen.getByText("Every agent is hidden")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Show hidden" }));
    expect(store.getState().agents.showHidden).toBe(true);
  });

  it("lists a blocked loop run under Needs input with its state first", () => {
    const store = loadedStore([
      {
        key: "loop-deps-bump-2b3c4d5e",
        name: "deps-bump",
        status: "needsInput",
        hidden: false,
        detail: "Which major version of eslint should I target?",
        loopRun: { loop: "deps-bump", attention: "blocked" },
      },
    ]);
    renderWithStore(<Sidebar />, store);
    const group = screen.getByRole("region", { name: "Needs input" });
    expect(within(group).getByText("deps-bump")).toBeInTheDocument();
    expect(within(group).getByText(/Blocked · Which major version/)).toHaveTextContent("Blocked · Which major version of eslint should I target?");
  });

  it("marks a child in Needs input with the agent it was started from", () => {
    const store = loadedStore([
      { key: "root", workspaceId: "root", name: "fix-login" },
      { key: "c", workspaceId: "c", name: "login-tests", parentId: "root", status: "needsInput", detail: "Writing tests" },
    ]);
    renderWithStore(<Sidebar />, store);
    const group = screen.getByRole("region", { name: "Needs input" });
    expect(within(group).getByRole("treeitem")).toHaveTextContent("Started by fix-login");
    expect(within(group).getByRole("treeitem")).toHaveTextContent("Writing tests");
  });

  it("includes a needs-input child in Needs input, with its parent", () => {
    renderWithStore(<Sidebar />, loadedTree());
    const group = screen.getByRole("region", { name: "Needs input" });
    expect(within(group).getByRole("treeitem")).toHaveTextContent("Started by t1-impl");
  });

  it("has no Hidden group", () => {
    renderWithStore(<Sidebar />, loadedTree());
    expect(screen.queryByRole("region", { name: "Hidden" })).not.toBeInTheDocument();
  });

  it("shows only root agents at first", () => {
    renderWithStore(<Sidebar />, loadedTree());
    expect(within(tree()).getByText("orchestrate")).toBeInTheDocument();
    expect(within(tree()).getByText("solo")).toBeInTheDocument();
    expect(within(tree()).getByText("lint-sweep")).toBeInTheDocument();
    expect(within(tree()).getByText("scratch")).toBeInTheDocument();
    expect(within(tree()).queryByText("t1-impl")).not.toBeInTheDocument();
  });

  it("expands and collapses a node from the keyboard, and reports it with aria-expanded", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await expand("orchestrate");
    expect(within(tree()).getByText("t1-impl")).toBeInTheDocument();
    expect(store.getState().agents.expanded.orch).toBe(true);
    expect(row("orchestrate")).toHaveAttribute("aria-expanded", "true");
    await userEvent.keyboard("{ArrowLeft}");
    expect(within(tree()).queryByText("t1-impl")).not.toBeInTheDocument();
    expect(row("orchestrate")).toHaveAttribute("aria-expanded", "false");
  });

  it("keeps a hidden root with a visible child as a muted context row", () => {
    renderWithStore(<Sidebar />, loadedTree());
    expect(within(tree()).getByText("lint-sweep").closest(".muted")).not.toBeNull();
  });

  it("shows hidden agents when Show hidden is on, muted and tagged hidden", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await userEvent.click(screen.getByRole("button", { name: /Show hidden/ }));
    expect(store.getState().agents.showHidden).toBe(true);
    await expand("orchestrate");
    expect(within(tree()).getByText("review-42").closest(".muted")).not.toBeNull();
    expect(within(tree()).getAllByText("hidden").length).toBeGreaterThan(0);
  });

  it("expands toward matches while searching, without any expand action", async () => {
    renderWithStore(<Sidebar />, loadedTree());
    await userEvent.type(screen.getByLabelText("Search agents"), "t1-review");
    expect(await within(tree()).findByText("t1-review")).toBeInTheDocument();
    expect(within(tree()).getByText("orchestrate").closest(".muted")).not.toBeNull();
    expect(within(tree()).queryByText("solo")).not.toBeInTheDocument();
  });

  it("filters the tree by status", async () => {
    renderWithStore(<Sidebar />, loadedTree());
    await chooseStatus("Stopped");
    expect(within(tree()).getByText("solo")).toBeInTheDocument();
    expect(within(tree()).queryByText("orchestrate")).not.toBeInTheDocument();
  });

  it("says nothing matches when a search finds no agent, and offers Clear filters", async () => {
    renderWithStore(<Sidebar />, loadedTree());
    await userEvent.type(screen.getByLabelText("Search agents"), "zzz");
    expect(await screen.findByText("No agents match")).toBeInTheDocument();
    expect(screen.getByText('Search "zzz"')).toBeInTheDocument();
  });

  it("clears the search and shows the tree again on Clear filters", async () => {
    renderWithStore(<Sidebar />, loadedTree());
    const search = screen.getByLabelText("Search agents");
    await userEvent.type(search, "zzz");
    await userEvent.click(await screen.findByRole("button", { name: "Clear filters" }));
    expect(search).toHaveValue("");
    expect(within(tree()).getByText("orchestrate")).toBeInTheDocument();
  });

  it("shows a selected hidden entry in the tree with Show hidden off", () => {
    const store = loadedTree();
    store.dispatch(selected("rev"));
    renderWithStore(<Sidebar />, store);
    expect(within(tree()).getByText("review-42")).toBeInTheDocument();
  });

  it("expands the ancestors of a selected child", () => {
    const store = loadedTree();
    store.dispatch(selected("t1r"));
    renderWithStore(<Sidebar />, store);
    expect(within(tree()).getByRole("treeitem", { name: /t1-review/ })).toHaveAttribute("aria-selected", "true");
  });

  describe("environment filter", () => {
    const remoteEntries = [
      entry({ key: "here", workspaceId: "here", name: "here-agent" }),
      entry({ key: "env:linux-server:far", workspaceId: "far", name: "far-agent", environment: "linux-server" }),
      entry({ key: "env:win-rig:wr", workspaceId: "wr", name: "rig-agent", environment: "win-rig" }),
    ];
    const withEnvironments = (names: readonly string[]): ReturnType<typeof testStore> => {
      const store = testStore({
        state: {
          environments: {
            items: names.map((name) => remoteEnvironment({ id: name, name })),
            loadedAt: Date.now(),
            error: null,
            latestRequestId: null,
            warnings: [],
            lastChoice: "local",
          },
        },
      });
      store.dispatch(fetchEntries.fulfilled({ entries: remoteEntries, warnings: [] }, "req"));
      return store;
    };

    it("shows no chips without an environment", () => {
      renderWithStore(<Sidebar />, loadedStore([{ key: "a" }]));
      expect(screen.queryByRole("group", { name: "Environment" })).not.toBeInTheDocument();
    });

    it("choosing one filters the list", async () => {
      renderWithStore(<Sidebar />, withEnvironments(["linux-server", "win-rig"]));
      expect(within(tree()).getAllByRole("treeitem")).toHaveLength(3);
      await userEvent.click(within(chips()).getByRole("button", { name: /linux-server/ }));
      expect(within(tree()).getByText("far-agent")).toBeInTheDocument();
      expect(within(tree()).queryByText("here-agent")).not.toBeInTheDocument();
      expect(within(tree()).queryByText("rig-agent")).not.toBeInTheDocument();
    });

    it("This machine shows only this machine's entries, and All shows everything", async () => {
      renderWithStore(<Sidebar />, withEnvironments(["linux-server", "win-rig"]));
      await userEvent.click(within(chips()).getByRole("button", { name: "This machine" }));
      expect(within(tree()).getByText("here-agent")).toBeInTheDocument();
      expect(within(tree()).queryByText("far-agent")).not.toBeInTheDocument();
      await userEvent.click(within(chips()).getByRole("button", { name: "All" }));
      expect(within(tree()).getByText("far-agent")).toBeInTheDocument();
    });

    it("ignores a choice whose environment was removed", () => {
      const store = withEnvironments(["win-rig"]);
      store.dispatch(environmentFilterChanged("gone"));
      renderWithStore(<Sidebar />, store);
      expect(within(tree()).getAllByRole("treeitem")).toHaveLength(3);
    });

    it("offers Clear filters when the environment filter leaves nothing", async () => {
      const store = withEnvironments(["linux-server"]);
      store.dispatch(fetchEntries.fulfilled({ entries: remoteEntries.slice(0, 1), warnings: [] }, "req"));
      renderWithStore(<Sidebar />, store);
      await userEvent.click(within(chips()).getByRole("button", { name: /linux-server/ }));
      expect(screen.getByText("No agents match")).toBeInTheDocument();
      expect(screen.getByText("Environment: linux-server")).toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", { name: "Clear filters" }));
      expect(within(tree()).getByText("here-agent")).toBeInTheDocument();
    });
  });
});

describe("Sidebar with a child on another environment", () => {
  const storeWithRemoteChild = (): ReturnType<typeof testStore> =>
    loadedStore([
      { key: "plan-scope", workspaceId: "plan-scope", name: "plan-scope" },
      {
        key: "win-rig:ip-win",
        workspaceId: "ip-win",
        name: "ip-win",
        environment: "win-rig",
        detail: "Report the private IP",
        scopeParent: { environment: "local", workspaceId: "plan-scope" },
      },
    ]);

  it("nests a remote child under its parent and names the parent's environment", async () => {
    renderWithStore(<Sidebar />, storeWithRemoteChild());
    await expand("plan-scope");
    expect(row("ip-win")).toHaveTextContent("Started by plan-scope on local");
  });

  it("lists a remote child whose parent isn't listed as a root", async () => {
    renderWithStore(
      <Sidebar />,
      loadedStore([
        {
          key: "win-rig:ip-win",
          workspaceId: "ip-win",
          name: "ip-win",
          environment: "win-rig",
          scopeParent: { environment: "local", workspaceId: "gone" },
        },
      ]),
    );
    await waitFor(() => expect(row("ip-win")).toBeVisible());
  });
});

describe("selection mode", () => {
  const enterSelection = async (): Promise<void> => {
    await userEvent.click(screen.getByRole("button", { name: "Select agents" }));
  };

  it("Select enters the mode, hides Needs input and makes the tree multiselectable", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    expect(screen.getByRole("region", { name: "Needs input" })).toBeInTheDocument();
    await enterSelection();
    expect(store.getState().selection.active).toBe(true);
    expect(screen.queryByRole("region", { name: "Needs input" })).not.toBeInTheDocument();
    expect(within(tree()).getByRole("tree")).toHaveAttribute("aria-multiselectable", "true");
  });

  it("clicking rows toggles them and does not open the agent", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    const openBefore = store.getState().ui.selectedKey;
    await enterSelection();
    await userEvent.click(row("orchestrate"));
    // Checking a parent checks everything it started, hidden children included.
    expect(store.getState().selection.keys).toEqual(["orch", "rev", "t1", "t1r"]);
    await userEvent.click(row("orchestrate"));
    expect(store.getState().selection.keys).toEqual([]);
    expect(store.getState().ui.selectedKey).toBe(openBefore);
  });

  it("Clear drops every selected row but stays in the mode", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.click(row("orchestrate"));
    await userEvent.click(row("solo"));
    expect(store.getState().selection.keys).toEqual(["orch", "rev", "t1", "t1r", "solo"]);
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(store.getState().selection.keys).toEqual([]);
    expect(store.getState().selection.active).toBe(true);
  });

  it("Shift-click after Clear ranges from nothing, not from the row toggled before", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.click(row("orchestrate"));
    await userEvent.click(row("solo"));
    await userEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(store.getState().selection.anchor).toBeNull();
    await userEvent.keyboard("{Shift>}");
    await userEvent.click(row("scratch"));
    await userEvent.keyboard("{/Shift}");
    expect(store.getState().selection.keys).toEqual(["shell"]);
  });

  it("two Shift-clicks in a row both range from the toggled row", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Select agents" }));
    await user.click(row("orchestrate"));
    await user.keyboard("{Shift>}");
    await user.click(row("solo"));
    await user.click(row("scratch"));
    await user.keyboard("{/Shift}");
    expect(store.getState().selection.anchor).toBe("orch");
    expect(new Set(store.getState().selection.keys)).toEqual(new Set(["orch", "rev", "t1", "t1r", "solo", "hid", "hidkid", "shell"]));
  });

  it("an empty list prunes the selection with an empty key list", async () => {
    const store = loadedTree();
    const dispatch = vi.spyOn(store, "dispatch");
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.click(row("orchestrate"));
    await userEvent.type(screen.getByLabelText("Search agents"), "zzzz-no-such-agent");
    await waitFor(() => expect(store.getState().selection.keys).toEqual([]));
    expect(dispatch).toHaveBeenLastCalledWith(selectionPruned([]));
  });

  it("Done leaves the mode, shows Needs input again and makes the tree single-select", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    expect(screen.queryByRole("region", { name: "Needs input" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(store.getState().selection.active).toBe(false);
    expect(screen.getByRole("region", { name: "Needs input" })).toBeInTheDocument();
    expect(within(tree()).getByRole("tree")).not.toHaveAttribute("aria-multiselectable", "true");
  });

  it("Select all picks matching rows on screen only", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.click(screen.getByRole("button", { name: "Select all" }));
    // lint-sweep is hidden and shown only as a dimmed context row, so it is left out; orchestrate brings its descendants.
    expect(new Set(store.getState().selection.keys)).toEqual(new Set(["orch", "rev", "t1", "t1r", "solo", "shell"]));
  });

  it("with no row selectable, Select all stays offered and the header does not read as all selected", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.type(screen.getByLabelText("Search agents"), "zzz-no-such-agent");
    await waitFor(() => expect(screen.queryAllByRole("treeitem")).toHaveLength(0));
    expect(screen.getByRole("button", { name: "Select all" })).toBeInTheDocument();
    expect(store.getState().selection.keys).toEqual([]);
  });

  it("a filter change drops selected rows it hides", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.click(row("orchestrate"));
    await userEvent.click(row("solo"));
    await userEvent.type(screen.getByLabelText("Search agents"), "orchestrate");
    // solo, selected on its own, is dropped; orchestrate keeps what it brought, although those rows are collapsed away.
    await waitFor(() => expect(store.getState().selection.keys).toEqual(["orch", "rev", "t1", "t1r"]));
  });

  it("collapsing a parent drops its selected children", async () => {
    const store = loadedTree();
    store.dispatch(nodeToggled({ key: "orch", open: true }));
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.click(row("t1-impl"));
    expect(store.getState().selection.keys).toEqual(["t1", "t1r"]);
    await userEvent.keyboard("{ArrowLeft}{ArrowLeft}");
    expect(within(tree()).queryByText("t1-impl")).not.toBeInTheDocument();
    expect(store.getState().selection.keys).toEqual([]);
  });

  it("Esc leaves the mode; not while a dialog is open", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    const dialog = document.createElement("div");
    dialog.setAttribute("role", "dialog");
    document.body.append(dialog);
    await userEvent.keyboard("{Escape}");
    expect(store.getState().selection.active).toBe(true);
    dialog.remove();
    await userEvent.keyboard("{Escape}");
    expect(store.getState().selection.active).toBe(false);
  });

  it("Esc leaves the mode although a hidden docked drawer (role dialog) is mounted", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    const drawer = document.createElement("div");
    drawer.setAttribute("role", "dialog");
    drawer.style.visibility = "hidden";
    document.body.append(drawer);
    await userEvent.keyboard("{Escape}");
    expect(store.getState().selection.active).toBe(false);
    drawer.remove();
  });

  it("moves focus to the first control on Select and back to Select agents on Done and on Esc", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await userEvent.click(screen.getByRole("button", { name: "Select agents" }));
    expect(screen.getByRole("button", { name: "Select all" })).toHaveFocus();
    await userEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(screen.getByRole("button", { name: "Select agents" })).toHaveFocus();
    await userEvent.click(screen.getByRole("button", { name: "Select agents" }));
    await userEvent.click(row("solo"));
    await userEvent.keyboard("{Escape}");
    expect(store.getState().selection.active).toBe(false);
    expect(screen.getByRole("button", { name: "Select agents" })).toHaveFocus();
  });

  it("Esc does not leave the mode while a menu is open", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    const menu = document.createElement("div");
    menu.setAttribute("role", "menu");
    document.body.append(menu);
    await userEvent.keyboard("{Escape}");
    expect(store.getState().selection.active).toBe(true);
    menu.remove();
    await userEvent.keyboard("{Escape}");
    expect(store.getState().selection.active).toBe(false);
  });

  it("Select all hides itself and shows Clear, and comes back when one row is unselected", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    await enterSelection();
    await userEvent.click(screen.getByRole("button", { name: "Select all" }));
    expect(screen.queryByRole("button", { name: "Select all" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Clear" })).toBeInTheDocument();
    await userEvent.click(row("solo"));
    expect(store.getState().selection.keys).not.toContain("solo");
    expect(screen.getByRole("button", { name: "Select all" })).toBeInTheDocument();
  });

  it("Ctrl-click a row outside the mode enters it with that row", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    const user = userEvent.setup();
    await user.keyboard("{Control>}");
    await user.click(row("solo"));
    await user.keyboard("{/Control}");
    expect(store.getState().selection.active).toBe(true);
    expect(store.getState().selection.keys).toEqual(["solo"]);
  });

  it("Ctrl-click entry does not move focus to the first mode-on control", async () => {
    const store = loadedTree();
    renderWithStore(<Sidebar />, store);
    const user = userEvent.setup();
    await user.keyboard("{Control>}");
    await user.click(row("solo"));
    await user.keyboard("{/Control}");
    expect(store.getState().selection.active).toBe(true);
    expect(screen.getByRole("button", { name: "Select all" })).not.toHaveFocus();
  });
});

describe("bulk actions", () => {
  const select = async (...names: string[]): Promise<void> => {
    await userEvent.click(screen.getByRole("button", { name: "Select agents" }));
    for (const name of names) {
      await userEvent.click(row(name));
    }
  };

  /** A store whose list is `entries` both at load and after a run's refresh, so the selection is kept. */
  const bulkStore = (entries: ReturnType<typeof entry>[], api: ReturnType<typeof fakeApi>): ReturnType<typeof testStore> => {
    const store = testStore({ api });
    vi.mocked(api.listEntries).mockImplementation(async () => ({ entries, warnings: [] }));
    store.dispatch(fetchEntries.fulfilled({ entries, warnings: [] }, "req"));
    return store;
  };

  const stopped = (key: string, name: string): ReturnType<typeof entry> =>
    entry({ key, name, workspaceId: key, status: "stopped" });
  const working = (key: string, name: string): ReturnType<typeof entry> =>
    entry({ key, name, workspaceId: key, status: "working" });

  it("Resume runs for eligible selected agents only", async () => {
    const api = fakeApi();
    const store = bulkStore([stopped("alpha", "alpha"), working("gamma", "gamma")], api);
    renderWithStore(<Sidebar />, store);
    await select("alpha", "gamma");
    await userEvent.click(screen.getByRole("button", { name: "Resume 1" }));
    await waitFor(() => expect(store.getState().bulk.run?.finished).toBe(true));
    expect(vi.mocked(api.resumeAgent).mock.calls.map((call) => call[0])).toEqual(["alpha"]);
  });

  it("Remove opens one confirmation listing the selection; Cancel removes nothing", async () => {
    const api = fakeApi();
    const store = bulkStore([stopped("alpha", "alpha"), stopped("beta", "beta")], api);
    renderWithStore(<Sidebar />, store);
    await select("alpha", "beta");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Remove 2…" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByRole("list", { name: "Removed" })).toHaveTextContent("alpha");
    expect(within(dialog).getByRole("list", { name: "Removed" })).toHaveTextContent("beta");
    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(store.getState().bulk.confirmKeys).toBeNull());
    expect(api.removeEntry).not.toHaveBeenCalled();
  });

  it("confirming removes each root once, children included, not twice", async () => {
    const api = fakeApi();
    vi.mocked(api.listEntries).mockImplementation(async () => ({ entries: [...treeEntries()], warnings: [] }));
    const store = testStore({ api });
    store.dispatch(fetchEntries.fulfilled({ entries: [...treeEntries()], warnings: [] }, "req"));
    renderWithStore(<Sidebar />, store);
    await expand("orchestrate");
    await select("orchestrate");
    await userEvent.click(screen.getByRole("button", { name: /^Remove \d+…$/ }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: /^Remove \d+ agents$/ }));
    expect(store.getState().bulk.confirmKeys).toBeNull();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await waitFor(() => expect(store.getState().bulk.run?.finished).toBe(true));
    expect(vi.mocked(api.removeEntry).mock.calls.map((call) => call[0])).toEqual(["orch"]);
  });

  it("a filter that hides a selected root's child on another environment still counts and removes that child", async () => {
    const api = fakeApi();
    const entries = [
      stopped("plan-scope", "plan-scope"),
      entry({
        key: "win-rig:ip-win",
        workspaceId: "ip-win",
        name: "ip-win",
        environment: "win-rig",
        status: "stopped",
        scopeParent: { environment: "local", workspaceId: "plan-scope" },
      }),
    ];
    const store = testStore({
      api,
      state: {
        environments: {
          items: [remoteEnvironment({ id: "win-rig", name: "win-rig" })],
          loadedAt: Date.now(),
          error: null,
          latestRequestId: null,
          warnings: [],
          lastChoice: "local",
        },
      },
    });
    vi.mocked(api.listEntries).mockImplementation(async () => ({ entries, warnings: [] }));
    store.dispatch(fetchEntries.fulfilled({ entries, warnings: [] }, "req"));
    store.dispatch(environmentFilterChanged("local"));
    renderWithStore(<Sidebar />, store);
    expect(within(tree()).queryByText("ip-win")).not.toBeInTheDocument();
    await select("plan-scope");
    await userEvent.click(screen.getByRole("button", { name: "Remove 2…" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByRole("list", { name: "Removed" })).toHaveTextContent("ip-win");
    await userEvent.click(within(dialog).getByRole("button", { name: "Remove 2 agents" }));
    await waitFor(() => expect(store.getState().bulk.run?.finished).toBe(true));
    expect(vi.mocked(api.removeEntry).mock.calls.map((call) => call[0])).toEqual(["plan-scope"]);
  });

  it("a remove in progress names the agent on its row and counts it in the bar", async () => {
    const api = fakeApi({ removeEntry: vi.fn(() => new Promise<never>(() => undefined)) });
    const store = bulkStore([stopped("alpha", "alpha")], api);
    renderWithStore(<Sidebar />, store);
    await select("alpha");
    await userEvent.click(screen.getByRole("button", { name: "Remove 1…" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove" }));
    expect(await screen.findByText("Removing… 0 of 1")).toBeInTheDocument();
    expect(await screen.findByRole("progressbar", { name: "Removing alpha" })).toBeInTheDocument();
  });

  it("a failure shows an error toast with Retry and keeps the failed row selected", async () => {
    const api = fakeApi({
      resumeAgent: vi.fn(async (workspaceId: string) => {
        if (workspaceId === "beta") {
          throw new Error("boom");
        }
        return { id: workspaceId, restored: true, state: "stopped" as const };
      }),
    });
    const store = bulkStore([stopped("alpha", "alpha"), stopped("beta", "beta")], api);
    renderWithStore(<Sidebar />, store);
    await select("alpha", "beta");
    await userEvent.click(screen.getByRole("button", { name: "Resume 2" }));
    await waitFor(() => expect(store.getState().bulk.run?.finished).toBe(true));
    const toast = store.getState().ui.toasts.find((t) => t.severity === "error");
    expect(toast?.message).toBe("Couldn't resume 1 of 2 agents: beta");
    expect(toast?.action?.label).toBe("Retry");
    expect(store.getState().selection.keys).toEqual(["beta"]);
  });

  it("the bar shows progress while the run is going", async () => {
    const api = fakeApi({ resumeAgent: vi.fn(() => new Promise<never>(() => undefined)) });
    const store = bulkStore([stopped("alpha", "alpha")], api);
    renderWithStore(<Sidebar />, store);
    await select("alpha");
    await userEvent.click(screen.getByRole("button", { name: "Resume 1" }));
    expect(await screen.findByText("Resuming… 0 of 1 · alpha")).toBeInTheDocument();
    expect(screen.getByRole("progressbar", { name: "Bulk progress" })).toBeInTheDocument();
    expect(await screen.findByRole("progressbar", { name: "Resuming alpha" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Stop" })).toBeEnabled();
    await userEvent.click(screen.getByRole("button", { name: "Stop" }));
    expect(store.getState().bulk.run?.stopping).toBe(true);
    await userEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(screen.getByText("Resuming… 0 of 1 · alpha")).toBeInTheDocument();
  });
});

describe("children in the selection", () => {
  const family = () => [
    entry({ key: "boss", workspaceId: "boss", name: "boss", status: "stopped", updatedAt: "2026-11-11T09:00:00Z" }),
    entry({ key: "kid-a", workspaceId: "kid-a", name: "kid-a", parentId: "boss", status: "stopped", updatedAt: "2026-11-11T08:00:00Z" }),
    entry({ key: "kid-b", workspaceId: "kid-b", name: "kid-b", parentId: "boss", status: "stopped", updatedAt: "2026-11-11T07:00:00Z" }),
    entry({ key: "kid-h", workspaceId: "kid-h", name: "kid-h", parentId: "boss", hidden: true, status: "stopped", updatedAt: "2026-11-11T06:00:00Z" }),
  ];
  const setup = (api = fakeApi()): ReturnType<typeof testStore> => {
    const entries = family();
    vi.mocked(api.listEntries).mockImplementation(async () => ({ entries, warnings: [] }));
    const store = testStore({ api });
    store.dispatch(fetchEntries.fulfilled({ entries, warnings: [] }, "req"));
    store.dispatch(nodeToggled({ key: "boss", open: true }));
    renderWithStore(<Sidebar />, store);
    return store;
  };
  const enter = async (): Promise<void> => {
    await userEvent.click(screen.getByRole("button", { name: "Select agents" }));
  };
  const countLine = (): HTMLElement => screen.getByText(/^\d+ selected/);
  const checked = (name: string): boolean => row(name).getAttribute("aria-selected") === "true";

  it("checking a parent checks its visible children", async () => {
    setup();
    await enter();
    await userEvent.click(row("boss"));
    expect(checked("boss")).toBe(true);
    expect(checked("kid-a")).toBe(true);
    expect(checked("kid-b")).toBe(true);
  });

  it("unchecking a child leaves the parent checked", async () => {
    const store = setup();
    await enter();
    await userEvent.click(row("boss"));
    await userEvent.click(row("kid-a"));
    expect(checked("boss")).toBe(true);
    expect(checked("kid-a")).toBe(false);
    expect(store.getState().selection.keys).not.toContain("kid-a");
  });

  it("selecting a child does not select its parent", async () => {
    const store = setup();
    await enter();
    await userEvent.click(row("kid-a"));
    expect(store.getState().selection.keys).toEqual(["kid-a"]);
  });

  it("Space on a focused parent selects its children, and Esc still leaves the mode", async () => {
    const store = setup();
    await enter();
    row("boss").focus();
    await userEvent.keyboard(" ");
    expect(checked("kid-a")).toBe(true);
    await userEvent.keyboard("{Escape}");
    expect(store.getState().selection.active).toBe(false);
  });

  it("the count says how many selected agents are not shown", async () => {
    setup();
    await enter();
    await userEvent.click(row("boss"));
    expect(countLine()).toHaveTextContent("4 selected (1 not shown)");
    expect(screen.queryByRole("treeitem", { name: /kid-h/ })).not.toBeInTheDocument();
  });

  it("the Selected agents panel lists the hidden child as not shown, and unchecking it drops it", async () => {
    const store = setup();
    await enter();
    await userEvent.click(row("boss"));
    await userEvent.click(screen.getByRole("button", { name: /Selected agents/ }));
    const panel = screen.getByRole("list", { name: "Selected agents" });
    const hidden = within(panel).getByRole("checkbox", { name: "kid-h" });
    expect(hidden.closest("li")).toHaveTextContent("under boss");
    expect(hidden.closest("li")).toHaveTextContent("not shown");
    expect(within(panel).getByRole("checkbox", { name: "kid-a" }).closest("li")).not.toHaveTextContent("not shown");
    await userEvent.click(hidden);
    expect(store.getState().selection.keys).not.toContain("kid-h");
    expect(store.getState().selection.keys).toContain("boss");
    expect(countLine()).toHaveTextContent("3 selected");
    expect(countLine()).not.toHaveTextContent("not shown");
  });

  it("a hidden child selected through its parent stays selected with Show hidden off", async () => {
    const store = setup();
    await enter();
    await userEvent.click(row("boss"));
    await waitFor(() => expect(store.getState().selection.keys).toContain("kid-h"));
  });

  it("says how many children are selected, as text and as the row's description", async () => {
    setup();
    await enter();
    await userEvent.click(row("boss"));
    expect(row("boss")).toHaveAccessibleDescription("3 children selected");
    await userEvent.click(row("kid-a"));
    expect(row("boss")).toHaveAccessibleDescription("2 of 3 children selected");
    expect(within(row("boss")).getByText("2 of 3 children selected")).toBeInTheDocument();
    expect(row("kid-b")).toHaveAccessibleDescription("");
  });

  it("keeps the hint out of the row's name and describes only rows that have one", async () => {
    setup();
    await enter();
    await userEvent.click(row("boss"));
    expect(row("boss").getAttribute("aria-describedby")).not.toBeNull();
    expect(row("boss")).toHaveAccessibleName(expect.not.stringContaining("children selected"));
    expect(row("kid-b")).not.toHaveAttribute("aria-describedby");
  });

  it("shows no hint on an unchecked parent whose child is checked", async () => {
    setup();
    await enter();
    await userEvent.click(row("kid-a"));
    expect(row("boss")).toHaveAccessibleDescription("");
    expect(screen.queryByText(/children selected/)).not.toBeInTheDocument();
  });

  it("says 1 child for a single descendant", async () => {
    const entries = [family()[0], family()[1]].filter((e): e is NonNullable<typeof e> => e !== undefined);
    const api = fakeApi();
    vi.mocked(api.listEntries).mockImplementation(async () => ({ entries, warnings: [] }));
    const store = testStore({ api });
    store.dispatch(fetchEntries.fulfilled({ entries, warnings: [] }, "req"));
    renderWithStore(<Sidebar />, store);
    await enter();
    await userEvent.click(row("boss"));
    expect(row("boss")).toHaveAccessibleDescription("1 child selected");
  });

  it("shows no hint outside the mode", () => {
    setup();
    expect(screen.queryByText(/children selected/)).not.toBeInTheDocument();
  });

  it("Select all includes a hidden descendant of a matching row", async () => {
    const store = setup();
    await enter();
    await userEvent.click(screen.getByRole("button", { name: "Select all" }));
    expect(store.getState().selection.keys).toContain("kid-h");
    expect(countLine()).toHaveTextContent("4 selected (1 not shown)");
  });

  it("Ctrl-click outside the mode enters it with the row's subtree", async () => {
    const store = setup();
    const user = userEvent.setup();
    await user.keyboard("{Control>}");
    await user.click(row("boss"));
    await user.keyboard("{/Control}");
    expect(new Set(store.getState().selection.keys)).toEqual(new Set(["boss", "kid-a", "kid-b", "kid-h"]));
    expect(store.getState().selection.anchor).toBe("boss");
  });

  it("the remove confirmation names the kept child under its parent, children first", async () => {
    setup();
    await enter();
    await userEvent.click(row("boss"));
    await userEvent.click(row("kid-b"));
    await userEvent.click(screen.getByRole("button", { name: "Remove 3…" }));
    const dialog = screen.getByRole("dialog");
    const items = within(within(dialog).getByRole("list", { name: "Removed" })).getAllByRole("listitem");
    expect(items.map((li) => li.querySelector("b")?.textContent)).toEqual(["kid-a", "kid-h", "boss"]);
    expect(items[2]).toHaveTextContent("Kept as top-level: kid-b");
    expect(within(dialog).getByText("1 unselected child is kept and becomes a top-level agent.")).toBeInTheDocument();
  });

  it("removes children first, the parent last with keepChildren", async () => {
    const api = fakeApi();
    const store = setup(api);
    await enter();
    await userEvent.click(row("boss"));
    await userEvent.click(row("kid-b"));
    await userEvent.click(screen.getByRole("button", { name: "Remove 3…" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Remove 3 agents" }));
    await waitFor(() => expect(store.getState().bulk.run?.finished).toBe(true));
    const calls = vi.mocked(api.removeEntry).mock.calls;
    expect(calls.map((c) => [c[0], c[2]])).toEqual([
      ["kid-a", false],
      ["kid-h", false],
      ["boss", true],
    ]);
  });

  it("resumes children before their parent, hidden ones included", async () => {
    const api = fakeApi();
    const store = setup(api);
    await enter();
    await userEvent.click(row("boss"));
    await userEvent.click(screen.getByRole("button", { name: "Resume 4" }));
    await waitFor(() => expect(store.getState().bulk.run?.finished).toBe(true));
    expect(vi.mocked(api.resumeAgent).mock.calls.map((c) => c[0])).toEqual(["kid-a", "kid-b", "kid-h", "boss"]);
  });

  it("Retry of a remove reopens the confirmation with exactly the given keys, without their descendants", async () => {
    const store = setup();
    store.dispatch(removeConfirmOpened(["boss"]));
    const dialog = await screen.findByRole("dialog");
    // boss is planned alone: its children are not selected, so they are kept, not added (Retry does not expand a parent's children).
    expect(within(dialog).getByRole("heading", { name: "Remove agent boss?" })).toBeInTheDocument();
    const items = within(within(dialog).getByRole("list", { name: "Removed" })).getAllByRole("listitem");
    expect(items).toHaveLength(1);
    expect(items[0]).toHaveTextContent("Kept as top-level: kid-a, kid-b");
  });

  it("the Selected agents list is not in the tree, so the tree's roving stop is unchanged", async () => {
    setup();
    await enter();
    await userEvent.click(row("boss"));
    expect(within(tree()).queryByRole("checkbox")).not.toBeInTheDocument();
  });
});

describe("offline reasons while the selection sits idle", () => {
  afterEach(() => vi.useRealTimers());

  it("refreshes the clock they quote, so a reason does not use the time the selection was made", async () => {
    vi.useFakeTimers();
    const local = (day: number, h: number, m: number, sec = 0): Date => new Date(2026, 11, day, h, m, sec);
    vi.setSystemTime(local(3, 23, 59, 50));
    const remote = entry({ key: "env:win-rig:far", workspaceId: "far", name: "far-agent", environment: "win-rig", environmentOnline: false, status: "stopped" });
    const store = testStore({
      state: {
        environments: {
          items: [remoteEnvironment({ id: "win-rig", name: "win-rig", status: "offline", lastSeen: local(3, 23, 50).toISOString() })],
          loadedAt: Date.now(),
          error: null,
          latestRequestId: null,
          warnings: [],
          lastChoice: "local",
        },
      },
    });
    store.dispatch(fetchEntries.fulfilled({ entries: [remote], warnings: [] }, "req"));
    store.dispatch(selectionStarted([remote.key]));
    renderWithStore(<Sidebar />, store);
    expect(document.body.textContent).toContain("win-rig is offline (last seen 23:50)");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(31_000);
    });
    expect(document.body.textContent).toContain("win-rig is offline (last seen 2026-12-03 23:50)");
  });
});
