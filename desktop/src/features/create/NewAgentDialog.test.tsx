import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, type Artifact } from "../../api";
import { configListingWith, fakeApi, remoteEnvironment, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEnvironments, lastChoiceKey } from "../environments/environmentsSlice";
import { dialogOpened } from "../ui/uiSlice";
import { NewAgentDialog } from "./NewAgentDialog";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(async () => []),
  Channel: class {},
}));

afterEach(() => {
  vi.restoreAllMocks();
});

const openDialog = (api = fakeApi()): ReturnType<typeof testStore> => {
  const store = testStore({ api });
  store.dispatch(dialogOpened("agent"));
  renderWithStore(<NewAgentDialog />, store);
  return store;
};

/** Picks the ws runner once the runner's models have loaded and enabled it. */
const chooseWsRunner = async (): Promise<void> => {
  await userEvent.click(screen.getByRole("combobox", { name: "Runner" }));
  await waitFor(() => expect(screen.getByRole("option", { name: "ws runner" })).not.toHaveAttribute("aria-disabled", "true"));
  await userEvent.click(screen.getByRole("option", { name: "ws runner" }));
};

/** Picks a runner by its menu label. */
const chooseRunner = async (label: string): Promise<void> => {
  await userEvent.click(screen.getByRole("combobox", { name: "Runner" }));
  await userEvent.click(screen.getByRole("option", { name: label }));
};

const openWithEnvironments = (items = [remoteEnvironment()], api = fakeApi(), lastChoice = "local"): ReturnType<typeof testStore> => {
  const store = testStore({
    api,
    state: { environments: { items, loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice } },
  });
  store.dispatch(dialogOpened("agent"));
  renderWithStore(<NewAgentDialog />, store);
  return store;
};

describe("NewAgentDialog environment", () => {
  it("hides the picker without environments", () => {
    openDialog();
    expect(screen.queryByLabelText("Environment")).not.toBeInTheDocument();
  });

  it("omits environment for local", async () => {
    const api = fakeApi();
    openWithEnvironments([remoteEnvironment()], api);
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(vi.mocked(api.createAgent).mock.calls[0]?.[0]).not.toHaveProperty("environment");
  });

  it("sends environment with the new agent", async () => {
    const api = fakeApi();
    openWithEnvironments([remoteEnvironment()], api);
    await userEvent.click(screen.getByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ environment: "linux-server" }));
  });

  it("remembers the last choice on submit", async () => {
    const store = openWithEnvironments();
    await userEvent.click(screen.getByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    await waitFor(() => expect(store.getState().environments.lastChoice).toBe("linux-server"));
    expect(window.localStorage.getItem(lastChoiceKey)).toBe("linux-server");
  });

  it("doesn't remember a choice when the agent didn't start", async () => {
    const api = fakeApi({ createAgent: vi.fn(async () => Promise.reject({ code: "x", message: "no" })) });
    const store = openWithEnvironments([remoteEnvironment()], api);
    await userEvent.click(screen.getByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    await screen.findByText("no");
    expect(store.getState().environments.lastChoice).toBe("local");
  });

  it("starts at the remembered environment", async () => {
    const api = fakeApi();
    openWithEnvironments([remoteEnvironment()], api, "linux-server");
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ environment: "linux-server" }));
  });

  it("sends local when the remembered environment is offline", async () => {
    const api = fakeApi();
    openWithEnvironments([remoteEnvironment({ status: "offline" })], api, "linux-server");
    expect(screen.getByText("linux-server is offline; using local")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(vi.mocked(api.createAgent).mock.calls[0]?.[0]).not.toHaveProperty("environment");
  });

  it("falls back to local and says so when the picked environment goes offline", async () => {
    const api = fakeApi({
      environmentsList: vi.fn(async () => ({ environments: [remoteEnvironment({ status: "offline", lastSeen: "2026-11-23T14:02:00Z" })], warnings: [] })),
    });
    const store = testStore({
      api,
      state: { environments: { items: [remoteEnvironment()], loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice: "local" } },
    });
    store.dispatch(dialogOpened("agent"));
    renderWithStore(<NewAgentDialog />, store);
    await userEvent.click(screen.getByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
    await act(async () => {
      await store.dispatch(fetchEnvironments());
    });
    expect(screen.getByRole("combobox", { name: "Environment" })).toHaveTextContent("local");
    expect(screen.getByText("linux-server is offline; using local")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(vi.mocked(api.createAgent).mock.calls[0]?.[0]).not.toHaveProperty("environment");
  });

  it("disables Start when claude is missing on the environment", async () => {
    const hello = { ...remoteEnvironment().hello!, claude: "missing" as const, claudeVersion: null };
    openWithEnvironments([remoteEnvironment({ hello })], fakeApi(), "linux-server");
    expect(screen.getByText("claude isn't installed on linux-server.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start agent" })).toBeDisabled();
    await userEvent.click(screen.getByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "local" }));
    expect(screen.queryByText(/isn't installed/)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled();
  });
});

describe("NewAgentDialog", () => {
  it("starts an agent with the name and task", async () => {
    const api = fakeApi();
    openDialog(api);
    await userEvent.type(screen.getByLabelText("Name"), "fix-login");
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(
      expect.objectContaining({ name: "fix-login", prompt: "Fix the bug", specs: [] }),
    );
  });

  it("starts a ws runner agent with its model and endpoint, and no permission mode", async () => {
    const api = fakeApi();
    openDialog(api);
    await chooseWsRunner();
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.click(screen.getByRole("combobox", { name: "Model" }));
    await userEvent.click(screen.getByRole("option", { name: "qwen9b · qwen/qwen3.5-9b" }));
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(
      expect.objectContaining({ runner: "ws", model: "qwen9b", endpoint: "", permissionMode: "", prompt: "Fix the bug" }),
    );
  });

  it("requires a task for the ws runner: submit focuses it, and starts once one is typed", async () => {
    const api = fakeApi();
    openDialog(api);
    await chooseWsRunner();
    const start = screen.getByRole("button", { name: "Start agent" });
    expect(start).toBeEnabled();
    await userEvent.click(start);
    expect(screen.getByLabelText("Task")).toHaveFocus();
    expect(screen.getByText("Required for the ws runner")).toBeInTheDocument();
    expect(api.createAgent).not.toHaveBeenCalled();
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.click(start);
    await waitFor(() => expect(api.createAgent).toHaveBeenCalled());
  });

  it("offers to leave the task empty for Claude Code only", async () => {
    openDialog();
    expect(screen.getByPlaceholderText(/Leave empty to start it needing input/)).toBeInTheDocument();
    await chooseWsRunner();
    expect(screen.queryByPlaceholderText(/Leave empty/)).not.toBeInTheDocument();
    expect(screen.getByPlaceholderText("What should the agent do?")).toBeInTheDocument();
  });

  it("starts a Claude headless agent with runner claude-headless, and no endpoint or permission mode", async () => {
    const api = fakeApi();
    openDialog(api);
    await chooseRunner("Claude headless (experimental)");
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(
      expect.objectContaining({ runner: "claude-headless", endpoint: "", permissionMode: "", prompt: "Fix the bug" }),
    );
  });

  it("requires a task for Claude headless: submit focuses it, says so, and starts nothing", async () => {
    const api = fakeApi();
    openDialog(api);
    await chooseRunner("Claude headless (experimental)");
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(screen.getByLabelText("Task")).toHaveFocus();
    expect(screen.getByText("Required for Claude headless")).toBeInTheDocument();
    expect(api.createAgent).not.toHaveBeenCalled();
  });

  it("shows the task placeholder without the leave-empty note for Claude headless", async () => {
    openDialog();
    await chooseRunner("Claude headless (experimental)");
    expect(screen.getByPlaceholderText("What should the agent do?")).toBeInTheDocument();
    expect(screen.queryByPlaceholderText(/Leave empty/)).not.toBeInTheDocument();
  });

  it("starts Claude headless without the Claude Code model or permission mode chosen before the switch", async () => {
    const api = fakeApi();
    openDialog(api);
    await userEvent.click(screen.getByRole("combobox", { name: "Model" }));
    await userEvent.click(screen.getByRole("option", { name: "opus" }));
    await userEvent.click(screen.getByRole("combobox", { name: "Permission mode" }));
    await userEvent.click(screen.getByRole("option", { name: "acceptEdits" }));
    await chooseRunner("Claude headless (experimental)");
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(
      expect.objectContaining({ runner: "claude-headless", model: "", endpoint: "", permissionMode: "", prompt: "Fix the bug" }),
    );
  });

  it("sends runner claude for Claude Code, the default", async () => {
    const api = fakeApi();
    openDialog(api);
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ runner: "claude" }));
  });

  it("closes once the agent has started", async () => {
    const store = openDialog();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(store.getState().ui.dialog).toBeNull();
  });

  it("clears Name, Task and repo specs once the agent has started", async () => {
    const store = openDialog();
    await userEvent.type(screen.getByLabelText("Name"), "Fix login");
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.type(screen.getByRole("combobox", { name: /Repositories/ }), "api{Enter}");
    expect(screen.getByRole("button", { name: "Remove api" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(store.getState().ui.dialog).toBeNull();

    act(() => {
      store.dispatch(dialogOpened("agent"));
    });

    expect(screen.getByLabelText("Name")).toHaveValue("");
    expect(screen.getByLabelText("Task")).toHaveValue("");
    expect(screen.queryByRole("button", { name: "Remove api" })).not.toBeInTheDocument();
  });

  it("keeps the untrusted hint true beside an older ws's message asking for trust by hand", async () => {
    const older = "Trust the workspace root once: run `claude` in /w, accept the trust prompt, then retry";
    const api = fakeApi({
      createAgent: vi.fn(async () =>
        Promise.reject({ code: "claude_untrusted", message: older, details: { directory: "/w" } }),
      ),
    });
    openDialog(api);
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(await screen.findByText(/A current ws trusts each workspace itself/)).toHaveTextContent(
      "A current ws trusts each workspace itself. If the message above asks you to trust a folder by hand, that ws is older: update it, or do as the message says.",
    );
    expect(screen.queryByText(/nothing to trust by hand/)).not.toBeInTheDocument();
    expect(screen.queryByText(/claude --version/)).not.toBeInTheDocument();
  });

  it("puts a reference to an attached file in the task", async () => {
    vi.spyOn(api, "artifactAdd").mockResolvedValue(storedArtifact("art-00000009", "shot.png"));
    openDialog();

    await userEvent.upload(pickerInput(), new File(["png"], "shot.png", { type: "image/png" }));

    await waitFor(() => expect(screen.getByLabelText("Task")).toHaveValue("@artifact:art-00000009 "));
  });

  it("is a drawer named New agent", () => {
    openDialog(fakeApi());
    expect(screen.getByRole("dialog", { name: "New agent" })).toBeInTheDocument();
  });

  it("ignores Escape while the agent starts", async () => {
    const store = openDialog(fakeApi({ createAgent: vi.fn(() => new Promise<never>(() => undefined)) }));
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Start agent" })).toBeDisabled());
    // The disabled button drops focus; put it back inside the drawer so Escape reaches it.
    await userEvent.click(screen.getByLabelText("Name"));
    await userEvent.keyboard("{Escape}");
    expect(store.getState().ui.dialog).toBe("agent");
  });

  it("keeps the values when the agent doesn't start", async () => {
    const api = fakeApi({ createAgent: vi.fn(async () => Promise.reject({ code: "x", message: "no" })) });
    openDialog(api);
    await userEvent.type(screen.getByLabelText("Name"), "Fix login");
    await userEvent.type(screen.getByLabelText("Task"), "Fix the bug");
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    await screen.findByText("no");
    expect(screen.getByLabelText("Name")).toHaveValue("Fix login");
    expect(screen.getByLabelText("Task")).toHaveValue("Fix the bug");
  });

  it("asks before closing a changed draft, and Keep editing keeps it", async () => {
    const store = openDialog();
    await userEvent.type(screen.getByLabelText("Name"), "Fix login");
    await userEvent.keyboard("{Escape}");
    expect(screen.getByRole("dialog", { name: "Discard changes?" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Keep editing" }));
    await waitFor(() => expect(screen.getByRole("dialog", { name: "New agent" })).toBeInTheDocument());
    expect(screen.getByLabelText("Name")).toHaveValue("Fix login");
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await userEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect(store.getState().ui.dialog).toBeNull();
  });

  it("keeps Start agent in the footer, with the fields in the scrolling content", () => {
    openDialog(fakeApi());
    const dialog = screen.getByRole("dialog");
    const content = dialog.querySelector(".content");

    expect(dialog.querySelector("form")).toHaveClass("form");
    expect(content).toHaveClass("content");
    expect(content).toContainElement(screen.getByLabelText("Task"));
    expect(content).not.toContainElement(screen.getByRole("button", { name: "Start agent" }));
  });

  it("holds Start agent while a file uploads", async () => {
    let finish: (value: Artifact) => void = () => undefined;
    const add = vi.spyOn(api, "artifactAdd").mockImplementation(() => new Promise<Artifact>((resolve) => (finish = resolve)));
    openDialog();

    await userEvent.upload(pickerInput(), new File(["png"], "shot.png", { type: "image/png" }));

    expect(screen.getByRole("button", { name: "Start agent" })).toBeDisabled();
    // The file is read before the API call, and `finish` does nothing until that call is made.
    await waitFor(() => expect(add).toHaveBeenCalled());
    finish(storedArtifact("art-00000009", "shot.png"));
    await waitFor(() => expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled());
  });
});

const scopeListing = (value: readonly string[]) =>
  configListingWith([{ key: "environments.default_scope", type: "strings", value, default: [], set: true }]);

const scopeApi = (value: readonly string[] = []) => fakeApi({ configList: vi.fn(async () => scopeListing(value)) });

/** A config read the test resolves by hand, to play out a slow default_scope load. */
const deferredConfig = () => {
  let resolve: (listing: ReturnType<typeof scopeListing>) => void = () => undefined;
  const configList = vi.fn(() => new Promise<ReturnType<typeof scopeListing>>((done) => (resolve = done)));
  return { configList, land: (listing: ReturnType<typeof scopeListing>) => resolve(listing) };
};

const startForm = (): HTMLFormElement => {
  // The Start button sits in the drawer footer, outside the form, and submits it by id.
  const formId = screen.getByRole("button", { name: "Start agent" }).getAttribute("form");
  const form = formId === null ? null : document.getElementById(formId);
  if (!(form instanceof HTMLFormElement)) {
    throw new Error("New agent has no form");
  }
  return form;
};

const enrolledNames = (count: number) =>
  Array.from({ length: count }, (_, index) => remoteEnvironment({ id: `env_${index}`, name: `env-${index}` }));

describe("NewAgentDialog scope", () => {
  it("defaults to its own environment when default_scope is empty", async () => {
    const api = scopeApi();
    openWithEnvironments([remoteEnvironment()], api);
    await waitFor(() => expect(api.configList).toHaveBeenCalledTimes(1));
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local"] }));
  });

  it("preselects default_scope's enrolled names and warns about the rest", async () => {
    const api = scopeApi(["linux-server", "old-rig"]);
    openWithEnvironments([remoteEnvironment()], api);
    expect(await screen.findByRole("checkbox", { name: "linux-server" })).toBeChecked();
    expect(screen.getByText("default_scope lists old-rig, which isn't enrolled; it's left out.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local", "linux-server"] }));
  });

  it("never remembers a widened scope between openings", async () => {
    const api = scopeApi();
    const store = openWithEnvironments([remoteEnvironment()], api);
    await userEvent.click(await screen.findByRole("checkbox", { name: "linux-server" }));
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    act(() => {
      store.dispatch(dialogOpened("agent"));
    });
    expect(await screen.findByRole("checkbox", { name: "linux-server" })).not.toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local"] }));
  });

  it("prefilled specs never touch the scope", async () => {
    const api = scopeApi();
    const store = testStore({
      api,
      state: { environments: { items: [remoteEnvironment()], loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice: "local" } },
    });
    store.dispatch(dialogOpened("agent", ["acme/app@main"]));
    renderWithStore(<NewAgentDialog />, store);
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(
      expect.objectContaining({ specs: ["acme/app@main"], envScope: ["local"] }),
    );
  });

  it("its own environment is always checked and can't be unchecked", async () => {
    openWithEnvironments([remoteEnvironment()], scopeApi(), "linux-server");
    const own = await screen.findByRole("checkbox", { name: "linux-server · its own environment" });
    expect(own).toBeChecked();
    expect(own).toBeDisabled();
  });

  it("switching the target doesn't carry the old target into the scope", async () => {
    const api = scopeApi();
    openWithEnvironments([remoteEnvironment()], api);
    await userEvent.click(await screen.findByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
    expect(screen.getByRole("checkbox", { name: "local" })).not.toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["linux-server"] }));
  });

  it("pending environments aren't offered", async () => {
    const pending = remoteEnvironment({ id: "env_5e6f", name: "lab-pi", state: "pending", status: "pending" });
    openWithEnvironments([remoteEnvironment(), pending], scopeApi(["lab-pi"]));
    await waitFor(() => expect(screen.queryByRole("checkbox", { name: "lab-pi" })).not.toBeInTheDocument());
  });

  it("offline environments can be chosen with a note", async () => {
    const api = scopeApi();
    openWithEnvironments([remoteEnvironment({ name: "win-rig", status: "offline" })], api);
    await userEvent.click(await screen.findByRole("checkbox", { name: "win-rig · offline" }));
    expect(screen.getByText("win-rig is offline: a child can start there once it's back online.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local", "win-rig"] }));
  });

  it("omits envScope when no environment is enrolled", async () => {
    const api = scopeApi(["linux-server"]);
    openDialog(api);
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(vi.mocked(api.createAgent).mock.calls[0]?.[0]).not.toHaveProperty("envScope");
  });

  it("sends envScope with its own environment first", async () => {
    const api = scopeApi(["local"]);
    openWithEnvironments([remoteEnvironment()], api);
    await userEvent.click(await screen.findByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["linux-server", "local"] }));
  });

  it("shows environment_unknown with a hint", async () => {
    const api = fakeApi({
      createAgent: vi.fn(async () =>
        Promise.reject({
          code: "environment_unknown",
          message: "no such environment: old-rig (ws env list shows them)",
          details: { environment: "old-rig" },
        }),
      ),
    });
    openDialog(api);
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(await screen.findByText("no such environment: old-rig (ws env list shows them)")).toBeInTheDocument();
    expect(
      screen.getByText("An environment in the scope was removed or never enrolled; reopen New agent to refresh the list."),
    ).toBeInTheDocument();
  });

  it("a failed config read falls back to its own environment with a warning", async () => {
    const api = fakeApi({
      configList: vi.fn(async () => Promise.reject({ code: "config", message: "config.toml is unreadable" })),
    });
    openWithEnvironments([remoteEnvironment()], api);
    expect(
      await screen.findByText(
        "couldn't read default_scope: config.toml is unreadable; the agent will start with its own environment only.",
      ),
    ).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local"] }));
  });

  it("opens with Start enabled when default_scope holds 64 names besides its own environment", async () => {
    const names = enrolledNames(64).map((env) => env.name);
    const api = scopeApi(names);
    openWithEnvironments(enrolledNames(64), api);
    await waitFor(() => expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled());
    expect(screen.queryByText("At most 64 environments.")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    const kept = names.slice(0, 63).sort((a, b) => a.localeCompare(b));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local", ...kept] }));
  });

  it("disables Start with more than 64 environments in the scope", async () => {
    const names = enrolledNames(64).map((env) => env.name);
    openWithEnvironments(enrolledNames(64), scopeApi(names.slice(0, 63)));
    await waitFor(() => expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled());
    await userEvent.click(screen.getByRole("checkbox", { name: "env-63" }));
    expect(await screen.findByText("At most 64 environments.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start agent" })).toBeDisabled();
    await userEvent.click(screen.getByRole("checkbox", { name: "env-0" }));
    expect(screen.queryByText("At most 64 environments.")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled();
  });

  it("keeps Start disabled until default_scope has loaded, then preselects it", async () => {
    const config = deferredConfig();
    const api = fakeApi({ configList: config.configList });
    openWithEnvironments([remoteEnvironment()], api);
    await waitFor(() => expect(api.configList).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: "Start agent" })).toBeDisabled();
    await act(async () => config.land(scopeListing(["linux-server"])));
    await waitFor(() => expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local", "linux-server"] }));
  });

  it("enables Start while default_scope loads with no environment enrolled", async () => {
    const config = deferredConfig();
    openDialog(fakeApi({ configList: config.configList }));
    await waitFor(() => expect(config.configList).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled();
  });

  it("ignores a submit while default_scope is still loading", async () => {
    const config = deferredConfig();
    const api = fakeApi({ configList: config.configList });
    openWithEnvironments([remoteEnvironment()], api);
    await waitFor(() => expect(config.configList).toHaveBeenCalledTimes(1));
    fireEvent.submit(startForm());
    await act(async () => undefined);
    expect(api.createAgent).not.toHaveBeenCalled();
    await act(async () => config.land(scopeListing(["linux-server"])));
  });

  it("keeps a toggle made before default_scope lands", async () => {
    const config = deferredConfig();
    const api = fakeApi({ configList: config.configList });
    openWithEnvironments([remoteEnvironment(), remoteEnvironment({ id: "env_b20d", name: "win-rig" })], api);
    await waitFor(() => expect(api.configList).toHaveBeenCalledTimes(1));
    await userEvent.click(screen.getByRole("checkbox", { name: "win-rig" }));
    await act(async () => config.land(scopeListing(["linux-server"])));
    await waitFor(() => expect(screen.getByRole("button", { name: "Start agent" })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(api.createAgent).toHaveBeenCalledWith(expect.objectContaining({ envScope: ["local", "linux-server", "win-rig"] }));
  });

  it("hints at starting the app outside a workspace when ws refuses a scope", async () => {
    const api = fakeApi({
      createAgent: vi.fn(async () =>
        Promise.reject({
          code: "usage",
          message: "an agent never grants a scope or picks an environment with --env-scope; use ws machine spawn --env",
        }),
      ),
    });
    openDialog(api);
    await userEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(await screen.findByText("ws refuses a scope from inside a workspace; start the desktop app outside one.")).toBeInTheDocument();
  });
});

const pickerInput = (): HTMLInputElement => {
  const picker = document.querySelector<HTMLInputElement>('input[type="file"]');
  if (picker === null) {
    throw new Error("no file picker");
  }
  return picker;
};

const storedArtifact = (id: string, name: string): Artifact => ({
  id,
  reference: `@artifact:${id}`,
  name,
  title: null,
  kind: "image",
  contentType: "image/png",
  latest: 1,
  size: 3,
  createdAt: "2026-11-23T18:00:00Z",
  updatedAt: "2026-11-23T18:00:00Z",
  createdBy: { kind: "person", workspace: null, name: null },
  threads: { open: 0, resolved: 0, detached: 0 },
  revisions: [],
});
