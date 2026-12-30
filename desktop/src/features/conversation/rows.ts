import type { ConversationItem, MailMessage } from "../../api";

type Of<K extends ConversationItem["kind"]> = Extract<ConversationItem, { kind: K }>;

export type ToolResult = Of<"toolResult">;

/** What the conversation shows: messages, and each tool call with its result. */
export type Row =
  | { readonly kind: "message"; readonly item: Of<"user" | "assistant" | "thinking" | "notice" | "warning" | "message"> }
  | { readonly kind: "tool"; readonly use: Of<"toolUse">; readonly result: ToolResult | null }
  /** A message from the person the agent has not taken yet: queued, held or cancelled. */
  | { readonly kind: "pending"; readonly message: MailMessage };

/** The states of a message that is not an event yet, so the transcript has no row for it. */
const notYetEvent = new Set(["queued", "held", "cancelled"]);

/**
 * Pairs each tool call with its result, which the transcript records later.
 * A result whose call was dropped is left out. A message from the person
 * that is still queued, held or cancelled follows as a pending row, until
 * the transcript has the row of its own (matched by message id). A decision
 * never gets one, so it has no pending row either.
 */
export const toRows = (items: readonly ConversationItem[], mail: readonly MailMessage[] = []): readonly Row[] => {
  const results = new Map<string, ToolResult>();
  for (const item of items) {
    if (item.kind === "toolResult") {
      results.set(item.toolUseId, item);
    }
  }
  const rows: Row[] = [];
  for (const item of items) {
    if (item.kind === "toolResult" || item.kind === "turnEnd") {
      continue;
    }
    if (item.kind === "toolUse") {
      rows.push({ kind: "tool", use: item, result: results.get(item.toolUseId) ?? null });
      continue;
    }
    rows.push({ kind: "message", item });
  }
  const seen = new Set<string>();
  for (const item of items) {
    if (item.kind === "message") {
      seen.add(item.messageId);
    }
  }
  const pending = mail
    .filter((message) => message.from.kind === "person" && message.kind !== "decision" && notYetEvent.has(message.state) && !seen.has(message.id))
    .toSorted((a, b) => a.seq - b.seq);
  for (const message of pending) {
    rows.push({ kind: "pending", message });
  }
  return rows;
};

/** The states of an approval request that no longer waits for the person. */
const settled = new Set(["answered", "expired", "cancelled"]);

/**
 * The approval requests that still wait for a decision. A request keeps the state it was read with, so one is also
 * decided once its decision is there.
 */
export const pendingApprovals = (messages: readonly MailMessage[]): readonly MailMessage[] => {
  const decided = new Set(messages.filter((message) => message.kind === "decision").map((message) => message.replyTo));
  return messages.filter((message) => message.kind === "approval_request" && !settled.has(message.state) && !decided.has(message.id));
};

/** The questions and approval requests to the person that still wait for an answer. */
export const openForPerson = (messages: readonly MailMessage[]): number =>
  messages.filter(
    (message) => message.to.kind === "person" && (message.kind === "question" || message.kind === "approval_request") && !settled.has(message.state),
  ).length;
