import { Button, MenuItem, TextField } from "@mui/material";
import type { JSX } from "react";
import type { MergeStatus, PullRequest, ReviewReport, ReviewsView } from "../../api";
import { age } from "../../format";
import { useAppDispatch, useAppSelector } from "../../store";
import { Banner } from "../../ui/Banner";
import { Disclosure } from "../../ui/Disclosure";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { List, ListRow, type ListGroupSpec } from "../../ui/List";
import { SearchField } from "../../ui/SearchField";
import { Spinner } from "../../ui/Spinner";
import { Tag, type Tone } from "../../ui/Tag";
import { watchedOpened } from "./reviewsSlice";
import { activeFilterCount, authorsOf, checksSummary, groupPrs, mergeLabels, mergeTones, repoName, stateLabels, summary, watchedCount, type Involves } from "./groups";
import { PrDot } from "./PrDot";
import { reportKey } from "./reportsSlice";
import { addDialogOpened, authorFiltered, fetchReviews, filterChanged, filtersCleared, involvesFiltered, mergeFiltered, reviewSelected } from "./reviewsSlice";
import { useReports } from "./useReports";
import styles from "./ReviewsList.module.css";

const mergeStatuses = Object.keys(mergeLabels) as MergeStatus[];

const involvesOptions: readonly { readonly value: Involves; readonly label: string }[] = [
  { value: "anyone", label: "Anyone" },
  { value: "meAny", label: "Me: mine or requested" },
  { value: "mine", label: "Opened by me" },
  { value: "requested", label: "Review requested from me" },
];

const hostOf = (repo: string): string => repo.split("/")[0] ?? repo;

/** Hosts with pull requests that have no login, so "mine" and "requested" can't match them. */
const hostsWithoutLogin = (view: ReviewsView): readonly string[] => {
  const withPrs = new Set(view.prs.map((pr) => hostOf(pr.repo)));
  return view.hosts.filter((host) => host.login === null && withPrs.has(host.host)).map((host) => host.host);
};

/** A merge status's tone on a Tag: an error is shown as danger. */
const toneOf = (status: MergeStatus): Tone => {
  const tone = mergeTones[status];
  return tone === "error" ? "danger" : tone;
};

/** Pull requests in watched repos, grouped by review status. */
export const ReviewsList = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const view = useAppSelector((s) => s.reviews.view);
  const loading = useAppSelector((s) => s.reviews.loading);
  const loadError = useAppSelector((s) => s.reviews.error);
  const filter = useAppSelector((s) => s.reviews.filter);
  const filters = useAppSelector((s) => s.reviews.filters);
  const selectedKey = useAppSelector((s) => s.reviews.selectedKey);
  const reports = useAppSelector((s) => s.reports.byKey);
  useReports(view?.prs ?? []);
  const reportOf = (pr: PullRequest): ReviewReport | null => {
    const review = pr.reviews[0];
    return review?.recorded === true ? reports[reportKey(pr.repo, review.sha, review.environment)]?.report ?? null : null;
  };
  const prs = view?.prs ?? [];
  const groups = groupPrs(prs, filter, filters);
  const active = groups.filter((g) => g.id !== "dismissed");
  const activePrs = active.flatMap((g) => g.prs);
  const dismissed = groups.find((g) => g.id === "dismissed")?.prs ?? [];
  const listGroups: readonly ListGroupSpec[] = active.map((g) => ({ id: g.id, label: g.title, keys: g.prs.map((pr) => pr.key) }));
  const watched = watchedCount(view);
  const filtering = filter.trim() !== "" || activeFilterCount(filters) > 0;
  const nothingMatches = filtering && activePrs.length + dismissed.length === 0;
  const loginless = view === null || filters.involves === "anyone" ? [] : hostsWithoutLogin(view);
  const failing = view?.repos.filter((r) => r.watch && r.forge !== null && r.error !== null) ?? [];
  const hostErrors = view?.hosts.flatMap((host) => (host.error === null ? [] : [`${host.host}: ${host.error.message}`])) ?? [];
  const autoWarnings = view?.warnings.filter((w) => w.startsWith("auto-review")) ?? [];
  const warnings = [
    ...loginless.map((host) => `Mine and requested don't include ${host}: no login there.`),
    ...hostErrors,
    ...failing.map((r) => `${repoName(r.id)}: ${r.error ?? ""}`),
    ...autoWarnings,
  ];
  const renderPr = (pr: PullRequest): JSX.Element => {
    const reasons = pr.merge.reasons.length === 0 ? [pr.merge.status] : pr.merge.reasons;
    const checks = checksSummary(pr.merge.checks);
    return (
      <ListRow
        leading={<PrDot pr={pr} withLabel />}
        primary={`#${pr.number} ${pr.title}`}
        secondary={
          <span className={styles.rowDetail}>
            {pr.added && <Tag tone="info">Added by URL</Tag>}
            {pr.state === "open" ? null : <Tag tone="neutral">{stateLabels[pr.state]}</Tag>}
            {reasons.map((reason) => (
              <Tag key={reason} tone={toneOf(reason)}>
                {mergeLabels[reason]}
              </Tag>
            ))}
            {checks === null ? null : <span className={styles.checks}>{checks}</span>}
            <span>{summary(pr, reportOf(pr))}</span>
            <span>{age(pr.updatedAt)}</span>
          </span>
        }
      />
    );
  };
  const onSelect = (key: string): void => {
    dispatch(reviewSelected(key));
  };
  return (
    <div className={styles.root}>
      <div className={styles.header}>
        <SearchField label="Filter pull requests" value={filter} onChange={(value) => dispatch(filterChanged(value))} />
        <div className={styles.filters}>
          <TextField
            select
            size="small"
            label="Author"
            value={filters.author ?? ""}
            onChange={(e) => dispatch(authorFiltered(e.target.value === "" ? null : e.target.value))}
          >
            <MenuItem value="">All authors</MenuItem>
            {authorsOf(prs).map((login) => (
              <MenuItem key={login} value={login}>
                {login}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            label="Involves"
            value={filters.involves}
            onChange={(e) => dispatch(involvesFiltered(e.target.value as Involves))}
          >
            {involvesOptions.map((option) => (
              <MenuItem key={option.value} value={option.value}>
                {option.label}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            label="Merge status"
            value={filters.merge ?? ""}
            onChange={(e) => dispatch(mergeFiltered(e.target.value === "" ? null : (e.target.value as MergeStatus)))}
          >
            <MenuItem value="">Any status</MenuItem>
            {mergeStatuses.map((status) => (
              <MenuItem key={status} value={status}>
                {mergeLabels[status]}
              </MenuItem>
            ))}
          </TextField>
          {activeFilterCount(filters) > 0 && !nothingMatches && (
            <Button size="small" onClick={() => dispatch(filtersCleared())}>
              Clear filters
            </Button>
          )}
        </div>
      </div>
      <div className={styles.body}>
        {warnings.map((warning) => (
          <div key={warning} className={styles.banner}>
            <Banner severity="warning">{warning}</Banner>
          </div>
        ))}
        {view === null && loadError !== null && (
          <ErrorState title="Couldn't load pull requests." detail={loadError.message} onRetry={() => void dispatch(fetchReviews())} retrying={loading} />
        )}
        {view === null && loadError === null && <Spinner label="Loading pull requests" delay={0} />}
        {view !== null && watched === 0 && prs.length === 0 && (
          <EmptyState
            title="Watch a repo to see its pull requests"
            action={
              <Button variant="contained" onClick={() => dispatch(watchedOpened())}>
                Watched repos…
              </Button>
            }
            secondary={<Button onClick={() => dispatch(addDialogOpened())}>Review a pull request…</Button>}
          >
            Reviews checks your watched repos for open pull requests and starts a review agent for any of them in one click.
          </EmptyState>
        )}
        {view !== null && watched > 0 && prs.length === 0 && (
          <EmptyState
            title={`No open pull requests in ${watched} watched ${watched === 1 ? "repo" : "repos"}`}
            action={<Button onClick={() => dispatch(addDialogOpened())}>Review a pull request…</Button>}
          />
        )}
        {nothingMatches && (
          <EmptyState
            title="No pull requests match"
            action={
              <Button
                onClick={() => {
                  dispatch(filtersCleared());
                  dispatch(filterChanged(""));
                }}
              >
                Clear filters
              </Button>
            }
          >
            Clear the filters to see every open pull request in your watched repos.
          </EmptyState>
        )}
        {activePrs.length > 0 && (
          <List
            label="Pull requests"
            items={activePrs}
            getKey={(pr) => pr.key}
            selectedKey={selectedKey}
            onSelect={onSelect}
            renderItem={renderPr}
            groups={listGroups}
          />
        )}
        {dismissed.length > 0 && (
          <Disclosure id="reviews-dismissed" title="Dismissed" count={dismissed.length} level="group" remember>
            <List label="Dismissed" items={dismissed} getKey={(pr) => pr.key} selectedKey={selectedKey} onSelect={onSelect} renderItem={renderPr} />
          </Disclosure>
        )}
      </div>
    </div>
  );
};
