import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { fakeHost, remoteEnvironment, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { dialogOpened } from "../ui/uiSlice";
import { NewShellDialog } from "./NewShellDialog";

vi.mock("@tauri-apps/api/core", () => ({
  invoke: vi.fn(async () => []),
  Channel: class {},
}));

const open = (items = [remoteEnvironment()], lastChoice = "local") => {
  const terminals = fakeHost();
  const store = testStore({
    terminals,
    state: { environments: { items, loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice } },
  });
  store.dispatch(dialogOpened("shell"));
  renderWithStore(<NewShellDialog />, store);
  return { store, terminals };
};

describe("NewShellDialog", () => {
  it("hides the picker without environments", () => {
    open([]);
    expect(screen.queryByLabelText("Environment")).not.toBeInTheDocument();
  });

  it("is a drawer named New shell", () => {
    open();
    expect(screen.getByRole("dialog", { name: "New shell" })).toBeInTheDocument();
  });

  it("keeps the drawer open with the reason when the shell doesn't start, and keeps the draft", async () => {
    const terminals = fakeHost();
    vi.mocked(terminals.open).mockRejectedValueOnce(new Error("no shell here"));
    const store = testStore({ terminals, state: { environments: { items: [], loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice: "local" } } });
    store.dispatch(dialogOpened("shell"));
    renderWithStore(<NewShellDialog />, store);
    await userEvent.type(screen.getByLabelText("Name"), "API bump");
    await userEvent.click(screen.getByRole("button", { name: "Start shell" }));
    expect(await screen.findByText("no shell here")).toBeInTheDocument();
    expect(screen.getByRole("dialog", { name: "New shell" })).toBeInTheDocument();
    expect(screen.getByLabelText("Name")).toHaveValue("API bump");
    expect(store.getState().ui.dialog).toBe("shell");
  });

  it("ignores Escape while the shell starts", async () => {
    const { store, terminals } = open();
    vi.mocked(terminals.open).mockImplementationOnce(() => new Promise<never>(() => undefined));
    await userEvent.click(screen.getByRole("button", { name: "Start shell" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Start shell" })).toBeDisabled());
    // The disabled button drops focus; put it back inside the drawer so Escape reaches it.
    await userEvent.click(screen.getByLabelText("Name"));
    await userEvent.keyboard("{Escape}");
    expect(store.getState().ui.dialog).toBe("shell");
  });

  it("asks before closing a changed draft", async () => {
    open();
    await userEvent.type(screen.getByLabelText("Name"), "API bump");
    await userEvent.keyboard("{Escape}");
    expect(screen.getByRole("dialog", { name: "Discard changes?" })).toBeInTheDocument();
  });

  it("opens a local shell without environment", async () => {
    const { terminals } = open();
    await userEvent.click(screen.getByRole("button", { name: "Start shell" }));
    await waitFor(() => expect(terminals.open).toHaveBeenCalled());
    expect(vi.mocked(terminals.open).mock.calls[0]?.[1]).toEqual({ kind: "shell", name: "", specs: [] });
  });

  it("opens the shell on the chosen environment and remembers it", async () => {
    const { store, terminals } = open();
    await userEvent.click(screen.getByRole("combobox", { name: "Environment" }));
    await userEvent.click(screen.getByRole("option", { name: "linux-server" }));
    await userEvent.click(screen.getByRole("button", { name: "Start shell" }));
    await waitFor(() => expect(terminals.open).toHaveBeenCalled());
    expect(vi.mocked(terminals.open).mock.calls[0]?.[1]).toEqual({ kind: "shell", name: "", specs: [], environment: "linux-server" });
    expect(store.getState().environments.lastChoice).toBe("linux-server");
  });
});
