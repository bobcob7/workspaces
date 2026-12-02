import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { JSX } from "react";
import { describe, expect, it, vi } from "vitest";
import { Row, useRowSaves } from "./Row";

describe("Row", () => {
  it("names its control with its label, so getByLabelText finds it", () => {
    render(
      <Row label="Check interval" errors={[]} controlId="interval">
        <input id="interval" />
      </Row>,
    );
    expect(screen.getByRole("textbox", { name: "Check interval" })).toBe(screen.getByRole("textbox"));
  });

  it("groups the control under its label", () => {
    render(
      <Row label="Check interval" errors={[]}>
        <button type="button">Pick</button>
      </Row>,
    );
    expect(screen.getByRole("group", { name: "Check interval" })).toContainElement(screen.getByRole("button", { name: "Pick" }));
  });

  it("shows the first error as an alert", () => {
    render(
      <Row label="At most" errors={[undefined, "at most 20", "other"]}>
        <span>control</span>
      </Row>,
    );
    expect(screen.getByRole("alert")).toHaveTextContent("at most 20");
  });
});

/** A row whose one control runs a save through useRowSaves. */
const Saver = ({ save }: { readonly save: () => Promise<void> }): JSX.Element => {
  const saves = useRowSaves();
  return (
    <Row label="At most" errors={[]} status={saves.status("max")}>
      <button type="button" onClick={() => void saves.run("max", save)}>
        Change
      </button>
    </Row>
  );
};

describe("useRowSaves", () => {
  it("shows Saved after a save that works", async () => {
    const save = vi.fn(async () => undefined);
    render(<Saver save={save} />);
    await userEvent.click(screen.getByRole("button", { name: "Change" }));
    expect(await screen.findByText("Saved")).toBeInTheDocument();
    expect(save).toHaveBeenCalledTimes(1);
  });

  it("shows Couldn't save with Retry after a failed save, and Retry runs the save again", async () => {
    const save = vi.fn().mockRejectedValueOnce(new Error("no")).mockResolvedValueOnce(undefined);
    render(<Saver save={save} />);
    await userEvent.click(screen.getByRole("button", { name: "Change" }));
    expect(await screen.findByText("Couldn't save.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(await screen.findByText("Saved")).toBeInTheDocument();
    expect(screen.queryByText("Couldn't save.")).not.toBeInTheDocument();
  });
});
