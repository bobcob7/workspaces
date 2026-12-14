import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Api, AskStarted } from "../../api";
import { fakeApi, fakeHost, pullRequest, reviewsView, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { attachKey } from "../terminals/terminalsSlice";
import { AskDialog } from "./AskDialog";
import { sectionChosen } from "../ui/uiSlice";
import { askDialogOpened, askMarked, askStartSucceeded } from "./askSlice";
import { askAboutPr, fetchReviews } from "./reviewsSlice";

const started: AskStarted = { id: "ask-buff-bear-42-3f2a9c1-0a1b2c3d", session: "5f6e7d8c", path: "/w/a", already: false };
const about = "bobcob7/buff-bear#42";

type Store = ReturnType<typeof testStore>;

const openDialog = (store: Store, t0: number): void => {
  store.dispatch(askDialogOpened({ prKey: pullRequest().key, about, t0 }));
};

const deferredStart = (): { api: Api; resolve: (value: AskStarted) => void } => {
  let resolve: (value: AskStarted) => void = () => undefined;
  const api = fakeApi({ reviewsAsk: vi.fn(() => new Promise<AskStarted>((done) => (resolve = done))) });
  return { api, resolve: (value) => resolve(value) };
};

afterEach(() => {
  vi.useRealTimers();
});

describe("AskDialog", () => {
  it("holds a question while starting and types it once Claude is ready", async () => {
    const { api, resolve } = deferredStart();
    const host = fakeHost();
    const store = testStore({ api, terminals: host });
    renderWithStore(<AskDialog />, store);
    act(() => {
      void store.dispatch(askAboutPr(pullRequest()));
    });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Your question"), "what changed?");
    await userEvent.click(screen.getByRole("button", { name: "Send when ready" }));
    expect(screen.getByText("Claude is starting; your question is sent as soon as it's ready.")).toBeInTheDocument();
    expect(host.send).not.toHaveBeenCalled();
    resolve(started);
    await waitFor(() => expect(host.send).toHaveBeenCalledWith(attachKey("5f6e7d8c"), "what changed?"), { timeout: 5000 });
    expect(store.getState().ui.section).toBe("agents");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  });

  it("shows the start failure with a working Try again", async () => {
    const api = fakeApi({
      reviewsAsk: vi
        .fn()
        .mockRejectedValueOnce({ code: "ws_timeout", message: "ws did not answer in 30 s" })
        .mockResolvedValueOnce(started),
    });
    const store = testStore({ api });
    const view = reviewsView({ prs: [pullRequest()] });
    store.dispatch(fetchReviews.fulfilled(view, "req"));
    renderWithStore(<AskDialog />, store);
    await act(async () => {
      await store.dispatch(askAboutPr(pullRequest()));
    });
    expect(screen.getByText("ws did not answer in 30 s")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(store.getState().ask.dialog?.phase).toBe("ready"));
    expect(api.reviewsAsk).toHaveBeenCalledTimes(2);
  });

  it("lists the known timing marks as +N ms from t0", () => {
    const store = testStore();
    openDialog(store, 1000);
    store.dispatch(askMarked({ mark: "dialog_painted", at: 1005 }));
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    expect(within(screen.getByText("t0").closest("li") as HTMLElement).getByText("+0 ms")).toBeInTheDocument();
    expect(within(screen.getByText("dialog_painted").closest("li") as HTMLElement).getByText("+5 ms")).toBeInTheDocument();
    expect(within(screen.getByText("ipc_returned").closest("li") as HTMLElement).getByText("+40 ms")).toBeInTheDocument();
  });

  it("marks dialog_painted once the dialog has been drawn", async () => {
    const store = testStore();
    openDialog(store, 1000);
    renderWithStore(<AskDialog />, store);
    await waitFor(() => expect(store.getState().ask.dialog?.marks.dialog_painted).toBeTypeOf("number"));
  });

  it("counts elapsed seconds while Claude starts", () => {
    vi.useFakeTimers();
    const store = testStore();
    openDialog(store, Date.now());
    renderWithStore(<AskDialog />, store);
    expect(screen.getByText("0 s")).toBeInTheDocument();
    act(() => {
      vi.advanceTimersByTime(3000);
    });
    expect(screen.getByText("3 s")).toBeInTheDocument();
  });

  it("opens the conversation in Agents once ready", async () => {
    const store = testStore();
    store.dispatch(sectionChosen("reviews"));
    openDialog(store, 1000);
    store.dispatch(askStartSucceeded({ started, at: 1040 }));
    renderWithStore(<AskDialog />, store);
    await userEvent.click(screen.getByRole("button", { name: "Open conversation" }));
    expect(store.getState().ui.section).toBe("agents");
    expect(store.getState().ui.selectedKey).toBe(started.id);
    expect(store.getState().ask.dialog).toBeNull();
  });
});
