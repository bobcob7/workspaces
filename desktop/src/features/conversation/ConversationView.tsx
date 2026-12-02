import { Alert, Button, CircularProgress } from "@mui/material";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type JSX } from "react";
import Markdown, { defaultUrlTransform, type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, type Status } from "../../api";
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
import { toRows, type Row } from "./rows";
import styles from "./ConversationView.module.css";

export interface ConversationViewProps {
  readonly sessionId: string;
  /** The workspace of a `ws` runner's agent, whose transcript is read instead; null for Claude. */
  readonly workspaceId: string | null;
  readonly status: Status;
  readonly detail: string | null;
  readonly onShowTerminal: () => void;
  /** The workspace whose linked artifacts the strip lists; null shows no strip (ADR 0084). */
  readonly linkWorkspaceId?: string | null;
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
      <span key={id} className={styles.hintChip}>
        <ArtifactRef id={id} rev={null} raw={`@artifact:${id}`} />
      </span>
    ))}
  </div>
);

/** The wiki hint line `ws` appends to a prompt, shown as a row of the pages it names. */
const WikiHintRow = ({ refs }: { readonly refs: readonly string[] }): JSX.Element => (
  <div className={styles.hintRow}>
    <span>Wiki pages:</span>
    {refs.map((reference) => (
      <span key={reference} className={styles.hintChip}>
        <WikiRef reference={reference} />
      </span>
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

const RowView = ({ row }: { readonly row: Row }): JSX.Element | null => {
  if (row.kind === "tool") {
    return (
      <details className={`${styles.tool} ${toolState(row)}`}>
        <summary>
          <span className={styles.toolName}>{row.use.name}</span>
          <span className={styles.toolSummary}>{row.use.summary}</span>
        </summary>
        <pre className={styles.toolInput}>{row.use.input}</pre>
        {row.result !== null && row.result.text !== "" && (
          <pre className={styles.toolOutput}>
            <LinkedText text={row.result.text} />
          </pre>
        )}
      </details>
    );
  }
  const { item } = row;
  switch (item.kind) {
    case "user":
      return (
        <div className={styles.user} aria-label="You">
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
        <details className={styles.thinking}>
          <summary>Thinking</summary>
          <MarkdownText text={item.text} />
        </details>
      );
    case "notice":
      return (
        <div className={styles.notice}>
          <LinkedText text={item.text} />
        </div>
      );
    case "warning":
      return <div className={styles.warning}>{item.text}</div>;
  }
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
  onShowTerminal,
  linkWorkspaceId = null,
}: ConversationViewProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const conversation = useAppSelector((s) => s.conversations.bySession[sessionId]);
  const rows = useMemo(() => toRows(conversation?.items ?? []), [conversation?.items]);
  const scroller = useRef<HTMLDivElement>(null);
  const following = useRef(true);
  const [behind, setBehind] = useState(false);
  useEffect(() => {
    const source = { sessionId, workspaceId };
    void dispatch(fetchConversation(source));
    const timer = window.setInterval(() => void dispatch(fetchConversation(source)), followInterval);
    return () => {
      window.clearInterval(timer);
      dispatch(conversationClosed(sessionId));
    };
  }, [dispatch, sessionId, workspaceId]);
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
  }, [rows.length, status]);
  const onScroll = (): void => {
    const element = scroller.current;
    if (element === null) {
      return;
    }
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
    element.scrollTo({ top: element.scrollHeight, behavior: "smooth" });
    setBehind(false);
  };
  if (conversation?.loaded !== true) {
    return (
      <div className={styles.center}>
        <CircularProgress size={20} aria-label="Loading conversation" />
      </div>
    );
  }
  return (
    <div className={styles.root}>
      {linkWorkspaceId !== null && <ConversationArtifacts workspaceId={linkWorkspaceId} />}
      {linkWorkspaceId !== null && <ConversationWiki workspaceId={linkWorkspaceId} />}
      <div ref={scroller} className={styles.scroller} onScroll={onScroll} role="log" aria-label="Conversation">
        <div className={styles.column}>
          {conversation.error !== null && (
            <Alert severity="warning" className={styles.waiting} action={<Button size="small" onClick={onShowTerminal}>Terminal</Button>}>
              {conversation.error.message}
            </Alert>
          )}
          {conversation.dropped > 0 && (
            <div className={styles.notice}>{conversation.dropped} earlier items aren't shown</div>
          )}
          {conversation.error === null && rows.length === 0 && (
            <div className={styles.notice}>Nothing in the conversation yet.</div>
          )}
          {rows.map((row) => (
            <RowView key={row.kind === "tool" ? row.use.id : row.item.id} row={row} />
          ))}
          {status === "working" && (
            <div className={styles.working}>
              <CircularProgress size={12} />
              <span>{detail ?? "Working"}</span>
            </div>
          )}
          {status === "needsInput" && (
            <Alert severity="info" className={styles.waiting} action={<Button size="small" onClick={onShowTerminal}>Terminal</Button>}>
              Waiting for you.<span className={styles.waitingMore}> A permission prompt or question shows only in the terminal.</span>
            </Alert>
          )}
        </div>
      </div>
      {behind && (
        <Button className={styles.jump} size="small" variant="contained" onClick={jumpToLatest}>
          Jump to latest
        </Button>
      )}
    </div>
  );
};
