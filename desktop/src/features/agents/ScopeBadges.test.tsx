import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { ScopeEnvironment } from "../../api";
import { ScopeBadges } from "./ScopeBadges";

const environments: readonly ScopeEnvironment[] = [
  { id: "local", name: "local", state: "online", current: true },
  { id: "env_7f3a", name: "linux-server", state: "online", current: false },
  { id: "env_b20d", name: "win-rig", state: "offline", current: false },
  { id: "env_old1", name: "old-box", state: "removed", current: false },
  { id: "env_unk1", name: "mac", state: "unknown", current: false },
];

const pick = (...names: readonly string[]): readonly ScopeEnvironment[] =>
  names.flatMap((name) => environments.filter((environment) => environment.name === name));

const renderScope = (scope: readonly ScopeEnvironment[]) => {
  render(<ScopeBadges scope={scope} />);
  return screen.getByRole("list", { name: "Environments it may start children on" });
};

describe("ScopeBadges", () => {
  it("labels an online environment by its name and the others with their state", () => {
    renderScope(environments);

    expect(screen.getByText("linux-server")).toBeInTheDocument();
    expect(screen.getByText("win-rig · offline")).toBeInTheDocument();
    expect(screen.getByText("old-box · removed")).toBeInTheDocument();
    expect(screen.getByText("mac · unknown")).toBeInTheDocument();
  });

  it("explains each state in a tooltip, not a title attribute", async () => {
    renderScope(environments);

    const badge = screen.getByText("win-rig · offline");
    expect(badge).not.toHaveAttribute("title");
    await userEvent.hover(badge);
    expect(await screen.findByRole("tooltip")).toHaveTextContent("win-rig is offline; a child can't start there now");
  });

  it("explains each removed, unknown and online state in words", async () => {
    renderScope(environments);

    await userEvent.hover(screen.getByText("old-box · removed"));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("old-box was removed with ws env rm; a child can't start there");
    await userEvent.unhover(screen.getByText("old-box · removed"));
    await userEvent.hover(screen.getByText("mac · unknown"));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("mac's state is unknown");
    await userEvent.unhover(screen.getByText("mac · unknown"));
    await userEvent.hover(screen.getByText("linux-server"));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("linux-server is online");
  });

  it("says the current environment is its own", async () => {
    renderScope(environments);

    await userEvent.hover(screen.getByText("local"));
    expect(await screen.findByRole("tooltip")).toHaveTextContent("local is online (its own environment)");
  });

  it("keeps the order it is given", () => {
    const list = renderScope(pick("win-rig", "local", "linux-server"));

    const labels = within(list)
      .getAllByRole("listitem")
      .map((item) => item.textContent);
    expect(labels).toEqual(["win-rig · offline", "local", "linux-server"]);
  });

  it("marks removed and offline differently and leaves online unmarked", () => {
    renderScope(environments);

    expect(screen.getByText("old-box · removed")).toHaveAttribute("data-state", "removed");
    expect(screen.getByText("win-rig · offline")).toHaveAttribute("data-state", "offline");
    expect(screen.getByText("linux-server")).not.toHaveAttribute("data-state");
  });

  it("styles each state: only offline and unknown warn, removed gets its own state, online is plain", () => {
    renderScope(environments);

    const badge = (label: string): HTMLElement => screen.getByText(label);
    expect(badge("linux-server").className).not.toMatch(/warn/);
    expect(badge("linux-server")).not.toHaveAttribute("data-state");
    expect(badge("win-rig · offline").className).toMatch(/warn/);
    expect(badge("win-rig · offline")).toHaveAttribute("data-state", "offline");
    expect(badge("mac · unknown").className).toMatch(/warn/);
    expect(badge("mac · unknown")).toHaveAttribute("data-state", "unknown");
    expect(badge("old-box · removed").className).not.toMatch(/warn/);
    expect(badge("old-box · removed")).toHaveAttribute("data-state", "removed");
  });
});
