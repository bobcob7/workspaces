import { Fragment, type JSX } from "react";
import type { ProductivityRow } from "../../api";
import { Card } from "../../ui/Card";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { formatCount, formatMinutes, formatPercent, formatRate } from "./format";
import { formatCostPerLine, languageInsights, rowsByLanguage } from "./insights";
import cards from "./Cards.module.css";
import styles from "./StatsPane.module.css";

const columns: readonly DataTableColumn<ProductivityRow>[] = [
  { key: "model", header: "Model", render: (row) => row.label },
  { key: "share", header: "Share", numeric: true, render: (row) => formatPercent(row.shareOfLanguage) },
  { key: "lines", header: "Lines", numeric: true, render: (row) => formatCount(row.linesAdded) },
  { key: "time", header: "Agent time", numeric: true, render: (row) => formatMinutes(row.activeMinutes) },
  { key: "linesPerMinute", header: "Lines/min", numeric: true, render: (row) => formatRate(row.locPerMinute, 1) },
  { key: "minutesPer100", header: "Min/100 lines", numeric: true, render: (row) => formatRate(row.minutesPer100Loc, 1) },
  { key: "tokensPerLine", header: "Tokens/line", numeric: true, render: (row) => formatRate(row.tokensPerLoc, 0) },
  { key: "costPerLine", header: "Cost/line", numeric: true, render: (row) => formatCostPerLine(row.costPerLoc) },
];

/** Per model and language: share of lines, speed, time and cost per line, with a sentence comparing the models. */
export const ProductivityCard = ({ rows }: { readonly rows: readonly ProductivityRow[] }): JSX.Element => {
  const insights = languageInsights(rows);
  return (
    <div className={styles.wide}>
      <Card title="Productivity by model and language">
        {rows.length === 0 ? (
          <p className={styles.muted}>No edits in this window.</p>
        ) : (
          <>
            <ul className={cards.list}>
              {insights.map((insight) => (
                <li key={insight}>{insight}</li>
              ))}
            </ul>
            {[...rowsByLanguage(rows)].map(([language, group]) => (
              <Fragment key={language}>
                <h3 className={cards.groupHeading}>{language}</h3>
                <DataTable
                  label={`Productivity for ${language}`}
                  columns={columns}
                  rows={group}
                  rowKey={(row) => row.model}
                />
              </Fragment>
            ))}
            <p className={cards.footnote}>
              Lines are lines added by agents' edits; agent time is active session time split by lines changed. Costs
              are estimates at API rates.
            </p>
          </>
        )}
      </Card>
    </div>
  );
};
