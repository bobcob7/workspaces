import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { AgentsMain } from "./AgentsMain";

const withError = (code: string, message: string): ReturnType<typeof testStore> =>
  testStore({ state: { agents: { ...testStore().getState().agents, error: { code, message } } } });

describe("AgentsMain", () => {
  it("offers New agent… in the Select an agent empty state", () => {
    renderWithStore(<AgentsMain />, testStore());
    expect(screen.getByText("Select an agent")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "New agent…" })).toBeInTheDocument();
  });

  it("shows Couldn't load agents with the raw message in Details and a Retry", () => {
    renderWithStore(<AgentsMain />, withError("failed", "boom"));
    expect(screen.getByRole("alert")).toHaveTextContent("Couldn't load agents");
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    expect(screen.getByText("boom")).toBeInTheDocument();
  });

  it("explains a missing ws in plain words", () => {
    renderWithStore(<AgentsMain />, withError("ws_missing", "ws not found"));
    expect(screen.getByText("Install ws (make build in this repo) and put it on your PATH.")).toBeInTheDocument();
  });

  it("Retry dispatches a new load of the agents", async () => {
    const store = withError("failed", "boom");
    const spy = vi.spyOn(store, "dispatch");
    renderWithStore(<AgentsMain />, store);
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(spy).toHaveBeenCalled();
  });
});
