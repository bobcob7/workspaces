import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it } from "vitest";
import { selected } from "./features/ui/uiSlice";
import { ShellBackBar } from "./ShellBackBar";
import { PHONE_QUERY } from "./styles/breakpoints";
import { testStore } from "./test/fixtures";
import { renderWithStore } from "./test/render";

/** Makes every media query match only the phone query. Returns the function that puts matchMedia back. */
const stubPhone = (): (() => void) => {
  const original = window.matchMedia;
  window.matchMedia = ((query: string) => ({
    matches: query === PHONE_QUERY,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as typeof window.matchMedia;
  return () => {
    window.matchMedia = original;
  };
};

describe("ShellBackBar", () => {
  let restore: () => void = () => undefined;

  afterEach(() => {
    restore();
    restore = () => undefined;
  });

  it("shows Back on a phone detail pane with no PaneHeader, and returns to the list", async () => {
    restore = stubPhone();
    const store = testStore();
    store.dispatch(selected("fix-login"));
    renderWithStore(<ShellBackBar headerMounted={false} />, store);
    await userEvent.click(screen.getByRole("button", { name: "Back" }));
    expect(store.getState().ui.narrowPane).toBe("list");
  });

  it("hides itself while a PaneHeader is mounted, since the header has its own Back", () => {
    restore = stubPhone();
    const store = testStore();
    store.dispatch(selected("fix-login"));
    renderWithStore(<ShellBackBar headerMounted />, store);
    expect(screen.queryByRole("button", { name: "Back" })).not.toBeInTheDocument();
  });

  it("is absent on a phone list screen", () => {
    restore = stubPhone();
    renderWithStore(<ShellBackBar headerMounted={false} />, testStore());
    expect(screen.queryByRole("button", { name: "Back" })).not.toBeInTheDocument();
  });

  it("is absent on desktop, even in a detail pane", () => {
    const store = testStore();
    store.dispatch(selected("fix-login"));
    renderWithStore(<ShellBackBar headerMounted={false} />, store);
    expect(screen.queryByRole("button", { name: "Back" })).not.toBeInTheDocument();
  });
});
