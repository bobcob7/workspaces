import { describe, expect, it } from "vitest";
import type { ConversationItem } from "../../api";
import type { MailMessage } from "../../api";
import { pendingApprovals, toRows } from "./rows";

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
  it("pairs a tool call with its later result", () => {
    const rows = toRows([use("t1"), { kind: "assistant", id: "a", at: null, text: "hi" }, result("t1")]);
    expect(rows.map((r) => (r.kind === "tool" ? `tool:${r.result?.text ?? "none"}` : r.item.kind))).toEqual([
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
