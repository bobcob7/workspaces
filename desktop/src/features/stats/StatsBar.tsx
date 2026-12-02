import { Button } from "@mui/material";
import type { JSX } from "react";
import { useAppDispatch, useAppSelector } from "../../store";
import { sectionChosen } from "../ui/uiSlice";
import { formatCount, formatPercent, formatPercentValue, formatUsd, usedRatio, workspaceCounts } from "./format";
import styles from "./StatsBar.module.css";
import { useStatsPolling } from "./useStatsPolling";

export interface StatusValue {
  readonly label: string;
  /** The text the bar shows for this value. */
  readonly value: string;
}

/** The status bar's values, in order: agents, tokens, cache, cost, CPU, RAM, disk. The phone More sheet shows the same. */
export const useStatusValues = (): readonly StatusValue[] => {
  const entries = useAppSelector((s) => s.agents.entries);
  const data = useAppSelector((s) => s.stats.results.today.data);
  const counts = workspaceCounts(entries);
  const totals = data?.usage.totals;
  const system = data?.system;
  const memory = usedRatio(system?.memoryUsedBytes ?? null, system?.memoryTotalBytes ?? null);
  const disk = usedRatio(system?.disk?.usedBytes ?? null, system?.disk?.totalBytes ?? null);
  return [
    { label: "Workspaces", value: `${counts.active} / ${counts.total} agents` },
    { label: "Tokens", value: `${totals ? formatCount(totals.totalTokens) : "—"} tokens` },
    { label: "Cache", value: `cache ${formatPercent(totals?.cacheHitRatio ?? null)}` },
    { label: "Cost", value: totals ? `${formatUsd(totals.costUsd)} (est.)` : "—" },
    { label: "CPU", value: `CPU ${formatPercentValue(system?.cpuPercent ?? null)}` },
    { label: "RAM", value: `RAM ${formatPercent(memory)}` },
    { label: "Disk", value: `disk ${formatPercent(disk)}` },
  ];
};

/** The app's bottom bar: today's agents, tokens, cache, cost and host load (ADR 0059). */
export const StatsBar = (): JSX.Element => {
  useStatsPolling("today");
  const dispatch = useAppDispatch();
  const values = useStatusValues();
  return (
    <footer className={styles.bar} aria-label="Stats">
      {values.map((item, index) => (
        <span key={item.label} className={styles.item} data-wide={index >= 3 ? true : undefined}>
          {item.value}
        </span>
      ))}
      <Button size="small" data-wide onClick={() => dispatch(sectionChosen("stats"))}>
        Open stats
      </Button>
    </footer>
  );
};
