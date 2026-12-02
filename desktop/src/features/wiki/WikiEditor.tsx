import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, Tab, Tabs, TextField, useMediaQuery } from "@mui/material";
import { useEffect, useId, useRef, useState, type ChangeEvent, type JSX, type KeyboardEvent } from "react";
import type { WikiOutgoingLink, WikiPage, WikiPutInput } from "../../api";
import { PHONE_QUERY } from "../../styles/breakpoints";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { DisabledReason } from "../../ui/DisabledReason";
import { SaveStatus, useSaveStatus } from "../../ui/SaveStatus";
import { SplitPane } from "../../ui/SplitPane";
import { matchesMod } from "../../ui/shortcuts";
import { useAppDispatch, useAppSelector } from "../../store";
import { maxTags, slugify, validPagePath, validTag } from "./slug";
import { WikiMarkdown } from "./WikiMarkdown";
import {
  editorClosed,
  navigationDiscarded,
  navigationDismissed,
  openPage,
  savePage,
  wikiEditorDirtyChanged,
  wikiModeChosen,
} from "./wikiSlice";
import styles from "./WikiEditor.module.css";
import dialogStyles from "./WikiDialog.module.css";

const previewDelayMs = 300;
const noLinks: readonly WikiOutgoingLink[] = [];

type EditorView = "edit" | "preview";

interface Draft {
  readonly title: string;
  readonly path: string;
  /** The scope a new page is saved into; null until the writer picks one, so the scope in effect at save time is used. */
  readonly scope: string | null;
  readonly tags: string;
  readonly body: string;
}

export interface WikiEditorProps {
  /** The page being edited, or null for a new page. */
  readonly page: WikiPage | null;
}

const draftOf = (page: WikiPage | null): Draft => ({
  title: page?.title ?? "",
  path: page?.path ?? "",
  scope: page?.scope ?? null,
  tags: page?.tags.join(", ") ?? "",
  body: page?.body ?? "",
});

const parseTags = (text: string): readonly string[] =>
  text
    .split(",")
    .map((tag) => tag.trim())
    .filter((tag) => tag !== "");

const sameDraft = (a: Draft, b: Draft): boolean =>
  a.title === b.title && a.path === b.path && a.scope === b.scope && a.tags === b.tags && a.body === b.body;

/** The reason Save is unavailable, or null when the draft can be saved. */
const problemWith = (draft: Draft, isNew: boolean, scope: string): string | null => {
  const tags = parseTags(draft.tags);
  if (draft.title.trim() === "") {
    return "A page needs a title.";
  }
  if (isNew && !validPagePath(draft.path)) {
    return "The path is lower-case names separated by slashes, with no .md suffix.";
  }
  if (isNew && (draft.scope ?? scope) === "") {
    return "Choose a scope for the page.";
  }
  if (tags.length > maxTags) {
    return `A page has at most ${maxTags} tags.`;
  }
  if (!tags.every(validTag)) {
    return "Tags are lower-case letters, digits, dashes, underscores and slashes.";
  }
  return null;
};

const putInputOf = (draft: Draft, page: WikiPage | null, scope: string, baseEtag: string | null): WikiPutInput => ({
  scope: page?.scope ?? draft.scope ?? scope,
  id: page?.id ?? null,
  path: page?.path ?? draft.path,
  title: draft.title.trim(),
  tags: parseTags(draft.tags),
  frontmatter: page?.frontmatter ?? null,
  body: draft.body,
  baseEtag,
  createOnly: page === null,
});

interface ConflictDialogProps {
  readonly open: boolean;
  readonly onKeep: () => void;
  readonly onReload: () => void;
  readonly onOverwrite: () => void;
}

/** A blocking choice: Esc and the backdrop do not close it, and Keep editing is the safe default with focus. */
const ConflictDialog = ({ open, onKeep, onReload, onOverwrite }: ConflictDialogProps): JSX.Element => (
  <Dialog open={open} onClose={() => undefined} aria-labelledby="wiki-conflict-title" aria-describedby="wiki-conflict-body">
    <DialogTitle id="wiki-conflict-title">Changed since you opened it</DialogTitle>
    <DialogContent>
      <p id="wiki-conflict-body">
        Someone saved this page since you opened it. Reload to see their version and drop your draft, or overwrite it with yours.
      </p>
    </DialogContent>
    <DialogActions className={dialogStyles.conflictActions}>
      <Button variant="contained" className={dialogStyles.action} autoFocus onClick={onKeep}>
        Keep editing
      </Button>
      <Button variant="outlined" className={dialogStyles.action} onClick={onReload}>
        Reload
      </Button>
      <Button color="error" variant="contained" className={dialogStyles.action} onClick={onOverwrite}>
        Overwrite
      </Button>
    </DialogActions>
  </Dialog>
);

/** Edits a page's title, tags and Markdown body, with a live preview; a new page also takes its path and scope. */
export const WikiEditor = ({ page }: WikiEditorProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const scopes = useAppSelector((s) => s.wiki.scopes);
  const scope = useAppSelector((s) => s.wiki.scope ?? "");
  const savedLinks = useAppSelector((s) => (page === null ? undefined : s.wiki.links[page.id]));
  const phone = useMediaQuery(PHONE_QUERY);
  const reasonId = useId();
  const [draft, setDraft] = useState<Draft>(() => draftOf(page));
  /** The draft as last loaded or saved; scopes loading later must not make the draft look edited. */
  const baseline = useRef<Draft>(draft);
  const [pathEdited, setPathEdited] = useState(false);
  const [previewBody, setPreviewBody] = useState(draft.body);
  const [view, setView] = useState<EditorView>("edit");
  const [conflict, setConflict] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const saveStatus = useSaveStatus();
  const writableScopes = scopes.filter((item) => item.writable);
  const dirty = !sameDraft(draft, baseline.current);
  const problem = problemWith(draft, page === null, scope);
  const saving = saveStatus.state === "saving";
  /** A section, mode, scope or page change the guard held because the draft is dirty; the Discard changes dialog answers it. */
  const held = useAppSelector((s) => s.wiki.heldNavigation);

  useEffect(() => {
    const timer = setTimeout(() => setPreviewBody(draft.body), previewDelayMs);
    return () => clearTimeout(timer);
  }, [draft.body]);

  useEffect(() => {
    dispatch(wikiEditorDirtyChanged(dirty));
  }, [dispatch, dirty]);

  useEffect(
    () => () => {
      dispatch(editorClosed());
    },
    [dispatch],
  );

  const changeTitle = (title: string): void => setDraft((current) => ({ ...current, title, path: pathEdited ? current.path : slugify(title) }));
  const changeField = (field: "path" | "scope" | "tags" | "body") => (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    if (field === "path") {
      setPathEdited(true);
    }
    setDraft((current) => ({ ...current, [field]: event.target.value }));
  };

  /** Saves the draft. A refused save is an error in the status line; a changed page opens the conflict dialog instead. */
  const save = async (baseEtag: string | null): Promise<void> => {
    const snapshot = draft;
    const input = putInputOf(snapshot, page, scope, baseEtag);
    await saveStatus.run(async () => {
      // Inside the run so that Retry, which replays this callback, also clears the last refusal.
      setError(null);
      const result = await dispatch(savePage(input));
      if (savePage.fulfilled.match(result)) {
        baseline.current = snapshot;
        return;
      }
      if (result.payload?.code === "wiki_conflict") {
        setConflict(true);
      } else {
        setError(result.payload?.message ?? "Could not save the page.");
      }
      throw new Error("The page was not saved.");
    });
  };

  const reload = async (): Promise<void> => {
    setConflict(false);
    if (page === null) {
      return;
    }
    const result = await dispatch(openPage(page.id));
    if (!openPage.fulfilled.match(result)) {
      setError(result.payload?.message ?? "Could not reload the page.");
      return;
    }
    const reloaded = draftOf(result.payload.page);
    baseline.current = reloaded;
    setDraft(reloaded);
    setPreviewBody(result.payload.page.body ?? "");
  };

  const overwrite = (): void => {
    setConflict(false);
    void save(null);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLElement>): void => {
    if (event.key !== "Enter" || !matchesMod(event) || event.nativeEvent.isComposing) {
      return;
    }
    event.preventDefault();
    if (problem === null && !saving) {
      void save(page?.etag ?? null);
    }
  };

  /** Cancel leaves for the read view; the guard holds it and asks first when the draft is dirty. */
  const leave = (): void => {
    dispatch(wikiModeChosen("read"));
  };

  const fields = (
    <TextField label="Body" multiline minRows={12} value={draft.body} onChange={changeField("body")} fullWidth />
  );
  const preview = (
    <div className={styles.preview} role="region" aria-label="Preview">
      <WikiMarkdown source={previewBody} outgoing={savedLinks?.outgoing ?? noLinks} />
    </div>
  );

  return (
    <section className={styles.root} aria-label={page === null ? "New page" : `Edit ${page.title}`} onKeyDown={onKeyDown}>
      <div className={styles.fields}>
        <TextField label="Title" value={draft.title} onChange={(event) => changeTitle(event.target.value)} fullWidth />
        {page === null && (
          <>
            <TextField label="Path" value={draft.path} onChange={changeField("path")} fullWidth />
            <TextField select label="Scope" value={draft.scope ?? scope} onChange={changeField("scope")} fullWidth>
              {writableScopes.map((item) => (
                <MenuItem key={item.scope} value={item.scope}>
                  {item.scope}
                </MenuItem>
              ))}
            </TextField>
          </>
        )}
        <TextField label="Tags" helperText="Comma-separated" value={draft.tags} onChange={changeField("tags")} fullWidth />
      </div>
      {phone ? (
        <>
          <Tabs value={view} onChange={(_, next: EditorView) => setView(next)} aria-label="View" variant="fullWidth" className={styles.tabs}>
            <Tab value="edit" label="Edit" />
            <Tab value="preview" label="Preview" />
          </Tabs>
          {view === "edit" ? fields : preview}
        </>
      ) : (
        <div className={styles.panes}>
          <SplitPane
            id="wikiEditorSplit"
            orientation="vertical"
            defaultSize="50%"
            min="30%"
            max="70%"
            label="Resize preview"
            primary={fields}
            secondary={preview}
          />
        </div>
      )}
      {error !== null && <Alert severity="error">{error}</Alert>}
      {problem !== null && <DisabledReason id={reasonId}>{problem}</DisabledReason>}
      <div className={styles.actions}>
        <SaveStatus state={conflict ? "idle" : saveStatus.state} onRetry={saveStatus.retry} />
        <Button variant="outlined" onClick={leave}>
          Cancel
        </Button>
        <Button
          variant="contained"
          loading={saving}
          disabled={problem !== null || saving}
          aria-describedby={problem !== null ? reasonId : undefined}
          onClick={() => void save(page?.etag ?? null)}
        >
          Save
        </Button>
      </div>
      <ConflictDialog open={conflict} onKeep={() => setConflict(false)} onReload={() => void reload()} onOverwrite={overwrite} />
      <ConfirmDialog
        open={held !== null}
        title="Discard changes?"
        confirmLabel="Discard"
        cancelLabel="Keep editing"
        tone="danger"
        onClose={() => dispatch(navigationDismissed())}
        onConfirm={() => {
          dispatch(navigationDiscarded());
          if (held !== null) {
            dispatch(held);
          }
        }}
      >
        <p>{page === null ? "The new page will be lost." : `Your edits to ${page.title} since the last save will be lost.`}</p>
      </ConfirmDialog>
    </section>
  );
};
