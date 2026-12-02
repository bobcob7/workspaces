import type { JSX } from "react";
import type { ModelUsage } from "../../api";
import { Card } from "../../ui/Card";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { formatCount, formatPercent, formatMinutes, formatUsd } from "./format";
import cards from "./Cards.module.css";
import styles from "./StatsPane.module.css";

const columns: readonly DataTableColumn<ModelUsage>[] = [
  { key: "model", header: "Model", render: (model) => model.label },
  { key: "requests", header: "Requests", numeric: true, render: (model) => formatCount(model.requests) },
  { key: "sessions", header: "Sessions", numeric: true, render: (model) => formatCount(model.sessions) },
  { key: "time", header: "Agent time", numeric: true, render: (model) => formatMinutes(model.activeMinutes) },
  { key: "tokens", header: "Tokens", numeric: true, render: (model) => formatCount(model.totalTokens) },
  { key: "cache", header: "Cache hit", numeric: true, render: (model) => formatPercent(model.cacheHitRatio) },
  {
    key: "cost",
    header: "Est. cost",
    numeric: true,
    render: (model) => `${formatUsd(model.costUsd)}${model.priced ? "" : "*"}`,
  },
];

/** Requests, sessions, time, tokens, cache hit and estimated cost for each model in the window. */
export const ModelsCard = ({ models }: { readonly models: readonly ModelUsage[] }): JSX.Element => {
  const unpriced = models.some((model) => !model.priced);
  return (
    <div className={styles.wide}>
      <Card title="Usage by model">
        {models.length === 0 ? (
          <p className={styles.muted}>No requests in this window.</p>
        ) : (
          <DataTable label="Usage by model" columns={columns} rows={models} rowKey={(model) => model.model} />
        )}
        {unpriced && <p className={cards.footnote}>* No price known for this model; its cost is not counted.</p>}
      </Card>
    </div>
  );
};
