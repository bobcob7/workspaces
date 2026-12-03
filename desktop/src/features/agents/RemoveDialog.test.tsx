import { screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { entry, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { fetchEntries } from "./agentsSlice";
import { RemoveDialog } from "./RemoveDialog";

const root = entry({ key: "root", workspaceId: "root", name: "fix-login", path: "/w/root", status: "working" });
const child = entry({ key: "kid", workspaceId: "kid", name: "kid-1", path: "/w/kid", parentId: "root" });

afterEach(() => {
  vi.restoreAllMocks();
});

describe("RemoveDialog", () => {
  it("names the agents it started in the title and renders without a selector warning", () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => undefined);
    const store = testStore();
    store.dispatch(fetchEntries.fulfilled({ entries: [root, child], warnings: [] }, "req"));
    renderWithStore(<RemoveDialog entry={root} open onClose={() => undefined} />, store);
    expect(screen.getByText("Remove fix-login and 1 agent it started?")).toBeInTheDocument();
    // react-redux warns "Selector unknown returned a different result" when a selector builds a new array each call.
    const reduxWarnings = warn.mock.calls.filter((call) => String(call[0]).includes("returned a different result"));
    expect(reduxWarnings).toEqual([]);
  });

  it("asks only about the agent when it started none", () => {
    const store = testStore();
    store.dispatch(fetchEntries.fulfilled({ entries: [root], warnings: [] }, "req"));
    renderWithStore(<RemoveDialog entry={root} open onClose={() => undefined} />, store);
    expect(screen.getByText("Remove agent fix-login?")).toBeInTheDocument();
  });
});
