import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api, type Artifact } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { hintLine } from "../artifacts/references";
import { lastNotice } from "../ui/uiSlice";
import { MessageComposer } from "./MessageComposer";

const sent = { id: "m-2", seq: 2, thread: "m-2", kind: "instruction", state: "queued", duplicate: false, warnings: [] as string[] };

const setup = (
  mailSend = vi.fn(async () => sent),
  props: { environment?: string; disabled?: boolean; citeWorkspaceId?: string | null } = {},
) => {
  const fake = fakeApi({ mailSend });
  const store = testStore({ api: fake });
  renderWithStore(<MessageComposer workspaceId="fix-login" {...props} />, store);
  return { store, mailSend, fake, box: screen.getByRole("textbox", { name: "Message" }) };
};

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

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

  it("appends the artifact hint to the sent text", async () => {
    const { mailSend, box } = setup();
    await userEvent.type(box, "see @artifact:art-1a2b3c4d{Enter}");
    await vi.waitFor(() => expect(mailSend).toHaveBeenCalled());
    const text = (mailSend.mock.calls[0] as unknown[])[3];
    expect(text).toBe(`see @artifact:art-1a2b3c4d\n\n${hintLine(["art-1a2b3c4d"])}`);
  });

  it("keeps text typed while a send is pending", async () => {
    let release: (value: typeof sent) => void = () => undefined;
    const mailSend = vi.fn(() => new Promise<typeof sent>((resolve) => (release = resolve)));
    const { box } = setup(mailSend);
    await userEvent.type(box, "go{Enter}");
    await vi.waitFor(() => expect(mailSend).toHaveBeenCalled());
    await userEvent.type(box, " more");
    release(sent);
    await vi.waitFor(() => expect(screen.getByRole("button", { name: "Send" })).toBeEnabled());
    expect(box).toHaveValue("go more");
  });

  it("adds a line on Enter on a phone instead of sending", async () => {
    vi.stubGlobal("matchMedia", (query: string) => ({
      matches: true,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    }));
    const { mailSend, box } = setup();
    await userEvent.type(box, "a{Enter}b");
    expect(mailSend).not.toHaveBeenCalled();
    expect(box).toHaveValue("a\nb");
  });

  it("sends nothing while an attachment upload is running", async () => {
    let finish: (value: Artifact) => void = () => undefined;
    const add = vi.spyOn(api, "artifactAdd").mockImplementation(() => new Promise<Artifact>((resolve) => (finish = resolve)));
    const { mailSend, box } = setup();
    await userEvent.type(box, "look");
    const picker = document.querySelector<HTMLInputElement>('input[type="file"]') as HTMLInputElement;
    await userEvent.upload(picker, new File(["png"], "shot.png", { type: "image/png" }));
    await screen.findByRole("status");
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled();
    await userEvent.type(box, "{Enter}");
    expect(mailSend).not.toHaveBeenCalled();
    await vi.waitFor(() => expect(add).toHaveBeenCalled());
    finish({ id: "art-00000009", reference: "@artifact:art-00000009", name: "shot.png" } as Artifact);
    await vi.waitFor(() => expect(screen.getByRole("button", { name: "Send" })).toBeEnabled());
  });

  describe("citations", () => {
    const text = "see @artifact:art-1a2b3c4d and @wiki:local/notes{Enter}";

    it("records the artifacts and wiki pages a sent message cites for the workspace", async () => {
      const { fake, box } = setup(undefined, { citeWorkspaceId: "fix-1" });
      await userEvent.type(box, text);
      await vi.waitFor(() => expect(fake.artifactCite).toHaveBeenCalledWith("fix-1", ["@artifact:art-1a2b3c4d"]));
      await vi.waitFor(() => expect(fake.wikiCite).toHaveBeenCalledWith("fix-1", ["@wiki:local/notes"]));
    });

    it("records nothing without a citing workspace", async () => {
      const { mailSend, fake, box } = setup();
      await userEvent.type(box, text);
      await vi.waitFor(() => expect(mailSend).toHaveBeenCalled());
      await vi.waitFor(() => expect(box).toHaveValue(""));
      expect(fake.artifactCite).not.toHaveBeenCalled();
      expect(fake.wikiCite).not.toHaveBeenCalled();
    });

    it("records nothing for a message without references", async () => {
      const { fake, box } = setup(undefined, { citeWorkspaceId: "fix-1" });
      await userEvent.type(box, "go on{Enter}");
      await vi.waitFor(() => expect(box).toHaveValue(""));
      expect(fake.artifactCite).not.toHaveBeenCalled();
      expect(fake.wikiCite).not.toHaveBeenCalled();
    });

    it("caps the wiki pages recorded at 100", async () => {
      const { fake, box } = setup(undefined, { citeWorkspaceId: "fix-1" });
      const refs = Array.from({ length: 105 }, (_, i) => `@wiki:local/p${i}`).join(" ");
      await userEvent.click(box);
      await userEvent.paste(refs);
      await userEvent.type(box, "{Enter}");
      await vi.waitFor(() => expect(fake.wikiCite).toHaveBeenCalled());
      const cited = (fake.wikiCite as ReturnType<typeof vi.fn>).mock.calls[0]?.[1] as string[];
      expect(cited).toHaveLength(100);
      expect(cited[99]).toBe("@wiki:local/p99");
    });
  });
});
