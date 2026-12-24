import { Alert, Button, LinearProgress } from "@mui/material";
import { useEffect, useId, useMemo, type JSX, type KeyboardEvent } from "react";
import type { PullRequest, ReportComment, ReportProfile, ReviewReport, ReviewRun } from "../../api";
import { ChipButton } from "../../ui/ChipButton";
import { Disclosure } from "../../ui/Disclosure";
import { DisabledReason } from "../../ui/DisabledReason";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { useAppDispatch, useAppSelector } from "../../store";
import { conversationClosed, fetchConversation } from "../conversation/conversationSlice";
import { sectionChosen, selected } from "../ui/uiSlice";
import { openCommentDialog, openFixDialog } from "./actionsSlice";
import { FindingRow } from "./FindingRow";
import {
  bandCount,
  decidedEarlier,
  filterActive,
  findingTitle,
  groupFindings,
  keyAction,
  noFilter,
  pendingDecision,
  profilesIn,
  severityText,
  tally,
  tallyParts,
  verdictLabels,
  visibleFindings,
  type Finding,
  type ReportFilter,
} from "./report";
import {
  decideFindings,
  defaultTriage,
  fetchReport,
  filterChanged,
  findingFocused,
  findingToggled,
  noteDrafted,
  openFullReport,
  optionalToggled,
  reportKey,
  selectionCleared,
  selectionToggled,
} from "./reportsSlice";
import { useEnvironmentBlock } from "./remote";
import { startReview } from "./reviewsSlice";
import { clock } from "../environments/environments";
import styles from "./Report.module.css";

const plural = (count: number, word: string): string => `${count} ${word}${count === 1 ? "" : "s"}`;

const RUNNING = "The review is still running";
const DECIDE_FIRST = "Decide at least one finding first";
const OFFLINE = "The environment is offline, so these actions are unavailable";

/** The review agent's last reply, quoted when a profile never submitted. */
const useLastReply = (sessionId: string | null, wanted: boolean): string | null => {
  const dispatch = useAppDispatch();
  const conversation = useAppSelector((s) => (sessionId === null ? undefined : s.conversations.bySession[sessionId]));
  useEffect(() => {
    if (sessionId === null || !wanted) {
      return undefined;
    }
    void dispatch(fetchConversation({ sessionId, workspaceId: null }));
    return () => {
      dispatch(conversationClosed(sessionId));
    };
  }, [dispatch, sessionId, wanted]);
  const reply = conversation?.items.findLast((item) => item.kind === "assistant");
  return reply !== undefined && "text" in reply ? reply.text.trim() : null;
};

interface TileProps {
  readonly profile: ReportProfile;
  readonly working: boolean;
  readonly on: boolean;
  readonly onClick: () => void;
}

const ProfileTile = ({ profile, working, on, onClick }: TileProps): JSX.Element => {
  const state = profile.missing ? (working ? "pending" : "missing") : "in";
  return (
    <ChipButton pressed={on} onClick={onClick}>
      <span className={styles.tile} data-state={state}>
        {state === "pending" && <span className={styles.pendingDot} aria-hidden="true" />}
        <b>{profile.name}</b>
        {profile.model !== "" && <span className={styles.modelChip}>{profile.model}</span>}
        {state === "in" && profile.verdict !== null && (
          <span className={styles.verdict} data-verdict={profile.verdict}>
            {verdictLabels[profile.verdict]}
          </span>
        )}
        <span className={styles.muted}>{state === "in" ? severityText(profile) : state === "pending" ? "not in yet" : "missing"}</span>
      </span>
    </ChipButton>
  );
};

/** What reviewers dropped or lowered between their first draft and their review; nothing when they changed nothing. */
const ChangedFindings = ({ id, profiles }: { readonly id: string; readonly profiles: readonly ReportProfile[] }): JSX.Element | null => {
  const lines = profiles.flatMap((p) => [
    ...(p.withdrawn ?? []).map((f) => ({
      key: `${p.name}/withdrawn/${f.id}`,
      text: `${p.name} withdrew ${f.id} (priority ${f.priority}): ${f.title}`,
    })),
    ...(p.lowered ?? []).map((f) => ({
      key: `${p.name}/lowered/${f.id}`,
      text: `${p.name} lowered ${f.id} from priority ${f.from} to ${f.to}`,
    })),
    ...(["withdrawn", "lowered"] as const).flatMap((kind) => {
      const omitted = p[`${kind}_omitted`] ?? 0;
      return omitted > 0 ? [{ key: `${p.name}/${kind}/omitted`, text: `${p.name}: ${omitted} more ${kind} findings left out` }] : [];
    }),
  ]);
  if (lines.length === 0) {
    return null;
  }
  // The findings changed, not the lines: a line can stand for many left out.
  const count = profiles.reduce(
    (n, p) => n + (p.withdrawn?.length ?? 0) + (p.lowered?.length ?? 0) + (p.withdrawn_omitted ?? 0) + (p.lowered_omitted ?? 0),
    0,
  );
  return (
    <Disclosure id={id} level="group" title="Changed after reading the history" count={count}>
      <ul className={styles.changed}>
        {lines.map((line) => (
          <li key={line.key}>{line.text}</li>
        ))}
      </ul>
    </Disclosure>
  );
};

interface FiltersProps {
  readonly report: ReviewReport;
  readonly filter: ReportFilter;
  readonly onChange: (change: Partial<ReportFilter>) => void;
}

/** Profile and category chips, Hide decided, and Show superseded as a toggle chip. */
const Filters = ({ report, filter, onChange }: FiltersProps): JSX.Element => {
  const profiles = [...new Set(report.comments.map((c) => c.profile))];
  const categories = [...new Set(report.comments.map((c) => c.category))].toSorted();
  return (
    <div className={styles.filters} role="toolbar" aria-label="Filters">
      <ChipButton pressed={filter.profile === null} onClick={() => onChange({ profile: null })}>
        All profiles
      </ChipButton>
      {profiles.map((p) => (
        <ChipButton key={p} pressed={filter.profile === p} onClick={() => onChange({ profile: filter.profile === p ? null : p })}>
          {p}
        </ChipButton>
      ))}
      <span className={styles.gap} />
      <ChipButton pressed={filter.category === null} onClick={() => onChange({ category: null })}>
        Any category
      </ChipButton>
      {categories.map((c) => (
        <ChipButton key={c} pressed={filter.category === c} onClick={() => onChange({ category: filter.category === c ? null : c })}>
          {c}
        </ChipButton>
      ))}
      <span className={styles.spacer} />
      <ChipButton pressed={filter.hideDecided} onClick={() => onChange({ hideDecided: !filter.hideDecided })}>
        Hide decided
      </ChipButton>
      {report.superseded.length > 0 && (
        <ChipButton pressed={filter.showSuperseded} onClick={() => onChange({ showSuperseded: !filter.showSuperseded })}>
          Show superseded
        </ChipButton>
      )}
    </div>
  );
};

export interface ReportViewProps {
  readonly pr: PullRequest;
  /** The review shown; the newest unless an older one was picked. */
  readonly review: ReviewRun;
  /** Whether its agent is still working. */
  readonly working: boolean;
}

/** The Findings tab: profiles, filters, findings by band, and the action bar (report.md). */
export const ReportView = ({ pr, review, working }: ReportViewProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const reasonId = useId();
  const environment = review.environment;
  const remote = environment !== "local";
  const reviewId = remote ? review.workspaceId : undefined;
  const block = useEnvironmentBlock(environment);
  const offline = block !== "";
  const key = reportKey(pr.repo, review.sha, environment);
  const entry = useAppSelector((s) => s.reports.byKey[key]);
  const triage = useAppSelector((s) => s.reports.triage[pr.key]) ?? defaultTriage;
  const deciding = useAppSelector((s) => s.reports.deciding);
  const older = pr.reviews.slice(pr.reviews.indexOf(review) + 1).filter((r) => r.recorded);
  const byKey = useAppSelector((s) => s.reports.byKey);
  const olderReports = older.map((r) => byKey[reportKey(pr.repo, r.sha, r.environment)]?.report ?? null);
  const report = entry?.report ?? null;

  useEffect(() => {
    for (const r of older) {
      void dispatch(fetchReport({ repo: pr.repo, ref: r.sha, refresh: false, environment: r.environment, reviewId: r.environment === "local" ? undefined : r.workspaceId }));
    }
  }, [dispatch, pr.repo, older.map((r) => `${r.environment}/${r.workspaceId}`).join(",")]);

  const missing = report?.profiles.filter((p) => p.missing) ?? [];
  const lastReply = useLastReply(review.sessionId, !working && missing.length > 0);
  const groups = useMemo(() => (report === null ? [] : groupFindings(report, triage.filter)), [report, triage.filter]);
  const order = visibleFindings(groups, triage.optionalOpen);
  const earlier = decidedEarlier(olderReports.filter((r) => r !== null));

  const retry = (): void =>
    void dispatch(fetchReport({ repo: pr.repo, ref: review.sha, refresh: true, environment, reviewId }));

  if (report === null) {
    if (entry?.error != null) {
      return (
        <div className={styles.stateBlock}>
          <ErrorState
            title="Couldn't load the report"
            detail={`${entry.error.code}: ${entry.error.message}`}
            onRetry={retry}
            retrying={entry.loading}
          >
            {entry.error.message}
          </ErrorState>
        </div>
      );
    }
    return (
      <div className={styles.stateBlock}>
        <ListSkeleton rows={4} lines={2} label="Loading the report" />
      </div>
    );
  }

  const openAgent = (id: string): void => {
    dispatch(sectionChosen("agents"));
    dispatch(selected(id));
  };
  const reviewAgain = (): void => void dispatch(startReview({ pr }));
  const setFilter = (change: Partial<ReportFilter>): void => void dispatch(filterChanged({ pr: pr.key, value: change }));
  const busy = (c: ReportComment): boolean => offline || deciding.includes(c.id);
  const noteOf = (c: ReportComment): string => triage.notes[c.id] ?? c.decision?.note ?? "";
  // The findings are kept on screen while a decision or a re-read is in flight: a thin strip says so.
  const refreshing = entry?.loading === true || report.comments.some((c) => deciding.includes(c.id));

  /** The findings a decision on `finding` applies to: the selection, when it's in it. */
  const targets = (finding: Finding): readonly ReportComment[] => {
    if (!triage.selected.includes(finding.comment.id)) {
      return [finding.comment];
    }
    return order
      .filter((f) => !f.readOnly && f.comment.decision?.done == null && triage.selected.includes(f.comment.id))
      .map((f) => f.comment);
  };
  const decide = (finding: Finding, decision: "comment" | "fix" | "skip" | "clear", suggestion?: number): void => {
    if (finding.readOnly || offline) {
      return;
    }
    const comments = suggestion === undefined ? targets(finding) : [finding.comment];
    void dispatch(
      decideFindings({
        repo: pr.repo,
        ref: review.sha,
        findings: comments.map((c) => ({ id: c.id, note: noteOf(c) })),
        decision,
        suggestion: suggestion ?? null,
        environment,
        reviewId,
      }),
    );
  };
  const saveNote = (comment: ReportComment, text: string): void => {
    if (offline) {
      return;
    }
    if (comment.decision === null) {
      dispatch(noteDrafted({ pr: pr.key, value: { id: comment.id, text } }));
      return;
    }
    void dispatch(
      decideFindings({
        repo: pr.repo,
        ref: review.sha,
        findings: [{ id: comment.id, note: text }],
        decision: comment.decision.decision,
        suggestion: comment.decision.suggestion,
        environment,
        reviewId,
      }),
    );
  };

  const onKeyDown = (event: KeyboardEvent): void => {
    if (event.target instanceof HTMLElement && event.target.closest("input, textarea, [role=menu]") !== null) {
      return;
    }
    if (event.metaKey || event.ctrlKey || event.altKey) {
      return;
    }
    if (event.key === "Escape" && triage.selected.length > 0) {
      dispatch(selectionCleared(pr.key));
      return;
    }
    const action = keyAction(event.key);
    if (action === null || order.length === 0) {
      return;
    }
    const at = Math.max(
      order.findIndex((f) => f.comment.id === triage.focused),
      0,
    );
    const focused = order[at];
    if (action.kind === "move") {
      event.preventDefault();
      const next = order[Math.min(Math.max(at + action.by, 0), order.length - 1)];
      if (next !== undefined) {
        dispatch(findingFocused({ pr: pr.key, value: next.comment.id }));
        // The row's header is its first button: the disclosure toggle.
        document.getElementById(`finding-${next.comment.id}`)?.querySelector<HTMLElement>("button")?.focus();
      }
      return;
    }
    if (focused === undefined) {
      return;
    }
    event.preventDefault();
    const current = focused.comment.decision;
    const actionable = !focused.readOnly && current?.done == null;
    switch (action.kind) {
      case "toggle":
        dispatch(findingToggled({ pr: pr.key, value: focused.comment.id }));
        return;
      case "decide":
        if (actionable) {
          decide(focused, action.decision);
        }
        return;
      case "clear":
        if (actionable && current !== null) {
          decide(focused, "clear");
        }
        return;
      case "suggest":
        if (actionable && triage.expanded.includes(focused.comment.id) && action.index < focused.comment.suggestions.length) {
          decide(focused, "fix", action.index);
        }
        return;
    }
  };

  const { submitted, total } = profilesIn(report);
  const finishedEmpty = !working && submitted === 0;
  const counts = tally(report, groups, triage.optionalOpen);
  const parts = tallyParts(counts);
  const toComment = counts.comment;
  const toFix = counts.fix;
  const subject = { prKey: pr.key, repo: pr.repo, ref: review.sha, environment, reviewId };
  const comment = (): void => void dispatch(openCommentDialog({ ...subject, number: pr.number }));
  const fix = (): void => {
    const findings = report.comments
      .filter((c) => pendingDecision(c) === "fix")
      .map((c) => ({ id: c.id, title: findingTitle(c.body) }));
    void dispatch(openFixDialog({ ...subject, review: review.workspaceId, findings }));
  };

  // Why Comment… and Fix… are unavailable, said once on the footer and described by both buttons.
  const commentReason = working ? RUNNING : offline ? OFFLINE : toComment === 0 ? (toFix === 0 ? DECIDE_FIRST : "Mark a finding Comment first") : null;
  const fixReason = working ? RUNNING : offline ? OFFLINE : toFix === 0 ? (toComment === 0 ? DECIDE_FIRST : "Mark a finding Fix first") : null;
  const shownReason = commentReason ?? fixReason;
  const describedBy = (reason: string | null): string | undefined => (reason !== null && reason === shownReason ? reasonId : undefined);

  const noFindings = report.comments.length === 0 && report.superseded.length === 0;
  // A band with no match still has a heading (`0 of 2`); when nothing matches at all, the bands go and the empty state stays.
  const filteredOut = report.comments.length > 0 && groups.every((g) => g.findings.length === 0) && filterActive(triage.filter);
  const bandsShown = filteredOut ? [] : groups;

  return (
    <div className={styles.root} data-dimmed={offline || undefined}>
      <div className={styles.scroll}>
        {offline && (
          <Alert severity="warning" className={styles.alert}>
            {block}
            {entry?.loadedAt !== undefined && <span className={styles.asOf}> · as of {clock(new Date(entry.loadedAt).toISOString(), Date.now())}</span>}
          </Alert>
        )}
        {working && total > 0 && (
          <Alert severity="info" className={styles.alert}>
            {submitted} of {plural(total, "profile")} {submitted === 1 ? "has" : "have"} submitted. Findings appear as each one
            does; you can start deciding now.
          </Alert>
        )}
        {finishedEmpty ? (
          <Alert
            severity="warning"
            className={styles.alert}
            action={
              <>
                <Button size="small" onClick={() => openAgent(review.workspaceId)}>
                  Open agent
                </Button>
                <Button size="small" onClick={reviewAgain}>
                  Review again
                </Button>
              </>
            }
          >
            The review agent finished without submitting a review.
          </Alert>
        ) : (
          !working &&
          missing.length > 0 && (
            <Alert severity="warning" className={styles.alert}>
              <b>{missing.map((p) => p.name).join(", ")}</b> never submitted: the review agent finished without{" "}
              {missing.length === 1 ? "it" : "them"}.{lastReply !== null && ` Its last message: "${lastReply}".`}{" "}
              <button type="button" className={styles.linkButton} onClick={reviewAgain}>
                Review again
              </button>{" "}
              or{" "}
              <button type="button" className={styles.linkButton} onClick={() => openAgent(review.workspaceId)}>
                Open agent
              </button>
              .
            </Alert>
          )
        )}
        {report.profiles.length > 0 && (
          <div className={styles.profiles} aria-label="Profiles">
            {report.profiles.map((p) => (
              <ProfileTile
                key={p.name}
                profile={p}
                working={working}
                on={triage.filter.profile === p.name}
                onClick={() => setFilter({ profile: triage.filter.profile === p.name ? null : p.name })}
              />
            ))}
          </div>
        )}
        <ChangedFindings key={key} id={`report-changed-${pr.key.replace(/[^A-Za-z0-9_-]/g, "-")}`} profiles={report.profiles} />
        {(report.comments.length > 0 || report.superseded.length > 0) && (
          <Filters report={report} filter={triage.filter} onChange={setFilter} />
        )}
        {!working && noFindings && (
          <EmptyState title="No findings">{`No findings from ${plural(submitted, "profile")}.`}</EmptyState>
        )}
        {filteredOut && (
          <EmptyState
            title="No findings match the filters"
            action={
              <Button size="small" onClick={() => setFilter(noFilter)}>
                Clear filters
              </Button>
            }
          />
        )}
        {refreshing && <LinearProgress className={styles.refresh} aria-label="Refreshing the report" />}
        <div className={styles.findings} aria-label="Findings" onKeyDown={onKeyDown}>
          {bandsShown.map((group) => {
            const collapsed = group.band.id === "optional" && !triage.optionalOpen;
            const heading = (
              <>
                <span className={styles.bandBar} data-band={group.band.id} />
                {group.band.title}
                <span className={styles.bandCount}>{bandCount(group, triage.filter)}</span>
              </>
            );
            const rows = group.findings.map((f) => (
              <FindingRow
                key={f.comment.id}
                finding={f}
                repo={pr.repo}
                gitRef={review.sha}
                expanded={triage.expanded.includes(f.comment.id)}
                focused={triage.focused === f.comment.id || (triage.focused === null && order[0] === f)}
                selected={triage.selected.includes(f.comment.id)}
                busy={busy(f.comment)}
                decidedAt={f.comment.decision === null ? earlier.get(f.comment.id) : undefined}
                draft={triage.notes[f.comment.id]}
                onToggle={() => dispatch(findingToggled({ pr: pr.key, value: f.comment.id }))}
                onFocus={() => {
                  if (triage.focused !== f.comment.id) {
                    dispatch(findingFocused({ pr: pr.key, value: f.comment.id }));
                  }
                }}
                onSelect={() => dispatch(selectionToggled({ pr: pr.key, value: f.comment.id }))}
                onDecide={(d, s) => decide(f, d, s)}
                onNote={(text) => saveNote(f.comment, text)}
                onOpenAgent={openAgent}
                environment={remote ? environment : undefined}
              />
            ));
            if (group.band.id !== "optional") {
              return (
                <section key={group.band.id} aria-label={group.band.title}>
                  <h3 className={styles.band}>{heading}</h3>
                  {rows}
                </section>
              );
            }
            return (
              <section key={group.band.id} aria-label={group.band.title}>
                <Disclosure
                  id={`report-optional-${pr.key.replace(/[^A-Za-z0-9_-]/g, "-")}`}
                  level="group"
                  open={!collapsed}
                  onOpenChange={() => dispatch(optionalToggled(pr.key))}
                  title={heading}
                >
                  {/* Collapsed rows are not mounted: a hidden note field would still match the screen's queries. */}
                  {collapsed ? null : rows}
                </Disclosure>
              </section>
            );
          })}
        </div>
      </div>
      <footer className={styles.actionBar} aria-label="Actions">
        {shownReason !== null && (
          <div className={styles.reasonSlot}>
            <DisabledReason id={reasonId}>{shownReason}</DisabledReason>
          </div>
        )}
        <span className={styles.tally} aria-label="Tally">
          {parts.map((part) => (
            <span key={part.key} data-kind={part.key}>
              <b>{part.count}</b> {part.label}
            </span>
          ))}
        </span>
        <span className={styles.spacer} />
        <Button
          size="small"
          disabled={offline}
          onClick={() => void dispatch(openFullReport({ repo: pr.repo, ref: review.sha, environment, reviewId }))}
        >
          Open full report
        </Button>
        {/* Disabled while the agent works, so nothing is acted on while findings still arrive. */}
        <Button
          size="small"
          variant="outlined"
          disabled={commentReason !== null}
          aria-describedby={describedBy(commentReason)}
          onClick={comment}
        >
          {toComment > 0 && !working ? `Comment on ${toComment}…` : "Comment…"}
        </Button>
        <Button
          size="small"
          variant="contained"
          disabled={fixReason !== null}
          aria-describedby={describedBy(fixReason)}
          onClick={fix}
        >
          {toFix > 0 && !working ? `Fix ${toFix}…` : "Fix…"}
        </Button>
      </footer>
    </div>
  );
};
