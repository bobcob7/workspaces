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

    await screen.findByRole("button", { name: "Open artifact Artifact not found" });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS);
    });

    expect(await screen.findByRole("button", { name: "Open artifact Fresh" })).toBeInTheDocument();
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
    await screen.findAllByRole("button");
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

    await userEvent.click(await screen.findByRole("button", { name: "Open artifact Artifact not found" }));

    expect(store.getState().artifacts.selected).toBe("art-0000000a");
    expect(store.getState().artifacts.requestedRev).toBe(3);
  });

  /** Renders one unresolved reference and lets the first, immediate load settle. */
  const renderMissing = async (artifactList: () => Promise<readonly ArtifactSummary[]>): Promise<{ unmount: () => void }> => {
    const store = testStore({ api: fakeApi({ artifactList }) });
    const view = renderWithStore(<ArtifactRef id="art-0000000a" rev={null} raw="@artifact:art-0000000a" />, store);
    await screen.findByRole("button", { name: "Open artifact Artifact not found" });
    return view;
  };

  it("does not load again after it unmounts inside the throttle window", async () => {
    const artifactList = vi.fn(async () => [old]);
    const { unmount } = await renderMissing(artifactList);
    await userEvent.click(screen.getByRole("button"));
    const before = artifactList.mock.calls.length;

    unmount();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS * 3);
    });

    expect(artifactList).toHaveBeenCalledTimes(before);
  });

  it("refetches after the window ends for a click inside it", async () => {
    const artifactList = vi.fn(async () => [old]);
    await renderMissing(artifactList);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS);
    });
    const before = artifactList.mock.calls.length;

    await userEvent.click(screen.getByRole("button"));
    expect(artifactList).toHaveBeenCalledTimes(before);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS);
    });

    expect(artifactList).toHaveBeenCalledTimes(before + 1);
  });

  it("clears the click's timer when it unmounts before the window ends", async () => {
    const artifactList = vi.fn(async () => [old]);
    const { unmount } = await renderMissing(artifactList);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS);
    });
    await userEvent.click(screen.getByRole("button"));
    const before = artifactList.mock.calls.length;

    unmount();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS * 3);
    });

    expect(artifactList).toHaveBeenCalledTimes(before);
  });

  it("does not fetch twice for a click while a newer load is running", async () => {
    let release: (items: ArtifactSummary[]) => void = () => undefined;
    const artifactList = vi
      .fn()
      .mockResolvedValueOnce([old])
      .mockImplementation(() => new Promise<ArtifactSummary[]>((resolve) => (release = resolve)));
    await renderMissing(artifactList);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS);
    });
    const running = artifactList.mock.calls.length;

    await userEvent.click(screen.getByRole("button"));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS * 2);
    });
    expect(artifactList).toHaveBeenCalledTimes(running);

    await act(async () => release([old]));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REFERENCE_REFETCH_MS * 2);
    });
    expect(artifactList).toHaveBeenCalledTimes(running);
  });
});
