import { describe, expect, it } from "vitest";
import { slugify, validPagePath, validTag } from "./slug";

describe("slugify", () => {
  const cases: readonly (readonly [string, string])[] = [
    ["Deploy runbook", "deploy-runbook"],
    ["Café Déjà vu", "cafe-deja-vu"],
    ["Ünïcode ÖK", "unicode-ok"],
    ["  --Hello!! World--  ", "hello-world"],
    ["日本語", "page"],
    ["", "page"],
    ["a".repeat(100), "a".repeat(64)],
    ["a".repeat(64), "a".repeat(64)],
    ["a".repeat(65), "a".repeat(64)],
    [`${"a".repeat(63)}-b`, "a".repeat(63)],
    ["ab-".repeat(30), `${"ab-".repeat(21)}a`],
  ];

  it.each(cases)("turns %j into %j", (title, want) => {
    expect(slugify(title)).toBe(want);
  });
});

describe("validPagePath", () => {
  it("accepts lower-case segments joined by slashes", () => {
    expect(validPagePath("runbooks/deploy")).toBe(true);
  });

  it("rejects upper case, empty and dot-led segments", () => {
    expect(validPagePath("Runbooks")).toBe(false);
    expect(validPagePath("")).toBe(false);
    expect(validPagePath("a//b")).toBe(false);
    expect(validPagePath("a/../b")).toBe(false);
    expect(validPagePath("a/.hidden")).toBe(false);
  });

  it("rejects a .md suffix", () => {
    expect(validPagePath("notes.md")).toBe(false);
  });

  it("rejects more than eight segments", () => {
    expect(validPagePath("a/b/c/d/e/f/g/h")).toBe(true);
    expect(validPagePath("a/b/c/d/e/f/g/h/i")).toBe(false);
  });

  it("rejects a path over 200 characters", () => {
    expect(validPagePath(`${"a".repeat(200)}`)).toBe(false);
    expect(validPagePath(["a", "b", "c", "d"].map((name) => name.repeat(64)).join("/"))).toBe(false);
  });
});

describe("validTag", () => {
  it("accepts lower-case tags with dashes, underscores and slashes", () => {
    expect(validTag("ops/on-call_v2")).toBe(true);
  });

  it("rejects a tag that starts with a dash or has a space", () => {
    expect(validTag("-ops")).toBe(false);
    expect(validTag("on call")).toBe(false);
  });
});
