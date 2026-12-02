import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderWithStore } from "../test/render";
import { testStore } from "../test/fixtures";
import { selected } from "../features/ui/uiSlice";
import { PHONE_QUERY, WIDE_QUERY } from "../styles/breakpoints";
import { PaneHeader, type PaneAction } from "./PaneHeader";
import { PaneChromeContext } from "./paneChrome";

// PaneHeader dispatches through the store, so every render gets a fresh one.
const render = (ui: ReactElement) => renderWithStore(ui, testStore());

// Stubs window.matchMedia so only the listed queries match; jsdom has no matchMedia at all.
const stubMatchMedia = (matching: readonly string[]): void => {
  window.matchMedia = ((query: string) => ({
    matches: matching.includes(query),
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
};

const originalMatchMedia = window.matchMedia;
afterEach(() => {
  window.matchMedia = originalMatchMedia;
});

const action = (id: string, label: string, onSelect: () => void = vi.fn()): PaneAction => ({ id, label, onSelect });

// Six actions in priority order: Attach is the primary; the others are secondary.
const sixActions = (): PaneAction[] => [
  action("attach", "Attach"),
  action("stop", "Stop"),
  action("restart", "Restart"),
  action("fetch", "Fetch"),
  action("copy", "Copy path"),
  action("rename", "Rename…"),
];

describe("PaneHeader", () => {
  it("at wide width shows the primary and three secondary actions and puts two in ⋯", async () => {
    stubMatchMedia([WIDE_QUERY]);
    const user = userEvent.setup();
    render(<PaneHeader title="fix-login" actions={sixActions()} />);

    expect(screen.getByRole("button", { name: "Attach" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Stop" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Restart" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Fetch" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Copy path" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "More actions" }));
    const menu = await screen.findByRole("menu");
    expect(within(menu).getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Copy path", "Rename…"]);
  });

  it("at compact width shows the primary and two secondary actions", async () => {
    const user = userEvent.setup();
    render(<PaneHeader title="fix-login" actions={sixActions()} />);

    expect(screen.getByRole("button", { name: "Restart" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Fetch" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "More actions" }));
    const menu = await screen.findByRole("menu");
    expect(within(menu).getByRole("menuitem", { name: "Fetch" })).toBeInTheDocument();
    expect(within(menu).getByRole("menuitem", { name: "Copy path" })).toBeInTheDocument();
    expect(within(menu).getByRole("menuitem", { name: "Rename…" })).toBeInTheDocument();
  });

  it("on phone shows Back and the primary only, and every other action in ⋯", async () => {
    stubMatchMedia([PHONE_QUERY]);
    const user = userEvent.setup();
    const onRemove = vi.fn();
    render(
      <PaneHeader
        title="fix-login"
        actions={sixActions()}
        overflow={[{ divider: true }, { label: "Remove…", onSelect: onRemove, danger: true }]}
      />,
    );

    expect(screen.getByRole("button", { name: "Back" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Attach" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Stop" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "More actions" }));
    const menu = await screen.findByRole("menu");
    for (const label of ["Stop", "Restart", "Fetch", "Copy path", "Rename…", "Remove…"]) {
      expect(within(menu).getByRole("menuitem", { name: label })).toBeInTheDocument();
    }
    await user.click(within(menu).getByRole("menuitem", { name: "Remove…" }));
    expect(onRemove).toHaveBeenCalledTimes(1);
  });

  it("lists collapsed actions in ⋯ in front of the overflow items, with the divider before destructive ones", async () => {
    stubMatchMedia([PHONE_QUERY]);
    const user = userEvent.setup();
    render(
      <PaneHeader
        title="fix-login"
        actions={sixActions()}
        overflow={[{ divider: true }, { label: "Remove…", onSelect: vi.fn(), danger: true }]}
      />,
    );
    await user.click(screen.getByRole("button", { name: "More actions" }));
    const menu = await screen.findByRole("menu");
    const rows = Array.from(menu.querySelectorAll('[role="menuitem"], hr')).map((row) =>
      row.tagName === "HR" ? "divider" : row.textContent,
    );
    expect(rows).toEqual(["Stop", "Restart", "Fetch", "Copy path", "Rename…", "divider", "Remove…"]);
  });

  it("renders an action with items as a menu button that opens its items", async () => {
    stubMatchMedia([WIDE_QUERY]);
    const user = userEvent.setup();
    const onOpen = vi.fn();
    const open: PaneAction = {
      id: "open",
      label: "Open",
      onSelect: vi.fn(),
      items: [
        { label: "Open in Editor", onSelect: onOpen },
        { label: "Open folder", onSelect: vi.fn() },
      ],
    };
    render(<PaneHeader title="fix-login" actions={[action("attach", "Attach"), open]} />);

    const trigger = screen.getByRole("button", { name: "Open" });
    expect(trigger).toHaveAttribute("aria-haspopup", "menu");
    await user.click(trigger);
    await user.click(await screen.findByRole("menuitem", { name: "Open in Editor" }));
    expect(onOpen).toHaveBeenCalledTimes(1);
  });

  it("lists an action's own items in ⋯ when it collapses, not the action itself", async () => {
    stubMatchMedia([PHONE_QUERY]);
    const user = userEvent.setup();
    const open: PaneAction = {
      id: "open",
      label: "Open",
      onSelect: vi.fn(),
      items: [
        { label: "Open in Editor", onSelect: vi.fn() },
        { label: "Open folder", onSelect: vi.fn() },
      ],
    };
    render(<PaneHeader title="fix-login" actions={[action("attach", "Attach"), open]} />);

    await user.click(screen.getByRole("button", { name: "More actions" }));
    const menu = await screen.findByRole("menu");
    expect(within(menu).getByRole("menuitem", { name: "Open in Editor" })).toBeInTheDocument();
    expect(within(menu).getByRole("menuitem", { name: "Open folder" })).toBeInTheDocument();
    expect(within(menu).queryByRole("menuitem", { name: "Open" })).not.toBeInTheDocument();
  });

  it("shows a busy action as loading and keeps its label", () => {
    stubMatchMedia([WIDE_QUERY]);
    render(<PaneHeader title="fix-login" actions={[{ ...action("save", "Save"), busy: true }]} />);
    const save = screen.getByRole("button", { name: "Save" });
    expect(save).toBeDisabled();
    expect(within(save).getByRole("progressbar")).toBeInTheDocument();
  });

  it("colours a danger action with the error colour", () => {
    stubMatchMedia([WIDE_QUERY]);
    render(<PaneHeader title="fix-login" actions={[action("attach", "Attach"), { ...action("delete", "Delete"), danger: true }]} />);
    expect(screen.getByRole("button", { name: "Delete" })).toHaveClass("MuiButton-colorError");
    expect(screen.getByRole("button", { name: "Attach" })).not.toHaveClass("MuiButton-colorError");
  });

  it("Back dispatches narrowBack to the store when no onBack is given", async () => {
    stubMatchMedia([PHONE_QUERY]);
    const user = userEvent.setup();
    const store = testStore();
    store.dispatch(selected("fix-login"));
    expect(store.getState().ui.narrowPane).toBe("detail");

    renderWithStore(<PaneHeader title="fix-login" actions={sixActions()} />, store);
    await user.click(screen.getByRole("button", { name: "Back" }));
    expect(store.getState().ui.narrowPane).toBe("list");
  });

  it("Back calls onBack when one is given", async () => {
    stubMatchMedia([PHONE_QUERY]);
    const user = userEvent.setup();
    const onBack = vi.fn();
    render(<PaneHeader title="fix-login" actions={sixActions()} onBack={onBack} />);
    await user.click(screen.getByRole("button", { name: "Back" }));
    expect(onBack).toHaveBeenCalledTimes(1);
  });

  it("has no Back button on desktop", () => {
    render(<PaneHeader title="fix-login" actions={sixActions()} />);
    expect(screen.queryByRole("button", { name: "Back" })).not.toBeInTheDocument();
  });

  it("makes only the primary action contained", () => {
    stubMatchMedia([WIDE_QUERY]);
    const { container } = render(<PaneHeader title="fix-login" actions={sixActions()} />);
    const contained = container.querySelectorAll(".MuiButton-contained");
    expect(contained).toHaveLength(1);
    expect(contained[0]).toHaveTextContent("Attach");
  });

  it("with primary={false} makes no action contained", () => {
    stubMatchMedia([WIDE_QUERY]);
    const { container } = render(<PaneHeader title="fix-login" primary={false} actions={sixActions()} />);
    expect(container.querySelectorAll(".MuiButton-contained")).toHaveLength(0);
    expect(screen.getByRole("button", { name: "Attach" })).toBeInTheDocument();
  });

  it("keeps a disabled action visible, disabled, with its reason as the description", () => {
    stubMatchMedia([WIDE_QUERY]);
    render(
      <PaneHeader
        title="loam-port"
        actions={[action("resume", "Resume"), { ...action("stop", "Stop"), disabledReason: "mini is offline" }]}
      />,
    );
    const stop = screen.getByRole("button", { name: "Stop" });
    expect(stop).toHaveAttribute("aria-disabled", "true");
    expect(stop).toHaveAccessibleName("Stop");
    expect(stop).toHaveAccessibleDescription("mini is offline");
    expect(stop).not.toHaveAttribute("title");
  });

  it("gives a disabled action the unavailable style, so it looks disabled as well as sounds it", () => {
    stubMatchMedia([WIDE_QUERY]);
    render(
      <PaneHeader
        title="loam-port"
        actions={[action("resume", "Resume"), { ...action("stop", "Stop"), disabledReason: "mini is offline" }]}
      />,
    );
    expect(screen.getByRole("button", { name: "Stop" })).toHaveClass("unavailable");
    expect(screen.getByRole("button", { name: "Resume" })).not.toHaveClass("unavailable");
  });

  it("disables a busy action that collapses into ⋯, with the reason Working…", async () => {
    stubMatchMedia([PHONE_QUERY]);
    const user = userEvent.setup();
    const onSave = vi.fn();
    render(<PaneHeader title="fix-login" actions={[action("attach", "Attach"), { ...action("save", "Save", onSave), busy: true }]} />);

    await user.click(screen.getByRole("button", { name: "More actions" }));
    const save = await screen.findByRole("menuitem", { name: "Save" });
    expect(save).toHaveAttribute("aria-disabled", "true");
    expect(save).toHaveAccessibleDescription("Working…");
    fireEvent.click(save);
    expect(onSave).not.toHaveBeenCalled();
  });

  it("renders a menu button action as a text button", () => {
    stubMatchMedia([WIDE_QUERY]);
    const open: PaneAction = { id: "open", label: "Open", onSelect: vi.fn(), items: [{ label: "Open folder", onSelect: vi.fn() }] };
    render(<PaneHeader title="fix-login" actions={[action("attach", "Attach"), open]} />);
    const trigger = screen.getByRole("button", { name: "Open" });
    expect(trigger).toHaveClass("MuiButton-text");
    expect(trigger).not.toHaveClass("MuiButton-outlined");
  });

  it("does not call onSelect for a disabled action", async () => {
    stubMatchMedia([WIDE_QUERY]);
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(
      <PaneHeader
        title="loam-port"
        actions={[action("resume", "Resume"), { ...action("stop", "Stop", onSelect), disabledReason: "mini is offline" }]}
      />,
    );
    await user.click(screen.getByRole("button", { name: "Stop" }));
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("renders the title as a heading that takes programmatic focus", () => {
    render(<PaneHeader title="fix-login" titleId="pane-title" actions={[]} />);
    const heading = screen.getByRole("heading", { level: 1, name: "fix-login" });
    expect(heading).toHaveAttribute("id", "pane-title");
    expect(heading).toHaveAttribute("tabindex", "-1");
  });

  it("replaces the title with the title editor while renaming", () => {
    render(<PaneHeader title="fix-login" actions={[]} titleEditor={<input aria-label="Name" />} />);
    expect(screen.queryByRole("heading", { name: "fix-login" })).not.toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toBeInTheDocument();
  });

  it("reports itself as mounted to the pane chrome and clears it on unmount", () => {
    const setHeaderMounted = vi.fn();
    const { unmount } = render(
      <PaneChromeContext.Provider value={{ setHeaderMounted }}>
        <PaneHeader title="fix-login" actions={[]} />
      </PaneChromeContext.Provider>,
    );
    expect(setHeaderMounted).toHaveBeenLastCalledWith(true);
    unmount();
    expect(setHeaderMounted).toHaveBeenLastCalledWith(false);
  });
});
