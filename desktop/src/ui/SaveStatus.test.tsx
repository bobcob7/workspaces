import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SaveStatus, useSaveStatus } from "./SaveStatus";

describe("SaveStatus", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("renders nothing while idle", () => {
    const { container } = render(<SaveStatus state="idle" />);
    expect(container).toBeEmptyDOMElement();
  });

  it("announces Saving… in a status region", () => {
    render(<SaveStatus state="saving" />);
    expect(screen.getByRole("status")).toHaveTextContent("Saving…");
  });

  it("shows Saved with a check, then removes it after 2 s", () => {
    const { container } = render(<SaveStatus state="saved" />);
    expect(screen.getByRole("status")).toHaveTextContent("Saved");
    act(() => {
      vi.advanceTimersByTime(1999);
    });
    expect(screen.getByRole("status")).toHaveTextContent("Saved");
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(container).toBeEmptyDOMElement();
  });

  it("goes Saving… → Saved → nothing as the state changes", () => {
    const { rerender, container } = render(<SaveStatus state="saving" />);
    expect(screen.getByRole("status")).toHaveTextContent("Saving…");
    rerender(<SaveStatus state="saved" />);
    expect(screen.getByRole("status")).toHaveTextContent("Saved");
    act(() => {
      vi.advanceTimersByTime(2000);
    });
    expect(container).toBeEmptyDOMElement();
  });

  it("shows the error as an alert with Retry, and Retry calls back", () => {
    const onRetry = vi.fn();
    render(<SaveStatus state="error" onRetry={onRetry} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't save.");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it("omits Retry when there is no callback", () => {
    render(<SaveStatus state="error" />);
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't save.");
    expect(screen.queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
  });
});

describe("useSaveStatus", () => {
  it("moves saving → saved on success", async () => {
    const { result } = renderHook(() => useSaveStatus());
    expect(result.current.state).toBe("idle");
    await act(async () => {
      await result.current.run(async () => {});
    });
    expect(result.current.state).toBe("saved");
  });

  it("moves to error on failure without throwing, and retry runs the same save again", async () => {
    const { result } = renderHook(() => useSaveStatus());
    const save = vi.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce(undefined);
    await act(async () => {
      await result.current.run(save);
    });
    expect(result.current.state).toBe("error");

    act(() => {
      result.current.retry();
    });
    expect(save).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(result.current.state).toBe("saved"));
  });
});
