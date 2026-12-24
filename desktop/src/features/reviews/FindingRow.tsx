import { Button, TextField } from "@mui/material";
import { useState, type JSX, type MouseEvent } from "react";
import { api, type DecisionKind, type FindingDecision, type FindingPrior, type ReportComment } from "../../api";
import { age } from "../../format";
import { Disclosure } from "../../ui/Disclosure";
import { Kbd } from "../../ui/Kbd";
import { SegmentedControl } from "../../ui/SegmentedControl";
import { Tag, type Tone } from "../../ui/Tag";
import { MarkdownText } from "../conversation/ConversationView";
import { anchorLabel, anchorUrl, bandOf, findingTitle, pendingDecision, type BandId, type Finding } from "./report";
import styles from "./Report.module.css";

const decisions: readonly { readonly value: DecisionKind; readonly label: string }[] = [
  { value: "comment", label: "Comment" },
  { value: "fix", label: "Fix" },
  { value: "skip", label: "Skip" },
];

const toneOf = (band: BandId): Tone => {
  switch (band) {
    case "must":
      return "danger";
    case "should":
      return "warning";
    case "worth":
      return "info";
    case "optional":
      return "neutral";
  }
};

export interface DecisionControlProps {
  readonly comment: ReportComment;
  readonly busy: boolean;
  readonly onDecide: (decision: DecisionKind | "clear") => void;
}

/** Comment · Fix · Skip; clicking the selected one again clears it. */
export const DecisionControl = ({ comment, busy, onDecide }: DecisionControlProps): JSX.Element => {
  const current = pendingDecision(comment);
  const options = decisions.map((option) => ({
    ...option,
    disabledReason: busy ? "Decisions are unavailable right now" : undefined,
  }));
  return (
    <div
      className={styles.decision}
      onClickCapture={(event) => {
        // A click on the pressed segment makes the group emit no change: that click is the clear.
        const button = (event.target as HTMLElement).closest("button");
        if (!busy && current !== null && button?.getAttribute("aria-pressed") === "true") {
          onDecide("clear");
        }
      }}
    >
      <SegmentedControl<DecisionKind | "none">
        label={`Decision for ${comment.id}`}
        value={current ?? "none"}
        options={options}
        onChange={(decision) => {
          if (decision !== "none") {
            onDecide(decision);
          }
        }}
      />
    </div>
  );
};

interface DoneProps {
  readonly comment: ReportComment;
  readonly onActAgain: () => void;
  readonly onOpenAgent: (id: string) => void;
}

/** What was done about a finding, with Act again to put its decision back. */
const Done = ({ comment, onActAgain, onOpenAgent }: DoneProps): JSX.Element | null => {
  const done = comment.decision?.done;
  if (done === undefined || done === null) {
    return null;
  }
  return (
    <span className={styles.done}>
      {done.commented !== undefined ? (
        <>
          ✓ Commented ·{" "}
          <a
            href={done.commented}
            onClick={(e) => {
              e.preventDefault();
              void api.openExternal(done.commented ?? "");
            }}
          >
            view on GitHub
          </a>
        </>
      ) : (
        <>
          ✓ Fix sent to{" "}
          <a
            href={`#${done.fix_sent ?? ""}`}
            onClick={(e) => {
              e.preventDefault();
              onOpenAgent(done.fix_sent ?? "");
            }}
          >
            {done.fix_sent}
          </a>
          {` · ${age(done.at)}`}
        </>
      )}
      <Button size="small" onClick={onActAgain}>
        Act again
      </Button>
    </span>
  );
};

/** The reviewer's code excerpt, numbered from the first anchor's line. */
const CodeExcerpt = ({ comment }: { readonly comment: ReportComment }): JSX.Element | null => {
  if (comment.code === null || comment.code === "") {
    return null;
  }
  const first = comment.anchors[0]?.line ?? 0;
  return (
    <pre className={styles.code} aria-label="Code">
      {comment.code.split("\n").map((line, i) => (
        <span key={i} className={styles.codeLine}>
          {first > 0 && <span className={styles.lineNo}>{first + i}</span>}
          {line}
          {"\n"}
        </span>
      ))}
    </pre>
  );
};

interface SuggestionsProps {
  readonly comment: ReportComment;
  readonly busy: boolean;
  readonly onChoose: (index: number) => void;
}

/** Suggestions as cards; choosing one decides Fix with it. */
const Suggestions = ({ comment, busy, onChoose }: SuggestionsProps): JSX.Element | null => {
  if (comment.suggestions.length === 0) {
    return null;
  }
  const chosen = pendingDecision(comment) === "fix" ? comment.decision?.suggestion ?? null : null;
  return (
    <div className={styles.suggestions} role="radiogroup" aria-label="Suggestions">
      {comment.suggestions.map((s, i) => (
        <label key={i} className={styles.suggestion} data-chosen={chosen === i || undefined}>
          <span className={styles.suggestionHead}>
            <input
              type="radio"
              name={`suggestion-${comment.id}`}
              checked={chosen === i}
              disabled={busy}
              onChange={() => onChoose(i)}
            />
            <span>{s.summary}</span>
          </span>
          <span className={styles.chips}>
            <span className={styles.smallChip}>effort: {s.effort}</span>
            <span className={styles.smallChip}>scope: {s.scope}</span>
          </span>
          <span className={styles.prosCons}>
            <span>
              {s.pros.map((p) => (
                <span key={p} className={styles.pro}>
                  {p}
                </span>
              ))}
            </span>
            <span>
              {s.cons.map((c) => (
                <span key={c} className={styles.con}>
                  {c}
                </span>
              ))}
            </span>
          </span>
          {s.code !== null && <pre className={styles.code}>{s.code}</pre>}
        </label>
      ))}
    </div>
  );
};

const decidedBy = (decision: FindingDecision): string => {
  if (decision.authority === "person") {
    return "a person";
  }
  return (decision.authority === "agent" && decision.by) || "unknown";
};

/** The earlier finding's decision beside the reviewer's reason. Both texts are untrusted, so neither is Markdown. */
const History = ({ prior }: { readonly prior: FindingPrior }): JSX.Element => {
  const decision = prior.decision ?? null;
  return (
    <dl className={styles.history}>
      <dt>Earlier decision</dt>
      <dd>
        {decision === null ? (
          "None recorded"
        ) : (
          <>
            {decisions.find((d) => d.value === decision.decision)?.label ?? decision.decision} by {decidedBy(decision)}
            {decision.note && <p className={styles.plainText}>{decision.note}</p>}
          </>
        )}
      </dd>
      <dt>Why now</dt>
      <dd className={styles.plainText}>{prior.why_now?.trim() || "No reason given"}</dd>
    </dl>
  );
};

interface NoteProps {
  readonly comment: ReportComment;
  readonly draft: string | undefined;
  readonly onSave: (text: string) => void;
}

/** A note for the fixer or the comment, collapsed until clicked. */
const Note = ({ comment, draft, onSave }: NoteProps): JSX.Element => {
  const saved = comment.decision?.note ?? "";
  const [text, setText] = useState(draft ?? saved);
  const [open, setOpen] = useState(text !== "");
  if (!open) {
    return (
      <Button size="small" className={styles.noteButton} onClick={() => setOpen(true)}>
        Add a note for the fixer or the comment
      </Button>
    );
  }
  return (
    <TextField
      size="small"
      multiline
      minRows={2}
      label="Note"
      placeholder="Add a note for the fixer or the comment"
      helperText={comment.decision === null ? "Saved with the decision you choose." : undefined}
      value={text}
      onChange={(e) => setText(e.target.value)}
      onBlur={() => {
        if (text.trim() !== (draft ?? saved).trim()) {
          onSave(text);
        }
      }}
    />
  );
};

export interface FindingRowProps {
  readonly finding: Finding;
  readonly repo: string;
  readonly gitRef: string;
  readonly expanded: boolean;
  readonly focused: boolean;
  readonly selected: boolean;
  readonly busy: boolean;
  /** The commit an older review decided this id at, while it's undecided here. */
  readonly decidedAt: string | undefined;
  readonly draft: string | undefined;
  readonly onToggle: () => void;
  readonly onFocus: () => void;
  readonly onSelect: () => void;
  readonly onDecide: (decision: DecisionKind | "clear", suggestion?: number) => void;
  readonly onNote: (text: string) => void;
  readonly onOpenAgent: (id: string) => void;
  /** The remote environment the report is from; absent for a local one. */
  readonly environment?: string;
}

/**
 * One finding: a disclosure row (priority, title, profile) with its anchor and decision beside it, and a body with the
 * anchors, code, suggestions, and note.
 */
export const FindingRow = ({
  finding,
  repo,
  gitRef,
  expanded,
  focused,
  selected,
  busy,
  decidedAt,
  draft,
  onToggle,
  onFocus,
  onSelect,
  onDecide,
  onNote,
  onOpenAgent,
  environment,
}: FindingRowProps): JSX.Element => {
  const { comment, readOnly } = finding;
  const [first, ...more] = comment.anchors;
  const open = (url: string) => (event: MouseEvent): void => {
    event.preventDefault();
    event.stopPropagation();
    void api.openExternal(url);
  };
  const done = comment.decision?.done != null;
  const prior = comment.prior ?? null;
  return (
    <div
      id={`finding-${comment.id}`}
      className={styles.finding}
      data-read-only={readOnly || undefined}
      data-labelled={prior !== null || undefined}
      data-selected={selected || undefined}
      data-focused={focused || undefined}
      onFocus={onFocus}
      onClickCapture={(event) => {
        // A modifier click selects the row; the header's toggle and the anchor are not reached. The trail keeps its own clicks.
        if ((event.metaKey || event.ctrlKey || event.shiftKey) && !(event.target as HTMLElement).closest("[data-trail]")) {
          event.preventDefault();
          event.stopPropagation();
          onSelect();
        }
      }}
    >
      <div className={styles.head}>
        <Disclosure
          id={`finding-${comment.id}`}
          level="row"
          open={expanded}
          onOpenChange={onToggle}
          title={
            <>
              <Tag tone={toneOf(bandOf(comment.priority))}>{comment.priority}</Tag>{" "}
              <span className={styles.title} data-open={expanded || undefined}>
                {findingTitle(comment.body)}
              </span>
            </>
          }
          meta={`${comment.profile} · ${comment.id}`}
        >
          {/* A collapsed body is not mounted, so its note field and suggestions don't match the screen's queries. */}
          {expanded ? (
            <div className={styles.findingBody}>
              <MarkdownText text={comment.body} />
              {comment.truncated === true && environment !== undefined && (
                <p className={styles.truncated}>This finding was cut to fit; open the full report on {environment}</p>
              )}
              {comment.anchors.length > 1 && (
                <ul className={styles.anchors} aria-label="Anchors">
                  {comment.anchors.map((a) => (
                    <li key={anchorLabel(a)}>
                      <a className={styles.anchor} href={anchorUrl(repo, gitRef, a)} onClick={open(anchorUrl(repo, gitRef, a))}>
                        {anchorLabel(a)}
                      </a>
                    </li>
                  ))}
                </ul>
              )}
              <CodeExcerpt comment={comment} />
              {prior !== null && <History prior={prior} />}
              {!readOnly && <Suggestions comment={comment} busy={busy || done} onChoose={(i) => onDecide("fix", i)} />}
              {!readOnly && !done && <Note comment={comment} draft={draft} onSave={onNote} />}
            </div>
          ) : null}
        </Disclosure>
      </div>
      <div className={styles.trail} data-trail>
        {first !== undefined && (
          <a className={styles.anchor} href={anchorUrl(repo, gitRef, first)} onClick={open(anchorUrl(repo, gitRef, first))}>
            {anchorLabel(first)}
            {more.length > 0 && <span className={styles.more}> +{more.length}</span>}
          </a>
        )}
        {prior !== null && (
          <span className={styles.priorLabel}>
            <Tag tone={prior.unjustified ? "warning" : "neutral"}>
              {prior.label}
              {prior.unjustified && " · no reason given"}
            </Tag>
          </span>
        )}
        {decidedAt !== undefined && <span className={styles.muted}>decided at {decidedAt}</span>}
        {readOnly ? (
          <span className={styles.muted}>read-only</span>
        ) : done ? (
          <Done
            comment={comment}
            onActAgain={() => comment.decision !== null && onDecide(comment.decision.decision, comment.decision.suggestion ?? undefined)}
            onOpenAgent={onOpenAgent}
          />
        ) : (
          <>
            <DecisionControl comment={comment} busy={busy} onDecide={(d) => onDecide(d)} />
            {focused && (
              <span className={styles.hints}>
                <Kbd keys="C" /> <Kbd keys="F" /> <Kbd keys="S" />
              </span>
            )}
          </>
        )}
      </div>
    </div>
  );
};
