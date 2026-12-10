import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api";
import { loop, remoteEnvironment, testStore, wsLoop } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEnvironments } from "../environments/environmentsSlice";
import { LoopForm, type LoopFormProps } from "./LoopForm";

const renderForm = (props: Partial<LoopFormProps> = {}) => {
  const onSubmit = vi.fn();
  renderWithStore(
    <LoopForm error={null} submitting={false} onCancel={vi.fn()} onSubmit={onSubmit} {...props} />,
    testStore(),
  );
  return { onSubmit };
};

const typeRequiredFields = async (): Promise<void> => {
  await userEvent.type(screen.getByRole("textbox", { name: /Name/ }), "deps");
  await userEvent.type(screen.getByRole("textbox", { name: /Prompt/ }), "Update the dependencies.");
};

afterEach(() => {
  vi.restoreAllMocks();
});

describe("LoopForm", () => {
  it("keeps a runner it does not know, shows it read-only, and saves it unchanged", async () => {
    const { onSubmit } = renderForm({ loop: loop({ runner: "claude-headless" }) });
    const runner = screen.getByRole("combobox", { name: "Runner" });
    expect(runner).toHaveAttribute("aria-disabled", "true");
    expect(runner).toHaveTextContent("claude-headless");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ runner: "claude-headless" }));
  });

  it("adds a loop with a period in minutes, repos, and the default keep", async () => {
    const { onSubmit } = renderForm();
    await typeRequiredFields();
    const every = screen.getByRole("spinbutton", { name: "Every" });
    await userEvent.clear(every);
    await userEvent.type(every, "90");
    await userEvent.click(screen.getByRole("combobox", { name: "Every unit" }));
    await userEvent.click(screen.getByRole("option", { name: "minutes" }));
    await userEvent.type(screen.getByRole("combobox", { name: /Repositories/ }), "buff-bear{Enter}api{Enter}");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith({
      name: "deps",
      title: "deps",
      every: "1h30m",
      prompt: "Update the dependencies.",
      specs: ["buff-bear", "api"],
      keep: 5,
      model: "",
      permissionMode: "",
      hidden: true,
      runner: "claude",
      endpoint: "",
    });
  });

  it("edits a loop, keeping its name, script, timeout, and variables", async () => {
    const { onSubmit } = renderForm({
      loop: loop({ every: "48h", script: "true", scriptTimeout: "45s", vars: { A: "1" }, specs: ["buff-bear"] }),
    });
    expect(screen.getByRole("heading", { name: "Edit deps" })).toBeInTheDocument();
    expect(screen.getByText("ID: deps; the ID can't be changed")).toBeInTheDocument();
    expect(screen.getByRole("spinbutton", { name: "Every" })).toHaveValue(2);
    expect(screen.getByRole("combobox", { name: "Every unit" })).toHaveTextContent("days");
    expect(screen.getByRole("textbox", { name: /Script/ })).toHaveValue("true");
    expect(screen.getByRole("spinbutton", { name: /Timeout/ })).toHaveValue(45);
    expect(screen.getByRole("combobox", { name: "Timeout unit" })).toHaveTextContent("seconds");
    expect(screen.getByRole("textbox", { name: "Key 1" })).toHaveValue("A");
    expect(screen.getByText("buff-bear")).toBeInTheDocument();
    await userEvent.clear(screen.getByRole("spinbutton", { name: "Keep runs" }));
    await userEvent.type(screen.getByRole("spinbutton", { name: "Keep runs" }), "3");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith({
      name: "deps",
      title: "deps",
      every: "48h",
      prompt: "Update the dependencies and open a PR.",
      specs: ["buff-bear"],
      keep: 3,
      model: "",
      permissionMode: "",
      script: "true",
      scriptTimeout: "45s",
      vars: [{ key: "A", value: "1" }],
      hidden: true,
      runner: "claude",
      endpoint: "",
    });
  });

  it("round-trips a ws loop's runner, model and endpoint", async () => {
    const { onSubmit } = renderForm({ loop: wsLoop({ endpoint: "gpu" }) });
    expect(screen.getByRole("combobox", { name: "Runner" })).toHaveTextContent("ws runner");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ runner: "ws", model: "qwen9b", endpoint: "gpu", permissionMode: "" }),
    );
  });

  it("keeps a Claude loop's model and permission mode, with no endpoint", async () => {
    const { onSubmit } = renderForm({ loop: loop({ model: "opus", permissionMode: "acceptEdits" }) });
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ runner: "claude", model: "opus", permissionMode: "acceptEdits", endpoint: "" }),
    );
  });

  it("clears the model and permission mode when the runner is switched to ws", async () => {
    const { onSubmit } = renderForm({ loop: loop({ model: "opus", permissionMode: "acceptEdits" }) });
    await userEvent.click(screen.getByRole("combobox", { name: "Runner" }));
    await waitFor(() => expect(screen.getByRole("option", { name: "ws runner" })).not.toHaveAttribute("aria-disabled", "true"));
    await userEvent.click(screen.getByRole("option", { name: "ws runner" }));
    expect(screen.queryByRole("combobox", { name: "Permission mode" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ runner: "ws", model: "", permissionMode: "", endpoint: "" }),
    );
  });

  it("shows the hide switch on for a new loop", () => {
    renderForm();
    expect(screen.getByRole("switch", { name: "Hide runs in Agents" })).toBeChecked();
    expect(screen.getByText("Blocked runs and runs that need attention are shown anyway")).toBeInTheDocument();
  });

  it("shows the hide switch off for a loop whose runs are shown", () => {
    renderForm({ loop: loop({ hidden: false }) });
    expect(screen.getByRole("switch", { name: "Hide runs in Agents" })).not.toBeChecked();
  });

  it("submits the loop with hidden turned off", async () => {
    const { onSubmit } = renderForm({ loop: loop({ hidden: true }) });
    await userEvent.click(screen.getByRole("switch", { name: "Hide runs in Agents" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ hidden: false }));
  });

  it("shows the period error and doesn't submit an invalid period", async () => {
    const { onSubmit } = renderForm();
    await typeRequiredFields();
    const every = screen.getByRole("spinbutton", { name: "Every" });
    await userEvent.clear(every);
    await userEvent.type(every, "4");
    await userEvent.click(screen.getByRole("combobox", { name: "Every unit" }));
    await userEvent.click(screen.getByRole("option", { name: "minutes" }));
    expect(screen.getByText("A whole number, 5 minutes to 7 days")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("drops a repo chip when it is removed", async () => {
    const { onSubmit } = renderForm();
    await typeRequiredFields();
    const repos = screen.getByRole("combobox", { name: /Repositories/ });
    await userEvent.type(repos, "buff-bear{Enter}");
    await userEvent.type(repos, "{Backspace}");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ specs: [] }));
  });

  it("makes the prompt and script multiline textareas", () => {
    renderForm();
    expect(screen.getByRole("textbox", { name: /Prompt/ }).tagName).toBe("TEXTAREA");
    expect(screen.getByRole("textbox", { name: /Script/ }).tagName).toBe("TEXTAREA");
  });

  it("has a group for each section", () => {
    renderForm();
    for (const section of ["Schedule", "Prompt", "Repos", "Agent", "Gate script"]) {
      expect(screen.getByRole("group", { name: section })).toBeInTheDocument();
    }
    expect(screen.getByText("Variables", { selector: "legend" }).closest("fieldset")).toBeInTheDocument();
  });

  it("sets the prompt and script in a monospace font", () => {
    renderForm();
    expect(screen.getByRole("textbox", { name: /Prompt/ })).toHaveClass("mono");
    expect(screen.getByRole("textbox", { name: /Script/ })).toHaveClass("mono");
  });

  it("derives the ID from the title and submits it as the name", async () => {
    const { onSubmit } = renderForm();
    await userEvent.type(screen.getByRole("textbox", { name: /Name/ }), "Nightly Deps Bump!");
    expect(screen.getByText("ID: nightly-deps-bump")).toBeInTheDocument();
    await userEvent.type(screen.getByRole("textbox", { name: /Prompt/ }), "Update.");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ name: "nightly-deps-bump", title: "Nightly Deps Bump!" }),
    );
  });

  it("doesn't submit a title that makes no ID", async () => {
    const { onSubmit } = renderForm();
    await userEvent.type(screen.getByRole("textbox", { name: /Name/ }), "!!!");
    await userEvent.type(screen.getByRole("textbox", { name: /Prompt/ }), "Update.");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("Use at least one letter or digit")).toBeInTheDocument();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("edits the title and keeps the ID", async () => {
    const { onSubmit } = renderForm({ loop: loop({ title: "Old title" }) });
    expect(screen.getByRole("heading", { name: "Edit Old title" })).toBeInTheDocument();
    const name = screen.getByRole("textbox", { name: /Name/ });
    expect(name).toHaveValue("Old title");
    await userEvent.clear(name);
    await userEvent.type(name, "New title");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ name: "deps", title: "New title" }));
  });

  it("suggests repos from the cache and adds the one picked", async () => {
    vi.spyOn(api, "cacheRepos").mockResolvedValue(["github.com/bobcob7/api"]);
    const { onSubmit } = renderForm();
    await typeRequiredFields();
    await userEvent.type(screen.getByRole("combobox", { name: /Repositories/ }), "api");
    await userEvent.click(await screen.findByRole("option", { name: "bobcob7/api" }));
    expect(screen.getByText("bobcob7/api")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ specs: ["bobcob7/api"] }));
  });

  it("shows the error and disables submit while submitting", () => {
    renderForm({ error: { code: "loop_invalid", message: "name is taken" }, submitting: true });
    expect(screen.getByRole("alert")).toHaveTextContent("name is taken");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("calls onCancel from Cancel", async () => {
    const onCancel = vi.fn();
    renderWithStore(<LoopForm error={null} submitting={false} onSubmit={vi.fn()} onCancel={onCancel} />, testStore());
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onCancel).toHaveBeenCalledOnce();
  });
});

const renderRemote = (props: Partial<LoopFormProps> = {}) => {
  const onSubmit = vi.fn();
  const base = testStore();
  const store = testStore({ state: { environments: { ...base.getState().environments, items: [remoteEnvironment()] } } });
  renderWithStore(<LoopForm error={null} submitting={false} onCancel={vi.fn()} onSubmit={onSubmit} {...props} />, store);
  return { onSubmit };
};

const chooseRemote = async (): Promise<void> => {
  await userEvent.click(screen.getByRole("combobox", { name: "Environment" }));
  await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
};

const typeScript = async (): Promise<void> => {
  await userEvent.type(screen.getByRole("textbox", { name: "Script" }), "make check");
};

describe("LoopForm on a remote environment", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("a new script on a remote loop asks for confirmation", async () => {
    const { onSubmit } = renderRemote();
    await chooseRemote();
    await typeRequiredFields();
    await typeScript();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("Save and allow this script to run on linux-server?")).toBeInTheDocument();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("cancelling the confirmation sends nothing", async () => {
    const { onSubmit } = renderRemote();
    await chooseRemote();
    await typeRequiredFields();
    await typeScript();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await userEvent.click(screen.getByRole("button", { name: "Cancel", description: "" }));
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.queryByText("Save and allow this script to run on linux-server?")).not.toBeInTheDocument();
  });

  it("confirming sends the environment and confirmed", async () => {
    const { onSubmit } = renderRemote();
    await chooseRemote();
    await typeRequiredFields();
    await typeScript();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await userEvent.click(screen.getByRole("button", { name: "Save and allow" }));
    expect(onSubmit).toHaveBeenCalledOnce();
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ environment: "linux-server", confirmed: true, script: "make check" }));
  });

  it("bypassPermissions on a remote loop asks for confirmation", async () => {
    const { onSubmit } = renderRemote();
    await chooseRemote();
    await typeRequiredFields();
    await userEvent.click(screen.getByRole("combobox", { name: "Permission mode" }));
    await userEvent.click(screen.getByRole("option", { name: "bypassPermissions" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText(/with every permission \(bypassPermissions\)/)).toBeInTheDocument();
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("a remote loop without a script or bypass sends no confirmed", async () => {
    const { onSubmit } = renderRemote();
    await chooseRemote();
    await typeRequiredFields();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).toHaveBeenCalledOnce();
    const sent = onSubmit.mock.calls[0]?.[0];
    expect(sent).toMatchObject({ environment: "linux-server" });
    expect(sent).not.toHaveProperty("confirmed");
  });

  it("a local loop with a script never asks", async () => {
    const { onSubmit } = renderRemote();
    await typeRequiredFields();
    await typeScript();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.queryByText(/Save and allow this script to run on/)).not.toBeInTheDocument();
    const sent = onSubmit.mock.calls[0]?.[0];
    expect(sent).toMatchObject({ script: "make check" });
    expect(sent).not.toHaveProperty("confirmed");
    expect(sent).not.toHaveProperty("environment");
  });

  it("editing a remote script confirms, then sends confirmed and the previous values", async () => {
    const existing = loop({ environment: "linux-server", script: "true", scriptTimeout: "1m" });
    const { onSubmit } = renderRemote({ loop: existing });
    const script = screen.getByRole("textbox", { name: "Script" });
    await userEvent.clear(script);
    await userEvent.type(script, "make check");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Save and allow" }));
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        environment: "linux-server",
        confirmed: true,
        script: "make check",
        previous: expect.objectContaining({ script: "true", name: "deps", environment: "linux-server" }),
      }),
    );
  });

  it("editing a remote loop's title leaves its script alone and asks nothing", async () => {
    const existing = loop({ environment: "linux-server", script: "true", scriptTimeout: "1m" });
    const { onSubmit } = renderRemote({ loop: existing });
    const name = screen.getByRole("textbox", { name: /Name/ });
    await userEvent.clear(name);
    await userEvent.type(name, "Renamed");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.queryByText(/Save and allow this script to run on/)).not.toBeInTheDocument();
    const sent = onSubmit.mock.calls[0]?.[0];
    expect(sent).toMatchObject({ environment: "linux-server", title: "Renamed", previous: expect.objectContaining({ script: "true" }) });
    expect(sent).not.toHaveProperty("confirmed");
  });

  it("Escape on the confirmation sends nothing", async () => {
    const { onSubmit } = renderRemote();
    await chooseRemote();
    await typeRequiredFields();
    await typeScript();
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await userEvent.keyboard("{Escape}");
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.queryByText("Save and allow this script to run on linux-server?")).not.toBeInTheDocument();
  });

  it("changing only the title of an already-bypass remote loop asks nothing", async () => {
    const existing = loop({ environment: "linux-server", permissionMode: "bypassPermissions" });
    const { onSubmit } = renderRemote({ loop: existing });
    const name = screen.getByRole("textbox", { name: /Name/ });
    await userEvent.clear(name);
    await userEvent.type(name, "Renamed");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.queryByText(/Save and allow this script to run on/)).not.toBeInTheDocument();
    expect(onSubmit).toHaveBeenCalledOnce();
    expect(onSubmit.mock.calls[0]?.[0]).not.toHaveProperty("confirmed");
  });

  it("moving a remote loop from bypassPermissions to manual asks nothing", async () => {
    const existing = loop({ environment: "linux-server", permissionMode: "bypassPermissions" });
    const { onSubmit } = renderRemote({ loop: existing });
    await userEvent.click(screen.getByRole("combobox", { name: "Permission mode" }));
    await userEvent.click(screen.getByRole("option", { name: "manual" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.queryByText(/Save and allow this script to run on/)).not.toBeInTheDocument();
    expect(onSubmit).toHaveBeenCalledOnce();
    expect(onSubmit.mock.calls[0]?.[0]).not.toHaveProperty("confirmed");
  });

  it("moving a remote loop from manual to bypassPermissions asks, then sends confirmed", async () => {
    const existing = loop({ environment: "linux-server", permissionMode: "manual" });
    const { onSubmit } = renderRemote({ loop: existing });
    await userEvent.click(screen.getByRole("combobox", { name: "Permission mode" }));
    await userEvent.click(screen.getByRole("option", { name: "bypassPermissions" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByText(/with every permission \(bypassPermissions\)/)).toBeInTheDocument();
    expect(screen.queryByText(/This script runs as the agent's user/)).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Save and allow" }));
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ permissionMode: "bypassPermissions", confirmed: true }));
  });

  it("a script edit on an already-bypass loop shows the script text, not the bypass text", async () => {
    const existing = loop({ environment: "linux-server", permissionMode: "bypassPermissions", script: "true", scriptTimeout: "1m" });
    renderRemote({ loop: existing });
    const script = screen.getByRole("textbox", { name: "Script" });
    await userEvent.clear(script);
    await userEvent.type(script, "make check");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText(/This script runs as the agent's user on linux-server/)).toBeInTheDocument();
    expect(screen.queryByText(/with every permission/)).not.toBeInTheDocument();
    expect(screen.getByLabelText("Script", { selector: "pre" })).toHaveTextContent("make check");
  });

  it("a script and bypass change together show both texts", async () => {
    const existing = loop({ environment: "linux-server", permissionMode: "manual", script: "true", scriptTimeout: "1m" });
    renderRemote({ loop: existing });
    const script = screen.getByRole("textbox", { name: "Script" });
    await userEvent.clear(script);
    await userEvent.type(script, "make check");
    await userEvent.click(screen.getByRole("combobox", { name: "Permission mode" }));
    await userEvent.click(screen.getByRole("option", { name: "bypassPermissions" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText(/This script runs as the agent's user on linux-server/)).toBeInTheDocument();
    expect(screen.getByText(/with every permission \(bypassPermissions\)/)).toBeInTheDocument();
  });

  it("blocks the submit when the picked environment went offline", async () => {
    const base = testStore();
    const store = testStore({ state: { environments: { ...base.getState().environments, items: [remoteEnvironment()] } } });
    const onSubmit = vi.fn();
    renderWithStore(<LoopForm error={null} submitting={false} onCancel={vi.fn()} onSubmit={onSubmit} />, store);
    await chooseRemote();
    await typeRequiredFields();
    act(() => {
      store.dispatch(fetchEnvironments.pending("env", undefined));
      store.dispatch(
        fetchEnvironments.fulfilled({ listing: { environments: [remoteEnvironment({ status: "offline" })], warnings: [] }, at: 2 }, "env", undefined),
      );
    });
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByText(/linux-server is no longer available/)).toBeInTheDocument();
  });

  it("Cancel with unsaved edits asks first, and Discard leaves without saving", async () => {
    const onCancel = vi.fn();
    renderForm({ onCancel });
    await typeRequiredFields();
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    const dialog = await screen.findByRole("dialog", { name: "Discard changes?" });
    expect(onCancel).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: "Discard" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("Cancel with no edits leaves at once", async () => {
    const onCancel = vi.fn();
    renderForm({ onCancel });
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });
});
