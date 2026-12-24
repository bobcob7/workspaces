import { Alert, Button, Chip, CircularProgress, Tab, Tabs, useMediaQuery } from "@mui/material";
import { useEffect, useId, type JSX } from "react";
import { api, type AppError, type PullRequest, type ReviewRun } from "../../api";
import { age } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { Banner } from "../../ui/Banner";
import { Card } from "../../ui/Card";
import { ChatIcon } from "../../ui/icons";
import { Disclosure } from "../../ui/Disclosure";
import { DisabledReason } from "../../ui/DisabledReason";
import { MenuButton, type MenuItemSpec } from "../../ui/OverflowMenu";
import { PaneHeader, type PaneAction } from "../../ui/PaneHeader";
import { Tag } from "../../ui/Tag";
import { MarkdownText } from "../conversation/ConversationView";
import { noticeShown, sectionChosen, selected } from "../ui/uiSlice";
import { openOnForge } from "./actionsSlice";
import { commandPreview, isReviewing, ownerRepo, shortSha, stateLabels, watchedCount } from "./groups";
import { MergeBadge } from "./MergeBadge";
import { PrDot } from "./PrDot";
import { ReportView } from "./ReportView";
import { defaultTriage, fetchReport, reportKey, reviewViewed, tabChosen, type DetailTab } from "./reportsSlice";
import { useEnvironmentBlock } from "./remote";
import { ReviewCard } from "./ReviewCard";
import { addDialogOpened, askClicked, dismissPr, fetchAskPreflight, fetchPlan, openStartDialog, restorePr, startReview, watchedOpened } from "./reviewsSlice";
import styles from "./ReviewsPane.module.css";

const commands = /(brew install gh|gh auth login)/;
const commandsEverywhere = new RegExp(commands.source, "g");

/** `gh` missing or signed out: the plain sentence, with the command in a Details disclosure. */
export const GhAlert = ({ error }: { readonly error: AppError }): JSX.Element => {
  const found = error.message.match(commandsEverywhere) ?? [];
  const plain = error.message.replace(commandsEverywhere, "the command under Details");
  return (
    <Banner severity="warning">
      {plain}
      {found.length > 0 && (
        <Disclosure id="gh-setup" title="Details">
          {found.map((command, i) => (
            <code key={i} className={styles.ghCommand}>
              {command}
            </code>
          ))}
        </Disclosure>
      )}
    </Banner>
  );
};

const plural = (count: number, word: string): string => `${count} ${word}${count === 1 ? "" : "s"}`;

const quoteList = (subjects: readonly string[]): string => {
  const quoted = subjects.map((s) => `"${s}"`);
  if (quoted.length <= 1) {
    return quoted.join("");
  }
  return `${quoted.slice(0, -1).join(", ")} and ${quoted.at(-1) ?? ""}`;
};

const ReviewWillRun = ({ pr }: { readonly pr: PullRequest }): JSX.Element => {
  const dispatch = useAppDispatch();
  const plan = useAppSelector((s) => s.reviews.plans[pr.key]);
  useEffect(() => {
    void dispatch(fetchPlan(pr));
  }, [pr.key, pr.headRefOid, pr.environment]);
  return (
    <Card
      title="Review will run"
      actions={
        <Button size="small" onClick={() => void dispatch(openStartDialog(pr))}>
          Edit before starting
        </Button>
      }
    >
      <div className={styles.cardBody}>
        <pre className={styles.command}>{plan === undefined ? "…" : commandPreview(plan)}</pre>
        <p className={styles.caption}>
          A new workspace with the PR's head commit. The review agent runs one reviewer per profile, and each submits its findings with ws review; nothing is posted to GitHub.
        </p>
      </div>
    </Card>
  );
};

const openAgent = (dispatch: ReturnType<typeof useAppDispatch>, id: string): void => {
  dispatch(sectionChosen("agents"));
  dispatch(selected(id));
};

const reviewingReason = "Review is running. Open the agent to follow it, or wait for it to finish.";

interface PrHeaderProps {
  readonly pr: PullRequest;
  /** The review shown, if any. */
  readonly review: ReviewRun | undefined;
}

const PrHeader = ({ pr, review }: PrHeaderProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const preflight = useAppSelector((s) => s.reviews.preflight);
  const reasonId = useId();
  const phone = useMediaQuery(PHONE_QUERY);
  const requester = useAppSelector((s) =>
    review === undefined || !review.recorded
      ? null
      : review.requester ?? s.reports.byKey[reportKey(pr.repo, review.sha, review.environment)]?.report?.review?.requester ?? null,
  );
  const busy = useAppSelector((s) => s.reviews.busy.includes(pr.key));
  // Added doesn't mean unwatched: a merged or closed pull request of a watched repo is added too, and isn't isolated.
  const watched = useAppSelector((s) => s.reviews.view?.repos.some((r) => r.id === pr.repo && r.watch) === true);
  const reviewing = pr.group === "reviewing";
  const reviewedAtHead = pr.group === "reviewed" && !pr.outOfDate;
  const updatedLater = age(pr.updatedAt) !== age(pr.createdAt);

  const dismiss = async (): Promise<void> => {
    const result = await dispatch(dismissPr(pr));
    if (dismissPr.fulfilled.match(result)) {
      dispatch(
        noticeShown({
          severity: "info",
          message: `Dismissed ${ownerRepo(pr.repo)}#${pr.number}`,
          undo: { kind: "restorePr", target: pr.key },
        }),
      );
    }
  };

  const primary: PaneAction | null = reviewedAtHead
    ? null
    : {
        id: "review",
        label: busy ? "Starting…" : pr.outOfDate ? "Review again" : "Review",
        onSelect: () => void dispatch(startReview({ pr })),
        busy,
        disabledReason: reviewing ? reviewingReason : undefined,
      };
  const actions: PaneAction[] = [
    ...(primary === null ? [] : [primary]),
    {
      id: "ask",
      label: "Ask Claude",
      icon: <ChatIcon />,
      busy: false,
      // Unknown (null) leaves it enabled; the reason is the tooltip.
      disabledReason: preflight?.supported === false ? (preflight.reason ?? "Ask Claude isn't available with this Claude Code.") : undefined,
      onSelect: () => void dispatch(askClicked(pr)),
    },
    { id: "open", label: openOnForge(pr.forge), onSelect: () => void api.openExternal(pr.url) },
  ];
  const overflow: MenuItemSpec[] = [
    { label: "Review with options…", onSelect: () => void dispatch(openStartDialog(pr)) },
    pr.group === "dismissed"
      ? { label: "Restore", onSelect: () => void dispatch(restorePr(pr)) }
      : { label: "Dismiss", onSelect: () => void dismiss() },
    ...(reviewing && review !== undefined
      ? [{ label: "Open agent", onSelect: () => openAgent(dispatch, review.workspaceId) }]
      : []),
  ];

  // What marks an added pull request. A phone's PaneHeader hides its tags, so there they go under it.
  const marks = (
    <>
      {pr.added && <Tag tone="info">Added by URL</Tag>}
      {pr.state === "open" ? null : <Tag tone="neutral">{stateLabels[pr.state]}</Tag>}
    </>
  );
  const isolation = pr.added && !watched ? <p className={styles.caption}>From a repo you don't watch: its Claude settings and hooks aren't loaded.</p> : null;

  const tags = (
    <>
      <div className={styles.meta}>
        <Chip
          size="small"
          color="primary"
          variant="outlined"
          clickable
          label={`${ownerRepo(pr.repo)}#${pr.number}`}
          onClick={() => void api.openExternal(pr.url)}
        />
        <span>
          {pr.author.login} opened {age(pr.createdAt)}
          {updatedLater && `, updated ${age(pr.updatedAt)}`}
        </span>
        <span className={styles.sep}>·</span>
        <span className={styles.mono}>
          {pr.headRefName} → {pr.baseRefName}
        </span>
        <span className={styles.sep}>·</span>
        <span className={styles.mono}>{shortSha(pr.headRefOid)}</span>
        <span className={styles.sep}>·</span>
        <span>
          <span className={styles.adds}>+{pr.additions}</span> <span className={styles.dels}>−{pr.deletions}</span> in{" "}
          {plural(pr.changedFiles, "file")}
        </span>
        <MergeBadge merge={pr.merge} />
        {!phone && marks}
        {pr.isDraft && <span className={styles.chip}>Draft</span>}
        {pr.requested && <span className={styles.warnChip}>Review requested from you</span>}
        {pr.outOfDate && pr.group === "reviewed" && (
          <span className={styles.warnChip}>
            {pr.newCommits === null ? "new commits since review" : `${plural(pr.newCommits.count, "new commit")} since review`}
          </span>
        )}
        {requester !== null && requester !== "" && (
          <Chip
            size="small"
            color="primary"
            variant="outlined"
            clickable
            label={`Requested by ${requester}`}
            onClick={() => openAgent(dispatch, requester)}
          />
        )}
      </div>
      {!phone && isolation}
      {reviewing && <DisabledReason id={reasonId}>{reviewingReason}</DisabledReason>}
      <p className={styles.caption}>
        Ask Claude starts a read-only agent at this pull request's head to answer questions. It can't change code or post
        to GitHub.
      </p>
    </>
  );

  return (
    <>
      <PaneHeader
        // On a phone the title takes two lines, and the status moves below to give it the room.
        title={phone ? <span className={styles.phoneTitle}>{pr.title}</span> : pr.title}
        status={phone ? undefined : <PrDot pr={pr} withLabel />}
        tags={tags}
        actions={actions}
        primary={primary !== null}
        overflow={overflow}
      />
      {phone && (
        <div className={styles.phoneMarks}>
          <div className={styles.meta}>
            <PrDot pr={pr} withLabel />
            {marks}
          </div>
          {isolation}
        </div>
      )}
    </>
  );
};

const Description = ({ pr }: { readonly pr: PullRequest }): JSX.Element => (
  <Card title="Description">
    <div className={styles.cardBody}>
      {pr.body.trim() === "" ? <p className={styles.caption}>No description provided.</p> : <MarkdownText text={pr.body} />}
    </div>
  </Card>
);

/** What was pushed since a review of an older commit, and where its decisions stay. */
const OutOfDate = ({ pr, review }: { readonly pr: PullRequest; readonly review: ReviewRun }): JSX.Element => {
  const newest = pr.reviews[0] === review;
  const pushed =
    !newest || pr.newCommits === null
      ? `This review is of ${shortSha(review.sha)}; the pull request's head is now ${shortSha(pr.headRefOid)}.`
      : pr.newCommits.subjects.length === 0
        ? `${pr.author.login} pushed ${plural(pr.newCommits.count, "commit")} after this review.`
        : `${pr.author.login} pushed ${plural(pr.newCommits.count, "commit")} after this review: ${quoteList(pr.newCommits.subjects)}.`;
  return (
    <>
      {pushed} These decisions stay with {shortSha(review.sha)}
      {pr.outOfDate ? (
        <>
          ; <b>Review again</b> reviews {shortSha(pr.headRefOid)} from scratch.
        </>
      ) : (
        "."
      )}
    </>
  );
};

interface TabRowProps {
  readonly pr: PullRequest;
  readonly review: ReviewRun;
  readonly tabs: readonly DetailTab[];
  readonly tab: DetailTab;
  readonly findings: number | null;
}

const tabLabels: Readonly<Record<DetailTab, string>> = {
  findings: "Findings",
  description: "Description",
  agent: "Review agent",
};

/** Findings / Description / Review agent, with the review shown and a menu of the others. */
const TabRow = ({ pr, review, tabs, tab, findings }: TabRowProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const others = pr.reviews.filter((r) => r !== review);
  const working = isReviewing(review.status);
  const items: MenuItemSpec[] = others.map((r) => ({
    label: `${shortSha(r.sha)} · ${age(r.createdAt)} · ${r.workspaceId}`,
    onSelect: () => dispatch(reviewViewed({ pr: pr.key, value: r === pr.reviews[0] ? null : r.workspaceId })),
  }));
  return (
    <div className={styles.tabRow}>
      <Tabs
        value={tab}
        onChange={(_, value: DetailTab) => dispatch(tabChosen({ pr: pr.key, value }))}
        aria-label="Pull request view"
      >
        {tabs.map((t) => (
          <Tab
            key={t}
            value={t}
            label={
              <>
                {tabLabels[t]}
                {t === "findings" && findings !== null && <span className={styles.tabCount}>{findings}</span>}
              </>
            }
          />
        ))}
      </Tabs>
      <span className={styles.spacer} />
      <span className={styles.caption}>
        {review.workspaceId} · {working ? "started" : `reviewed ${shortSha(review.sha)} ·`} {age(review.createdAt)}
        {items.length > 0 && (
          <>
            {" · "}
            <MenuButton
              label={pr.reviews[0] === review ? `older reviews (${others.length})` : "other reviews"}
              items={items}
            />
          </>
        )}
      </span>
    </div>
  );
};

const ReviewedDetail = ({ pr, review }: { readonly pr: PullRequest; readonly review: ReviewRun }): JSX.Element => {
  const dispatch = useAppDispatch();
  const triage = useAppSelector((s) => s.reports.triage[pr.key]) ?? defaultTriage;
  const entry = useAppSelector((s) => s.reports.byKey[reportKey(pr.repo, review.sha, review.environment)]);
  const busy = useAppSelector((s) => s.reviews.busy.includes(pr.key));
  const offline = useEnvironmentBlock(review.environment) !== "";
  const working = isReviewing(review.status);
  useEffect(() => {
    if (review.recorded && !offline) {
      const reviewId = review.environment === "local" ? undefined : review.workspaceId;
      void dispatch(fetchReport({ repo: pr.repo, ref: review.sha, refresh: true, environment: review.environment, reviewId }));
    }
  }, [dispatch, pr.repo, review.sha, review.recorded, review.environment, review.workspaceId, offline]);
  const report = entry?.report ?? null;
  const hasFindings =
    review.recorded &&
    (entry?.error != null || (report !== null && (!working || report.profiles.some((p) => !p.missing))));
  const tabs: readonly DetailTab[] = hasFindings ? ["findings", "description", "agent"] : ["description", "agent"];
  const chosen = triage.tab ?? (hasFindings ? "findings" : "agent");
  const tab = tabs.includes(chosen) ? chosen : "agent";
  const atHead = review.sha !== "" && pr.headRefOid.startsWith(review.sha.slice(0, 7));
  return (
    <>
      <TabRow pr={pr} review={review} tabs={tabs} tab={tab} findings={report?.comments.length ?? null} />
      {!atHead && !working && (
        <div className={styles.strip}>
          <Banner
            severity="warning"
            action={
              pr.outOfDate ? (
                <Button size="small" disabled={busy} onClick={() => void dispatch(startReview({ pr }))}>
                  Review again
                </Button>
              ) : undefined
            }
          >
            <OutOfDate pr={pr} review={review} />
          </Banner>
        </div>
      )}
      {tab === "findings" ? (
        <ReportView pr={pr} review={review} working={working} />
      ) : (
        <div className={styles.body}>
          {tab === "description" ? (
            <Description pr={pr} />
          ) : (
            pr.reviews.map((r) => <ReviewCard key={r.workspaceId} review={r} pr={pr} collapsed={r !== review} />)
          )}
        </div>
      )}
    </>
  );
};

const PrDetail = ({ pr }: { readonly pr: PullRequest }): JSX.Element => {
  const viewed = useAppSelector((s) => s.reports.triage[pr.key]?.viewed ?? null);
  const review = pr.reviews.find((r) => r.workspaceId === viewed) ?? pr.reviews[0];
  return (
    <section className={styles.root} aria-label={`${ownerRepo(pr.repo)}#${pr.number}`}>
      <PrHeader pr={pr} review={review} />
      {pr.checkError !== null && (
        <div className={styles.strip}>
          <Banner severity="warning">{`Couldn't refresh this pull request: ${pr.checkError}`}</Banner>
        </div>
      )}
      {review === undefined ? (
        <div className={styles.body}>
          <Description pr={pr} />
          <ReviewWillRun pr={pr} />
        </div>
      ) : (
        <ReviewedDetail pr={pr} review={review} />
      )}
    </section>
  );
};

const EmptyWatch = ({ error }: { readonly error: AppError | null }): JSX.Element => {
  const dispatch = useAppDispatch();
  return (
    <div className={styles.empty}>
      <div className={styles.emptyBox}>
        <h2>Watch a repo to see its pull requests here</h2>
        <p>
          Reviews checks your watched repos for open pull requests and starts a review agent for any of them in one
          click.
        </p>
        <Button variant="contained" onClick={() => dispatch(watchedOpened())}>
          Choose repos to watch
        </Button>
        <Button onClick={() => dispatch(addDialogOpened())}>Review a pull request…</Button>
        {error !== null && <GhAlert error={error} />}
      </div>
    </div>
  );
};

/** The selected pull request, or what Reviews is for when there's none. */
export const ReviewsPane = (): JSX.Element => {
  const dispatch = useAppDispatch();
  useEffect(() => {
    void dispatch(fetchAskPreflight());
  }, [dispatch]);
  const view = useAppSelector((s) => s.reviews.view);
  const selectedKey = useAppSelector((s) => s.reviews.selectedKey);
  const fetchError = useAppSelector((s) => s.reviews.error);
  const pr = view?.prs.find((p) => p.key === selectedKey);
  if (view === null) {
    return (
      <div className={styles.empty}>
        {fetchError === null ? <CircularProgress size={20} aria-label="Loading" /> : <Alert severity="error">{fetchError.message}</Alert>}
      </div>
    );
  }
  const watched = watchedCount(view);
  if (pr !== undefined) {
    return (
      <>
        {view.error !== null && <GhAlert error={view.error} />}
        <PrDetail key={pr.key} pr={pr} />
      </>
    );
  }
  if (watched === 0 && view.prs.length === 0) {
    return <EmptyWatch error={view.error} />;
  }
  const checked = view.checkedAtMs === null ? "" : ` Checked ${age(new Date(view.checkedAtMs).toISOString())}.`;
  return (
    <div className={styles.empty}>
      <div className={styles.emptyBox}>
        {view.prs.length === 0 ? (
          <p>
            No open pull requests in {watched} watched repo{watched === 1 ? "" : "s"}.{checked}
          </p>
        ) : (
          <p>Select a pull request.</p>
        )}
        {view.error !== null && <GhAlert error={view.error} />}
      </div>
    </div>
  );
};
