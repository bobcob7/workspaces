import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { lastNotice } from "../ui/uiSlice";
import { MessageComposer } from "./MessageComposer";

const sent = { id: "m-2", seq: 2, thread: "m-2", kind: "instruction", state: "queued", duplicate: false };

const setup = (mailSend = vi.fn(async () => sent), props: { environment?: string; disabled?: boolean } = {}) => {
  const store = testStore({ api: fakeApi({ mailSend }) });
  renderWithStore(<MessageComposer workspaceId="fix-login" {...props} />, store);
  return { store, mailSend, box: screen.getByRole("textbox", { name: "Message" }) };
};

describe("MessageComposer", () => {
  it("sends an instruction on Enter", async () => {
    const { mailSend, box } = setup();
    await userEvent.type(box, "go on{Enter}");
    await vi.waitFor(() => expect(mailSend).toHaveBeenCalledWith("fix-login", "local", "instruction", "go on", null));
  });

  it("sends to the entry's environment", async () => {
    const { mailSend, box } = setup(undefined, { environment: "win-rig" });
    await userEvent.type(box, "go{Enter}");
    await vi.waitFor(() => expect(mailSend).toHaveBeenCalledWith("fix-login", "win-rig", "instruction", "go", null));
  });

  it("keeps a new line on Shift+Enter instead of sending", async () => {
    const { mailSend, box } = setup();
    await userEvent.type(box, "a{Shift>}{Enter}{/Shift}b");
    expect(mailSend).not.toHaveBeenCalled();
    expect(box).toHaveValue("a\nb");
  });

  it("clears the box after a send", async () => {
    const { box } = setup();
    await userEvent.type(box, "go on{Enter}");
    await vi.waitFor(() => expect(box).toHaveValue(""));
  });

  it("sends nothing for a blank message", async () => {
    const { mailSend, box } = setup();
    await userEvent.type(box, "   {Enter}");
    expect(mailSend).not.toHaveBeenCalled();
  });

  it("sends the kind picked in the menu", async () => {
    const { mailSend, box } = setup();
    await userEvent.click(screen.getByRole("combobox", { name: "Kind" }));
    await userEvent.click(screen.getByRole("option", { name: "Question" }));
    await userEvent.type(box, "why?{Enter}");
    await vi.waitFor(() => expect(mailSend).toHaveBeenCalledWith("fix-login", "local", "question", "why?", null));
  });

  it("asks before sending a cancel and sends nothing until confirmed", async () => {
    const { mailSend, box } = setup();
    await userEvent.click(screen.getByRole("combobox", { name: "Kind" }));
    await userEvent.click(screen.getByRole("option", { name: "Cancel" }));
    await userEvent.type(box, "stop that{Enter}");
    const dialog = await screen.findByRole("dialog");
    expect(mailSend).not.toHaveBeenCalled();
    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel the work" }));
    await vi.waitFor(() => expect(mailSend).toHaveBeenCalledWith("fix-login", "local", "cancel", "stop that", null));
  });

  it("drops the cancel when the confirm is declined", async () => {
    const { mailSend, box } = setup();
    await userEvent.click(screen.getByRole("combobox", { name: "Kind" }));
    await userEvent.click(screen.getByRole("option", { name: "Cancel" }));
    await userEvent.type(box, "stop that{Enter}");
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Keep working" }));
    expect(mailSend).not.toHaveBeenCalled();
    expect(box).toHaveValue("stop that");
  });

  it("raises an error toast and keeps the text when the send fails", async () => {
    const mailSend = vi.fn(async () => {
      throw { code: "mailbox_full", message: "The mailbox is full" };
    });
    const { store, box } = setup(mailSend);
    await userEvent.type(box, "go on{Enter}");
    await vi.waitFor(() => expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "The mailbox is full" }));
    expect(box).toHaveValue("go on");
  });

  it("disables the box and the button when disabled", () => {
    setup(undefined, { disabled: true });
    expect(screen.getByRole("textbox", { name: "Message" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
  });
});
