import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, MenuItem, TextField, useMediaQuery } from "@mui/material";
import { useEffect, useRef, useState, type ChangeEvent, type JSX } from "react";
import type { WikiOutgoingLink, WikiPage, WikiPutInput } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { maxTags, slugify, validPagePath, validTag } from "./slug";
import { WikiMarkdown } from "./WikiMarkdown";
import { openPage, savePage, wikiModeChosen } from "./wikiSlice";
import styles from "./WikiEditor.module.css";

const previewDelayMs = 300;
const phoneQuery = "(max-width: 720px)";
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
  readonly onReload: () => void;
  readonly onOverwrite: () => void;
}

const ConflictDialog = ({ open, onReload, onOverwrite }: ConflictDialogProps): JSX.Element => (
  <Dialog open={open} aria-labelledby="wiki-conflict-title">
    <DialogTitle id="wiki-conflict-title">Changed since you opened it</DialogTitle>
    <DialogContent>
      <p>Someone saved this page since you opened it. Reload to see their version, or overwrite it with yours.</p>
    </DialogContent>
    <DialogActions>
      <Button onClick={onReload}>Reload</Button>
      <Button color="error" variant="contained" onClick={onOverwrite}>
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
  const phone = useMediaQuery(phoneQuery);
  const [draft, setDraft] = useState<Draft>(() => draftOf(page));
  /** The draft as last loaded or saved; scopes loading later must not make the draft look edited. */
  const baseline = useRef<Draft>(draft);
  const [pathEdited, setPathEdited] = useState(false);
  const [previewBody, setPreviewBody] = useState(draft.body);
  const [view, setView] = useState<EditorView>("edit");
  const [conflict, setConflict] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const writableScopes = scopes.filter((item) => item.writable);
  const dirty = !sameDraft(draft, baseline.current);
  const problem = problemWith(draft, page === null, scope);

  useEffect(() => {
    const timer = setTimeout(() => setPreviewBody(draft.body), previewDelayMs);
    return () => clearTimeout(timer);
  }, [draft.body]);

  const changeTitle = (title: string): void => setDraft((current) => ({ ...current, title, path: pathEdited ? current.path : slugify(title) }));
  const changeField = (field: "path" | "scope" | "tags" | "body") => (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    if (field === "path") {
      setPathEdited(true);
    }
    setDraft((current) => ({ ...current, [field]: event.target.value }));
  };

  const save = async (baseEtag: string | null): Promise<void> => {
    setSaving(true);
    setError(null);
    const result = await dispatch(savePage(putInputOf(draft, page, scope, baseEtag)));
    setSaving(false);
    if (savePage.fulfilled.match(result)) {
      baseline.current = draft;
      return;
    }
    if (result.payload?.code === "wiki_conflict") {
      setConflict(true);
      return;
    }
    setError(result.payload?.message ?? "Could not save the page.");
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

  const leave = (): void => {
    if (dirty && !window.confirm("Discard unsaved changes?")) {
      return;
    }
    dispatch(wikiModeChosen("read"));
  };

  const showEdit = !phone || view === "edit";
  const showPreview = !phone || view === "preview";

  return (
    <section className={styles.root} aria-label={page === null ? "New page" : `Edit ${page.title}`}>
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
      {phone && (
        <div className={styles.tabs} role="group" aria-label="View">
          <Button className={styles.tab} aria-pressed={view === "edit"} onClick={() => setView("edit")}>
            Edit
          </Button>
          <Button className={styles.tab} aria-pressed={view === "preview"} onClick={() => setView("preview")}>
            Preview
          </Button>
        </div>
      )}
      <div className={styles.panes}>
        {showEdit && <TextField label="Body" multiline minRows={12} value={draft.body} onChange={changeField("body")} fullWidth />}
        {showPreview && (
          <div className={styles.preview} role="region" aria-label="Preview">
            <WikiMarkdown source={previewBody} outgoing={savedLinks?.outgoing ?? noLinks} />
          </div>
        )}
      </div>
      {dirty && problem !== null && <p className={styles.problem}>{problem}</p>}
      {error !== null && <Alert severity="error">{error}</Alert>}
      <div className={styles.actions}>
        <Button variant="outlined" onClick={leave}>
          Cancel
        </Button>
        <Button variant="contained" disabled={problem !== null || saving} onClick={() => void save(page?.etag ?? null)}>
          Save
        </Button>
      </div>
      <ConflictDialog open={conflict} onReload={() => void reload()} onOverwrite={overwrite} />
    </section>
  );
};
