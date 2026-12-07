import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Artifact, ArtifactSummary } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { ArtifactsActions, artifactPickerId } from "./ArtifactsActions";
import { ArtifactsList, visibleArtifacts } from "./ArtifactsList";
import { artifactSearchChanged } from "./artifactsSlice";

const summary = (overrides: Partial<ArtifactSummary>): ArtifactSummary => ({
  id: "art-00000001",
  reference: "@artifact:art-00000001",
  name: "pitch.md",
  title: null,
  kind: "markdown",
  contentType: "text/markdown; charset=utf-8",
  latest: 1,
  size: 2311,
  createdAt: "2026-11-23T18:00:00Z",
  updatedAt: "2026-11-23T18:00:00Z",
  createdBy: { kind: "person", workspace: null, name: null },
  threads: { open: 0, resolved: 0, detached: 0 },
  ...overrides,
});

const asArtifact = (item: ArtifactSummary): Artifact => ({ ...item, revisions: [] });

const login = summary({ id: "art-00000002", name: "login-error.png", kind: "image", contentType: "image/png" });
const pitch = summary({
  id: "art-00000001",
  title: "Pitch: cache sharing",
  latest: 2,
  threads: { open: 2, resolved: 1, detached: 1 },
  createdBy: { kind: "agent", workspace: "pitch-ab12cd34", name: "pitch" },
});
const log = summary({ id: "art-00000003", name: "build.log", kind: "text", contentType: "text/plain" });

const renderList = (items: readonly ArtifactSummary[], extra: Parameters<typeof fakeApi>[0] = {}) => {
  const store = testStore({ api: fakeApi({ artifactList: vi.fn(async () => items), ...extra }) });
  renderWithStore(
    <>
      <ArtifactsActions />
      <ArtifactsList />
    </>,
    store,
  );
  return store;
};

/** A paste event carrying one image, as the browser sends it. */
const imagePaste = () => ({
  items: [{ kind: "file", type: "image/png", getAsFile: () => new File(["png"], "", { type: "image/png" }) }],
});

describe("visibleArtifacts", () => {
  const items = [login, pitch, log];

  it("keeps every artifact under All and an empty search", () => {
    expect(visibleArtifacts(items, "all", "")).toEqual(items);
  });

  it("keeps one kind under its chip", () => {
    expect(visibleArtifacts(items, "markdown", "")).toEqual([pitch]);
  });

  it("matches the search against the name and the title", () => {
    expect(visibleArtifacts(items, "all", "CACHE")).toEqual([pitch]);
    expect(visibleArtifacts(items, "all", "build")).toEqual([log]);
    expect(visibleArtifacts(items, "all", "nothing")).toEqual([]);
  });
});

describe("ArtifactsList", () => {
  it("loads the list when it opens, with the store empty", async () => {
    const artifactList = vi.fn(async () => [pitch, login]);
    const store = testStore({ api: fakeApi({ artifactList }) });
    renderWithStore(<ArtifactsList />, store);
    expect(store.getState().artifacts.items).toEqual([]);
    expect(await screen.findByRole("option", { name: /Pitch: cache sharing/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /login-error.png/ })).toBeInTheDocument();
    expect(artifactList).toHaveBeenCalledWith(null, null);
  });

  it("shows a skeleton rather than an empty message during the first load", () => {
    const artifactList = vi.fn(() => new Promise<ArtifactSummary[]>(() => undefined));
    renderWithStore(<ArtifactsList />, testStore({ api: fakeApi({ artifactList }) }));

    expect(screen.getByRole("status", { name: "Loading artifacts" })).toBeInTheDocument();
    expect(screen.queryByText(/No artifacts yet/)).not.toBeInTheDocument();
  });

  it("explains how to add the first artifact when the list is empty, with an Upload… button", async () => {
    renderList([]);

    expect(await screen.findByText("No artifacts yet")).toBeInTheDocument();
    expect(screen.getByText("Upload a file, drop one here, or paste an image.")).toBeInTheDocument();
  });

  it("opens the file picker from the empty state's Upload… button", async () => {
    renderList([]);
    await screen.findByText("No artifacts yet");
    const picker = document.getElementById(artifactPickerId) as HTMLInputElement;
    const open = vi.spyOn(picker, "click").mockImplementation(() => undefined);

    // The top bar and the empty state each have an Upload… button; the empty state's comes second.
    await userEvent.click(screen.getAllByRole("button", { name: "Upload…" })[1] as HTMLElement);

    expect(open).toHaveBeenCalledTimes(1);
  });

  it("says no artifact matches when the search or kind hides them all", async () => {
    const store = renderList([pitch]);
    await screen.findByRole("option", { name: /Pitch: cache sharing/ });

    store.dispatch(artifactSearchChanged("nothing"));

    expect(await screen.findByText("No artifacts match")).toBeInTheDocument();
    expect(screen.getByText("Try another search or kind.")).toBeInTheDocument();
  });

  it("shows each artifact by its title, with its kind, revision and threads", async () => {
    renderList([login, pitch]);
    const row = await screen.findByRole("option", { name: /Pitch: cache sharing/ });
    expect(row).toHaveTextContent("Document");
    expect(row).toHaveTextContent("r2");
    expect(row).toHaveTextContent("2 open · 1 detached");
    expect(screen.getByRole("option", { name: /login-error.png/ })).toHaveTextContent("you");
  });

  it("marks the chosen kind chip as pressed", async () => {
    renderList([pitch]);
    await screen.findByRole("option", { name: /Pitch: cache sharing/ });

    expect(screen.getByRole("button", { name: "All" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Images" })).toHaveAttribute("aria-pressed", "false");
  });

  it("filters by kind when a chip is chosen", async () => {
    const store = renderList([login, pitch, log]);
    await screen.findByRole("option", { name: /build.log/ });
    await userEvent.click(screen.getByRole("button", { name: "Text" }));
    expect(store.getState().artifacts.filter).toBe("text");
    expect(screen.getByRole("button", { name: "Text" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("listbox", { name: "Artifacts" })).toHaveTextContent("build.log");
    expect(screen.queryByText("Pitch: cache sharing")).not.toBeInTheDocument();
  });

  it("filters by the search after a pause", async () => {
    renderList([pitch, log]);
    await screen.findByRole("option", { name: /Pitch: cache sharing/ });

    await userEvent.type(screen.getByRole("searchbox", { name: "Search artifacts" }), "build");

    await waitFor(() => expect(screen.queryByText("Pitch: cache sharing")).not.toBeInTheDocument());
    expect(screen.getByRole("option", { name: /build.log/ })).toBeInTheDocument();
  });

  it("gives the chips the class the phone layout sizes", async () => {
    renderList([pitch]);
    await screen.findByRole("option", { name: /Pitch: cache sharing/ });

    expect(screen.getByRole("button", { name: "Text" })).toHaveClass("chip");
  });

  it("gives the Upload… button the class the phone layout sizes", () => {
    renderWithStore(<ArtifactsActions />, testStore());

    expect(screen.getByRole("button", { name: "Upload…" })).toHaveClass("upload");
  });

  it("selects a row when it is clicked", async () => {
    const store = renderList([pitch]);
    await userEvent.click(await screen.findByRole("option", { name: /Pitch: cache sharing/ }));
    expect(store.getState().artifacts.selected).toBe("art-00000001");
  });

  it("shows the drop zone as an active target while a file is dragged over the list", async () => {
    renderList([pitch]);
    await screen.findByRole("option", { name: /Pitch: cache sharing/ });
    const zone = screen.getByRole("note");
    expect(zone).not.toHaveClass("dropActive");

    fireEvent.dragEnter(screen.getByRole("listbox", { name: "Artifacts" }), { dataTransfer: { types: ["Files"] } });
    expect(zone).toHaveClass("dropActive");

    fireEvent.dragLeave(screen.getByRole("listbox", { name: "Artifacts" }), { relatedTarget: document.body });
    expect(zone).not.toHaveClass("dropActive");
  });

  it("uploads files dropped on the list and selects the one made last", async () => {
    const artifactAdd = vi.fn(async () => asArtifact(pitch));
    const store = renderList([], { artifactAdd, artifactList: vi.fn(async () => [pitch]) });
    await screen.findByRole("option", { name: /Pitch: cache sharing/ });
    const file = new File(["# Pitch"], "pitch.md", { type: "text/markdown" });
    fireEvent.drop(screen.getByRole("listbox", { name: "Artifacts" }), {
      dataTransfer: { files: [file], types: ["Files"] },
    });
    await waitFor(() => expect(store.getState().artifacts.selected).toBe("art-00000001"));
    expect(artifactAdd).toHaveBeenCalledWith("pitch.md", null, expect.any(String));
  });

  it("uploads an image pasted while focus is in the list", async () => {
    const artifactAdd = vi.fn(async () => asArtifact(login));
    const store = renderList([], { artifactAdd, artifactList: vi.fn(async () => [login]) });
    await screen.findByRole("option", { name: /login-error.png/ });

    fireEvent.paste(screen.getByRole("searchbox", { name: "Search artifacts" }), { clipboardData: imagePaste() });

    await waitFor(() => expect(artifactAdd).toHaveBeenCalled());
    expect(artifactAdd).toHaveBeenCalledWith(expect.stringMatching(/^pasted-\d{8}-\d{6}\.png$/), null, expect.any(String));
    expect(store.getState().artifacts.selected).toBe("art-00000002");
  });

  it("ignores an image pasted outside the list", async () => {
    const artifactAdd = vi.fn(async () => asArtifact(login));
    const store = renderList([], { artifactAdd, artifactList: vi.fn(async () => [login]) });
    await screen.findByRole("option", { name: /login-error.png/ });

    fireEvent.paste(document.body, { clipboardData: imagePaste() });
    // An upload starts synchronously (its row appears) and reaches the API a tick later.
    await new Promise((resolve) => setTimeout(resolve, 20));

    expect(store.getState().artifacts.uploads).toEqual([]);
    expect(artifactAdd).not.toHaveBeenCalled();
  });

  it("uploads files chosen in the picker", async () => {
    const artifactAdd = vi.fn(async () => asArtifact(log));
    renderList([], { artifactAdd, artifactList: vi.fn(async () => [log]) });
    await screen.findByRole("option", { name: /build.log/ });
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;
    await userEvent.upload(input, new File(["ok"], "build.log", { type: "text/plain" }));
    await waitFor(() => expect(artifactAdd).toHaveBeenCalledWith("build.log", null, "b2s="));
  });

  it("shows each upload as a determinate progress bar that fills as its batch's files settle", async () => {
    // The first file stores; the second never settles, so the batch stays half done.
    const artifactAdd = vi
      .fn<(...args: unknown[]) => Promise<Artifact>>()
      .mockResolvedValueOnce(asArtifact(log))
      .mockImplementation(() => new Promise<Artifact>(() => undefined));
    renderList([log], { artifactAdd, artifactList: vi.fn(async () => [log]) });
    await screen.findByRole("option", { name: /build.log/ });
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;

    await userEvent.upload(input, [
      new File(["ok"], "screenshot-fit.png", { type: "image/png" }),
      new File(["ok"], "notes.txt", { type: "text/plain" }),
    ]);

    expect(await screen.findByText("Uploading screenshot-fit.png…")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole("progressbar", { name: "Uploading screenshot-fit.png" })).toHaveAttribute("aria-valuenow", "1"),
    );
    expect(screen.getByRole("progressbar", { name: "Uploading screenshot-fit.png" })).toHaveAttribute("aria-valuemax", "2");
    expect(screen.getByRole("progressbar", { name: "Uploading notes.txt" })).toHaveAttribute("aria-valuenow", "1");
  });

  it("shows an upload failure inline, naming the file", async () => {
    renderList([log], {
      artifactAdd: vi.fn(() => Promise.reject({ code: "artifact_busy", message: "boom" })),
      artifactList: vi.fn(async () => [log]),
    });
    await screen.findByRole("option", { name: /build.log/ });
    const input = document.querySelector('input[type="file"]') as HTMLInputElement;

    await userEvent.upload(input, new File(["ok"], "build.log", { type: "text/plain" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("build.log: boom");
  });

  it("shows a load failure with Retry, and loads the list again on Retry", async () => {
    const artifactList = vi
      .fn()
      .mockRejectedValueOnce({ code: "daemon_down", message: "daemon down" })
      .mockResolvedValue([pitch]);
    renderWithStore(<ArtifactsList />, testStore({ api: fakeApi({ artifactList }) }));

    expect(await screen.findByRole("alert")).toHaveTextContent("Couldn't load artifacts");
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(await screen.findByRole("option", { name: /Pitch: cache sharing/ })).toBeInTheDocument();
    expect(artifactList).toHaveBeenCalledTimes(2);
  });
});
