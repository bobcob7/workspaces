import type { JSX } from "react";
import type { LanguageLines } from "../../api";
import { Card } from "../../ui/Card";
import { DataTable, type DataTableColumn } from "../../ui/DataTable";
import { formatCount, formatPercent, usedRatio } from "./format";
import cards from "./Cards.module.css";
import styles from "./StatsPane.module.css";

/** Lines added and removed, and edits, per language in the window, with each language's share of lines added. */
export const LanguagesCard = ({ languages }: { readonly languages: readonly LanguageLines[] }): JSX.Element => {
  const totalAdded = languages.reduce((total, language) => total + language.linesAdded, 0);
  const shareOf = (language: LanguageLines): number | null => usedRatio(language.linesAdded, totalAdded);
  const columns: readonly DataTableColumn<LanguageLines>[] = [
    { key: "language", header: "Language", render: (language) => language.language },
    { key: "added", header: "Lines added", numeric: true, render: (language) => formatCount(language.linesAdded) },
    { key: "removed", header: "Lines removed", numeric: true, render: (language) => formatCount(language.linesRemoved) },
    { key: "edits", header: "Edits", numeric: true, render: (language) => formatCount(language.edits) },
    {
      key: "share",
      header: "Share of added",
      render: (language) => {
        const share = shareOf(language);
        return (
          <span className={cards.shareCell}>
            <span>{formatPercent(share)}</span>
            <span className={cards.shareTrack} aria-hidden="true">
              <span className={cards.shareFill} style={{ width: `${(share ?? 0) * 100}%` }} />
            </span>
          </span>
        );
      },
    },
  ];
  return (
    <Card title="Lines by language">
      {languages.length === 0 ? (
        <p className={styles.muted}>No edits in this window.</p>
      ) : (
        <DataTable
          label="Lines by language"
          columns={columns}
          rows={languages}
          rowKey={(language) => language.language}
        />
      )}
    </Card>
  );
};
