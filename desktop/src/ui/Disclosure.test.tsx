import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Disclosure } from "./Disclosure";

describe("Disclosure", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("toggles aria-expanded on the header button and hides the body from roles while closed", async () => {
    const user = userEvent.setup();
    render(
      <Disclosure id="facts" title="Details">
        <button type="button">Copy path</button>
      </Disclosure>,
    );
    const header = screen.getByRole("button", { name: "Details" });
    expect(header).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: "Copy path" })).not.toBeInTheDocument();

    await user.click(header);
    expect(header).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: "Copy path" })).toBeInTheDocument();

    await user.click(header);
    expect(header).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: "Copy path" })).not.toBeInTheDocument();
  });

  it("points aria-controls at the body and renders the count and meta", () => {
    render(
      <Disclosure id="children" title="Children" count={3} meta="Idle">
        <p>Body text</p>
      </Disclosure>,
    );
    const header = screen.getByRole("button", { name: /Children/ });
    const body = document.getElementById(header.getAttribute("aria-controls") ?? "");
    expect(body).not.toBeNull();
    expect(body).toHaveTextContent("Body text");
    expect(header).toHaveTextContent("3");
    expect(header).toHaveTextContent("Idle");
  });

  it("remembers the open state under ws.disclosure.<id> and reads it back on mount", async () => {
    const user = userEvent.setup();
    const { unmount } = render(
      <Disclosure id="reviews-dismissed" title="Dismissed" remember>
        <p>Hidden rows</p>
      </Disclosure>,
    );
    await user.click(screen.getByRole("button", { name: "Dismissed" }));
    expect(localStorage.getItem("ws.disclosure.reviews-dismissed")).toBe("true");
    unmount();

    render(
      <Disclosure id="reviews-dismissed" title="Dismissed" remember>
        <p>Hidden rows</p>
      </Disclosure>,
    );
    expect(screen.getByRole("button", { name: "Dismissed" })).toHaveAttribute("aria-expanded", "true");
  });

  it("does not write storage when remember is off, and falls back to defaultOpen on a bad value", () => {
    localStorage.setItem("ws.disclosure.bad", "maybe");
    render(
      <Disclosure id="bad" title="Bad" defaultOpen remember>
        <p>Body</p>
      </Disclosure>,
    );
    expect(screen.getByRole("button", { name: "Bad" })).toHaveAttribute("aria-expanded", "true");

    render(
      <Disclosure id="plain" title="Plain">
        <p>Body</p>
      </Disclosure>,
    );
    expect(localStorage.getItem("ws.disclosure.plain")).toBeNull();
  });

  it("in controlled mode calls onOpenChange and leaves the open state to the parent", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    const { rerender } = render(
      <Disclosure id="agent-details" title="Details" open={false} onOpenChange={onOpenChange}>
        <p>Facts</p>
      </Disclosure>,
    );
    await user.click(screen.getByRole("button", { name: "Details" }));
    expect(onOpenChange).toHaveBeenCalledWith(true);
    expect(screen.getByRole("button", { name: "Details" })).toHaveAttribute("aria-expanded", "false");
    expect(localStorage.getItem("ws.disclosure.agent-details")).toBeNull();

    rerender(
      <Disclosure id="agent-details" title="Details" open onOpenChange={onOpenChange}>
        <p>Facts</p>
      </Disclosure>,
    );
    expect(screen.getByRole("button", { name: "Details" })).toHaveAttribute("aria-expanded", "true");
  });

  it("keeps working when the parent holds the open state in its own state", async () => {
    const user = userEvent.setup();
    const Parent = () => {
      const [open, setOpen] = useState(false);
      return (
        <Disclosure id="parent" title="Parent" open={open} onOpenChange={setOpen}>
          <p>Shown</p>
        </Disclosure>
      );
    };
    render(<Parent />);
    await user.click(screen.getByRole("button", { name: "Parent" }));
    expect(screen.getByRole("button", { name: "Parent" })).toHaveAttribute("aria-expanded", "true");
  });
});
