import { describe, expect, it, vi } from "vitest";
import { registerUndo, undoHandler } from "./undo";

describe("undo registry", () => {
  it("has no handler for a kind nobody registered", () => {
    expect(undoHandler("resumeAgent")).toBeUndefined();
  });

  it("returns the handler registered for a kind", () => {
    const handler = vi.fn(() => () => undefined);
    registerUndo("restoreHost", handler);
    expect(undoHandler("restoreHost")).toBe(handler);
  });

  it("replaces an earlier handler for the same kind", () => {
    const first = vi.fn(() => () => undefined);
    const second = vi.fn(() => () => undefined);
    registerUndo("restoreOwner", first);
    registerUndo("restoreOwner", second);
    expect(undoHandler("restoreOwner")).toBe(second);
  });
});
