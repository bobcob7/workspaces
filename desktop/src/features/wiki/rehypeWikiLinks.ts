import type { Element, ElementContent, Root, RootContent } from "hast";
import { markdownDest, refsIn, wikilinkSource } from "./wikiLinks";
import type { WikiOutgoingLink } from "./wikiTypes";

/** The property that marks a link this plugin made; the `a` component opens only marked links. */
export const wikiLinkMark = "dataWsWiki";

/** Elements whose text is never linked: code, and links already. */
const skipped = new Set(["code", "pre"]);

interface Targets {
  readonly byText: ReadonlyMap<string, WikiOutgoingLink>;
  readonly byDest: ReadonlyMap<string, WikiOutgoingLink>;
}

/** The page's resolved links, keyed by their text (`[[…]]`, `@wiki:`) and by destination (`[label](wiki:…)`). */
const targetsOf = (outgoing: readonly WikiOutgoingLink[]): Targets => {
  const byText = new Map<string, WikiOutgoingLink>();
  const byDest = new Map<string, WikiOutgoingLink>();
  for (const link of outgoing) {
    const dest = link.kind === "markdown" ? markdownDest(link.text) : null;
    if (dest !== null) {
      byDest.set(dest, link);
    } else {
      byText.set(link.text, link);
    }
  }
  return { byText, byDest };
};

const linkTo = (id: string, children: ElementContent[]): Element => ({
  type: "element",
  tagName: "a",
  properties: { href: `ws-wiki:${id}`, [wikiLinkMark]: id },
  children,
});

const brokenSpan = (children: ElementContent[]): Element => ({
  type: "element",
  tagName: "span",
  properties: { className: ["broken"] },
  children,
});

/** The element for one resolved link: a link to its page, a broken span, or null when the link is unresolved. */
const elementFor = (link: WikiOutgoingLink | undefined, children: ElementContent[]): Element | null => {
  if (link === undefined) {
    return null;
  }
  if (link.status === "ok" && link.target !== null) {
    return linkTo(link.target.id, children);
  }
  return link.status === "broken" ? brokenSpan(children) : null;
};

const wikilinkParts = new RegExp(`^${wikilinkSource}$`);

/** What a resolved link shows: a wikilink's label, else its page's title. Broken and unresolved links keep their text. */
const shownText = (text: string, link: WikiOutgoingLink | undefined): string => {
  if (link?.status !== "ok" || link.target === null) {
    return text;
  }
  return wikilinkParts.exec(text)?.[3] ?? link.target.title;
};

/** A text node split at each reference; references the page doesn't resolve stay plain text. */
const linkText = (value: string, targets: Targets): ElementContent[] => {
  const parts: ElementContent[] = [];
  let at = 0;
  for (const ref of refsIn(value)) {
    if (ref.start < at) {
      continue;
    }
    const link = targets.byText.get(ref.text);
    const text: ElementContent = { type: "text", value: shownText(ref.text, link) };
    const element = elementFor(link, [text]);
    if (element === null) {
      continue;
    }
    if (ref.start > at) {
      parts.push({ type: "text", value: value.slice(at, ref.start) });
    }
    parts.push(element);
    at = ref.end;
  }
  if (at === 0) {
    return [{ type: "text", value }];
  }
  if (at < value.length) {
    parts.push({ type: "text", value: value.slice(at) });
  }
  return parts;
};

/** A Markdown link whose destination is `wiki:`, rewritten to its page when the page resolves it. */
const markdownLink = (link: Element, targets: Targets): ElementContent => {
  const href = link.properties.href;
  if (typeof href !== "string" || !href.startsWith("wiki:")) {
    return link;
  }
  return elementFor(targets.byDest.get(href), link.children) ?? link;
};

const visit = (node: Root | Element, targets: Targets): void => {
  const children: (RootContent | ElementContent)[] = [];
  for (const child of node.children) {
    if (child.type === "text") {
      children.push(...linkText(child.value, targets));
      continue;
    }
    if (child.type !== "element") {
      children.push(child);
      continue;
    }
    if (child.tagName === "a") {
      children.push(markdownLink(child, targets));
      continue;
    }
    if (!skipped.has(child.tagName)) {
      visit(child, targets);
    }
    children.push(child);
  }
  node.children = children as typeof node.children;
};

/** A rehype plugin that links `[[…]]`, `wiki:` and `@wiki:` references to their pages, in-app, using the page's resolved links. */
export const rehypeWikiLinks = (outgoing: readonly WikiOutgoingLink[]) => (tree: Root): void => {
  visit(tree, targetsOf(outgoing));
};
