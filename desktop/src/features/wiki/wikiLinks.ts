/** Link and reference syntax from design.md Links and Conversation references. The Go regexes, in JavaScript form. */
export const wikilinkSource = String.raw`\[\[([^\[\]|#\n]{1,256})(?:#([^\[\]|\n]{1,128}))?(?:\|([^\[\]\n]{1,256}))?\]\]`;

export const referenceSource = String.raw`@wiki:((?:wp-[0-9a-f]{12})|(?:local|global|project:[a-z0-9][a-z0-9-]{0,62}|repo:[a-z0-9.-]+(?::[0-9]{1,5})?/[A-Za-z0-9._-]{1,100}/[A-Za-z0-9._-]{1,100})/[a-z0-9][a-z0-9._/-]{0,199})(?:#([A-Za-z0-9._-]{1,128}))?`;

export const mdlinkSource = String.raw`\[((?:[^\[\]\n]|\[[^\[\]\n]*\]){0,512})\]\(\s*<?([^()\s<>]{1,1024})>?(?:\s+"[^"\n]{0,256}")?\s*\)`;

/** The line `ws machine wiki get` asks an agent to run for each page it was given (design.md Prompts). */
export const wikiHintMarker = 'run "ws machine wiki get <ref>"';

export interface WikiRefMatch {
  readonly kind: "wikilink" | "reference";
  readonly text: string;
  readonly start: number;
  readonly end: number;
}

const trailingPunctuation = /[.,)/]+$/;

const referenceText = (match: RegExpExecArray): string => {
  const [whole = "", path = ""] = match;
  const trimmed = path.replace(trailingPunctuation, "");
  return trimmed === path ? whole : `@wiki:${trimmed}`;
};

/** Every `[[…]]` and `@wiki:` reference in text, in order. A reference's trailing prose punctuation is not part of it. */
export const refsIn = (text: string): readonly WikiRefMatch[] => {
  const found: WikiRefMatch[] = [];
  for (const match of text.matchAll(new RegExp(wikilinkSource, "g"))) {
    found.push({ kind: "wikilink", text: match[0], start: match.index, end: match.index + match[0].length });
  }
  for (const match of text.matchAll(new RegExp(referenceSource, "g"))) {
    const shown = referenceText(match);
    found.push({ kind: "reference", text: shown, start: match.index, end: match.index + shown.length });
  }
  return found.sort((left, right) => left.start - right.start);
};

/** The reference texts on a hint line, so a conversation can show the pages it points at. */
export const hintLineRefs = (text: string): readonly string[] =>
  text
    .split("\n")
    .filter((line) => line.includes(wikiHintMarker))
    .flatMap((line) => refsIn(line).map((ref) => ref.text));

/** A message split from the wiki hint paragraph `ws` appended to it: the text before, and the hint's references, or null without one. */
export const splitWikiHint = (text: string): { readonly body: string; readonly refs: readonly string[] | null } => {
  const paragraphs = text.split("\n\n");
  const last = paragraphs[paragraphs.length - 1] ?? "";
  if (paragraphs.length < 2 || !last.includes(wikiHintMarker)) {
    return { body: text, refs: null };
  }
  return { body: paragraphs.slice(0, -1).join("\n\n"), refs: hintLineRefs(last) };
};

/** The destination of a Markdown link written as `[label](dest)`, or null when text is not one. */
export const markdownDest = (text: string): string | null => {
  const match = new RegExp(`^${mdlinkSource}$`).exec(text);
  return match?.[2] ?? null;
};
