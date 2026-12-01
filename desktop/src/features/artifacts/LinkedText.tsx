import { Fragment, type JSX } from "react";
import { WikiRef } from "../wiki/WikiRef";
import { refsIn as wikiRefsIn } from "../wiki/wikiLinks";
import { ArtifactRef } from "./ArtifactRef";
import { refsIn } from "./references";

interface Piece {
  readonly start: number;
  readonly end: number;
  readonly node: JSX.Element;
}

const piecesOf = (text: string): readonly Piece[] => {
  const artifacts = refsIn(text).map(
    (ref): Piece => ({
      start: ref.start,
      end: ref.end,
      node: <ArtifactRef key={`a${ref.start}`} id={ref.id} rev={ref.rev} raw={text.slice(ref.start, ref.end)} />,
    }),
  );
  const wikis = wikiRefsIn(text)
    .filter((ref) => ref.kind === "reference")
    .map(
      (ref): Piece => ({
        start: ref.start,
        end: ref.end,
        node: <WikiRef key={`w${ref.start}`} reference={ref.text} />,
      }),
    );
  return [...artifacts, ...wikis].sort((left, right) => left.start - right.start);
};

/** Plain text with each `@artifact:` reference outside code shown as an in-app link (ADR 0084), and each `@wiki:` reference as a wiki chip. */
export const LinkedText = ({ text }: { readonly text: string }): JSX.Element => {
  const pieces = piecesOf(text);
  if (pieces.length === 0) {
    return <>{text}</>;
  }
  const parts: JSX.Element[] = [];
  let at = 0;
  for (const piece of pieces) {
    if (piece.start < at) {
      continue;
    }
    parts.push(<Fragment key={`t${at}`}>{text.slice(at, piece.start)}</Fragment>);
    parts.push(piece.node);
    at = piece.end;
  }
  parts.push(<Fragment key={`t${at}`}>{text.slice(at)}</Fragment>);
  return <>{parts}</>;
};
