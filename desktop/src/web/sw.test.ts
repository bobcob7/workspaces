import { describe, expect, it, vi } from "vitest";
import source from "../../public/sw.js?raw";

type Handler = (event: unknown) => void;

/** Runs the service worker against a fake `self`, with `windows` open. */
const worker = (windows: readonly unknown[]) => {
  const handlers = new Map<string, Handler>();
  const self = {
    addEventListener: (type: string, handler: Handler) => handlers.set(type, handler),
    clients: { matchAll: vi.fn(async () => windows), openWindow: vi.fn(async () => undefined) },
    registration: { showNotification: vi.fn(async () => undefined) },
  };
  new Function("self", "caches", source)(self, {});
  const run = async (type: string, event: Record<string, unknown>): Promise<void> => {
    let done: Promise<unknown> = Promise.resolve();
    handlers.get(type)?.({ ...event, waitUntil: (promise: Promise<unknown>) => (done = promise) });
    await done;
  };
  const click = (data: unknown) => run("notificationclick", { notification: { close: vi.fn(), data } });
  return { self, run, click };
};

const client = () => ({ focus: vi.fn(async () => undefined), postMessage: vi.fn() });

describe("sw.js", () => {
  it("keeps a push's item with its notification", async () => {
    const { self, run } = worker([]);
    const payload = { title: "Fix login asks", url: "/?item=m-1", key: "w1", item: "m-1" };
    await run("push", { data: { json: async () => payload } });
    expect(self.registration.showNotification).toHaveBeenCalledWith(
      "Fix login asks",
      expect.objectContaining({ data: { url: "/?item=m-1", key: "w1", item: "m-1" } }),
    );
  });

  it("focuses an open window and tells it the item", async () => {
    const window = client();
    await worker([window]).click({ url: "/?item=m-1", key: "w1", item: "m-1" });
    expect(window.focus).toHaveBeenCalled();
    expect(window.postMessage).toHaveBeenCalledWith({ type: "select", item: "m-1" });
  });

  it("tells an open window the agent when there is no item", async () => {
    const window = client();
    await worker([window]).click({ url: "/?agent=w1", key: "w1" });
    expect(window.postMessage).toHaveBeenCalledWith({ type: "select", key: "w1" });
  });

  it("opens the link when no window is open", async () => {
    const { self, click } = worker([]);
    await click({ url: "/?item=m-1", key: "w1", item: "m-1" });
    expect(self.clients.openWindow).toHaveBeenCalledWith("/?item=m-1");
  });
});
