import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ConfirmDialog, type ConfirmDialogProps } from "./ConfirmDialog";

const renderDialog = (over: Partial<ConfirmDialogProps> = {}) => {
  const props: ConfirmDialogProps = {
    open: true,
    title: "Remove agent fix-login?",
    confirmLabel: "Remove",
    onConfirm: vi.fn(),
    onClose: vi.fn(),
    children: "The workspace is deleted. The branch stays.",
    ...over,
  };
  render(<ConfirmDialog {...props} />);
  return props;
};

describe("ConfirmDialog", () => {
  it("is a dialog named by its question", () => {
    renderDialog();
    expect(screen.getByRole("dialog", { name: "Remove agent fix-login?" })).toBeInTheDocument();
  });

  it("puts the initial focus on Cancel", async () => {
    renderDialog();
    await waitFor(() => expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus());
  });

  it("calls onClose when Cancel is chosen", async () => {
    const user = userEvent.setup();
    const props = renderDialog();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(props.onClose).toHaveBeenCalledTimes(1);
    expect(props.onConfirm).not.toHaveBeenCalled();
  });

  it("shows a spinner in the confirm button and disables both buttons while onConfirm runs", async () => {
    const user = userEvent.setup();
    let finish: () => void = () => undefined;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    const props = renderDialog({ onConfirm: () => pending });
    await user.click(screen.getByRole("button", { name: "Remove" }));

    const confirm = screen.getByRole("button", { name: "Remove" });
    expect(within(confirm).getByRole("progressbar")).toBeInTheDocument();
    expect(confirm).toBeDisabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();

    finish();
    await waitFor(() => expect(props.onClose).toHaveBeenCalledTimes(1));
  });

  it("ignores Esc while onConfirm runs", async () => {
    const user = userEvent.setup();
    let finish: () => void = () => undefined;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    const props = renderDialog({ onConfirm: () => pending });
    await user.click(screen.getByRole("button", { name: "Remove" }));
    // Both buttons are disabled, so focus has left the dialog: send Esc to the dialog itself, where MUI listens.
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(props.onClose).not.toHaveBeenCalled();

    finish();
    await waitFor(() => expect(props.onClose).toHaveBeenCalledTimes(1));
  });

  it("shows the error as an alert and re-enables the buttons when onConfirm rejects", async () => {
    const user = userEvent.setup();
    const props = renderDialog({ onConfirm: () => Promise.reject(new Error("The agent is still running")) });
    await user.click(screen.getByRole("button", { name: "Remove" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("The agent is still running");
    expect(screen.getByRole("button", { name: "Remove" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeEnabled();
    expect(props.onClose).not.toHaveBeenCalled();
  });

  it("calls onClose once onConfirm succeeds", async () => {
    const user = userEvent.setup();
    const props = renderDialog({ onConfirm: vi.fn().mockResolvedValue(undefined) });
    await user.click(screen.getByRole("button", { name: "Remove" }));
    await waitFor(() => expect(props.onClose).toHaveBeenCalledTimes(1));
    expect(props.onConfirm).toHaveBeenCalledTimes(1);
  });

  it("gives a danger confirm the error colour", () => {
    renderDialog({ tone: "danger" });
    expect(screen.getByRole("button", { name: "Remove" })).toHaveClass("MuiButton-colorError");
  });

  it("keeps the default confirm in the primary colour", () => {
    renderDialog({ tone: "default" });
    const confirm = screen.getByRole("button", { name: "Remove" });
    expect(confirm).toHaveClass("MuiButton-colorPrimary");
    expect(confirm).not.toHaveClass("MuiButton-colorError");
  });

  it("renders the extra choice above the buttons", () => {
    renderDialog({ extra: <label><input type="checkbox" /> Also remove the 3 agents it started</label> });
    expect(screen.getByRole("checkbox", { name: "Also remove the 3 agents it started" })).toBeInTheDocument();
  });
});
