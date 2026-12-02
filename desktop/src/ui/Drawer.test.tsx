import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { BottomSheet, Drawer, type DrawerProps } from "./Drawer";

// Stubs window.matchMedia so that every query matches (a phone) or none does (the desktop default).
let restoreMatchMedia: () => void = () => undefined;
const stubMatchMedia = (matches: boolean): void => {
  const original = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
  restoreMatchMedia = () => {
    window.matchMedia = original;
  };
};

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  restoreMatchMedia();
  restoreMatchMedia = () => undefined;
});

const renderDrawer = (over: Partial<DrawerProps> = {}) => {
  const props: DrawerProps = {
    open: true,
    title: "New agent",
    onClose: vi.fn(),
    children: <label>Name <input /></label>,
    ...over,
  };
  render(<Drawer {...props} />);
  return props;
};

describe("Drawer", () => {
  it("is a dialog named by its title", () => {
    renderDrawer();
    expect(screen.getByRole("dialog", { name: "New agent" })).toBeInTheDocument();
  });

  it("is modal by default", () => {
    renderDrawer();
    expect(screen.getByRole("dialog", { name: "New agent" })).toHaveAttribute("aria-modal", "true");
  });

  it("is not modal when modal is false, so it has no aria-modal", () => {
    renderDrawer({ modal: false });
    expect(screen.getByRole("dialog", { name: "New agent" })).not.toHaveAttribute("aria-modal");
  });

  it("calls onClose when Close is chosen", async () => {
    const user = userEvent.setup();
    const props = renderDrawer();
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });

  it("calls onClose on Esc", async () => {
    const user = userEvent.setup();
    const props = renderDrawer();
    await user.keyboard("{Escape}");
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });

  it("focuses the first field on open when it has autoFocus", () => {
    renderDrawer({ children: <input aria-label="Name" autoFocus /> });
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveFocus();
  });

  it("asks Discard changes? when a dirty drawer is closed, and does not close it", async () => {
    const user = userEvent.setup();
    const props = renderDrawer({ dirty: true });
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(await screen.findByRole("dialog", { name: "Discard changes?" })).toBeInTheDocument();
    expect(props.onClose).not.toHaveBeenCalled();
  });

  it("keeps the drawer open when Keep editing is chosen on the discard question", async () => {
    const user = userEvent.setup();
    const props = renderDrawer({ dirty: true });
    await user.click(screen.getByRole("button", { name: "Close" }));
    await user.click(await screen.findByRole("button", { name: "Keep editing" }));
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "Discard changes?" })).not.toBeInTheDocument());
    expect(screen.getByRole("dialog", { name: "New agent" })).toBeInTheDocument();
    expect(props.onClose).not.toHaveBeenCalled();
  });

  it("closes only when Discard is chosen on the discard question", async () => {
    const user = userEvent.setup();
    const props = renderDrawer({ dirty: true });
    await user.click(screen.getByRole("button", { name: "Close" }));
    await user.click(await screen.findByRole("button", { name: "Discard" }));
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });

  it("ignores Esc, the scrim and Close while busy", async () => {
    const user = userEvent.setup();
    const props = renderDrawer({ busy: true });
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Close" }));
    const scrim = document.querySelector(".MuiBackdrop-root");
    expect(scrim).not.toBeNull();
    await user.click(scrim as Element);
    expect(props.onClose).not.toHaveBeenCalled();
  });

  it("shows the primary action in the header on the phone, in place of the footer", () => {
    stubMatchMedia(true);
    renderDrawer({
      primary: <button type="button">Create agent</button>,
      footer: <button type="button">Footer action</button>,
    });
    const header = screen.getByRole("dialog", { name: "New agent" }).querySelector("header");
    expect(header).not.toBeNull();
    expect(within(header as HTMLElement).getByRole("button", { name: "Create agent" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Footer action" })).not.toBeInTheDocument();
  });

  it("shows the footer on the desktop", () => {
    renderDrawer({ footer: <button type="button">Footer action</button> });
    expect(screen.getByRole("button", { name: "Footer action" })).toBeInTheDocument();
  });
});

describe("BottomSheet", () => {
  it("is a dialog named by its title", () => {
    render(
      <BottomSheet open title="More" onClose={vi.fn()}>
        <button type="button">Settings</button>
      </BottomSheet>,
    );
    expect(screen.getByRole("dialog", { name: "More" })).toBeInTheDocument();
  });

  it("closes on Esc", async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    render(
      <BottomSheet open title="More" onClose={onClose}>
        <button type="button">Settings</button>
      </BottomSheet>,
    );
    await user.keyboard("{Escape}");
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
