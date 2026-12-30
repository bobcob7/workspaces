import { Button } from "@mui/material";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type JSX } from "react";
import Markdown, { defaultUrlTransform, type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, type MailMessage, type Status } from "../../api";
import { Banner } from "../../ui/Banner";
import { Disclosure } from "../../ui/Disclosure";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { Spinner } from "../../ui/Spinner";
import { useReducedMotion } from "../../styles/useReducedMotion";
import { useAppDispatch, useAppSelector } from "../../store";
import { ArtifactRef } from "../artifacts/ArtifactRef";
import { LinkedText } from "../artifacts/LinkedText";
import { artifactLinkMark, rehypeArtifactLinks } from "../artifacts/rehypeArtifactLinks";
import { parseArtifactHref, splitHint } from "../artifacts/references";
import { ConversationWiki } from "../wiki/ConversationWiki";
import { WikiRef } from "../wiki/WikiRef";
import { splitWikiHint } from "../wiki/wikiLinks";
import { ConversationArtifacts } from "./ConversationArtifacts";
import { conversationClosed, fetchConversation } from "./conversationSlice";
import { MessageComposer } from "../mail/MessageComposer";
import { fetchMail, isMailboxOffline, mailKey, replyMail, watchMail } from "../mail/mailSlice";
import { pendingApprovals, toRows, type Row } from "./rows";
import styles from "./ConversationView.module.css";

export interface ConversationViewProps {
  readonly sessionId: string;
  /** The workspace of a `ws` runner's agent, whose transcript is read instead; null for Claude. */
  readonly workspaceId: string | null;
  readonly status: Status;
  readonly detail: string | null;
  /** False for a daemon runner, which has no terminal to point to. */
  readonly terminal: boolean;
  readonly onShowTerminal: () => void;
  /** The workspace whose linked artifacts the strip lists; null shows no strip (ADR 0084). */
  readonly linkWorkspaceId?: string | null;
  /** The workspace of a headless or `ws` runner agent: its mail is read, and the message box shown. */
  readonly mailWorkspaceId?: string | null;
  /** The environment of that workspace; local when left out. */
  readonly mailEnvironment?: string;
}

/** How often the transcript is checked for new lines while it's shown. */
export const followInterval = 1000;

/** How close to the bottom, in pixels, still counts as following along. */
const stickDistance = 48;

/** Keeps the in-app links the artifact plugin makes; every other URL is react-markdown's default. */
export const conversationUrl = (url: string): string =>
  url.startsWith("ws-artifact:") ? (parseArtifactHref(url) === null ? "" : url) : defaultUrlTransform(url);

// Links open in the browser; navigating the app's own webview would replace
// it. A ws-artifact: link opens the artifact in the app, but only when the
// plugin made it: one written into the text is shown as plain text.
const markdownComponents: Components = {
  a: ({ href, children, node }) => {
    const target = href === undefined ? null : parseArtifactHref(href);
    if (target !== null && node?.properties[artifactLinkMark] !== undefined) {
      return <ArtifactRef id={target.id} rev={target.rev} raw={String(children)} />;
    }
    if (href?.startsWith("ws-artifact:") === true || href === "") {
      return <span>{children}</span>;
    }
    return (
      <a
        href={href}
        onClick={(event) => {
          event.preventDefault();
          if (href !== undefined) {
            void api.openExternal(href);
          }
        }}
      >
        {children}
      </a>
    );
  },
};

/** Markdown as the conversation shows it, with links opening in the browser and artifact references in the app. */
export const MarkdownText = ({ text }: { readonly text: string }): JSX.Element => (
  <div className={styles.markdown}>
    <Markdown
      remarkPlugins={[remarkGfm]}
      rehypePlugins={[rehypeArtifactLinks]}
      urlTransform={conversationUrl}
      components={markdownComponents}
    >
      {text}
    </Markdown>
  </div>
);

/** The hint line `ws` appends to a prompt, shown as a row of the artifacts it names. */
const HintRow = ({ ids }: { readonly ids: readonly string[] }): JSX.Element => (
  <div className={styles.hintRow}>
    <span>Artifacts:</span>
    {ids.map((id) => (
      <ArtifactRef key={id} id={id} rev={null} raw={`@artifact:${id}`} />
    ))}
  </div>
);

/** The wiki hint line `ws` appends to a prompt, shown as a row of the pages it names. */
const WikiHintRow = ({ refs }: { readonly refs: readonly string[] }): JSX.Element => (
  <div className={styles.hintRow}>
    <span>Wiki pages:</span>
    {refs.map((reference) => (
      <WikiRef key={reference} reference={reference} />
    ))}
  </div>
);

/** A user message: its text, references linked, and its hint lines as rows. */
const UserText = ({ text }: { readonly text: string }): JSX.Element => {
  const wikiHint = splitWikiHint(text);
  const { body, ids } = splitHint(wikiHint.body);
  return (
    <>
      <LinkedText text={body} />
      {ids !== null && <HintRow ids={ids} />}
      {wikiHint.refs !== null && <WikiHintRow refs={wikiHint.refs} />}
    </>
  );
};

const toolState = (row: Extract<Row, { kind: "tool" }>): string => {
  if (row.result === null) {
    return styles.toolRunning ?? "";
  }
  return (row.result.isError ? styles.toolError : styles.toolDone) ?? "";
};

const rowKey = (row: Row): string => (row.kind === "tool" ? row.use.id : row.kind === "pending" ? `pending-${row.message.id}` : row.item.id);

const RowView = ({ row }: { readonly row: Row }): JSX.Element | null => {
  if (row.kind === "pending") {
    const { message } = row;
    return (
      <div className={styles.messageOut} role="group" aria-label={`Pending message to ${message.to.workspace}`}>
        <span className={styles.messageHeader}>{`To ${message.to.workspace} · ${message.kind} · ${message.state}`}</span>
        <LinkedText text={message.subject === "" ? message.body : `${message.subject}\n\n${message.body}`} />
      </div>
    );
  }
  if (row.kind === "tool") {
    return (
      <div className={`${styles.tool} ${toolState(row)}`}>
        <Disclosure
          id={`tool-${row.use.id}`}
          level="row"
          title={
            <span className={styles.toolHeader}>
              <span className={styles.toolName}>{row.use.name}</span>
              <span className={styles.toolSummary}>{row.use.summary}</span>
            </span>
          }
        >
          <pre className={styles.toolInput}>{row.use.input}</pre>
          {row.result !== null && row.result.text !== "" && (
            <pre className={styles.toolOutput}>
              <LinkedText text={row.result.text} />
            </pre>
          )}
        </Disclosure>
      </div>
    );
  }
  const { item } = row;
  switch (item.kind) {
    case "user":
      return (
        <div className={styles.user} role="group" aria-label="You">
          <UserText text={item.text} />
        </div>
      );
    case "assistant":
      return (
        <div className={styles.assistant}>
          <MarkdownText text={item.text} />
        </div>
      );
    case "thinking":
      return (
        <div className={styles.thinking}>
          <Disclosure id={`thinking-${item.id}`} level="row" title="Thinking">
            <MarkdownText text={item.text} />
          </Disclosure>
        </div>
      );
    case "notice":
      return (
        <div className={styles.notice}>
          <LinkedText text={item.text} />
        </div>
      );
    case "warning":
      return <div className={styles.warning}>{item.text}</div>;
    case "message": {
      const incoming = item.direction === "in";
      return (
        <div className={incoming ? styles.messageIn : styles.messageOut} role="group" aria-label={`Message ${incoming ? "from" : "to"} ${item.from}`}>
          <span className={styles.messageHeader}>{`${incoming ? "From" : "To"} ${item.from} · ${item.messageKind}`}</span>
          <LinkedText text={item.text} />
        </div>
      );
    }
  }
};

interface ApprovalCardProps {
  readonly message: MailMessage;
  readonly workspaceId: string;
  readonly environment: string | undefined;
}

/** A pending tool approval, decided with Allow or Deny. */
const ApprovalCard = ({ message, workspaceId, environment }: ApprovalCardProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [deciding, setDeciding] = useState(false);
  const data = typeof message.data === "object" && message.data !== null ? (message.data as Record<string, unknown>) : {};
  const tool = typeof data.tool === "string" ? data.tool : message.subject;
  const input = typeof data.input === "string" ? data.input : "";
  // Allow runs the whole input, so it's offered only when all of it is shown.
  const truncated = data.input_truncated === true;
  const decide = async (allow: boolean): Promise<void> => {
    setDeciding(true);
    try {
      await dispatch(replyMail({ workspaceId, environment, id: message.id, text: "", allow }));
    } finally {
      setDeciding(false);
    }
  };
  return (
    <div className={styles.approval} role="group" aria-label="Approval requested">
      <strong>{tool}</strong>
      {input !== "" && <pre className={styles.approvalInput}>{input}</pre>}
      {truncated && <div className={styles.warning}>The input is too long to show whole, so it can't be allowed. The rest is cut.</div>}
      <div className={styles.approvalActions}>
        {!truncated && (
          <Button size="small" variant="contained" disabled={deciding} onClick={() => void decide(true)}>
            Allow
          </Button>
        )}
        <Button size="small" color="error" disabled={deciding} onClick={() => void decide(false)}>
          Deny
        </Button>
      </div>
    </div>
  );
};

/**
 * An agent's conversation, read from its transcript and followed as it
 * grows. It stays at the bottom while the reader is there, and stays put
 * when they've scrolled up.
 */
export const ConversationView = ({
  sessionId,
  workspaceId,
  status,
  detail,
  terminal,
  onShowTerminal,
  linkWorkspaceId = null,
  mailWorkspaceId = null,
  mailEnvironment,
}: ConversationViewProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const conversation = useAppSelector((s) => s.conversations.bySession[sessionId]);
  const name = useAppSelector((s) => s.agents.entries.find((entry) => entry.sessionId === sessionId)?.name);
  const reducedMotion = useReducedMotion();
  const offline = useAppSelector((s) => mailWorkspaceId !== null && isMailboxOffline(s.mail, mailKey(mailWorkspaceId, mailEnvironment)));
  const approvals = useAppSelector((s) =>
    mailWorkspaceId === null ? undefined : s.mail.byWorkspace[mailKey(mailWorkspaceId, mailEnvironment)]?.messages,
  );
  const pending = useMemo(() => pendingApprovals(approvals ?? []), [approvals]);
  const rows = useMemo(() => toRows(conversation?.items ?? [], approvals ?? []), [conversation?.items, approvals]);
  const scroller = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const height = useRef(0);
  const [behind, setBehind] = useState(false);
  const source = useMemo(() => ({ sessionId, workspaceId }), [sessionId, workspaceId]);
  useEffect(() => {
    const poll = (): void => {
      void dispatch(fetchConversation(source));
      if (mailWorkspaceId !== null) {
        void dispatch(fetchMail({ workspaceId: mailWorkspaceId, environment: mailEnvironment, openOnly: true }));
      }
    };
    poll();
    const timer = window.setInterval(poll, followInterval);
    return () => {
      window.clearInterval(timer);
      dispatch(conversationClosed(sessionId));
    };
  }, [dispatch, sessionId, source, mailWorkspaceId, mailEnvironment]);
  useEffect(() => {
    if (mailWorkspaceId === null) {
      return;
    }
    const watch = dispatch(watchMail({ workspaceId: mailWorkspaceId, environment: mailEnvironment }));
    return () => watch.abort();
  }, [dispatch, mailWorkspaceId, mailEnvironment]);
  useLayoutEffect(() => {
    const element = scroller.current;
    if (element === null) {
      return;
    }
    if (following.current) {
      element.scrollTop = element.scrollHeight;
      return;
    }
    setBehind(true);
  }, [rows.length, pending.length, status]);
  // The pane around the conversation settles after the first render (the details block above it, the split, a window
  // resize), so the bottom moves without a new row. While following, stay on the bottom through that too.
  const loaded = conversation?.loaded === true;
  useLayoutEffect(() => {
    const element = scroller.current;
    if (element === null || typeof ResizeObserver === "undefined") {
      return;
    }
    height.current = element.clientHeight;
    const observer = new ResizeObserver(() => {
      height.current = element.clientHeight;
      if (following.current) {
        element.scrollTop = element.scrollHeight;
      }
    });
    observer.observe(element);
    if (element.firstElementChild !== null) {
      observer.observe(element.firstElementChild);
    }
    return () => observer.disconnect();
  }, [loaded]);
  const onScroll = (): void => {
    const element = scroller.current;
    if (element === null) {
      return;
    }
    // A pane that changes height makes the browser move scrollTop and fire a scroll event the reader did not cause:
    // keep following (and the bottom) through it, so a resize is never read as scrolling up.
    if (height.current !== 0 && element.clientHeight !== height.current) {
      height.current = element.clientHeight;
      if (following.current) {
        element.scrollTop = element.scrollHeight;
      }
      return;
    }
    height.current = element.clientHeight;
    following.current = element.scrollHeight - element.scrollTop - element.clientHeight < stickDistance;
    if (following.current) {
      setBehind(false);
    }
  };
  const jumpToLatest = (): void => {
    const element = scroller.current;
    if (element === null) {
      return;
    }
    following.current = true;
    element.scrollTo({ top: element.scrollHeight, behavior: reducedMotion ? "auto" : "smooth" });
    setBehind(false);
  };
  if (conversation?.loaded !== true) {
    return (
      <div className={styles.center}>
        <Spinner label="Loading conversation" />
      </div>
    );
  }
  const failed = conversation.error !== null;
  const empty = !failed && rows.length === 0;
  const retry = (): void => {
    void dispatch(fetchConversation(source));
  };
  return (
    <div className={styles.root}>
      {linkWorkspaceId !== null && <ConversationArtifacts workspaceId={linkWorkspaceId} />}
      {linkWorkspaceId !== null && <ConversationWiki workspaceId={linkWorkspaceId} />}
      {offline && (
        <div className={styles.bannerRow}>
          <Banner severity="warning">The mailbox is offline: the ws daemon is not running, so messages can't be sent or received.</Banner>
        </div>
      )}
      {status === "needsInput" && (
        <div className={styles.bannerRow}>
          <Banner
            severity="warning"
            action={
              terminal ? (
                <Button size="small" onClick={onShowTerminal}>
                  Attach
                </Button>
              ) : undefined
            }
          >
            {`${name ?? "This agent"} needs input. `}
            {terminal && <span>A permission prompt or question shows only in the terminal.</span>}
          </Banner>
        </div>
      )}
      <div ref={scroller} className={styles.scroller} onScroll={onScroll} role="log" aria-label="Conversation">
        <div className={styles.column}>
          {failed && rows.length === 0 && (
            <ErrorState title="Couldn't load the conversation" detail={conversation.error?.message} onRetry={retry}>
              {terminal && (
                <>
                  The agent's own output is in the terminal.{" "}
                  <Button size="small" onClick={onShowTerminal}>
                    Terminal
                  </Button>
                </>
              )}
            </ErrorState>
          )}
          {failed && rows.length > 0 && (
            <Banner
              severity="warning"
              action={
                terminal ? (
                  <Button size="small" onClick={onShowTerminal}>
                    Terminal
                  </Button>
                ) : undefined
              }
            >
              {conversation.error?.message}
            </Banner>
          )}
          {conversation.dropped > 0 && (
            <div className={styles.notice}>{conversation.dropped} earlier items aren't shown</div>
          )}
          {empty && <EmptyState title="No messages yet" />}
          {rows.map((row) => (
            <RowView key={rowKey(row)} row={row} />
          ))}
          {mailWorkspaceId !== null &&
            pending.map((message) => (
              <ApprovalCard key={message.id} message={message} workspaceId={mailWorkspaceId} environment={mailEnvironment} />
            ))}
          {status === "working" && (
            <div className={styles.working}>
              <Spinner label="Working" size={16} delay={0} />
              <span>{detail ?? "Working"}</span>
            </div>
          )}
        </div>
      </div>
      {behind && (
        <Button className={styles.jump} size="small" variant="contained" onClick={jumpToLatest}>
          Jump to latest
        </Button>
      )}
      {mailWorkspaceId !== null && (
        <MessageComposer
          workspaceId={mailWorkspaceId}
          environment={mailEnvironment}
          citeWorkspaceId={linkWorkspaceId}
          disabled={offline}
          hint={offline ? "The mailbox is offline: start the ws daemon, then send your message." : undefined}
        />
      )}
    </div>
  );
};
