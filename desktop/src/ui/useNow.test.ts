import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useNow } from "./useNow";

describe("useNow", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-03T12:00:00Z"));
  });
  afterEach(() => vi.useRealTimers());

  it("starts at the current time", () => {
    const { result } = renderHook(() => useNow());
    expect(result.current).toBe(Date.parse("2026-12-03T12:00:00Z"));
  });

  it("refreshes every 30 s by default and not before", () => {
    const { result } = renderHook(() => useNow());
    act(() => void vi.advanceTimersByTime(29_000));
    expect(result.current).toBe(Date.parse("2026-12-03T12:00:00Z"));
    act(() => void vi.advanceTimersByTime(1_000));
    expect(result.current).toBe(Date.parse("2026-12-03T12:00:30Z"));
    act(() => void vi.advanceTimersByTime(30_000));
    expect(result.current).toBe(Date.parse("2026-12-03T12:01:00Z"));
  });

  it("takes the interval as an argument", () => {
    const { result } = renderHook(() => useNow(1_000));
    act(() => void vi.advanceTimersByTime(1_000));
    expect(result.current).toBe(Date.parse("2026-12-03T12:00:01Z"));
  });

  it("stops ticking after unmount", () => {
    const { unmount } = renderHook(() => useNow());
    unmount();
    expect(vi.getTimerCount()).toBe(0);
  });
});
