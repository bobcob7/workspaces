import { lastNotice } from "../ui/uiSlice";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api, type Artifact, type ArtifactContent, type ArtifactSummary, type CommentList } from "../../api";
import { fakeApi, testStore } from "../../test/fixtures";
import { renderWithStore } from "../../test/render";
import { WIDE_QUERY } from "../../styles/breakpoints";
import { ArtifactsPane } from "./ArtifactsPane";
import { artifactLinkOpened, artifactSelected, loadArtifacts } from "./artifactsSlice";

const summary = (overrides: Partial<ArtifactSummary>): ArtifactSummary => ({
  id: "art-00000002",
  reference: "@artifact:art-00000002",
  name: "login-error.png",
  title: null,
  kind: "image",
  contentType: "image/png",
  latest: 1,
  size: 126,
  createdAt: "2026-11-23T18:00:00Z",
  updatedAt: "2026-11-23T18:00:00Z",
  createdBy: { kind: "person", workspace: null, name: null },
  threads: { open: 0, resolved: 0, detached: 0 },
  ...overrides,
});

const image = summary({});
const log = summary({ id: "art-00000003", name: "build.log", kind: "text", contentType: "text/plain" });
const pitch = summary({
  id: "art-00000001",
  name: "pitch.md",
  title: "Pitch: cache sharing",
  kind: "markdown",
  contentType: "text/markdown; charset=utf-8",
  latest: 2,
});

const asArtifact = (item: ArtifactSummary, revisions: Artifact["revisions"]): Artifact => ({ ...item, revisions });

const revision = (rev: number, contentType: string) => ({
  rev,
  contentType,
  size: 126,
  sha256: "0".repeat(64),
  createdAt: "2026-11-23T18:00:00Z",
  createdBy: { kind: "person" as const, workspace: null, name: null },
  note: null,
});

const content = (overrides: Partial<ArtifactContent>): ArtifactContent => ({
  rev: 1,
  contentType: "image/png",
  size: 126,
  dataBase64: "iVBORw0KGgo=",
  ...overrides,
});

const noComments = (id: string): CommentList => ({ artifactId: id, latest: 1, threads: [] });

const renderPane = (items: readonly ArtifactSummary[], selected: string, overrides: Parameters<typeof fakeApi>[0] = {}) => {
  const store = testStore({ api: fakeApi(overrides) });
  store.dispatch(loadArtifacts.fulfilled(items, "req", undefined));
  store.dispatch(artifactSelected(selected));
  renderWithStore(<ArtifactsPane />, store);
  return store;
};

/** Only the wide breakpoint can match, so the comment margin sits beside the content when `wide` is true. */
const stubBreakpoint = (wide: boolean): void => {
  window.matchMedia = ((query: string) => ({
    matches: wide && query === WIDE_QUERY,
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
};

/** Picks a revision in the Revision menu of the pane header. */
const pickRevision = async (rev: number): Promise<void> => {
  await userEvent.click(screen.getByRole("combobox", { name: "Revision" }));
  await userEvent.click(await screen.findByRole("option", { name: new RegExp(`^r${rev}\\b`) }));
};

/** The Revision menu shows this revision. */
const expectRevisionShown = (rev: number): void => {
  expect(screen.getByRole("combobox", { name: "Revision" })).toHaveTextContent(new RegExp(`^r${rev}\\b`));
};

/** Opens the header's ⋯ menu and chooses Delete…. */
const chooseDeleteFromMenu = async (): Promise<void> => {
  await userEvent.click(screen.getByRole("button", { name: "More actions" }));
  await userEvent.click(await screen.findByRole("menuitem", { name: "Delete…" }));
};

beforeEach(() => {
  localStorage.clear();
  stubBreakpoint(true);
  vi.spyOn(api, "artifactComments").mockImplementation(async (id) => noComments(id));
});

afterEach(() => {
  vi.restoreAllMocks();
  Reflect.deleteProperty(window, "matchMedia");
});

describe("ArtifactsPane", () => {
  it("asks for a selection when no artifact is selected", () => {
    renderWithStore(<ArtifactsPane />, testStore());

    expect(screen.getByText("Select an artifact")).toBeInTheDocument();
  });

  it("shows the latest revision of the selected image", async () => {
    const shown = asArtifact(image, [revision(1, "image/png")]);
    const read = vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    vi.spyOn(api, "artifactShow").mockResolvedValue(shown);
    renderPane([image], image.id);

    // The first render of the pane's header and menus can pass the default 1 s on a loaded machine.
    expect(await screen.findByRole("img", { name: "login-error.png" }, { timeout: 4000 })).toBeInTheDocument();
    expect(read).toHaveBeenCalledWith(image.id, 1);
  });

  it("reads the revision chosen in the picker", async () => {
    const revisions = [revision(1, "image/png"), revision(2, "image/png")];
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact({ ...image, latest: 2 }, revisions));
    const read = vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) => content({ rev: rev ?? 1 }));
    renderPane([image], image.id);
    await screen.findByRole("img", { name: "login-error.png" });

    await pickRevision(1);

    await waitFor(() => expect(read).toHaveBeenLastCalledWith(image.id, 1));
  });

  it("shows a text artifact as its text", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(log, [revision(1, "text/plain")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(
      content({ rev: 1, contentType: "text/plain", dataBase64: btoa("step 1 ok\nstep 2 failed") }),
    );
    renderPane([log], log.id);

    expect(await screen.findByText(/step 2 failed/)).toBeInTheDocument();
  });

  it("posts a comment on the whole image", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    const post = vi.spyOn(api, "artifactCommentAdd").mockResolvedValue({
      thread: { id: "t5", anchor: null, resolved: false, resolvedAt: null, resolvedBy: null, comments: [] },
      comment: { id: "c6", author: { kind: "person", workspace: null, name: null }, body: "Looks wrong", createdAt: "2026-11-23T18:10:00Z" },
    });
    renderPane([image], image.id);
    await screen.findByRole("img", { name: "login-error.png" });

    await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));
    await userEvent.type(screen.getByRole("textbox", { name: "Comment" }), "Looks wrong");
    await userEvent.click(screen.getByRole("button", { name: "Post" }));

    await waitFor(() => expect(post).toHaveBeenCalledWith(image.id, "Looks wrong", null, null));
  });

  it("opens the whole-artifact comment in a dialog beside its button, focused, for an image", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    renderPane([image], image.id);
    await screen.findByRole("img", { name: "login-error.png" });

    await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));

    const dialog = await screen.findByRole("dialog", { name: "New comment" });
    expect(within(dialog).getByRole("textbox", { name: "Comment" })).toHaveFocus();
  });

  it("opens the whole-artifact comment for a text artifact", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(log, [revision(1, "text/plain")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(
      content({ rev: 1, contentType: "text/plain", dataBase64: btoa("step 1 ok") }),
    );
    renderPane([log], log.id);
    await screen.findByText(/step 1 ok/);

    await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));

    expect(await screen.findByRole("dialog", { name: "New comment" })).toBeInTheDocument();
  });

  it("shows no composer until a comment is started on a text artifact", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(log, [revision(1, "text/plain")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(
      content({ rev: 1, contentType: "text/plain", dataBase64: btoa("step 1 ok") }),
    );
    renderPane([log], log.id);
    await screen.findByText(/step 1 ok/);

    expect(screen.queryByRole("textbox", { name: "Comment" })).toBeNull();
  });

  it("opens a comment on a selected Markdown block in a dialog, focused", async () => {
    const markdown = "text/markdown; charset=utf-8";
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, [revision(1, markdown), revision(2, markdown)]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 2, contentType: markdown, dataBase64: btoa("Today the cache is shared.\n") }));
    renderPane([pitch], pitch.id);
    await screen.findByText("Today the cache is shared.");
    const range = document.createRange();
    range.selectNodeContents(document.querySelector("p") as HTMLParagraphElement);
    window.getSelection()?.removeAllRanges();
    window.getSelection()?.addRange(range);
    fireEvent.mouseUp(screen.getByRole("article", { name: "Document" }));

    await userEvent.click(screen.getByRole("button", { name: "Comment" }));

    const dialog = await screen.findByRole("dialog", { name: "New comment" });
    expect(within(dialog).getByRole("textbox", { name: "Comment" })).toHaveFocus();
  });

  it("closes the comment dialog when Escape is pressed", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    renderPane([image], image.id);
    await screen.findByRole("img", { name: "login-error.png" });
    await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));
    await screen.findByRole("dialog", { name: "New comment" });

    await userEvent.keyboard("{Escape}");

    expect(screen.queryByRole("dialog", { name: "New comment" })).toBeNull();
  });

  it("closes the comment dialog when another revision is shown", async () => {
    const markdown = "text/markdown; charset=utf-8";
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, [revision(1, markdown), revision(2, markdown)]));
    vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) =>
      content({ rev: rev ?? 2, contentType: markdown, dataBase64: btoa("# Pitch\n") }),
    );
    renderPane([pitch], pitch.id);
    await userEvent.click(await screen.findByRole("button", { name: "Comment on the whole artifact" }));
    await screen.findByRole("dialog", { name: "New comment" });

    // The open comment popover is modal, so the rest of the page is hidden from the accessibility tree meanwhile.
    await userEvent.click(screen.getByRole("combobox", { name: "Revision", hidden: true }));
    await userEvent.click(await screen.findByRole("option", { name: /^r1\b/, hidden: true }));

    await waitFor(() => expect(screen.queryByRole("dialog", { name: "New comment" })).toBeNull());
  });

  it("closes the comment dialog after the comment is posted", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    const post = vi.spyOn(api, "artifactCommentAdd").mockResolvedValue({
      thread: { id: "t5", anchor: null, resolved: false, resolvedAt: null, resolvedBy: null, comments: [] },
      comment: { id: "c6", author: { kind: "person", workspace: null, name: null }, body: "Looks wrong", createdAt: "2026-11-23T18:10:00Z" },
    });
    renderPane([image], image.id);
    await screen.findByRole("img", { name: "login-error.png" });
    await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));
    await userEvent.type(await screen.findByRole("textbox", { name: "Comment" }), "Looks wrong");

    await userEvent.click(screen.getByRole("button", { name: "Post" }));

    await waitFor(() => expect(screen.queryByRole("dialog", { name: "New comment" })).toBeNull());
    expect(post).toHaveBeenCalledWith(image.id, "Looks wrong", null, null);
  });

  it("highlights an open thread's quote in a Markdown artifact", async () => {
    const text = "# Pitch\n\nToday the cache is shared.\n";
    vi.spyOn(api, "artifactShow").mockResolvedValue(
      asArtifact(pitch, [revision(1, "text/markdown; charset=utf-8"), revision(2, "text/markdown; charset=utf-8")]),
    );
    vi.spyOn(api, "artifactRead").mockResolvedValue(
      content({ rev: 2, contentType: "text/markdown; charset=utf-8", dataBase64: btoa(text) }),
    );
    vi.spyOn(api, "artifactComments").mockResolvedValue({
      artifactId: pitch.id,
      latest: 2,
      threads: [
        {
          id: "t1",
          anchor: { rev: 2, start: 0, end: 16, lineStart: 3, lineEnd: 3, quote: "cache is shared", prefix: "", suffix: ".", state: "anchored" },
          resolved: false,
          resolvedAt: null,
          resolvedBy: null,
          comments: [{ id: "c1", author: { kind: "person", workspace: null, name: null }, body: "Shared how?", createdAt: "2026-11-23T18:20:00Z" }],
        },
      ],
    });
    renderPane([pitch], pitch.id);

    expect(await screen.findByText("Shared how?")).toBeInTheDocument();
    expect(document.querySelector('mark[data-thread="t1"]')).toHaveTextContent("cache is shared");
  });

  it("puts the comment margin beside the content on a wide screen, and keeps the splitter's size", async () => {
    localStorage.setItem("ws.layout.artifactMarginWidth", "320");
    const markdown = "text/markdown; charset=utf-8";
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, [revision(1, markdown), revision(2, markdown)]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 2, contentType: markdown, dataBase64: btoa("# Pitch\n") }));
    renderPane([pitch], pitch.id);

    expect(await screen.findByRole("separator", { name: "Resize comments" })).toHaveAttribute("aria-valuenow", "320");
  });

  it("stacks the comment margin below the content behind a Comments button on a narrow screen", async () => {
    stubBreakpoint(false);
    const markdown = "text/markdown; charset=utf-8";
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, [revision(1, markdown), revision(2, markdown)]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 2, contentType: markdown, dataBase64: btoa("# Pitch\n") }));
    renderPane([pitch], pitch.id);

    const toggle = await screen.findByRole("button", { name: "Comments (0)" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("separator", { name: "Resize comments" })).not.toBeInTheDocument();
    await userEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(toggle).toHaveAttribute("aria-expanded", "true");
  });

  it("offers the whole-artifact comment as the primary action in the pane header", async () => {
    const markdown = "text/markdown; charset=utf-8";
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, [revision(1, markdown), revision(2, markdown)]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 2, contentType: markdown, dataBase64: btoa("# Pitch\n") }));
    renderPane([pitch], pitch.id);

    const comment = await screen.findByRole("button", { name: "Comment on the whole artifact" });
    expect(comment.closest("header")).not.toBeNull();
  });

  it("asks to confirm the delete in a dialog titled with the artifact's name", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    renderPane([image], image.id);
    await screen.findByRole("img", { name: "login-error.png" });

    await chooseDeleteFromMenu();

    expect(await screen.findByRole("dialog", { name: "Delete artifact login-error.png?" })).toBeInTheDocument();
  });

  it("removes the artifact after the user confirms the delete", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    const remove = vi.fn(async () => undefined);
    const store = renderPane([image], image.id, { artifactRemove: remove });
    await screen.findByRole("img", { name: "login-error.png" });

    await chooseDeleteFromMenu();
    const dialog = await screen.findByRole("dialog");
    await userEvent.click(within(dialog).getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(remove).toHaveBeenCalledWith(image.id));
    await waitFor(() => expect(store.getState().artifacts.selected).toBeNull());
  });

  describe("copy reference", () => {
    const openImage = async (): Promise<ReturnType<typeof renderPane>> => {
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
      vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
      const store = renderPane([image], image.id);
      await screen.findByRole("img", { name: "login-error.png" });
      return store;
    };

    afterEach(() => {
      vi.unstubAllGlobals();
    });

    it("says the reference was copied", async () => {
      const writeText = vi.fn(async () => undefined);
      vi.stubGlobal("navigator", { clipboard: { writeText } });
      const store = await openImage();

      await userEvent.click(screen.getByRole("button", { name: "Copy reference" }));

      await waitFor(() =>
        expect(lastNotice(store.getState())).toMatchObject({ severity: "info", message: "Copied @artifact:art-00000002" }),
      );
      expect(await screen.findByRole("button", { name: "Copied" })).toBeInTheDocument();
      expect(writeText).toHaveBeenCalledWith("@artifact:art-00000002");
    });

    it("says the copy failed when the clipboard rejects", async () => {
      vi.stubGlobal("navigator", { clipboard: { writeText: vi.fn(async () => Promise.reject(new Error("denied"))) } });
      const store = await openImage();

      await userEvent.click(screen.getByRole("button", { name: "Copy reference" }));

      await waitFor(() =>
        expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "Couldn't copy the reference" }),
      );
    });

    it("says the copy failed when there is no clipboard", async () => {
      vi.stubGlobal("navigator", {});
      const store = await openImage();

      await userEvent.click(screen.getByRole("button", { name: "Copy reference" }));

      await waitFor(() =>
        expect(lastNotice(store.getState())).toMatchObject({ severity: "error", message: "Couldn't copy the reference" }),
      );
    });
  });

  it("confirms the delete with a notice, returns a narrow screen to the list and shows the confirm button busy while the delete is pending", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    let finish: () => void = () => undefined;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    const store = renderPane([image], image.id, { artifactRemove: async () => pending });
    await screen.findByRole("img", { name: "login-error.png" });
    store.dispatch(artifactSelected(image.id));
    await chooseDeleteFromMenu();
    const dialog = await screen.findByRole("dialog");

    await userEvent.click(within(dialog).getByRole("button", { name: "Delete" }));

    expect(within(screen.getByRole("dialog")).getByRole("button", { name: "Delete" })).toBeDisabled();
    finish();
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(lastNotice(store.getState())).toMatchObject({ severity: "success", message: "Deleted login-error.png" });
    expect(store.getState().ui.narrowPane).toBe("list");
  });

  it("keeps the dialog open and shows the error inline when the delete fails", async () => {
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
    vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
    const store = renderPane([image], image.id, {
      artifactRemove: async () => Promise.reject({ code: "artifact_busy", message: "still in use" }),
    });
    await screen.findByRole("img", { name: "login-error.png" });
    await chooseDeleteFromMenu();
    await userEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Delete" }));

    await waitFor(() => expect(within(screen.getByRole("dialog")).getByRole("alert")).toHaveTextContent("still in use"));
    expect(store.getState().artifacts.selected).toBe(image.id);
  });

  it("says an older revision is read-only and goes back to the latest", async () => {
    const markdown = "text/markdown; charset=utf-8";
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, [revision(1, markdown), revision(2, markdown)]));
    vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) =>
      content({ rev: rev ?? 2, contentType: markdown, dataBase64: btoa("# Pitch\n") }),
    );
    renderPane([pitch], pitch.id);
    await screen.findByRole("button", { name: "Comment on the whole artifact" });
    expect(screen.queryByRole("status")).not.toBeInTheDocument();

    await pickRevision(1);

    expect(await screen.findByRole("status")).toHaveTextContent("Viewing r1, not the latest. Comments are read-only.");
    expect(screen.queryByRole("button", { name: "Comment on the whole artifact" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Go to latest" }));
    await waitFor(() => expect(screen.queryByRole("status")).not.toBeInTheDocument());
    expect(await screen.findByRole("button", { name: "Comment on the whole artifact" })).toBeInTheDocument();
    expectRevisionShown(2);
  });

  it("shows the error when the artifact can't be read", async () => {
    vi.spyOn(api, "artifactShow").mockRejectedValue({ code: "artifact_not_found", message: "no such artifact" });
    renderPane([image], image.id);

    expect(await screen.findByRole("alert")).toHaveTextContent("no such artifact");
  });

  it("doesn't show the previous revision's text while the chosen one loads", async () => {
    const revisions = [revision(1, "text/markdown; charset=utf-8"), revision(2, "text/markdown; charset=utf-8")];
    vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, revisions));
    let finishRev1: (value: ArtifactContent) => void = () => undefined;
    const rev1 = new Promise<ArtifactContent>((resolve) => {
      finishRev1 = resolve;
    });
    vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) =>
      rev === 2
        ? content({ rev: 2, contentType: "text/markdown; charset=utf-8", dataBase64: btoa("Latest draft text") })
        : rev1,
    );
    renderPane([pitch], pitch.id);
    await screen.findByText("Latest draft text");

    await pickRevision(1);

    expect(screen.queryByText("Latest draft text")).toBeNull();
    finishRev1(content({ rev: 1, contentType: "text/markdown; charset=utf-8", dataBase64: btoa("First draft text") }));
    expect(await screen.findByText("First draft text")).toBeInTheDocument();
  });
  describe("loading, errors and posting feedback", () => {
    const newComment = { id: "c9", author: { kind: "person" as const, workspace: null, name: null }, body: "Looks wrong", createdAt: "2026-11-23T18:10:00Z" };
    const newThread = { id: "t9", anchor: null, resolved: false, resolvedAt: null, resolvedBy: null, comments: [newComment] };

    it("says the artifact is loading until it arrives", async () => {
      let finish: (value: Artifact) => void = () => undefined;
      vi.spyOn(api, "artifactShow").mockReturnValue(new Promise<Artifact>((resolve) => (finish = resolve)));
      vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
      renderPane([image], image.id);

      expect(await screen.findByRole("progressbar", { name: "Loading artifact" })).toBeInTheDocument();
      finish(asArtifact(image, [revision(1, "image/png")]));
      await screen.findByRole("img", { name: "login-error.png" });
      expect(screen.queryByRole("progressbar", { name: "Loading artifact" })).not.toBeInTheDocument();
    });

    it("says the chosen revision is loading", async () => {
      const revisions = [revision(1, "image/png"), revision(2, "image/png")];
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact({ ...image, latest: 2 }, revisions));
      const rev1 = new Promise<ArtifactContent>(() => undefined);
      vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) => (rev === 1 ? rev1 : content({ rev: 2 })));
      renderPane([image], image.id);
      await screen.findByRole("img", { name: "login-error.png" });

      await pickRevision(1);

      expect(await screen.findByRole("progressbar", { name: "Loading r1" })).toBeInTheDocument();
    });

    it("offers Retry after the artifact can't be read, and loads it again", async () => {
      const show = vi
        .spyOn(api, "artifactShow")
        .mockRejectedValueOnce({ code: "artifact_busy", message: "try later" })
        .mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
      vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
      renderPane([image], image.id);
      expect(await screen.findByRole("alert")).toHaveTextContent("try later");

      await userEvent.click(screen.getByRole("button", { name: "Retry" }));

      expect(await screen.findByRole("img", { name: "login-error.png" })).toBeInTheDocument();
      expect(show).toHaveBeenCalledTimes(2);
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    });

    it("offers Retry when the artifact fails to load while the revision a link names loads fine", async () => {
      const revisions = [revision(1, "image/png"), revision(2, "image/png")];
      let finishRead: (value: ArtifactContent) => void = () => undefined;
      const show = vi
        .spyOn(api, "artifactShow")
        .mockRejectedValueOnce({ code: "artifact_busy", message: "try later" })
        .mockResolvedValue(asArtifact({ ...image, latest: 2 }, revisions));
      vi.spyOn(api, "artifactRead").mockImplementation(
        async (_id, rev) => new Promise<ArtifactContent>((resolve) => (finishRead = () => resolve(content({ rev: rev ?? 2 })))),
      );
      const store = testStore({ api: fakeApi() });
      store.dispatch(loadArtifacts.fulfilled([image], "req", undefined));
      store.dispatch(artifactLinkOpened({ id: image.id, rev: 1 }));
      renderWithStore(<ArtifactsPane />, store);
      await waitFor(() => expect(show).toHaveBeenCalledTimes(1));
      await screen.findByRole("alert");

      await act(async () => finishRead(content({ rev: 1 })));

      expect(await screen.findByRole("alert")).toHaveTextContent("try later");
      await userEvent.click(screen.getByRole("button", { name: "Retry" }));
      expect(await screen.findByRole("img", { name: "login-error.png" })).toBeInTheDocument();
    });

    it("returns to the revision a link names when the same link is opened again after picking another", async () => {
      const revisions = [revision(1, "image/png"), revision(2, "image/png")];
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact({ ...image, latest: 2 }, revisions));
      vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) => content({ rev: rev ?? 2 }));
      const store = testStore({ api: fakeApi() });
      store.dispatch(loadArtifacts.fulfilled([image], "req", undefined));
      store.dispatch(artifactLinkOpened({ id: image.id, rev: 1 }));
      renderWithStore(<ArtifactsPane />, store);
      await screen.findByRole("img", { name: "login-error.png" });
      await pickRevision(2);
      expectRevisionShown(2);

      act(() => {
        store.dispatch(artifactLinkOpened({ id: image.id, rev: 1 }));
      });

      await waitFor(() => expectRevisionShown(1));
    });

    it("goes back to the last revision that loaded when a revision can't be read", async () => {
      const revisions = [revision(1, "image/png"), revision(2, "image/png")];
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact({ ...image, latest: 2 }, revisions));
      vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) =>
        rev === 1 ? Promise.reject({ code: "artifact_gone", message: "r1 is gone" }) : content({ rev: 2 }),
      );
      renderPane([image], image.id);
      await screen.findByRole("img", { name: "login-error.png" });

      await pickRevision(1);

      expect(await screen.findByRole("alert")).toHaveTextContent("r1 is gone");
      expectRevisionShown(2);
      expect(screen.getByRole("img", { name: "login-error.png" })).toBeInTheDocument();
    });

    it("goes back to the last revision that loaded, not the latest, when a later choice can't be read", async () => {
      const revisions = [revision(1, "image/png"), revision(2, "image/png"), revision(3, "image/png")];
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact({ ...image, latest: 3 }, revisions));
      vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) =>
        rev === 1 ? Promise.reject({ code: "artifact_gone", message: "r1 is gone" }) : content({ rev: rev ?? 3 }),
      );
      renderPane([image], image.id);
      await screen.findByRole("img", { name: "login-error.png" });
      await pickRevision(2);
      await screen.findByText("Viewing r2, not the latest. Comments are read-only.");

      await pickRevision(1);

      expect(await screen.findByRole("alert")).toHaveTextContent("r1 is gone");
      expectRevisionShown(2);
    });

    it("shows no notice when another revision is chosen while a thread is active", async () => {
      const markdown = "text/markdown; charset=utf-8";
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(pitch, [revision(1, markdown), revision(2, markdown)]));
      vi.spyOn(api, "artifactRead").mockImplementation(async (_id, rev) =>
        content({ rev: rev ?? 2, contentType: markdown, dataBase64: btoa("# Pitch\n\nToday the cache is shared.\n") }),
      );
      vi.spyOn(api, "artifactComments").mockResolvedValue({
        artifactId: pitch.id,
        latest: 2,
        threads: [
          {
            id: "t1",
            anchor: { rev: 2, start: 0, end: 16, lineStart: 3, lineEnd: 3, quote: "cache is shared", prefix: "", suffix: ".", state: "anchored" },
            resolved: false,
            resolvedAt: null,
            resolvedBy: null,
            comments: [{ id: "c1", author: { kind: "person", workspace: null, name: null }, body: "Shared how?", createdAt: "2026-11-23T18:20:00Z" }],
          },
        ],
      });
      const store = renderPane([pitch], pitch.id);
      await screen.findByText("Shared how?");
      await userEvent.click(document.querySelector('mark[data-thread="t1"]') as HTMLElement);
      await waitFor(() => expect(document.querySelector('[data-thread-item="t1"]')?.className).toMatch(/itemActive/));
      expect(lastNotice(store.getState())).toBeNull();

      await pickRevision(1);

      await screen.findByText("Viewing r1, not the latest. Comments are read-only.");
      expect(lastNotice(store.getState())).toBeNull();
    });

    it("shows Posting… while the comment is sent, then confirms and activates the new thread", async () => {
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
      vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
      let finish: () => void = () => undefined;
      vi.spyOn(api, "artifactCommentAdd").mockImplementation(
        () => new Promise((resolve) => (finish = () => resolve({ thread: newThread, comment: newComment }))),
      );
      const store = renderPane([image], image.id);
      await screen.findByRole("img", { name: "login-error.png" });
      await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));
      await userEvent.type(await screen.findByRole("textbox", { name: "Comment" }), "Looks wrong");

      await userEvent.click(screen.getByRole("button", { name: "Post" }));

      expect(screen.getByRole("button", { name: "Posting…" })).toBeDisabled();
      vi.spyOn(api, "artifactComments").mockResolvedValue({ artifactId: image.id, latest: 1, threads: [newThread] });
      finish();
      await waitFor(() => expect(lastNotice(store.getState())).toMatchObject({ severity: "success", message: "Comment posted" }));
      await waitFor(() => expect(document.querySelector('[data-thread-item="t9"]')?.className).toMatch(/itemActive/));
    });

    it("shows a failed post inline, keeps the draft, skips the snackbar and clears the error on edit", async () => {
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
      vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
      vi.spyOn(api, "artifactCommentAdd").mockRejectedValue(new Error("server is down"));
      const store = renderPane([image], image.id);
      await screen.findByRole("img", { name: "login-error.png" });
      await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));
      await userEvent.type(await screen.findByRole("textbox", { name: "Comment" }), "Looks wrong");

      await userEvent.click(screen.getByRole("button", { name: "Post" }));

      expect(await screen.findByRole("alert")).toHaveTextContent("server is down");
      expect(screen.getByRole("textbox", { name: "Comment" })).toHaveValue("Looks wrong");
      expect(lastNotice(store.getState())).toBeNull();

      await userEvent.type(screen.getByRole("textbox", { name: "Comment" }), "!");
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    });

    it("clears the inline error when the next post attempt starts", async () => {
      vi.spyOn(api, "artifactShow").mockResolvedValue(asArtifact(image, [revision(1, "image/png")]));
      vi.spyOn(api, "artifactRead").mockResolvedValue(content({ rev: 1 }));
      let finish: () => void = () => undefined;
      vi.spyOn(api, "artifactCommentAdd")
        .mockRejectedValueOnce(new Error("server is down"))
        .mockImplementationOnce(() => new Promise((resolve) => (finish = () => resolve({ thread: newThread, comment: newComment }))));
      renderPane([image], image.id);
      await screen.findByRole("img", { name: "login-error.png" });
      await userEvent.click(screen.getByRole("button", { name: "Comment on the whole artifact" }));
      await userEvent.type(await screen.findByRole("textbox", { name: "Comment" }), "Looks wrong");
      await userEvent.click(screen.getByRole("button", { name: "Post" }));
      await screen.findByRole("alert");

      await userEvent.click(screen.getByRole("button", { name: "Post" }));

      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      finish();
    });
  });
});
