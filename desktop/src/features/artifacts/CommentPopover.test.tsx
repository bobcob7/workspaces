import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type JSX } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CommentPopover } from "./CommentPopover";

interface Rect {
  readonly top: number;
  readonly left: number;
  readonly width: number;
  readonly height: number;
}

const toDomRect = (rect: Rect): DOMRect => ({
  ...rect,
  x: rect.left,
  y: rect.top,
  right: rect.left + rect.width,
  bottom: rect.top + rect.height,
  toJSON: () => ({}),
});

const addAnchor = (rect: Rect): HTMLButtonElement => {
  const anchor = document.createElement("button");
  anchor.textContent = "Comment on paragraph";
  document.body.append(anchor);
  vi.spyOn(anchor, "getBoundingClientRect").mockReturnValue(toDomRect(rect));
  return anchor;
};

const setViewport = (width: number, height: number): void => {
  vi.stubGlobal("innerWidth", width);
  vi.stubGlobal("innerHeight", height);
};

const renderPopover = (anchorEl: HTMLElement | null, onDismiss = vi.fn()): ReturnType<typeof render> =>
  render(
    <CommentPopover anchorEl={anchorEl} onDismiss={onDismiss}>
      <textarea aria-label="Comment" />
    </CommentPopover>,
  );

/** Mounts the popover until it is dismissed, as the pane does. */
const Harness = ({ anchorEl }: { readonly anchorEl: HTMLElement }): JSX.Element | null => {
  const [open, setOpen] = useState(true);
  if (!open) {
    return null;
  }
  return (
    <CommentPopover anchorEl={anchorEl} onDismiss={() => setOpen(false)}>
      <textarea aria-label="Comment" />
      <button type="button" onClick={() => setOpen(false)}>
        Cancel
      </button>
    </CommentPopover>
  );
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  document.body.replaceChildren();
});

describe("CommentPopover", () => {
  it("moves focus into the comment textarea when it opens", () => {
    setViewport(1280, 800);
    renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }));

    expect(screen.getByRole("textbox", { name: "Comment" })).toHaveFocus();
  });

  it("calls onDismiss when Escape is pressed in the textarea", async () => {
    setViewport(1280, 800);
    const onDismiss = vi.fn();
    renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }), onDismiss);

    await userEvent.keyboard("{Escape}");

    expect(onDismiss).toHaveBeenCalledOnce();
  });

  it("calls onDismiss when Escape is pressed while focus is on the page body", () => {
    setViewport(1280, 800);
    const onDismiss = vi.fn();
    renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }), onDismiss);
    (document.activeElement as HTMLElement).blur();

    fireEvent.keyDown(document.body, { key: "Escape" });

    expect(onDismiss).toHaveBeenCalledOnce();
  });

  it("keeps the draft when Escape is pressed in another field of the pane", () => {
    setViewport(1280, 800);
    const onDismiss = vi.fn();
    renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }), onDismiss);
    const reply = document.createElement("textarea");
    document.body.append(reply);
    reply.focus();

    fireEvent.keyDown(reply, { key: "Escape" });

    expect(onDismiss).not.toHaveBeenCalled();
  });

  it("leaves Escape to another dialog that has focus", () => {
    setViewport(1280, 800);
    const onDismiss = vi.fn();
    renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }), onDismiss);
    const otherDialog = document.createElement("div");
    otherDialog.setAttribute("role", "dialog");
    const field = document.createElement("input");
    otherDialog.append(field);
    document.body.append(otherDialog);
    field.focus();

    fireEvent.keyDown(field, { key: "Escape" });

    expect(onDismiss).not.toHaveBeenCalled();
  });

  it("ignores keys other than Escape anywhere on the page", () => {
    setViewport(1280, 800);
    const onDismiss = vi.fn();
    renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }), onDismiss);

    fireEvent.keyDown(document.body, { key: "Enter" });

    expect(onDismiss).not.toHaveBeenCalled();
  });

  it("keeps the popover above the anchor's top edge as its content grows", () => {
    setViewport(1280, 800);
    const anchor = addAnchor({ top: 700, left: 50, width: 200, height: 20 });
    renderPopover(anchor);
    const dialog = screen.getByRole("dialog", { name: "New comment" });
    expect(dialog.style.bottom).toBe("108px");
    vi.spyOn(dialog, "getBoundingClientRect").mockReturnValue(toDomRect({ top: 0, left: 0, width: 360, height: 400 }));

    fireEvent.scroll(window);

    expect(dialog.style.bottom).toBe("108px");
    expect(dialog.style.top).toBe("");
  });

  it("flips the popover above when its measured growth no longer fits below", () => {
    setViewport(1280, 800);
    const observed: ResizeObserverCallback[] = [];
    const observedElements: Element[] = [];
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(callback: ResizeObserverCallback) {
          observed.push(callback);
        }
        observe(element: Element): void {
          observedElements.push(element);
        }
        unobserve(): void {}
        disconnect(): void {}
      },
    );
    renderPopover(addAnchor({ top: 500, left: 50, width: 200, height: 20 }));
    const dialog = screen.getByRole("dialog", { name: "New comment" });
    expect(dialog.style.top).toBe("528px");
    expect(observedElements).toEqual([dialog]);
    vi.spyOn(dialog, "getBoundingClientRect").mockReturnValue(toDomRect({ top: 0, left: 0, width: 360, height: 300 }));

    act(() => observed.forEach((callback) => callback([], {} as ResizeObserver)));

    expect(dialog.style.top).toBe("");
    expect(dialog.style.bottom).toBe("308px");
  });

  it("returns focus to the anchor when Escape dismisses it", async () => {
    setViewport(1280, 800);
    const anchor = addAnchor({ top: 100, left: 50, width: 200, height: 20 });
    render(<Harness anchorEl={anchor} />);

    await userEvent.keyboard("{Escape}");

    expect(anchor).toHaveFocus();
  });

  it("keeps focus in the textarea when the anchor changes while a draft is open", () => {
    setViewport(1280, 800);
    const first = addAnchor({ top: 100, left: 50, width: 200, height: 20 });
    const second = addAnchor({ top: 300, left: 50, width: 200, height: 20 });
    const popover = (anchorEl: HTMLElement): JSX.Element => (
      <CommentPopover anchorEl={anchorEl} onDismiss={vi.fn()}>
        <textarea aria-label="Comment" />
      </CommentPopover>
    );
    const { rerender } = render(popover(first));
    const textarea = screen.getByRole("textbox", { name: "Comment" });
    expect(textarea).toHaveFocus();

    rerender(popover(second));

    expect(textarea).toHaveFocus();
  });

  it("returns focus to the element that had it before the popover opened, when it closes", async () => {
    setViewport(1280, 800);
    const anchor = addAnchor({ top: 100, left: 50, width: 200, height: 20 });
    const before = document.createElement("button");
    document.body.append(before);
    before.focus();
    render(<Harness anchorEl={anchor} />);
    expect(screen.getByRole("textbox", { name: "Comment" })).toHaveFocus();

    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(before).toHaveFocus();
  });

  it("returns focus to the saved element when Escape closes it", async () => {
    setViewport(1280, 800);
    const anchor = addAnchor({ top: 100, left: 50, width: 200, height: 20 });
    const before = document.createElement("button");
    document.body.append(before);
    before.focus();
    render(<Harness anchorEl={anchor} />);

    await userEvent.keyboard("{Escape}");

    expect(before).toHaveFocus();
  });

  it("falls back to the article when nothing focusable was focused and the anchor can't take focus", async () => {
    setViewport(1280, 800);
    const article = document.createElement("article");
    article.tabIndex = -1;
    const block = document.createElement("p");
    article.append(block);
    document.body.append(article);
    vi.spyOn(block, "getBoundingClientRect").mockReturnValue(toDomRect({ top: 100, left: 50, width: 200, height: 20 }));
    render(<Harness anchorEl={block} />);

    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));

    expect(article).toHaveFocus();
  });

  it("repositions when the page scrolls", () => {
    setViewport(1280, 800);
    const anchor = addAnchor({ top: 100, left: 50, width: 200, height: 20 });
    renderPopover(anchor);
    const dialog = screen.getByRole("dialog", { name: "New comment" });
    expect(dialog.style.top).toBe("128px");

    vi.spyOn(anchor, "getBoundingClientRect").mockReturnValue(
      toDomRect({ top: 300, left: 50, width: 200, height: 20 }),
    );
    fireEvent.scroll(window);

    expect(dialog.style.top).toBe("328px");
  });

  it("repositions when a scrolling container above the anchor scrolls", () => {
    setViewport(1280, 800);
    const pane = document.createElement("div");
    document.body.append(pane);
    const anchor = addAnchor({ top: 100, left: 50, width: 200, height: 20 });
    pane.append(anchor);
    renderPopover(anchor);
    const dialog = screen.getByRole("dialog", { name: "New comment" });

    vi.spyOn(anchor, "getBoundingClientRect").mockReturnValue(
      toDomRect({ top: 300, left: 50, width: 200, height: 20 }),
    );
    fireEvent.scroll(pane);

    expect(dialog.style.top).toBe("328px");
  });

  it("repositions when the window resizes", () => {
    setViewport(1280, 800);
    const anchor = addAnchor({ top: 300, left: 50, width: 200, height: 20 });
    renderPopover(anchor);
    const dialog = screen.getByRole("dialog", { name: "New comment" });
    expect(dialog.style.top).toBe("328px");
    vi.spyOn(dialog, "getBoundingClientRect").mockReturnValue(
      toDomRect({ top: 0, left: 0, width: 360, height: 200 }),
    );

    setViewport(1280, 400);
    fireEvent.resize(window);

    expect(dialog.style.top).toBe("");
    expect(dialog.style.bottom).toBe("108px");
  });

  it("docks at the bottom of a narrow viewport", () => {
    setViewport(500, 800);
    renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }));

    expect(screen.getByRole("dialog", { name: "New comment" }).style.top).toBe("");
  });

  it("docks when there is no anchor element", () => {
    setViewport(1280, 800);
    renderPopover(null);

    expect(screen.getByRole("dialog", { name: "New comment" }).style.top).toBe("");
  });

  it("docks when the anchor has been removed from the document", () => {
    setViewport(1280, 800);
    const anchor = addAnchor({ top: 100, left: 50, width: 200, height: 20 });
    anchor.remove();
    renderPopover(anchor);

    expect(screen.getByRole("dialog", { name: "New comment" }).style.top).toBe("");
  });

  it("ignores an Escape that another handler already prevented", () => {
    setViewport(1280, 800);
    const onDismiss = vi.fn();
    const { container } = renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }), onDismiss);
    const textarea = container.querySelector("textarea") as HTMLTextAreaElement;
    textarea.addEventListener("keydown", (event) => event.preventDefault());

    fireEvent.keyDown(textarea, { key: "Escape" });

    expect(onDismiss).not.toHaveBeenCalled();
  });

  it("removes its scroll and resize listeners on unmount", () => {
    setViewport(1280, 800);
    const removeListener = vi.spyOn(window, "removeEventListener");
    const { unmount } = renderPopover(addAnchor({ top: 100, left: 50, width: 200, height: 20 }));

    unmount();

    expect(removeListener).toHaveBeenCalledWith("scroll", expect.any(Function), true);
    expect(removeListener).toHaveBeenCalledWith("resize", expect.any(Function));
  });
});
