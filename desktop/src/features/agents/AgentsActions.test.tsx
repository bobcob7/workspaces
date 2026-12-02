import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { fakeApi, remoteEnvironment, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { AgentsActions } from "./AgentsActions";

const storeWith = (items: ReturnType<typeof remoteEnvironment>[]): ReturnType<typeof testStore> =>
  testStore({
    state: { environments: { items, loadedAt: Date.now(), error: null, latestRequestId: null, warnings: [], lastChoice: "local" } },
  });

describe("AgentsActions", () => {
  it("labels the restore action Restore stopped agents without environments", () => {
    renderWithStore(<AgentsActions />, testStore());
    expect(screen.getByRole("button", { name: "Restore stopped agents" })).toBeInTheDocument();
  });

  it("keeps the same restore label once an environment is enrolled", () => {
    renderWithStore(<AgentsActions />, storeWith([remoteEnvironment()]));
    expect(screen.getByRole("button", { name: "Restore stopped agents" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Restore stopped (this machine)" })).not.toBeInTheDocument();
  });

  it("the restore toast names the agents restored on this machine", async () => {
    const store = testStore({ api: fakeApi({ restoreAgents: vi.fn(async () => ["a", "b"]) }) });
    renderWithStore(<AgentsActions />, store);
    await userEvent.click(screen.getByRole("button", { name: "Restore stopped agents" }));
    await waitFor(() =>
      expect(store.getState().ui.toasts.map((toast) => toast.message)).toContain("Restored a, b on this machine"),
    );
  });

  it("the restore toast says when there is nothing stopped on this machine", async () => {
    const store = testStore({ api: fakeApi({ restoreAgents: vi.fn(async () => []) }) });
    renderWithStore(<AgentsActions />, store);
    await userEvent.click(screen.getByRole("button", { name: "Restore stopped agents" }));
    await waitFor(() =>
      expect(store.getState().ui.toasts.map((toast) => toast.message)).toContain(
        "No stopped agents to restore on this machine",
      ),
    );
  });

  it("offers New shell… as an outlined button and New agent… as the contained primary", () => {
    renderWithStore(<AgentsActions />, testStore());
    expect(screen.getByRole("button", { name: "New shell…" })).toHaveClass("MuiButton-outlined");
    expect(screen.getByRole("button", { name: "New agent…" })).toHaveClass("MuiButton-contained");
  });

  it("shows no refreshing spinner while the list reloads in the background", () => {
    const store = testStore({ state: { agents: { ...testStore().getState().agents, loading: true } } });
    renderWithStore(<AgentsActions />, store);
    expect(screen.queryByRole("progressbar")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Refreshing")).not.toBeInTheDocument();
  });

  describe("on a phone", () => {
    const original = window.matchMedia;
    const onPhone = (): void => {
      window.matchMedia = ((query: string) => ({
        matches: true,
        media: query,
        onchange: null,
        addEventListener: () => undefined,
        removeEventListener: () => undefined,
        addListener: () => undefined,
        removeListener: () => undefined,
        dispatchEvent: () => false,
      })) as typeof window.matchMedia;
    };
    afterEach(() => {
      window.matchMedia = original;
    });

    it("keeps New agent… in the header and moves the other two actions into ⋯", async () => {
      onPhone();
      renderWithStore(<AgentsActions />, storeWith([]));
      expect(screen.getByRole("button", { name: "New agent…" })).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Restore stopped agents" })).not.toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "New shell…" })).not.toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      expect(screen.getByRole("menuitem", { name: "Restore stopped agents" })).toBeInTheDocument();
      expect(screen.getByRole("menuitem", { name: "New shell…" })).toBeInTheDocument();
    });

    it("opens the New shell dialog from the ⋯ menu", async () => {
      onPhone();
      const store = storeWith([]);
      renderWithStore(<AgentsActions />, store);
      await userEvent.click(screen.getByRole("button", { name: "More actions" }));
      await userEvent.click(screen.getByRole("menuitem", { name: "New shell…" }));
      expect(store.getState().ui.dialog).toBe("shell");
    });
  });
});
