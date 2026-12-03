import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { LoopMemory } from "../../api";
import { fakeApi, loop, loopMemoryEntry, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ToastHostContainer } from "../ui/ToastHostContainer";
import { MemoryCard } from "./MemoryCard";

const memory = (overrides: Partial<LoopMemory> = {}): LoopMemory => ({
  loop: "deps",
  entries: [loopMemoryEntry({ key: "seen", value: "#412 #415", rev: 3 })],
  bytes: 10,
  warnings: [],
  ...overrides,
});

const apiWith = (overrides: Parameters<typeof fakeApi>[0] = {}) => fakeApi({ loopsMemory: vi.fn(async () => memory()), ...overrides });

const save = "{Control>}{Enter}{/Control}";

describe("MemoryCard", () => {
  it("lists the remembered entries", async () => {
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api: apiWith() }));
    const table = await screen.findByRole("table", { name: "Memory" });
    expect(within(table).getByText("seen")).toBeInTheDocument();
    expect(within(table).getByText("#412 #415")).toBeInTheDocument();
  });

  it("adds a key in an inline row at the top of the table with rev 0", async () => {
    const api = apiWith({ loopsMemory: vi.fn(async () => memory({ entries: [] })) });
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Add memory…" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Key" }), "seen");
    await userEvent.type(screen.getByRole("textbox", { name: "Value" }), "x");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(api.loopsMemorySet).toHaveBeenCalledWith("deps", "seen", "x", 0, "local");
  });

  it("edits a value in place: Ctrl+Enter saves it with its rev", async () => {
    const api = apiWith();
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Edit seen" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Value seen" }), " #420");
    await userEvent.keyboard(save);
    expect(api.loopsMemorySet).toHaveBeenCalledWith("deps", "seen", "#412 #415 #420", 3, "local");
    await waitFor(() => expect(screen.queryByRole("textbox", { name: "Value seen" })).not.toBeInTheDocument());
  });

  it("Escape reverts an edit without saving it", async () => {
    const api = apiWith();
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Edit seen" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Value seen" }), " #420");
    await userEvent.keyboard("{Escape}");
    expect(api.loopsMemorySet).not.toHaveBeenCalled();
    expect(screen.queryByRole("textbox", { name: "Value seen" })).not.toBeInTheDocument();
    expect(screen.getByText("#412 #415")).toBeInTheDocument();
  });

  it("shows the size error and sends nothing for a value over 65,536 bytes", async () => {
    const api = apiWith();
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Edit seen" }));
    fireEvent.change(screen.getByRole("textbox", { name: "Value seen" }), { target: { value: "x".repeat(65_537) } });
    await userEvent.keyboard(save);
    expect(await screen.findByText("Too large: 65,537 / 65,536 bytes")).toBeInTheDocument();
    expect(api.loopsMemorySet).not.toHaveBeenCalled();
  });

  it("shows a conflict, and Reload clears it and reloads the entry's value and rev", async () => {
    let stored = memory();
    const api = apiWith({
      loopsMemory: vi.fn(async () => stored),
      loopsMemorySet: vi.fn(async () => {
        throw { code: "memory_conflict", message: "changed" };
      }),
    });
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Edit seen" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Value seen" }), " #420");
    await userEvent.keyboard(save);
    expect(await screen.findByText("A run changed seen since you opened it.")).toBeInTheDocument();
    const callsBefore = vi.mocked(api.loopsMemory).mock.calls.length;
    stored = memory({ entries: [loopMemoryEntry({ key: "seen", value: "#999", rev: 7 })] });
    await userEvent.click(screen.getByRole("button", { name: "Reload" }));
    await waitFor(() => expect(screen.queryByText("A run changed seen since you opened it.")).not.toBeInTheDocument());
    expect(api.loopsMemory).toHaveBeenCalledTimes(callsBefore + 1);
    expect(screen.getByRole("textbox", { name: "Value seen" })).toHaveValue("#999");
    await userEvent.type(screen.getByRole("textbox", { name: "Value seen" }), " #1");
    await userEvent.keyboard(save);
    expect(api.loopsMemorySet).toHaveBeenLastCalledWith("deps", "seen", "#999 #1", 7, "local");
  });

  it("does not show a stale conflict after the edit is escaped", async () => {
    const api = apiWith({
      loopsMemorySet: vi.fn(async () => {
        throw { code: "memory_conflict", message: "changed" };
      }),
    });
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Edit seen" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Value seen" }), " x");
    await userEvent.keyboard(save);
    expect(await screen.findByText("A run changed seen since you opened it.")).toBeInTheDocument();
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByText("A run changed seen since you opened it.")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Add memory…" }));
    expect(screen.getByRole("textbox", { name: "Key" })).toHaveValue("");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("deletes an entry at once and shows an Undo that puts its value back", async () => {
    const api = apiWith();
    renderWithStore(
      <>
        <MemoryCard loop={loop()} />
        <ToastHostContainer />
      </>,
      testStore({ api }),
    );
    await userEvent.click(await screen.findByRole("button", { name: "Delete seen" }));
    expect(api.loopsMemoryRemove).toHaveBeenCalledWith("deps", "seen", "local");
    expect((await screen.findAllByText("Deleted seen"))[0]).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Undo" }));
    expect(api.loopsMemorySet).toHaveBeenCalledWith("deps", "seen", "#412 #415", 0, "local");
  });

  it("gives a deleted secret no Undo, since its text is not known", async () => {
    const api = apiWith({ loopsMemory: vi.fn(async () => memory({ entries: [loopMemoryEntry({ key: "token", value: "key [redacted]", rev: 2 })] })) });
    renderWithStore(
      <>
        <MemoryCard loop={loop()} />
        <ToastHostContainer />
      </>,
      testStore({ api }),
    );
    await userEvent.click(await screen.findByRole("button", { name: "Delete token" }));
    expect((await screen.findAllByText("Deleted token"))[0]).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Undo" })).not.toBeInTheDocument();
  });

  it("clears the memory only from the confirm click, with confirmed", async () => {
    const api = apiWith();
    renderWithStore(<MemoryCard loop={loop({ environment: "linux-server" })} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Clear memory…" }));
    expect(screen.getByRole("dialog", { name: "Clear the memory of deps?" })).toBeInTheDocument();
    expect(api.loopsMemoryClear).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(api.loopsMemoryClear).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await userEvent.click(screen.getByRole("button", { name: "Clear memory…" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Clear memory" }));
    expect(api.loopsMemoryClear).toHaveBeenCalledWith("deps", true, "linux-server");
  });

  it("keeps the clear dialog open with the error when the clear fails", async () => {
    const api = apiWith({
      loopsMemoryClear: vi.fn(async () => {
        throw { code: "internal", message: "memory is locked" };
      }),
    });
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    await userEvent.click(await screen.findByRole("button", { name: "Clear memory…" }));
    await userEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Clear memory" }));
    expect(await within(screen.getByRole("dialog")).findByText("memory is locked")).toBeInTheDocument();
  });

  it("disables Save for a value over 65,536 bytes", async () => {
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api: apiWith({ loopsMemory: vi.fn(async () => memory({ entries: [] })) }) }));
    await userEvent.click(await screen.findByRole("button", { name: "Add memory…" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Key" }), "seen");
    fireEvent.change(screen.getByRole("textbox", { name: "Value" }), { target: { value: "x".repeat(65_537) } });
    expect(screen.getByText("65,537 / 65,536 bytes")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("rejects a key that starts with a digit and disables Save", async () => {
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api: apiWith({ loopsMemory: vi.fn(async () => memory({ entries: [] })) }) }));
    await userEvent.click(await screen.findByRole("button", { name: "Add memory…" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Key" }), "1x");
    expect(screen.getByText("Start with a letter or _, then letters, digits or _ (64 at most).")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  it("a redacted value is not shown and Edit replaces it with a new value", async () => {
    const api = apiWith({ loopsMemory: vi.fn(async () => memory({ entries: [loopMemoryEntry({ key: "token", value: "key [redacted]", rev: 2 })] })) });
    renderWithStore(<MemoryCard loop={loop({ environment: "linux-server" })} />, testStore({ api }));
    expect(await screen.findByText("This value holds a secret and is hidden; set a new value to replace it")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Edit token" }));
    const value = screen.getByRole("textbox", { name: "Value token" });
    expect(value).toHaveValue("");
    await userEvent.type(value, "fresh");
    await userEvent.keyboard(save);
    expect(api.loopsMemorySet).toHaveBeenCalledWith("deps", "token", "fresh", 2, "linux-server");
  });

  it("shows a load error with Retry and retries the fetch", async () => {
    const loopsMemory = vi
      .fn<() => Promise<LoopMemory>>()
      .mockRejectedValueOnce({ code: "internal", message: "memory unreadable" })
      .mockResolvedValueOnce(memory());
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api: fakeApi({ loopsMemory }) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Couldn't load memory.");
    expect(screen.getByRole("alert")).toHaveTextContent("memory unreadable");
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("table", { name: "Memory" })).toBeInTheDocument();
  });

  it("says nothing is remembered yet and offers Add memory…", async () => {
    const api = apiWith({ loopsMemory: vi.fn(async () => memory({ entries: [] })) });
    renderWithStore(<MemoryCard loop={loop()} />, testStore({ api }));
    expect(await screen.findByRole("heading", { name: "Nothing remembered yet" })).toBeInTheDocument();
    expect(screen.getByText("Runs write here with ws machine memory set.")).toBeInTheDocument();
    await userEvent.click(screen.getAllByRole("button", { name: "Add memory…" })[1]!);
    expect(screen.getByRole("textbox", { name: "Key" })).toBeInTheDocument();
  });
});
