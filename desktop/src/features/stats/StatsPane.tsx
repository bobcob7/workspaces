import { Button } from "@mui/material";
import type { JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { Banner } from "../../ui/Banner";
import { Card } from "../../ui/Card";
import { EmptyState } from "../../ui/EmptyState";
import { ErrorState } from "../../ui/ErrorState";
import { ListSkeleton } from "../../ui/ListSkeleton";
import { LanguagesCard } from "./LanguagesCard";
import { ModelsCard } from "./ModelsCard";
import { ProductivityCard } from "./ProductivityCard";
import { fetchStats, pollFailuresBeforeBanner, sinceFor, windowLabels } from "./statsSlice";
import styles from "./StatsPane.module.css";
import { SystemCard } from "./SystemCard";
import { TokenKindsCard } from "./TokenKindsCard";
import { UsageCard } from "./UsageCard";
import { useStatsPolling } from "./useStatsPolling";

const clock = (ms: number): string =>
  new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });

/** The cards, in the order they show; the first load shows a skeleton in each. */
const cardTitles = [
  "System",
  "Usage",
  "Usage by model",
  "Tokens by kind",
  "Lines by language",
  "Productivity by model and language",
] as const;

/** The chosen window's stats: the System and Usage cards, then the per-model and per-language tables. */
export const StatsPane = (): JSX.Element => {
  const dispatch = useAppDispatch();
  const statsWindow = useAppSelector((s) => s.stats.window);
  const result = useAppSelector((s) => s.stats.results[statsWindow]);
  const failures = useAppSelector((s) => s.stats.failures[statsWindow]);
  useStatsPolling(statsWindow);
  const data = result.data;
  const refresh = (): void => {
    void dispatch(fetchStats({ window: statsWindow, sinceMs: sinceFor(statsWindow, new Date()) }));
  };
  return (
    <div className={styles.root}>
      <header className={styles.header}>
        <h1 className={styles.title}>{windowLabels[statsWindow]}</h1>
        {data !== null && (
          <p className={styles.muted}>{`Updated ${clock(data.generatedAtMs)} · ${data.scan.files} transcripts`}</p>
        )}
      </header>
      {data === null && result.error !== null && (
        <ErrorState
          title="Couldn't load stats"
          detail={result.error.message}
          onRetry={refresh}
          retrying={result.loading}
        >
          {`Stats for ${windowLabels[statsWindow]} aren't available right now.`}
        </ErrorState>
      )}
      {data === null && result.error === null && (
        <div className={styles.cards}>
          {cardTitles.map((title) => (
            <Card key={title} title={title}>
              <ListSkeleton rows={3} label={`Loading ${title}`} />
            </Card>
          ))}
        </div>
      )}
      {data !== null && (
        <>
          {failures >= pollFailuresBeforeBanner && (
            <Banner
              severity="warning"
              action={
                <Button size="small" loading={result.loading} onClick={refresh}>
                  Retry now
                </Button>
              }
            >
              {`Couldn't refresh since ${clock(data.generatedAtMs)}. Retrying.`}
            </Banner>
          )}
          {data.usage.totals.requests === 0 && (
            <EmptyState title="No usage yet">
              No agent has run in this window. Usage shows here after the first session.
            </EmptyState>
          )}
          <div className={styles.cards}>
            <SystemCard system={data.system} />
            <UsageCard usage={data.usage} />
            <ModelsCard models={data.usage.byModel} />
            <TokenKindsCard totals={data.usage.totals} />
            <LanguagesCard languages={data.usage.byLanguage} />
            <ProductivityCard rows={data.productivity} />
          </div>
        </>
      )}
    </div>
  );
};
