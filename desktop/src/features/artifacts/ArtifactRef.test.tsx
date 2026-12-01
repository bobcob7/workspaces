import { act, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ArtifactSummary } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ArtifactRef, REFERENCE_REFETCH_MS } from "./ArtifactRef";

const summary = (id: string, overrides: Partial<ArtifactSummary> = {}): ArtifactSummary => ({
  id,
  reference: `@artifact:${id}`,
  name: `${id}.md`,
  title: null,
  kind: "markdown",
  contentType: "text/markdown; charset=utf-8",
  latest: 1,
  size: 10,
  createdAt: "2026-11-23T18:00:00Z",
  updatedAt: "2026-11-23T18:00:00Z",
  createdBy: { kind: "person", workspace: null, name: null },
  threads: { open: 0, resolved: 0, detached: 0 },
  ...overrides,
});

const old = summary("art-00000001", { title: "Old" });
const fresh = summary("art-00000002", { title: "Fresh" });

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
});

afterEach(() => {
  vi.useRealTimers();
});

describe("ArtifactRef", () => {
  it("refetches the list when a reference is missing from the loaded list, and then shows its title", async () => {
    const artifactList = vi.fn().mockResolvedValueOnce([old]).mockResolvedValue([old, fresh]);
    const store = testStore({ api: fakeApi({ artifactList }) });
    renderWithStore(<ArtifactRef id="art-00000002" rev={null} raw="@artifact:art-00000002" />, store);

    await screen.findByRole("link", { name: "@artifact:art-00000002" });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS);
    });

    expect(await screen.findByRole("link", { name: "Fresh" })).toBeInTheDocument();
    expect(artifactList).toHaveBeenCalledTimes(2);
  });

  it("refetches at most once for many missing references", async () => {
    const artifactList = vi.fn(async () => [old]);
    const store = testStore({ api: fakeApi({ artifactList }) });
    renderWithStore(
      <>
        <ArtifactRef id="art-0000000a" rev={null} raw="@artifact:art-0000000a" />
        <ArtifactRef id="art-0000000b" rev={null} raw="@artifact:art-0000000b" />
        <ArtifactRef id="art-0000000c" rev={null} raw="@artifact:art-0000000c" />
      </>,
      store,
    );
    await screen.findAllByRole("link");
    const before = artifactList.mock.calls.length;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS * 2);
    });

    expect(artifactList).toHaveBeenCalledTimes(before + 1);
  });

  it("renders a clickable unresolved link that opens the artifact", async () => {
    const artifactList = vi.fn(async () => [old]);
    const store = testStore({ api: fakeApi({ artifactList }) });
    renderWithStore(<ArtifactRef id="art-0000000a" rev={3} raw="@artifact:art-0000000a/r3" />, store);

    await userEvent.click(await screen.findByRole("link", { name: "@artifact:art-0000000a/r3" }));

    expect(store.getState().artifacts.selected).toBe("art-0000000a");
    expect(store.getState().artifacts.requestedRev).toBe(3);
  });
});
