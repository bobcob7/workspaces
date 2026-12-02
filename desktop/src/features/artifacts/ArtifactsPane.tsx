import { Button, MenuItem, TextField, useMediaQuery } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import type { AppError, Artifact, ArtifactContent, NewAnchor, Thread } from "../../api";
import { age } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { WIDE_QUERY } from "../../styles/breakpoints";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { ArtifactsIcon } from "../../ui/icons";
import { PaneHeader, type PaneAction } from "../../ui/PaneHeader";
import { Spinner } from "../../ui/Spinner";
import { SplitPane } from "../../ui/SplitPane";
import { noticeShown, narrowBack } from "../ui/uiSlice";
import { removeArtifact } from "./artifactsSlice";
import { CommentComposer } from "./CommentComposer";
import { CommentPopover } from "./CommentPopover";
import { decodeText } from "./content";
import { ImageViewer } from "./ImageViewer";
import { MarkdownViewer } from "./MarkdownViewer";
import { TextViewer } from "./TextViewer";
import { ThreadList } from "./ThreadList";
import { useArtifactDetail } from "./useArtifactDetail";
import { ConversationsSection } from "./ConversationsSection";
import styles from "./ArtifactsPane.module.css";

/** How long the Copy reference action says "Copied". */
const copiedMs = 2000;

const bylineOf = (artifact: Artifact): string => {
  const who = artifact.createdBy.kind === "person" ? "you" : (artifact.createdBy.workspace ?? "");
  return `added by ${who}, ${age(artifact.createdAt)}`;
};

const threadsText = (artifact: Artifact): string =>
  `${artifact.threads.open} open · ${artifact.threads.resolved} resolved · ${artifact.threads.detached} detached`;

/** The message a failed delete shows in its dialog. */
const deleteFailureText = (payload: unknown): string =>
  (payload as AppError | undefined)?.message ?? "Couldn't delete the artifact. Try again.";

/** A comment being written: anchored to a selection, or to the whole artifact when `anchor` is null. The popover opens beside `anchorEl`. */
interface Draft {
  readonly anchor: NewAnchor | null;
  readonly wholeBlock: boolean;
  readonly anchorEl: HTMLElement | null;
}

interface ArtifactBodyProps {
  readonly artifact: Artifact;
  readonly content: ArtifactContent;
  readonly shownRev: number;
  readonly threads: readonly Thread[];
  readonly onLatest: boolean;
  readonly activeThread: string | null;
  readonly onActivate: (thread: string) => void;
  readonly onChanged: () => void;
  readonly onGoToLatest: () => void;
  readonly draft: Draft | null;
  readonly setDraft: (draft: Draft | null) => void;
}

/** The viewer, the margin of threads and the comment popover for the shown revision. */
const ArtifactBody = ({
  artifact,
  content,
  shownRev,
  threads,
  onLatest,
  activeThread,
  onActivate,
  onChanged,
  onGoToLatest,
  draft,
  setDraft,
}: ArtifactBodyProps): JSX.Element => {
  const [showComments, setShowComments] = useState(false);
  const wide = useMediaQuery(WIDE_QUERY);
  const source = decodeText(content.dataBase64);
  const dismiss = (): void => setDraft(null);
  const popover = draft !== null && (
    <CommentPopover anchorEl={draft.anchorEl} onDismiss={dismiss}>
      <CommentComposer
        artifactId={artifact.id}
        anchor={draft.anchor}
        wholeBlock={draft.wholeBlock}
        onPosted={(thread) => {
          setDraft(null);
          onChanged();
          onActivate(thread);
        }}
        onDismiss={dismiss}
      />
    </CommentPopover>
  );
  const threadList = (
    <ThreadList
      artifactId={artifact.id}
      threads={threads}
      activeThread={activeThread}
      readOnly={!onLatest}
      onActivate={onActivate}
      onChanged={onChanged}
    />
  );

  const notice = !onLatest && (
    <p className={styles.notice} role="status">
      {`Viewing r${shownRev}, not the latest. Comments are read-only.`}
      <Button size="small" onClick={onGoToLatest}>
        Go to latest
      </Button>
    </p>
  );

  if (artifact.kind === "markdown") {
    const viewer = (
      <MarkdownViewer
        source={source}
        highlights={onLatest ? threads : []}
        threads={threads}
        revision={shownRev}
        onComment={onLatest ? (anchor, wholeBlock, anchorEl) => setDraft({ anchor, wholeBlock, anchorEl }) : null}
        activeThread={activeThread}
        onThreadClick={onActivate}
      />
    );
    const margin = <aside className={styles.margin}>{threadList}</aside>;
    return (
      <>
        {notice}
        {wide ? (
          <SplitPane
            id="artifactMarginWidth"
            orientation="vertical"
            defaultSize={300}
            min={240}
            max="50%"
            label="Resize comments"
            primarySide="end"
            primary={margin}
            secondary={viewer}
          />
        ) : (
          <>
            {viewer}
            <Button size="small" aria-expanded={showComments} onClick={() => setShowComments((shown) => !shown)}>
              {`Comments (${threads.length})`}
            </Button>
            {showComments && margin}
          </>
        )}
        {popover}
      </>
    );
  }

  return (
    <>
      {notice}
      {artifact.kind === "image" ? (
        <ImageViewer
          name={artifact.name}
          contentType={content.contentType}
          size={content.size}
          dataBase64={content.dataBase64}
          byline={bylineOf(artifact)}
        />
      ) : (
        <TextViewer text={source} />
      )}
      {threadList}
      {popover}
    </>
  );
};

interface ArtifactDetailProps {
  readonly id: string;
}

/** One artifact: its header, revision picker, viewer and threads. Remounted for each selection. */
const ArtifactDetail = ({ id }: ArtifactDetailProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const { artifact, content, comments, error, shownRev, chooseRev, reload, retry } = useArtifactDetail(id);
  const [confirming, setConfirming] = useState(false);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [copied, setCopied] = useState(false);
  const [active, setActive] = useState<{ readonly thread: string; readonly rev: number | null } | null>(null);
  const activeThread = active !== null && active.rev === shownRev ? active.thread : null;
  const setActiveThread = (thread: string): void => setActive({ thread, rev: shownRev });
  const onLatest = artifact !== null && shownRev === artifact.latest;

  // Another revision closes the comment being written on this one.
  useEffect(() => {
    setDraft(null);
  }, [shownRev]);

  useEffect(() => {
    if (!copied) {
      return undefined;
    }
    const timer = window.setTimeout(() => setCopied(false), copiedMs);
    return () => window.clearTimeout(timer);
  }, [copied]);

  const copyReference = async (): Promise<void> => {
    if (artifact === null || shownRev === null) {
      return;
    }
    const reference = `${artifact.reference}${onLatest ? "" : `/r${shownRev}`}`;
    try {
      await navigator.clipboard.writeText(reference);
      setCopied(true);
      dispatch(noticeShown({ severity: "info", message: `Copied ${reference}` }));
    } catch {
      dispatch(noticeShown({ severity: "error", message: "Couldn't copy the reference" }));
    }
  };

  // The whole-artifact comment opens beside the header button that asked for it, when the browser focused it.
  const commentOnWhole = (): void => {
    const focused = document.activeElement;
    const anchorEl = focused instanceof HTMLElement && focused !== document.body ? focused : null;
    setDraft({ anchor: null, wholeBlock: false, anchorEl });
  };

  // A failed delete throws, so the dialog stays open and shows the message inline.
  const remove = async (): Promise<void> => {
    const result = await dispatch(removeArtifact(id));
    if (!removeArtifact.fulfilled.match(result)) {
      throw new Error(deleteFailureText(result.payload));
    }
    dispatch(noticeShown({ severity: "success", message: `Deleted ${artifact?.name ?? "the artifact"}` }));
    dispatch(narrowBack());
  };

  const actions: PaneAction[] = [
    ...(onLatest ? [{ id: "comment", label: "Comment on the whole artifact", onSelect: commentOnWhole }] : []),
    { id: "copy", label: copied ? "Copied" : "Copy reference", onSelect: () => void copyReference() },
  ];

  return (
    <div className={styles.root}>
      {artifact !== null && (
        <PaneHeader
          title={artifact.title ?? artifact.name}
          status={threadsText(artifact)}
          tags={
            <div className={styles.tags}>
              {artifact.title !== null && <span className={styles.file}>{artifact.name}</span>}
              <TextField
                select
                size="small"
                label="Revision"
                className={styles.revision}
                value={shownRev ?? ""}
                onChange={(event) => chooseRev(Number(event.target.value))}
              >
                {artifact.revisions.map((revision) => (
                  <MenuItem key={revision.rev} value={revision.rev}>
                    {`r${revision.rev}${revision.rev === artifact.latest ? " (latest)" : ""}`}
                  </MenuItem>
                ))}
              </TextField>
            </div>
          }
          actions={actions}
          overflow={[{ divider: true }, { label: "Delete…", onSelect: () => setConfirming(true), danger: true }]}
        />
      )}
      {artifact !== null && <ConversationsSection rows={artifact.conversations ?? []} />}
      {error !== null && <ErrorState title="Couldn't load the artifact" detail={error.message} onRetry={retry} />}
      {error === null && (artifact === null || content === null) && (
        <Spinner label={artifact === null ? "Loading artifact" : `Loading r${shownRev ?? artifact.latest}`} />
      )}
      {artifact !== null && content !== null && comments !== null && shownRev !== null && (
        <ArtifactBody
          key={shownRev}
          artifact={artifact}
          content={content}
          shownRev={shownRev}
          threads={comments.threads}
          onLatest={onLatest}
          activeThread={activeThread}
          onActivate={setActiveThread}
          onChanged={reload}
          onGoToLatest={() => chooseRev(artifact.latest)}
          draft={draft}
          setDraft={setDraft}
        />
      )}
      <ConfirmDialog
        open={confirming}
        title={`Delete artifact ${artifact?.name ?? "this artifact"}?`}
        confirmLabel="Delete"
        tone="danger"
        onConfirm={remove}
        onClose={() => setConfirming(false)}
      >
        This removes the artifact with all its revisions and comments.
      </ConfirmDialog>
    </div>
  );
};

/** The Artifacts section's detail pane: the selected artifact's header, viewer and comment threads. */
export const ArtifactsPane = (): JSX.Element => {
  const selected = useAppSelector((s) => s.artifacts.selected);
  return (
    <section className={styles.pane} role="region" aria-label="Artifact">
      {selected === null ? (
        <EmptyState title="Select an artifact" icon={<ArtifactsIcon />} />
      ) : (
        <ArtifactDetail key={selected} id={selected} />
      )}
    </section>
  );
};
