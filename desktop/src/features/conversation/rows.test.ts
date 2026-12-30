import { describe, expect, it } from "vitest";
import type { ConversationItem } from "../../api";
import type { MailMessage } from "../../api";
import { pendingApprovals, toRows, type Row } from "./rows";

const use = (toolUseId: string): ConversationItem => ({
  kind: "toolUse",
  id: `use-${toolUseId}`,
  at: null,
  toolUseId,
  name: "Bash",
  summary: "ls",
  input: "ls",
});

const result = (toolUseId: string): ConversationItem => ({
  kind: "toolResult",
  id: `result-${toolUseId}`,
  at: null,
  toolUseId,
  text: "out",
  isError: false,
});

describe("toRows", () => {
  it("makes no row for a turn end", () => {
    expect(toRows([{ kind: "turnEnd", id: "t1", at: null }])).toEqual([]);
  });

  it("pairs a tool call with its later result", () => {
    const rows = toRows([use("t1"), { kind: "assistant", id: "a", at: null, text: "hi" }, result("t1")]);
    expect(rows.map((r) => (r.kind === "tool" ? `tool:${r.result?.text ?? "none"}` : r.kind === "pending" ? "pending" : r.item.kind))).toEqual([
      "tool:out",
      "assistant",
    ]);
  });

  it("leaves a call without a result running", () => {
    const [row] = toRows([use("t1")]);
    expect(row?.kind === "tool" && row.result).toBeNull();
  });

  it("leaves out a result whose call isn't kept", () => {
    expect(toRows([result("gone")])).toEqual([]);
  });
});

describe("toRows with messages", () => {
  it("keeps a message item as a message row, in order", () => {
    const item: ConversationItem = {
      kind: "message",
      id: "m",
      at: null,
      direction: "in",
      from: "parent plan-1",
      messageKind: "instruction",
      messageId: "m-1",
      text: "Do it",
    };
    const rows = toRows([{ kind: "user", id: "u", at: null, text: "hi" }, item]);
    expect(rows.map((r) => (r.kind === "message" ? r.item.kind : r.kind))).toEqual(["user", "message"]);
  });
});

const mail = (over: Partial<MailMessage>): MailMessage => ({
  id: "m-1",
  seq: 1,
  thread: "m-1",
  replyTo: null,
  kind: "approval_request",
  from: { kind: "agent", workspace: "w", environment: "" },
  to: { kind: "person", workspace: "", environment: "" },
  subject: "",
  body: "",
  data: null,
  options: [],
  decision: null,
  state: "delivered",
  createdAt: "2026-12-08T10:00:00Z",
  expiresAt: null,
  ...over,
});

describe("pendingApprovals", () => {
  it("keeps open approval requests only", () => {
    const list = [
      mail({ id: "a" }),
      mail({ id: "b", state: "answered" }),
      mail({ id: "c", kind: "question" }),
      mail({ id: "d", state: "expired" }),
      mail({ id: "e", kind: "approval_request", state: "read" }),
    ];
    expect(pendingApprovals(list).map((m) => m.id)).toEqual(["a", "e"]);
  });
});

describe("pendingApprovals between agents", () => {
  const child = { kind: "agent", workspace: "w", environment: "" };
  const parent = { kind: "agent", workspace: "p", environment: "" };

  it("drops a request once its decision arrives, as the watch doesn't send the request again", () => {
    const request = mail({ id: "a", from: child, to: parent });
    const decision = mail({ id: "d", seq: 2, kind: "decision", from: { ...parent, kind: "person", workspace: "" }, to: child, replyTo: "a" });
    expect(pendingApprovals([request]).map((m) => m.id)).toEqual(["a"]);
    expect(pendingApprovals([request, decision])).toEqual([]);
  });
});

describe("toRows with mail", () => {
  const person = { kind: "person", workspace: "", environment: "" };
  const agent = { kind: "agent", workspace: "w", environment: "" };
  const arrived = (id: string): ConversationItem => ({
    kind: "message",
    id: `row-${id}`,
    at: null,
    direction: "in",
    from: "person",
    messageKind: "instruction",
    messageId: id,
    text: "go",
  });
  const label = (r: Row): string => (r.kind === "pending" ? `pending:${r.message.id}` : r.kind === "tool" ? "tool" : r.item.kind);

  it("shows a queued, held or cancelled message from the person as a pending row", () => {
    const list = [
      mail({ id: "q", kind: "instruction", from: person, to: agent, state: "queued" }),
      mail({ id: "h", kind: "note", from: person, to: agent, state: "held" }),
      mail({ id: "c", kind: "instruction", from: person, to: agent, state: "cancelled" }),
    ];
    expect(toRows([], list).map(label)).toEqual(["pending:q", "pending:h", "pending:c"]);
  });

  it("replaces the pending row with the transcript row once the message is delivered", () => {
    const list = [mail({ id: "q", kind: "instruction", from: person, to: agent, state: "queued" })];
    expect(toRows([arrived("q")], list).map(label)).toEqual(["message"]);
  });

  it("shows no pending row for delivered, read or answered messages, or mail to the person", () => {
    const list = [
      mail({ id: "a", kind: "instruction", from: person, to: agent, state: "delivered" }),
      mail({ id: "b", kind: "instruction", from: person, to: agent, state: "read" }),
      mail({ id: "c", kind: "question", state: "queued" }),
    ];
    expect(toRows([], list)).toEqual([]);
  });

  it("orders pending rows by seq after the transcript rows", () => {
    const list = [
      mail({ id: "z", seq: 9, kind: "note", from: person, to: agent, state: "queued" }),
      mail({ id: "y", seq: 4, kind: "note", from: person, to: agent, state: "queued" }),
    ];
    expect(toRows([{ kind: "assistant", id: "a", at: null, text: "hi" }], list).map(label)).toEqual(["assistant", "pending:y", "pending:z"]);
  });
});
