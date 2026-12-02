import { Alert, Button, CircularProgress, MenuItem, TextField } from "@mui/material";
import { useState, type JSX } from "react";
import { api, type CommentPlan, type DraftComment, type ReviewEvent } from "../../api";
import { Drawer } from "../../ui/Drawer";
import { Kbd } from "../../ui/Kbd";
import { useShortcut } from "../../ui/shortcuts";
import { useAppDispatch, useAppSelector } from "../../store";
import { MarkdownText } from "../conversation/ConversationView";
import { commentDialogClosed, postReview } from "./actionsSlice";
import { ownerRepo, shortSha } from "./groups";
import styles from "./ActionDialogs.module.css";

/** Comment is the default; the others are never preselected (ADR 0041). */
const events: readonly { readonly value: ReviewEvent; readonly label: string }[] = [
  { value: "COMMENT", label: "Comment" },
  { value: "REQUEST_CHANGES", label: "Request changes" },
  { value: "APPROVE", label: "Approve" },
];

/** `line 58`, `lines 12–15`, or `file`. */
export const placeLabel = (comment: DraftComment): string => {
  if (comment.kind === "file" || comment.line === null) {
    return "file";
  }
  return comment.startLine === null ? `line ${comment.line}` : `lines ${comment.startLine}–${comment.line}`;
};

const plural = (count: number, word: string): string => `${count} ${word}${count === 1 ? "" : "s"}`;

/** `2 line comments · 0 file comments · 0 in summary`. */
export const commentCounts = (comments: readonly DraftComment[], inBody: number): string => {
  const lines = comments.filter((c) => c.kind === "line").length;
  return [plural(lines, "line comment"), plural(comments.length - lines, "file comment"), `${inBody} in summary`].join(" · ");
};

interface CardProps {
  readonly comment: DraftComment;
  readonly onChange: (body: string) => void;
}

const CommentCard = ({ comment, onChange }: CardProps): JSX.Element => {
  const [editing, setEditing] = useState(false);
  return (
    <section className={styles.card} aria-label={`Comment on ${comment.path}`}>
      <div className={styles.cardHead}>
        <span className={styles.path}>{comment.path}</span>
        <span className={styles.where}>{placeLabel(comment)}</span>
        <span className={styles.spacer} />
        <span className={styles.kind}>{comment.kind === "line" ? "line comment" : "file comment"}</span>
        <Button size="small" onClick={() => setEditing(!editing)}>
          {editing ? "Done" : "Edit"}
        </Button>
      </div>
      <div className={styles.cardBody}>
        {editing ? (
          <TextField
            fullWidth
            multiline
            minRows={3}
            value={comment.body}
            onChange={(e) => onChange(e.target.value)}
            slotProps={{ htmlInput: { "aria-label": `Text of the comment on ${comment.path}`, className: styles.mono } }}
          />
        ) : (
          <MarkdownText text={comment.body} />
        )}
      </div>
    </section>
  );
};

interface PreviewProps {
  readonly plan: CommentPlan;
  readonly title: string;
  /** "GitHub" or "Forgejo": names the link to the pull request. */
  readonly forge: string;
}

const Preview = ({ plan, title, forge }: PreviewProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const dialog = useAppSelector((s) => s.actions.comment);
  const [body, setBody] = useState(plan.body);
  const [event, setEvent] = useState<ReviewEvent>("COMMENT");
  const [comments, setComments] = useState(plan.comments);
  const posting = dialog?.posting ?? false;
  const error = dialog?.error ?? null;
  const pending = error?.code === "review_pending" ? (plan.pendingReview ?? plan.prUrl) : plan.pendingReview;
  const empty = body.trim() === "" && comments.length === 0;
  const canPost = !posting && !empty && pending === null;
  const post = (): void => {
    if (dialog === null) {
      return;
    }
    void dispatch(
      postReview({
        prKey: dialog.prKey,
        repo: dialog.repo,
        ref: dialog.ref,
        request: { number: plan.number, commitId: plan.commitId, body, event, comments, findings: plan.findings },
      }),
    );
  };
  // Mod+Enter posts, as the button does (A17); it does nothing while the button is disabled.
  useShortcut("Mod+Enter", () => {
    if (canPost) {
      post();
    }
  });
  return (
    <Drawer
      open
      title={title}
      width="wide"
      busy={posting}
      onClose={() => dispatch(commentDialogClosed())}
      footer={
        <>
          <span className={styles.counts}>{commentCounts(comments, plan.inBody)}</span>
          <Button onClick={() => dispatch(commentDialogClosed())} disabled={posting}>
            Cancel
          </Button>
          {pending === null && (
            <Button variant="contained" onClick={post} disabled={!canPost} loading={posting}>
              Post review
              <span className={styles.hint} aria-hidden="true">
                <Kbd keys="Mod+Enter" />
              </span>
            </Button>
          )}
        </>
      }
    >
      <div className={styles.content}>
        <p className={styles.lead}>
          One review, {plan.login === null ? "as you" : <>as <b>{plan.login}</b></>}, at <code className={styles.mono}>{shortSha(plan.commitId)}</code>
          {plan.outdated ? "" : " (the PR's current head)"}. Nothing is posted until you choose Post review.
        </p>
        {plan.outdated && (
          <Alert severity="warning">
            The pull request&apos;s head is now <code className={styles.mono}>{shortSha(plan.head)}</code>. These comments are
            pinned to <code className={styles.mono}>{shortSha(plan.commitId)}</code>, the commit that was reviewed, so GitHub
            may show them as outdated.
          </Alert>
        )}
        <div className={styles.row}>
          <TextField
            label="Review summary"
            className={styles.summary}
            multiline
            minRows={1}
            maxRows={8}
            value={body}
            onChange={(e) => setBody(e.target.value)}
          />
          <TextField select label="Verdict" className={styles.event} value={event} onChange={(e) => setEvent(e.target.value as ReviewEvent)}>
            {events.map((e) => (
              <MenuItem key={e.value} value={e.value}>
                {e.label}
              </MenuItem>
            ))}
          </TextField>
        </div>
        {comments.map((c, i) => (
          <CommentCard
            key={c.finding}
            comment={c}
            onChange={(text) => setComments(comments.map((other, j) => (j === i ? { ...other, body: text } : other)))}
          />
        ))}
        <Alert severity="info" icon={false}>
          @mentions in agent-written text are shown as code, so nobody is notified by a finding.
        </Alert>
        {pending !== null && (
          <Alert
            severity="warning"
            action={
              <Button color="inherit" size="small" onClick={() => void api.openExternal(pending)}>
                Open on {forge}
              </Button>
            }
          >
            You have an unsubmitted review on this pull request. Finish or discard it on GitHub first.
          </Alert>
        )}
        {error !== null && error.code !== "review_pending" && <Alert severity="error">{error.message}</Alert>}
      </div>
    </Drawer>
  );
};

/** Comment on N…: exactly what will be posted, editable, before anything is (report.md). */
export const CommentDialog = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const dialog = useAppSelector((s) => s.actions.comment);
  const pr = useAppSelector((s) => s.reviews.view?.prs.find((p) => p.key === dialog?.prKey));
  const title = pr === undefined ? "Post a review" : `Post a review on ${ownerRepo(pr.repo)}#${pr.number}`;
  const forge = pr?.forge === "forgejo" ? "Forgejo" : "GitHub";
  if (dialog?.plan) {
    return <Preview key={`${dialog.prKey}@${dialog.ref}`} plan={dialog.plan} title={title} forge={forge} />;
  }
  return (
    <Drawer
      open={dialog !== null}
      title={title}
      width="wide"
      busy={dialog?.posting === true}
      onClose={() => dispatch(commentDialogClosed())}
    >
      <div className={styles.loading}>
        {dialog?.error != null ? (
          <Alert severity="error">{dialog.error.message}</Alert>
        ) : (
          <CircularProgress size={20} aria-label="Reading the pull request" />
        )}
      </div>
    </Drawer>
  );
};
