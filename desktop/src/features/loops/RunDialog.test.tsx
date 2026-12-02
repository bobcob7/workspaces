import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, loopHistoryRun, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { RunDialog } from "./RunDialog";

describe("RunDialog", () => {
  it("does not show another environment's run with the same loop name and seq", () => {
    const api = fakeApi({ loopsHistoryRun: vi.fn(() => new Promise<never>(() => undefined)) });
    const base = testStore().getState().loopData;
    const state = {
      loopData: { ...base, loop: "local/deps", run: { loop: "deps", run: loopHistoryRun({ seq: 5 }), reportText: "LOCAL REPORT", warnings: [] } },
    };
    renderWithStore(<RunDialog name="deps" environment="alpha" seq={5} onClose={() => undefined} />, testStore({ api, state }));
    expect(screen.queryByText("LOCAL REPORT")).not.toBeInTheDocument();
    expect(screen.getByText("Loading…")).toBeInTheDocument();
  });

  it("shows every fact of the run and its report in a drawer", async () => {
    const api = fakeApi({
      loopsHistoryRun: vi.fn(async (name: string, seq: number) => ({
        loop: name,
        run: loopHistoryRun({ seq, trigger: "schedule", session: "9a8b7c6d", workspace: "loop-deps-5", error: null, verdict: null }),
        reportText: "Bumped two packages.",
        warnings: [],
      })),
    });
    renderWithStore(<RunDialog name="deps" environment="local" seq={5} onClose={() => undefined} />, testStore({ api }));
    expect(await screen.findByRole("dialog", { name: /Run 5/ })).toBeInTheDocument();
    for (const label of ["Trigger", "Started", "Finished", "Duration", "Workspace", "Session", "Gate", "Error", "Verdict"]) {
      expect(screen.getByText(label, { selector: "dt" })).toBeInTheDocument();
    }
    expect(screen.getByText("schedule")).toBeInTheDocument();
    expect(screen.getByText("9a8b7c6d")).toBeInTheDocument();
    expect(screen.getByText("loop-deps-5")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Report" })).toBeInTheDocument();
    expect(await screen.findByText("Bumped two packages.")).toBeInTheDocument();
  });
});
