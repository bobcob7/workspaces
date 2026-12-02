import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { JSX } from "react";
import { describe, expect, it, vi } from "vitest";
import { Row, unwrapSave, useRowSaves } from "./Row";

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

  it("renders no label tied to nothing when it has no control id", () => {
    const { container } = render(
      <Row label="Hosts" errors={[]}>
        <button type="button">Edit</button>
      </Row>,
    );
    expect(container.querySelector("label")).toBeNull();
  });

  it("names a select by its label and focuses it on a click of the label", async () => {
    render(
      <Row label="Interval" errors={[]} controlId="interval" combobox>
        <div id="interval" role="combobox" tabIndex={0} aria-expanded="false" aria-labelledby="interval-label" />
      </Row>,
    );
    expect(screen.getByRole("combobox", { name: "Interval" })).toBeInTheDocument();
    await userEvent.click(screen.getByText("Interval"));
    expect(screen.getByRole("combobox")).toHaveFocus();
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

describe("unwrapSave", () => {
  it("does nothing for a settled thunk", () => {
    expect(() => unwrapSave({ type: "settings/save/fulfilled" })).not.toThrow();
  });

  it("throws ws's message from a rejected payload", () => {
    expect(() => unwrapSave({ type: "settings/save/rejected", payload: { code: "invalid", message: "bad value" } })).toThrow("bad value");
  });

  it("throws the SerializedError message when the thunk threw without rejectWithValue", () => {
    expect(() => unwrapSave({ type: "settings/save/rejected", error: { message: "network down" } })).toThrow("network down");
  });

  it("throws a string payload as its text and never [object Object]", () => {
    expect(() => unwrapSave({ type: "settings/save/rejected", payload: "disk full" })).toThrow("disk full");
    expect(() => unwrapSave({ type: "settings/save/rejected", payload: { message: {} } })).toThrow("Couldn't save.");
  });

  it("throws the fallback when there is nothing to read", () => {
    expect(() => unwrapSave({ type: "settings/save/rejected" })).toThrow("Couldn't save.");
  });
});
