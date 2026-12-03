import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useStoredNumber } from "./useStoredNumber";

const isPositive = (n: number): boolean => n > 0;

describe("useStoredNumber", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => vi.restoreAllMocks());

  it("returns the fallback when nothing is stored", () => {
    const { result } = renderHook(() => useStoredNumber("ws.test.number", 300, isPositive));
    expect(result.current[0]).toBe(300);
  });

  it("reads a stored value that is valid", () => {
    localStorage.setItem("ws.test.number", "412");
    const { result } = renderHook(() => useStoredNumber("ws.test.number", 300, isPositive));
    expect(result.current[0]).toBe(412);
  });

  it.each(["banana", "", "-5", "0", "NaN", "Infinity"])("gives the fallback for the invalid value %j", (raw) => {
    localStorage.setItem("ws.test.number", raw);
    const { result } = renderHook(() => useStoredNumber("ws.test.number", 300, isPositive));
    expect(result.current[0]).toBe(300);
  });

  it("gives the fallback when the storage cannot be read", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied");
    });
    const { result } = renderHook(() => useStoredNumber("ws.test.number", 300, isPositive));
    expect(result.current[0]).toBe(300);
  });

  it("writes the new value to storage and to the returned value", () => {
    const { result } = renderHook(() => useStoredNumber("ws.test.number", 300, isPositive));
    act(() => result.current[1](455));
    expect(result.current[0]).toBe(455);
    expect(localStorage.getItem("ws.test.number")).toBe("455");
  });

  it("keeps the new value when the storage cannot be written", () => {
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("quota");
    });
    const { result } = renderHook(() => useStoredNumber("ws.test.number", 300, isPositive));
    act(() => result.current[1](455));
    expect(result.current[0]).toBe(455);
  });
});
