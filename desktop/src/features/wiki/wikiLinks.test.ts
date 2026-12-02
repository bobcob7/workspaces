import { describe, expect, it } from "vitest";
import { hintLineRefs, markdownDest, refsIn, splitWikiHint, wikiHintMarker } from "./wikiLinks";

describe("splitWikiHint", () => {
  const hint = `\n\n(Wiki pages @wiki:local/notes: ${wikiHintMarker} for each, then read the file at the "file" it prints.)`;

  it("splits the hint paragraph off a message and reads its references", () => {
    expect(splitWikiHint(`read @wiki:local/notes${hint}`)).toEqual({ body: "read @wiki:local/notes", refs: ["@wiki:local/notes"] });
  });

  it("leaves a message without the hint as it is", () => {
    expect(splitWikiHint("read @wiki:local/notes")).toEqual({ body: "read @wiki:local/notes", refs: null });
  });

  it("leaves a message that is only the hint paragraph in the body", () => {
    const only = hint.trim();
    expect(splitWikiHint(only)).toEqual({ body: only, refs: null });
  });

  it("leaves a paragraph that only mentions the marker in the body", () => {
    const text = `the marker is ${wikiHintMarker}\n\nand more`;
    expect(splitWikiHint(text)).toEqual({ body: text, refs: null });
  });
});

describe("refsIn", () => {
  it("finds wikilinks and references in the order they appear", () => {
    const refs = refsIn("See @wiki:project:infra/runbooks/deploy and [[runbooks/rollback|Rollback]].");
    expect(refs.map((ref) => [ref.kind, ref.text])).toEqual([
      ["reference", "@wiki:project:infra/runbooks/deploy"],
      ["wikilink", "[[runbooks/rollback|Rollback]]"],
    ]);
  });

  it("finds a reference by page id", () => {
    expect(refsIn("Ask @wiki:wp-3f9a0c1d2e4b.")[0]?.text).toBe("@wiki:wp-3f9a0c1d2e4b");
  });

  it("leaves prose punctuation after a reference out of it", () => {
    const [ref] = refsIn("Read @wiki:local/x/y.");
    expect(ref).toMatchObject({ kind: "reference", text: "@wiki:local/x/y" });
    expect(ref?.end).toBe("Read @wiki:local/x/y".length);
  });

  it("gives the offsets of each match", () => {
    const [ref] = refsIn("a [[Home]] b");
    expect(ref).toMatchObject({ start: 2, end: 10 });
  });

  it("does not take a single bracket pair for a wikilink", () => {
    expect(refsIn("[single] and [[]]")).toEqual([]);
  });

  it("finds nothing in plain text", () => {
    expect(refsIn("no links here")).toEqual([]);
  });
});

describe("hintLineRefs", () => {
  it("reads the references on the hint line only", () => {
    const text = `Do the task.\n\n(Wiki pages @wiki:project:infra/runbooks/deploy, @wiki:wp-3f9a0c1d2e4b: ${wikiHintMarker} for each.)\nSee @wiki:local/glossary too.`;
    expect(hintLineRefs(text)).toEqual(["@wiki:project:infra/runbooks/deploy", "@wiki:wp-3f9a0c1d2e4b"]);
  });

  it("returns nothing when no line has the marker", () => {
    expect(hintLineRefs("@wiki:local/glossary")).toEqual([]);
  });
});

describe("markdownDest", () => {
  it("returns the destination of a Markdown link", () => {
    expect(markdownDest("[Go testing](wiki:global/go/testing)")).toBe("wiki:global/go/testing");
  });

  it("returns null for text that is not a Markdown link", () => {
    expect(markdownDest("plain text")).toBeNull();
  });
});
