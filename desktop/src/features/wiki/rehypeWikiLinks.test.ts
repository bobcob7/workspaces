import type { Element, ElementContent, Root } from "hast";
import { describe, expect, it } from "vitest";
import type { WikiOutgoingLink, WikiPageSummary } from "../../api";
import { rehypeWikiLinks } from "./rehypeWikiLinks";

const target: WikiPageSummary = {
  id: "wp-3f9a0c1d2e4b",
  scope: "project:infra",
  path: "runbooks/deploy",
  ref: "@wiki:project:infra/runbooks/deploy",
  title: "Deploy runbook",
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
};

const resolved = (kind: string, text: string): WikiOutgoingLink => ({
  kind,
  text,
  line: 1,
  fragment: null,
  status: "ok",
  reason: null,
  target,
});

const broken = (text: string): WikiOutgoingLink => ({
  kind: "wikilink",
  text,
  line: 1,
  fragment: null,
  status: "broken",
  reason: "not_found",
  target: null,
});

const paragraph = (...children: ElementContent[]): Root => ({
  type: "root",
  children: [{ type: "element", tagName: "p", properties: {}, children }],
});

const run = (tree: Root, outgoing: readonly WikiOutgoingLink[]): ElementContent[] => {
  rehypeWikiLinks(outgoing)(tree);
  const [p] = tree.children;
  return p?.type === "element" ? p.children : [];
};

const element = (node: ElementContent | undefined): Element => {
  if (node?.type !== "element") {
    throw new Error("expected an element");
  }
  return node;
};

describe("rehypeWikiLinks", () => {
  it("links a resolved wikilink to its page inside the app", () => {
    const children = run(paragraph({ type: "text", value: "See [[runbooks/deploy]]." }), [resolved("wikilink", "[[runbooks/deploy]]")]);
    const link = element(children[1]);
    expect(link).toMatchObject({ tagName: "a", properties: { href: "ws-wiki:wp-3f9a0c1d2e4b", dataWsWiki: "wp-3f9a0c1d2e4b" } });
    expect(children[2]).toEqual({ type: "text", value: "." });
  });

  it("links a resolved @wiki: reference to its page", () => {
    const children = run(paragraph({ type: "text", value: "@wiki:project:infra/runbooks/deploy" }), [
      resolved("reference", "@wiki:project:infra/runbooks/deploy"),
    ]);
    expect(element(children[0]).properties.href).toBe("ws-wiki:wp-3f9a0c1d2e4b");
  });

  it("shows a wikilink's label, or the page title when it has none", () => {
    const labelled = run(paragraph({ type: "text", value: "[[runbooks/deploy|Deploy]]" }), [resolved("wikilink", "[[runbooks/deploy|Deploy]]")]);
    const plain = run(paragraph({ type: "text", value: "[[runbooks/deploy]]" }), [resolved("wikilink", "[[runbooks/deploy]]")]);
    expect(element(labelled[0]).children).toEqual([{ type: "text", value: "Deploy" }]);
    expect(element(plain[0]).children).toEqual([{ type: "text", value: "Deploy runbook" }]);
  });

  it("shows a broken link as a broken span", () => {
    const children = run(paragraph({ type: "text", value: "[[Missing]]" }), [broken("[[Missing]]")]);
    expect(element(children[0])).toMatchObject({ tagName: "span", properties: { className: ["broken"] } });
  });

  it("leaves a reference the page does not list as plain text", () => {
    const children = run(paragraph({ type: "text", value: "[[Other]]" }), [resolved("wikilink", "[[runbooks/deploy]]")]);
    expect(children).toEqual([{ type: "text", value: "[[Other]]" }]);
  });

  it("links a wiki: Markdown destination by its page", () => {
    const markdown: Element = {
      type: "element",
      tagName: "a",
      properties: { href: "wiki:project:infra/runbooks/deploy" },
      children: [{ type: "text", value: "Deploy" }],
    };
    const children = run(paragraph(markdown), [resolved("markdown", "[Deploy](wiki:project:infra/runbooks/deploy)")]);
    expect(element(children[0]).properties).toMatchObject({ href: "ws-wiki:wp-3f9a0c1d2e4b", dataWsWiki: "wp-3f9a0c1d2e4b" });
  });

  it("does not link text inside code", () => {
    const code: Element = { type: "element", tagName: "code", properties: {}, children: [{ type: "text", value: "[[runbooks/deploy]]" }] };
    const children = run(paragraph(code), [resolved("wikilink", "[[runbooks/deploy]]")]);
    expect(element(children[0]).tagName).toBe("code");
    expect(element(children[0]).children).toEqual([{ type: "text", value: "[[runbooks/deploy]]" }]);
  });
});
