import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { COPIED_MS } from "../../ui/copied";
import { CopyButton } from "./CopyButton";

const copyButton = (): HTMLElement => screen.getByRole("button", { name: "Copy version" });

const click = async (): Promise<void> => {
  await act(async () => {
    fireEvent.click(copyButton());
  });
};

describe("CopyButton", () => {
  const writeText = vi.fn<(text: string) => Promise<void>>();

  beforeEach(() => {
    vi.useFakeTimers();
    writeText.mockReset();
    writeText.mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("reads Copied after a copy, then Copy again once the delay is up", async () => {
    render(<CopyButton label="version" text="1.2.3" />);
    expect(copyButton()).toHaveTextContent("Copy");
    await click();
    expect(writeText).toHaveBeenCalledWith("1.2.3");
    expect(copyButton()).toHaveTextContent("Copied");
    act(() => {
      vi.advanceTimersByTime(COPIED_MS - 1);
    });
    expect(copyButton()).toHaveTextContent("Copied");
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(copyButton()).toHaveTextContent(/^Copy$/);
  });

  it("reads Copy again when text changes to a value that was not copied", async () => {
    const { rerender } = render(<CopyButton label="version" text="1.2.3" />);
    await click();
    expect(copyButton()).toHaveTextContent("Copied");
    rerender(<CopyButton label="version" text="2.0.0" />);
    expect(copyButton()).toHaveTextContent(/^Copy$/);
  });

  it("restarts the delay when it is copied again", async () => {
    render(<CopyButton label="version" text="1.2.3" />);
    await click();
    act(() => {
      vi.advanceTimersByTime(COPIED_MS - 500);
    });
    await click();
    act(() => {
      vi.advanceTimersByTime(COPIED_MS - 500);
    });
    expect(copyButton()).toHaveTextContent("Copied");
    act(() => {
      vi.advanceTimersByTime(500);
    });
    expect(copyButton()).toHaveTextContent(/^Copy$/);
  });

  it("calls onFailed and clears Copied when a copy fails after an earlier success", async () => {
    const onFailed = vi.fn();
    render(<CopyButton label="version" text="1.2.3" onFailed={onFailed} />);
    await click();
    expect(copyButton()).toHaveTextContent("Copied");
    writeText.mockRejectedValueOnce(new Error("denied"));
    await click();
    expect(onFailed).toHaveBeenCalledTimes(1);
    expect(copyButton()).toHaveTextContent(/^Copy$/);
  });
});
