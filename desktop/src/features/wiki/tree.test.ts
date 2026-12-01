import { describe, expect, it } from "vitest";
import type { WikiPageSummary } from "./wikiTypes";
import { buildTree } from "./tree";

const page = (path: string): WikiPageSummary => ({
  id: `wp-${path.replace(/[^a-z0-9]/g, "").padEnd(12, "0").slice(0, 12)}`,
  scope: "local",
  path,
  ref: `@wiki:local/${path}`,
  title: `Title of ${path}`,
  tags: [],
  updated_at: "2026-11-30T12:00:00Z",
  etag: "e",
  stale: false,
});

describe("buildTree", () => {
  it("nests pages under their folders", () => {
    const [folder] = buildTree([page("runbooks/deploy"), page("runbooks/rollback")]);
    expect(folder).toMatchObject({ name: "runbooks", path: "runbooks", page: null });
    expect(folder?.children.map((child) => child.name)).toEqual(["deploy", "rollback"]);
    expect(folder?.children[0]?.path).toBe("runbooks/deploy");
  });

  it("sorts siblings by name at every level", () => {
    const roots = buildTree([page("zeta"), page("runbooks/b"), page("alpha"), page("runbooks/a")]);
    expect(roots.map((node) => node.name)).toEqual(["alpha", "runbooks", "zeta"]);
    expect(roots[1]?.children.map((node) => node.name)).toEqual(["a", "b"]);
  });

  it("keeps a page that is also a folder, with its children", () => {
    const [node] = buildTree([page("runbooks"), page("runbooks/deploy")]);
    expect(node?.page?.path).toBe("runbooks");
    expect(node?.children.map((child) => child.name)).toEqual(["deploy"]);
  });

  it("gives a folder no page when only its children are pages", () => {
    const [node] = buildTree([page("runbooks/deploy")]);
    expect(node?.page).toBeNull();
  });

  it("returns no nodes for no pages", () => {
    expect(buildTree([])).toEqual([]);
  });
});
