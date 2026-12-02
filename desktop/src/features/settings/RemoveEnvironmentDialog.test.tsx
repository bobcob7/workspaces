import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, remoteEnvironment, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { RemoveEnvironmentDialog } from "./RemoveEnvironmentDialog";

describe("RemoveEnvironmentDialog", () => {
  it("offers Cancel, never Keep, and names the danger verb Remove", () => {
    renderWithStore(<RemoveEnvironmentDialog environment={remoteEnvironment()} onClose={() => undefined} />, testStore({ api: fakeApi() }));
    expect(screen.getByRole("button", { name: "Cancel" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Keep" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove" })).toHaveClass("MuiButton-colorError");
  });

  it("a pending environment is cancelled with Cancel enrollment", () => {
    renderWithStore(
      <RemoveEnvironmentDialog environment={remoteEnvironment({ state: "pending" })} onClose={() => undefined} />,
      testStore({ api: fakeApi() }),
    );
    expect(screen.getByRole("dialog", { name: /^Cancel / })).toHaveTextContent("The enrollment code");
    expect(screen.getByRole("button", { name: "Cancel enrollment" })).toBeInTheDocument();
  });

  it("keeps the dialog open with ws's message when the removal fails", async () => {
    const api = fakeApi({ environmentRemove: vi.fn(async () => Promise.reject({ code: "usage", message: "linux-server is in use" })) });
    renderWithStore(<RemoveEnvironmentDialog environment={remoteEnvironment()} onClose={() => undefined} />, testStore({ api }));
    await userEvent.click(screen.getByRole("button", { name: "Remove" }));
    expect(await screen.findByText("linux-server is in use")).toBeInTheDocument();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("a second click while removing issues one request", async () => {
    const api = fakeApi({ environmentRemove: vi.fn(() => new Promise<never>(() => undefined)) });
    renderWithStore(<RemoveEnvironmentDialog environment={remoteEnvironment()} onClose={() => undefined} />, testStore({ api }));
    await userEvent.dblClick(screen.getByRole("button", { name: "Remove" }));
    expect(screen.getByRole("button", { name: "Remove" })).toBeDisabled();
    expect(api.environmentRemove).toHaveBeenCalledTimes(1);
  });
});
