import { lastNotice, agentViewChosen } from "../ui/uiSlice";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type JSX } from "react";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, fakeHost, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ReplyBox } from "./ReplyBox";
import { messageKeys } from "./terminalsSlice";

describe("messageKeys", () => {
  it("types a one-line message as is", () => {
    expect(messageKeys("yes")).toBe("yes");
  });

  it("pastes a multi-line message so its newlines don't submit it", () => {
    expect(messageKeys("a\nb")).toBe("\x1b[200~a\nb\x1b[201~");
  });
});

describe("ReplyBox", () => {
  it("sends the message to the terminal on Enter", async () => {
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "go on{Enter}");
    expect(terminals.send).toHaveBeenCalledWith("attach:a", "go on");
  });

  it("presses Enter in its own write after the message", async () => {
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "go on{Enter}");
    await vi.waitFor(() => expect(terminals.send).toHaveBeenLastCalledWith("attach:a", "\r"));
  });

  it("clears the box after sending", async () => {
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore());
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "go on{Enter}");
    await vi.waitFor(() => expect(box).toHaveValue(""));
  });

  it("keeps the message when sending fails", async () => {
    const terminals = fakeHost();
    terminals.send = vi.fn(async () => {
      throw new Error("The terminal isn't open");
    });
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "go on{Enter}");
    await vi.waitFor(() => expect(terminals.send).toHaveBeenCalled());
    expect(box).toHaveValue("go on");
  });

  it("clears the box only once the send has finished", async () => {
    const terminals = fakeHost();
    let release: () => void = () => undefined;
    terminals.send = vi
      .fn<() => Promise<void>>()
      .mockImplementationOnce(() => new Promise<void>((resolve) => (release = resolve)))
      .mockResolvedValue(undefined);
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "go on{Enter}");
    expect(box).toHaveValue("go on");
    release();
    await vi.waitFor(() => expect(box).toHaveValue(""));
  });

  it("keeps the message after a rejected send has settled", async () => {
    const terminals = fakeHost();
    terminals.send = vi.fn(async () => {
      throw new Error("The terminal isn't open");
    });
    const store = testStore({ terminals });
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, store);
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "go on{Enter}");
    // The send button comes back once the rejected send has settled.
    await vi.waitFor(() => expect(screen.getByRole("button", { name: "Send" })).toBeEnabled());
    expect(screen.getByRole("alert")).toHaveTextContent("The terminal isn't open");
    expect(lastNotice(store.getState())).toBeNull();
    expect(box).toHaveValue("go on");
  });

  it("blocks a second Enter while a send is in flight", async () => {
    const terminals = fakeHost();
    let release: () => void = () => undefined;
    terminals.send = vi
      .fn<() => Promise<void>>()
      .mockImplementationOnce(() => new Promise<void>((resolve) => (release = resolve)))
      .mockResolvedValue(undefined);
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "go on{Enter}");
    await vi.waitFor(() => expect(screen.getByRole("button", { name: "Send" })).toBeDisabled());

    await userEvent.type(box, "{Enter}");
    expect(terminals.send).toHaveBeenCalledTimes(1);

    release();
    await vi.waitFor(() => expect(box).toHaveValue(""));
  });

  it("keeps text typed while the send was running", async () => {
    const terminals = fakeHost();
    let release: () => void = () => undefined;
    terminals.send = vi
      .fn<() => Promise<void>>()
      .mockImplementationOnce(() => new Promise<void>((resolve) => (release = resolve)))
      .mockResolvedValue(undefined);
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "go on{Enter}");
    await userEvent.type(box, " and more");

    release();
    await vi.waitFor(() => expect(screen.getByRole("button", { name: "Send" })).toBeEnabled());
    expect(box).toHaveValue("go on and more");
  });

  it("does not send an empty message", async () => {
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "  {Enter}");
    expect(terminals.send).not.toHaveBeenCalled();
  });

  it("uses a short placeholder and Enter adds a line on a phone", async () => {
    const terminals = fakeHost();
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: true,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    }));
    try {
      renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
      const box = screen.getByRole("textbox", { name: "Message" });
      expect(box).toHaveAttribute("placeholder", "Message");
      await userEvent.type(box, "a{Enter}b");
      expect(terminals.send).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("adds the artifact hint line to a message that refers to an artifact", async () => {
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "see @artifact:art-1a2b3c4d{Enter}");
    await vi.waitFor(() =>
      expect(terminals.send).toHaveBeenCalledWith("attach:a", expect.stringContaining('run "ws machine artifact get <id>"')),
    );
  });

  it("offers Attach beside the box, in the same row as Send", () => {
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore());

    expect(screen.getByRole("button", { name: "Attach a file" })).toBeInTheDocument();
  });
});

describe("ReplyBox states", () => {
  it("disables Send while the box is empty, and says what to type in the placeholder", () => {
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore());
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    expect(screen.getByRole("textbox", { name: "Message" })).toHaveAttribute("placeholder", expect.stringContaining("Enter to send"));
  });

  it("shows Send as loading while the message is sent", async () => {
    const terminals = fakeHost();
    let release: () => void = () => undefined;
    terminals.send = vi.fn(() => new Promise<void>((resolve) => (release = resolve)));
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), "go on{Enter}");
    const send = await screen.findByRole("button", { name: "Send" });
    await vi.waitFor(() => expect(within(send).getByRole("progressbar")).toBeInTheDocument());
    expect(send).toBeDisabled();
    release();
  });

  it("removes its inline error when the next send starts", async () => {
    const terminals = fakeHost();
    vi.mocked(terminals.send).mockRejectedValueOnce(new Error("closed")).mockResolvedValue(undefined);
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ terminals }));
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "go on{Enter}");
    expect(await screen.findByRole("alert")).toHaveTextContent("closed");
    await userEvent.type(box, "{Enter}");
    await vi.waitFor(() => expect(screen.queryByRole("alert")).not.toBeInTheDocument());
  });

  it("sets --composer-height while mounted and removes it on unmount", () => {
    const { unmount } = renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore());
    expect(document.documentElement.style.getPropertyValue("--composer-height")).toMatch(/px$/);
    unmount();
    expect(document.documentElement.style.getPropertyValue("--composer-height")).toBe("");
  });

  it("follows the composer's height with a ResizeObserver, and disconnects it on unmount", () => {
    const observers: FakeResizeObserver[] = [];
    class FakeResizeObserver {
      readonly callback: ResizeObserverCallback;
      readonly observe = vi.fn();
      readonly disconnect = vi.fn();
      constructor(callback: ResizeObserverCallback) {
        this.callback = callback;
        observers.push(this);
      }
    }
    vi.stubGlobal("ResizeObserver", FakeResizeObserver);
    const height = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(40);
    try {
      const { unmount } = renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore());
      // StrictMode mounts the effect twice, so the last observer is the live one.
      const live = observers[observers.length - 1];
      expect(live?.observe).toHaveBeenCalledWith(expect.any(HTMLElement));
      expect(document.documentElement.style.getPropertyValue("--composer-height")).toBe("40px");
      height.mockReturnValue(72);
      live?.callback([], live as unknown as ResizeObserver);
      expect(document.documentElement.style.getPropertyValue("--composer-height")).toBe("72px");
      unmount();
      for (const instance of observers) {
        expect(instance.disconnect).toHaveBeenCalled();
      }
      expect(document.documentElement.style.getPropertyValue("--composer-height")).toBe("");
    } finally {
      height.mockRestore();
      vi.unstubAllGlobals();
    }
  });

  it("shows the send and newline keys as a hint on desktop", () => {
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore());
    expect(screen.getByText("Enter to send · Shift+Enter for a new line")).toBeVisible();
  });

  it("shows Enter adds a line as the hint on a phone", () => {
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: true,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    }));
    try {
      renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore());
      expect(screen.getByText("Enter adds a line")).toBeVisible();
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe("ReplyBox citations", () => {
  const type = async (text: string): Promise<void> => {
    await userEvent.type(screen.getByRole("textbox", { name: "Message" }), `${text}{Enter}`);
  };

  it("records the references a sent message cites for a local agent", async () => {
    const api = fakeApi();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} citeWorkspaceId="fix-1" />, testStore({ api }));
    await type("see @artifact:art-1a2b3c4d/r2");
    await vi.waitFor(() => expect(api.artifactCite).toHaveBeenCalledWith("fix-1", ["@artifact:art-1a2b3c4d/r2"]));
  });

  it("records nothing for a message without references", async () => {
    const api = fakeApi();
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} citeWorkspaceId="fix-1" />, testStore({ api, terminals }));
    await type("go on");
    await vi.waitFor(() => expect(terminals.send).toHaveBeenLastCalledWith("attach:a", "\r"));
    expect(api.artifactCite).not.toHaveBeenCalled();
  });

  it("records nothing without a workspace, as for a remote agent", async () => {
    const api = fakeApi();
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} />, testStore({ api, terminals }));
    await type("see @artifact:art-1a2b3c4d");
    await vi.waitFor(() => expect(terminals.send).toHaveBeenLastCalledWith("attach:a", "\r"));
    expect(api.artifactCite).not.toHaveBeenCalled();
  });

  it("records the wiki pages a sent message cites for a local agent", async () => {
    const api = fakeApi();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} citeWorkspaceId="fix-1" />, testStore({ api }));
    await type("compare @wiki:local/notes with @wiki:wp-3f9a0c1d2e4b");
    await vi.waitFor(() => expect(api.wikiCite).toHaveBeenCalledWith("fix-1", ["@wiki:local/notes", "@wiki:wp-3f9a0c1d2e4b"]));
  });

  it("records a wiki page once when a sent message names it twice", async () => {
    const api = fakeApi();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} citeWorkspaceId="fix-1" />, testStore({ api }));
    await type("compare @wiki:local/notes with @wiki:local/notes");
    await vi.waitFor(() => expect(api.wikiCite).toHaveBeenCalledWith("fix-1", ["@wiki:local/notes"]));
  });

  it("records at most 100 wiki pages, the most one cite call takes", async () => {
    const api = fakeApi();
    const terminals = fakeHost();
    const refs = Array.from({ length: 101 }, (_, index) => `@wiki:local/page-${index}`);
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} citeWorkspaceId="fix-1" />, testStore({ api, terminals }));
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.click(box);
    await userEvent.paste(refs.join(" "));
    await userEvent.type(box, "{Enter}");
    await vi.waitFor(() => expect(api.wikiCite).toHaveBeenCalledWith("fix-1", refs.slice(0, 100)));
  });

  it("records no wiki pages for a message without wiki references", async () => {
    const api = fakeApi();
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} citeWorkspaceId="fix-1" />, testStore({ api, terminals }));
    await type("go on");
    await vi.waitFor(() => expect(terminals.send).toHaveBeenLastCalledWith("attach:a", "\r"));
    expect(api.wikiCite).not.toHaveBeenCalled();
  });

  it("records nothing when the message couldn't be sent", async () => {
    const api = fakeApi();
    const terminals = fakeHost();
    vi.mocked(terminals.send).mockRejectedValue(new Error("closed"));
    const store = testStore({ api, terminals });
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} citeWorkspaceId="fix-1" />, store);
    await type("see @artifact:art-1a2b3c4d");
    expect(await screen.findByRole("alert")).toHaveTextContent("closed");
    expect(api.artifactCite).not.toHaveBeenCalled();
  });
});

describe("ReplyBox while Claude shows a dialog", () => {
  const reason = "Claude is showing a dialog. Answer it in the terminal.";

  it("is disabled, says why, and offers Open terminal", () => {
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} blockedReason={reason} />, testStore());
    expect(screen.getByRole("textbox", { name: "Message" })).toBeDisabled();
    expect(screen.getByText(reason)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open terminal" })).toBeEnabled();
  });

  it("sends nothing while blocked", async () => {
    const terminals = fakeHost();
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} blockedReason={reason} />, testStore({ terminals }));
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    expect(terminals.send).not.toHaveBeenCalled();
  });

  it("switches the agent to its terminal on Open terminal", async () => {
    const store = testStore();
    store.dispatch(agentViewChosen("conversation"));
    renderWithStore(<ReplyBox terminalKey="attach:a" disabled={false} blockedReason={reason} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Open terminal" }));
    expect(store.getState().ui.agentView).toBe("terminal");
  });

  it("keeps typed text across being blocked and unblocked", async () => {
    const Toggle = (): JSX.Element => {
      const [blocked, setBlocked] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setBlocked((value) => !value)}>
            Toggle dialog
          </button>
          <ReplyBox terminalKey="attach:a" disabled={false} blockedReason={blocked ? reason : undefined} />
        </>
      );
    };
    renderWithStore(<Toggle />, testStore());
    const box = screen.getByRole("textbox", { name: "Message" });
    await userEvent.type(box, "draft");
    await userEvent.click(screen.getByRole("button", { name: "Toggle dialog" }));
    expect(box).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "Toggle dialog" }));
    expect(box).toBeEnabled();
    expect(box).toHaveValue("draft");
  });
});
