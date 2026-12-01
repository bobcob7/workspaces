import { beforeAll, describe, expect, it, vi } from "vitest";
import type { TermEvent } from "../../api";
import { Terminal } from "@xterm/xterm";
import { fakeApi } from "../../test/fixtures";
import { clipboardKeyHandler, TerminalRegistry } from "./registry";

beforeAll(() => {
  // jsdom has no matchMedia, which xterm reads when it opens.
  window.matchMedia = ((query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    onchange: null,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
});

const keydown = (init: KeyboardEventInit & { key: string }): KeyboardEvent => new KeyboardEvent("keydown", init);

const opened = async (): Promise<{ registry: TerminalRegistry; emit: (data: string) => Promise<void>; write: ReturnType<typeof vi.fn> }> => {
  const write = vi.fn(async () => undefined);
  let onEvent: (event: TermEvent) => void = () => undefined;
  const terminalOpen = vi.fn(async (_spec, _cols, _rows, handler: (event: TermEvent) => void) => {
    onEvent = handler;
    return 1;
  });
  const registry = new TerminalRegistry(fakeApi({ terminalWrite: write, terminalOpen }));
  await registry.open("t", { kind: "shell", name: "sh", specs: [] }, () => undefined);
  registry.mount("t", document.body);
  const emit = async (data: string): Promise<void> => {
    onEvent({ event: "data", data });
    await vi.waitFor(() => expect(registry.text("t")).not.toBe(""));
  };
  return { registry, emit, write };
};

describe("TerminalRegistry text", () => {
  it("joins wrapped lines and trims trailing spaces", async () => {
    const { registry, emit } = await opened();
    const long = "x".repeat(100);
    await emit(`first   \r\n${long}\r\nlast  \r\n`);
    await vi.waitFor(() => expect(registry.text("t")).toBe(`first\n${long}\nlast`));
  });

  it("returns only the last lines asked for", async () => {
    const { registry, emit } = await opened();
    await emit("a\r\nb\r\nc\r\n");
    await vi.waitFor(() => expect(registry.text("t", 2)).toBe("b\nc"));
  });

  it("is empty for an unknown terminal", async () => {
    const { registry } = await opened();
    expect(registry.text("nope")).toBe("");
  });
});

describe("TerminalRegistry paste", () => {
  it("writes the text to the pty", async () => {
    const { registry, write } = await opened();
    registry.paste("t", "hello");
    await vi.waitFor(() => expect(write).toHaveBeenCalledWith(1, "hello"));
  });
});

describe("clipboardKeyHandler", () => {
  const handler = (selected: boolean, copy = vi.fn()) => ({ copy, handle: clipboardKeyHandler(() => selected, copy) });

  it("lets the browser paste on Cmd+V and Ctrl+Shift+V", () => {
    const { handle } = handler(false);
    expect(handle(keydown({ key: "v", metaKey: true }))).toBe(false);
    expect(handle(keydown({ key: "V", ctrlKey: true, shiftKey: true }))).toBe(false);
  });

  it("copies the selection on Cmd+C", () => {
    const { handle, copy } = handler(true);
    expect(handle(keydown({ key: "c", metaKey: true }))).toBe(false);
    expect(copy).toHaveBeenCalledTimes(1);
  });

  it("sends Cmd+C on to the pty without a selection", () => {
    const { handle, copy } = handler(false);
    expect(handle(keydown({ key: "c", metaKey: true }))).toBe(true);
    expect(copy).not.toHaveBeenCalled();
  });

  it("sends plain Ctrl+C to the pty", () => {
    const { handle } = handler(true);
    expect(handle(keydown({ key: "c", ctrlKey: true }))).toBe(true);
  });
});

describe("TerminalRegistry open in flight", () => {
  const spec = { kind: "shell", name: "sh", specs: [] } as const;

  const pendingOpens = (): {
    registry: TerminalRegistry;
    resolveOpen: (index: number, id: number) => Promise<void>;
    terminalClose: ReturnType<typeof vi.fn>;
  } => {
    const resolvers: Array<(id: number) => void> = [];
    const terminalClose = vi.fn(async () => undefined);
    const terminalOpen = vi.fn(() => new Promise<number>((resolve) => resolvers.push(resolve)));
    const registry = new TerminalRegistry(fakeApi({ terminalOpen, terminalClose }));
    const resolveOpen = async (index: number, id: number): Promise<void> => {
      resolvers[index]?.(id);
      await Promise.resolve();
      await Promise.resolve();
    };
    return { registry, resolveOpen, terminalClose };
  };

  it("closes the pty when the terminal is closed before its open finishes", async () => {
    const { registry, resolveOpen, terminalClose } = pendingOpens();
    const opening = registry.open("t", spec, () => undefined);
    await registry.close("t");
    await resolveOpen(0, 7);
    await opening;
    expect(terminalClose).toHaveBeenCalledWith(7);
  });

  it("closes the first pty when the key is opened again before the first open finishes", async () => {
    const { registry, resolveOpen, terminalClose } = pendingOpens();
    const first = registry.open("t", spec, () => undefined);
    const second = registry.open("t", spec, () => undefined);
    await resolveOpen(0, 1);
    await first;
    expect(terminalClose).toHaveBeenCalledWith(1);
    await resolveOpen(1, 2);
    await second;
    expect(terminalClose).not.toHaveBeenCalledWith(2);
  });

  it("keeps the pty of a terminal that stays open", async () => {
    const { registry, resolveOpen, terminalClose } = pendingOpens();
    const opening = registry.open("t", spec, () => undefined);
    await resolveOpen(0, 3);
    await opening;
    expect(terminalClose).not.toHaveBeenCalled();
  });
});

describe("TerminalRegistry events after dispose", () => {
  const spec = { kind: "shell", name: "sh", specs: [] } as const;

  const capturing = (): {
    registry: TerminalRegistry;
    handlers: Array<(event: TermEvent) => void>;
  } => {
    const handlers: Array<(event: TermEvent) => void> = [];
    const terminalOpen = vi.fn(async (_spec, _cols, _rows, handler: (event: TermEvent) => void) => {
      handlers.push(handler);
      return handlers.length;
    });
    const registry = new TerminalRegistry(fakeApi({ terminalOpen, terminalClose: vi.fn(async () => undefined) }));
    return { registry, handlers };
  };

  it("ignores data and exit events that arrive after the terminal is closed", async () => {
    const write = vi.spyOn(Terminal.prototype, "write");
    const onExit = vi.fn();
    const { registry, handlers } = capturing();
    await registry.open("t", spec, onExit);
    await registry.close("t");

    handlers[0]?.({ event: "data", data: "late" });
    handlers[0]?.({ event: "exit", code: 0 });

    expect(write).not.toHaveBeenCalled();
    expect(onExit).not.toHaveBeenCalled();
    write.mockRestore();
  });

  it("ignores events from the first pty once the key is opened again", async () => {
    const write = vi.spyOn(Terminal.prototype, "write");
    const firstExit = vi.fn();
    const secondExit = vi.fn();
    const { registry, handlers } = capturing();
    await registry.open("t", spec, firstExit);
    await registry.open("t", spec, secondExit);

    handlers[0]?.({ event: "data", data: "stale" });
    handlers[0]?.({ event: "exit", code: 1 });

    expect(write).not.toHaveBeenCalled();
    expect(firstExit).not.toHaveBeenCalled();
    expect(secondExit).not.toHaveBeenCalled();
    handlers[1]?.({ event: "exit", code: 2 });
    expect(secondExit).toHaveBeenCalledWith(2);
    write.mockRestore();
  });

  it("ignores events that arrive while the open is still pending for a replaced handle", async () => {
    const onExit = vi.fn();
    let handler: (event: TermEvent) => void = () => undefined;
    let resolveOpen: (id: number) => void = () => undefined;
    const terminalOpen = vi.fn((_spec, _cols, _rows, h: (event: TermEvent) => void) => {
      handler = h;
      return new Promise<number>((resolve) => {
        resolveOpen = resolve;
      });
    });
    const registry = new TerminalRegistry(fakeApi({ terminalOpen, terminalClose: vi.fn(async () => undefined) }));
    const opening = registry.open("t", spec, onExit);
    await registry.close("t");
    handler({ event: "exit", code: 0 });
    resolveOpen(5);
    await opening;
    expect(onExit).not.toHaveBeenCalled();
  });
});
