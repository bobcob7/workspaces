import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { noticeShown } from "../features/ui/uiSlice";
import { fakeApi, testStore } from "../test/fixtures";
import { renderWithStore } from "../test/render";
import { ToastHost } from "./ToastHost";
import { registerUndo } from "./undo";

const stub = (matches: boolean): (() => void) => {
  const original = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
  return () => {
    window.matchMedia = original;
  };
};

/** The toast stack. The sr-only live regions repeat each message, so toast text is queried inside it. */
const stack = (): HTMLElement => screen.getByRole("region", { name: "Notifications" });

/** Lets the exit animation (150 ms) finish after a toast leaves. */
const settle = async (): Promise<void> => {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(200);
  });
};

describe("ToastHost", () => {
  let restoreMedia: (() => void) | undefined;

  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    restoreMedia = undefined;
  });

  afterEach(() => {
    restoreMedia?.();
    vi.useRealTimers();
  });

  const setup = (): ReturnType<typeof testStore> => {
    const store = testStore({ api: fakeApi() });
    renderWithStore(<ToastHost />, store);
    return store;
  };

  it("hides a success toast after 4 s", async () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Started agent fix-login" }));
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3900);
    });
    expect(within(stack()).getByText("Started agent fix-login")).toBeInTheDocument();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(400);
    });
    expect(within(stack()).queryByText("Started agent fix-login")).not.toBeInTheDocument();
  });

  it("keeps an error toast for 60 s", async () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "error", message: "Couldn't stop fix-login" }));
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60000);
    });
    expect(within(stack()).getByText("Couldn't stop fix-login")).toBeInTheDocument();
  });

  it("gives a warning and a toast with an action 6 s", async () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "warning", message: "Disk nearly full" }));
      store.dispatch(noticeShown({ severity: "info", message: "Agent is ready", action: { label: "Open", agent: "a" } }));
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(4500);
    });
    expect(within(stack()).getByText("Disk nearly full")).toBeInTheDocument();
    expect(within(stack()).getByText("Agent is ready")).toBeInTheDocument();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000);
    });
    expect(within(stack()).queryByText("Disk nearly full")).not.toBeInTheDocument();
    expect(within(stack()).queryByText("Agent is ready")).not.toBeInTheDocument();
  });

  it("pauses the timer while the pointer is over the stack", async () => {
    const store = setup();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Saved" }));
    });
    await user.hover(screen.getByRole("region", { name: "Notifications" }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10000);
    });
    expect(within(stack()).getByText("Saved")).toBeInTheDocument();
    await user.unhover(screen.getByRole("region", { name: "Notifications" }));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(4500);
    });
    expect(within(stack()).queryByText("Saved")).not.toBeInTheDocument();
  });

  it("pauses the timer while the page is hidden and resumes when it is shown", async () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Copied" }));
    });
    Object.defineProperty(document, "visibilityState", { value: "hidden", configurable: true });
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10000);
    });
    expect(within(stack()).getByText("Copied")).toBeInTheDocument();
    Object.defineProperty(document, "visibilityState", { value: "visible", configurable: true });
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(4500);
    });
    expect(within(stack()).queryByText("Copied")).not.toBeInTheDocument();
  });

  it("shows three toasts on desktop and the fourth waits until one leaves", async () => {
    const store = setup();
    act(() => {
      for (const name of ["one", "two", "three", "four"]) {
        store.dispatch(noticeShown({ severity: "error", message: name }));
      }
    });
    expect(within(stack()).getByText("one")).toBeInTheDocument();
    expect(within(stack()).getByText("three")).toBeInTheDocument();
    expect(within(stack()).queryByText("four")).not.toBeInTheDocument();
    await act(async () => {
      screen.getAllByRole("button", { name: "Dismiss" })[0]?.click();
    });
    await settle();
    expect(within(stack()).queryByText("one")).not.toBeInTheDocument();
    expect(within(stack()).getByText("four")).toBeInTheDocument();
  });

  it("shows one toast on a phone", () => {
    restoreMedia = stub(true);
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "error", message: "first" }));
      store.dispatch(noticeShown({ severity: "error", message: "second" }));
    });
    expect(within(stack()).getByText("first")).toBeInTheDocument();
    expect(within(stack()).queryByText("second")).not.toBeInTheDocument();
  });

  it("stacks a duplicate message into one toast showing ×2", () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Saved" }));
      store.dispatch(noticeShown({ severity: "success", message: "Saved" }));
    });
    expect(within(stack()).getAllByText("Saved")).toHaveLength(1);
    expect(within(stack()).getByText("×2")).toBeInTheDocument();
  });

  it("replaces the visible toast with the same key", () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ key: "save", severity: "info", message: "Saving" }));
      store.dispatch(noticeShown({ key: "save", severity: "success", message: "Saved" }));
    });
    expect(within(stack()).queryByText("Saving")).not.toBeInTheDocument();
    expect(within(stack()).getByText("Saved")).toBeInTheDocument();
  });

  it("runs the registered handler for Undo and then dismisses the toast", async () => {
    const run = vi.fn();
    registerUndo("hide", (undo) => () => {
      run(undo);
    });
    const store = setup();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Hid fix-login", undo: { kind: "hide", target: "fix-login" } }));
    });
    await user.click(screen.getByRole("button", { name: "Undo" }));
    expect(run).toHaveBeenCalledWith({ kind: "hide", target: "fix-login" });
    await settle();
    expect(within(stack()).queryByText("Hid fix-login")).not.toBeInTheDocument();
  });

  it("shows no Undo button when no handler is registered for the kind", () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Unhid x", undo: { kind: "unhide", target: "x" } }));
    });
    expect(within(stack()).getByText("Unhid x")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Undo" })).not.toBeInTheDocument();
  });

  it("announces a success message in the status region and an error in the alert region", () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Posted the review" }));
    });
    expect(screen.getByRole("status")).toHaveTextContent("Posted the review");
    act(() => {
      store.dispatch(noticeShown({ severity: "error", message: "Couldn't post the review" }));
    });
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't post the review");
  });

  it("closes a toast with its Dismiss button", async () => {
    const store = setup();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    act(() => {
      store.dispatch(noticeShown({ severity: "error", message: "Still failing" }));
    });
    await user.click(screen.getByRole("button", { name: "Dismiss" }));
    await settle();
    expect(within(stack()).queryByText("Still failing")).not.toBeInTheDocument();
  });

  it("dismisses the newest visible toast with Esc while focus is in the stack", async () => {
    const store = setup();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    act(() => {
      store.dispatch(noticeShown({ severity: "error", message: "older" }));
      store.dispatch(noticeShown({ severity: "error", message: "newer" }));
    });
    await user.tab();
    expect(screen.getAllByRole("button", { name: "Dismiss" })[0]).toHaveFocus();
    await user.keyboard("{Escape}");
    await settle();
    expect(within(stack()).queryByText("newer")).not.toBeInTheDocument();
    expect(within(stack()).getByText("older")).toBeInTheDocument();
  });

  it("shows the raw backend text in a Details disclosure", async () => {
    const store = setup();
    act(() => {
      store.dispatch(noticeShown({ severity: "error", message: "Couldn't copy", detail: "EPERM: write denied" }));
    });
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const toggle = within(stack()).getByRole("button", { name: "Details" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(within(stack()).getByText("EPERM: write denied")).toBeVisible();
  });

  it("opens an href action in the browser and dismisses the toast", async () => {
    const openExternal = vi.spyOn(api, "openExternal").mockResolvedValue(undefined);
    const store = setup();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Created PR", action: { label: "View on Forgejo", href: "https://example.test/pr/1" } }));
    });
    await user.click(screen.getByRole("button", { name: "View on Forgejo" }));
    expect(openExternal).toHaveBeenCalledWith("https://example.test/pr/1");
    openExternal.mockRestore();
    await settle();
    expect(within(stack()).queryByText("Created PR")).not.toBeInTheDocument();
  });

  it("selects the agent of an agent action on Agents", async () => {
    const store = setup();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    act(() => {
      store.dispatch(noticeShown({ severity: "success", message: "Started agent fix-login", action: { label: "Open agent", agent: "fix-login" } }));
    });
    await user.click(screen.getByRole("button", { name: "Open agent" }));
    expect(store.getState().ui).toMatchObject({ section: "agents", selectedKey: "fix-login" });
  });
});
