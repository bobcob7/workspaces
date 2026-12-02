import { describe, expect, it } from "vitest";
import type { Repo } from "../../api";
import { entry } from "../../test/fixtures";
import { liveWorkspaces } from "./liveWorkspaces";

const repo: Repo = { id: "github.com/o/a", path: "a", ref: null, refKind: null };

describe("liveWorkspaces", () => {
  it("lists local workspaces that have a repo, once each", () => {
    const found = liveWorkspaces([
      entry({ key: "a", name: "alpha", workspaceId: "ws-a", repos: [repo] }),
      entry({ key: "a-shell", kind: "shell", name: "alpha shell", workspaceId: "ws-a", repos: [repo] }),
      entry({ key: "b", name: "beta", workspaceId: "ws-b", repos: [repo] }),
    ]);
    expect(found).toEqual([
      { id: "ws-a", name: "alpha" },
      { id: "ws-b", name: "beta" },
    ]);
  });

  it("leaves out entries with no workspace, no repo, or another environment", () => {
    expect(
      liveWorkspaces([
        entry({ key: "p", workspaceId: null, repos: [repo] }),
        entry({ key: "n", workspaceId: "ws-n", repos: [] }),
        entry({ key: "r", workspaceId: "ws-r", repos: [repo], environment: "build-box" }),
      ]),
    ).toEqual([]);
  });
});
