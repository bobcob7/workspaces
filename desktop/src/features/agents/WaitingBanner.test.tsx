import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { FeedItem } from "../../api";
import { feedItem, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import type { InboxState } from "../inbox/inboxSlice";
import { WaitingBanner } from "./WaitingBanner";

const inboxWith = (items: readonly FeedItem[]): InboxState => ({
  items,
  status: "ready",
  selected: null,
  drafts: {},
  loaded: true,
  loading: false,
  refreshQueued: false,
  error: null,
  whole: {},
});

const question = (overrides: Partial<FeedItem>): FeedItem => feedItem({ workspace: "fix-login", ...overrides });

const older = question({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA1", title: "Run the tests?", createdAt: "2026-10-18T08:00:00Z" });
const middle = question({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA2", title: "Merge now?", createdAt: "2026-10-18T08:30:00Z" });
const newest = question({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA3", title: "Delete the branch?", createdAt: "2026-10-18T09:00:00Z" });

describe("WaitingBanner", () => {
  it("shows the oldest open question on the workspace, with Answer", () => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([older]) } }));
    expect(screen.getByText("Waiting for answer")).toBeInTheDocument();
    expect(screen.getByText("Run the tests?")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Answer" })).toBeInTheDocument();
  });

  it("names the oldest of several open questions", () => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([newest, older]) } }));
    expect(screen.getByText("Waiting for answer (2)")).toBeInTheDocument();
    expect(screen.getByText("Run the tests?")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Answer" })).toBeInTheDocument();
  });

  it("counts several open questions", () => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([older, middle, newest]) } }));
    expect(screen.getByText("Waiting for answer (3)")).toBeInTheDocument();
  });

  it("opens the oldest question in the inbox when Answer is pressed", async () => {
    const store = testStore({ state: { inbox: inboxWith([newest, older, middle]) } });
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, store);
    await userEvent.click(screen.getByRole("button", { name: "Answer" }));
    expect(store.getState().inbox.selected).toBe(older.id);
    expect(store.getState().ui.section).toBe("inbox");
  });

  it("shows a hidden agent's question too, since quiet only hides popups", () => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([question({ quiet: true })]) } }));
    expect(screen.getByText("Waiting for answer")).toBeInTheDocument();
  });

  it("shows nothing for another workspace's question", () => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([question({ workspace: "other" })]) } }));
    expect(screen.queryByText("Waiting for answer")).not.toBeInTheDocument();
  });

  it("shows nothing once the question is closed", () => {
    const closed = question({ open: false, closed: "answered", closedAt: "2026-10-18T09:05:00Z" });
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([closed]) } }));
    expect(screen.queryByText("Waiting for answer")).not.toBeInTheDocument();
  });

  it.each(["message", "loop_blocked", "approval", "untrusted"] as const)("shows nothing for an open %s item", (type) => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([question({ type })]) } }));
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it.each([
    ["a closed", question({ type: "blocked_action", open: false, closed: "allowed" })],
    ["a dismissed", question({ type: "blocked_action", open: false, closed: "read" })],
    ["another workspace's", question({ type: "blocked_action", workspace: "other" })],
  ])("shows nothing for %s blocked action", (_name, shown) => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([shown]) } }));
    expect(screen.queryByText(/Claude Code blocked an action/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review" })).not.toBeInTheDocument();
  });

  it("answers the question, not an older message, and counts only questions", async () => {
    const note = question({ id: "m-01ARZ3NDEKTSV4RRFFQ69G5FA9", type: "message", title: "A note", createdAt: "2026-10-18T07:00:00Z" });
    const store = testStore({ state: { inbox: inboxWith([note, older]) } });
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, store);
    expect(screen.getByText("Waiting for answer")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Answer" }));
    expect(store.getState().inbox.selected).toBe(older.id);
  });

  it("names the hidden characters in the title", () => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([question({ title: "Merge \u202Eon\u200B?" })]) } }));
    expect(screen.getByText("Merge U+202EonU+200B?")).toBeInTheDocument();
  });

  it("says that an action was blocked, and Review opens the newest, the one that can be allowed", async () => {
    const first = question({ id: older.id, type: "blocked_action", createdAt: "2026-10-18T08:00:00Z" });
    const last = question({ id: newest.id, type: "blocked_action", createdAt: "2026-10-18T09:00:00Z" });
    const store = testStore({ state: { inbox: inboxWith([first, last, middle]) } });
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, store);
    expect(screen.getByText("Claude Code blocked an action (2)")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Answer" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Review" }));
    expect(store.getState().inbox.selected).toBe(newest.id);
  });

  it("says to check the session when the newest blocked action's approval may have reached Claude", () => {
    const blocked = { tool: "Bash", command: "ls", reason: "r", allow: false, allow_refused: "maybe_sent", delivery: "held", held_reason: "", question: "", answer: "" };
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([question({ type: "blocked_action", blocked })]) } }));
    expect(screen.getByText("A blocked action may have run, check the session")).toBeInTheDocument();
    expect(screen.queryByText(/Claude Code blocked an action/)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Review" })).toBeInTheDocument();
  });

  it("has no control to dismiss it", () => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([older]) } }));
    expect(screen.queryByRole("button", { name: /dismiss|close/i })).not.toBeInTheDocument();
  });

  it.each(["", "claude", "claude-headless", "ws"])("says the same for runner %j", (runner) => {
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([question({ runner })]) } }));
    expect(screen.getByText("Waiting for answer")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Answer" })).toBeInTheDocument();
  });

  it.each(["", "claude", "claude-headless", "ws"])("leaves out a question of an ended %j agent", (runner) => {
    const ended = { ...older, runner, agentEnded: true };
    renderWithStore(<WaitingBanner workspaceId="fix-login" />, testStore({ state: { inbox: inboxWith([ended, middle]) } }));
    expect(screen.getByText("Waiting for answer")).toBeInTheDocument();
    expect(screen.getByText("Merge now?")).toBeInTheDocument();
    expect(screen.queryByText("Run the tests?")).not.toBeInTheDocument();
  });
});
