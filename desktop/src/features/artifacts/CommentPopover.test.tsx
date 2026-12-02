import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { CommentPopover } from "./CommentPopover";

/** Only the phone breakpoint matches when `phone` is true; every other query is false. */
const stubPhone = (phone: boolean): void => {
  window.matchMedia = ((query: string) => ({
    matches: phone && query === PHONE_QUERY,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
};

const anchorButton = (): HTMLButtonElement => {
  const anchor = document.createElement("button");
  anchor.textContent = "Comment on paragraph";
  document.body.append(anchor);
  anchors.push(anchor);
  return anchor;
};

const anchors: HTMLElement[] = [];

// The composer takes focus on mount (autoFocus), as CommentComposer does.
const form = (onDismiss: () => void, anchorEl: HTMLElement | null) => (
  <CommentPopover anchorEl={anchorEl} onDismiss={onDismiss}>
    <textarea aria-label="Comment" autoFocus />
  </CommentPopover>
);

beforeEach(() => {
  stubPhone(false);
});

afterEach(() => {
  Reflect.deleteProperty(window, "matchMedia");
  for (const anchor of anchors.splice(0)) {
    anchor.remove();
  }
});

describe("CommentPopover", () => {
  it("opens as a dialog beside the anchor, with focus moved into the textarea", async () => {
    const anchor = anchorButton();
    render(form(vi.fn(), anchor));

    expect(screen.getByRole("dialog", { name: "New comment" })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole("textbox", { name: "Comment" })).toHaveFocus());
  });

  it("calls onDismiss when Escape is pressed in the textarea", async () => {
    const onDismiss = vi.fn();
    render(form(onDismiss, anchorButton()));

    fireEvent.keyDown(await screen.findByRole("textbox", { name: "Comment" }), { key: "Escape" });

    expect(onDismiss).toHaveBeenCalledTimes(1);
  });

  it("returns focus to the anchor when the form closes", async () => {
    const anchor = anchorButton();
    const { unmount } = render(form(vi.fn(), anchor));
    await waitFor(() => expect(screen.getByRole("textbox", { name: "Comment" })).toHaveFocus());

    unmount();

    expect(anchor).toHaveFocus();
  });

  it("keeps the textarea focused when the anchor changes while a draft is open", async () => {
    const first = anchorButton();
    const second = anchorButton();
    const { rerender } = render(form(vi.fn(), first));
    await waitFor(() => expect(screen.getByRole("textbox", { name: "Comment" })).toHaveFocus());

    rerender(form(vi.fn(), second));

    expect(screen.getByRole("textbox", { name: "Comment" })).toHaveFocus();
  });

  it("docks in a bottom sheet when there is no anchor element", () => {
    render(form(vi.fn(), null));

    expect(screen.getByRole("dialog", { name: "New comment" })).toHaveClass("sheet");
  });

  it("uses the bottom sheet on a phone, even with an anchor", () => {
    stubPhone(true);
    render(form(vi.fn(), anchorButton()));

    expect(screen.getByRole("dialog", { name: "New comment" })).toHaveClass("sheet");
  });
});
