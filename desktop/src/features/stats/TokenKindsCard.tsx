import type { JSX } from "react";
import type { TokenCounts } from "../../api";
import { Card } from "../../ui/Card";
import { formatCount, formatPercent } from "./format";
import { tokenKinds, type TokenKind } from "./insights";
import cards from "./Cards.module.css";

const segmentClass: Readonly<Record<TokenKind, string | undefined>> = {
  Input: cards.segment,
  Output: `${cards.segment} ${cards.segmentOutput}`,
  "Cache write": `${cards.segment} ${cards.segmentCacheWrite}`,
  "Cache read": `${cards.segment} ${cards.segmentCacheRead}`,
};

/** Input, output and cache tokens of the window as a bar and a list, with thinking shown as part of output. */
export const TokenKindsCard = ({ totals }: { readonly totals: TokenCounts }): JSX.Element => {
  const kinds = tokenKinds(totals);
  return (
    <Card title="Tokens by kind">
      {/* The bar is a picture of the list below, which carries every value as text. */}
      <div className={cards.bar} aria-hidden="true">
        {kinds.map(({ kind, share }) => (
          <div key={kind} className={segmentClass[kind]} style={{ flexBasis: `${share * 100}%` }} />
        ))}
      </div>
      <ul className={cards.list}>
        {kinds.map(({ kind, tokens, share }) => (
          <li key={kind}>{`${kind} ${formatCount(tokens)} (${formatPercent(share)})`}</li>
        ))}
        <li>{`Thinking ${formatCount(totals.thinkingTokens)} (part of output)`}</li>
      </ul>
    </Card>
  );
};
