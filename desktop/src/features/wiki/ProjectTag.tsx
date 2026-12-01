import { Autocomplete, Button, Chip, Dialog, DialogActions, DialogContent, DialogTitle, TextField } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import type { WikiProjectRef } from "../../api";
import { useAppDispatch, useAppSelector } from "../../store";
import { loadProject, setProject, type WikiProjectMode } from "./wikiSlice";
import styles from "./ProjectTag.module.css";

/** What the tag says about the workspace's project: where it came from, shown after the name. */
export const sourceText = (project: WikiProjectRef): string => {
  if (project.source === "inherited") {
    return `inherited from ${project.from ?? "its parent"}`;
  }
  return project.source;
};

export interface ProjectTagProps {
  readonly workspaceId: string;
}

/**
 * The workspace's wiki project: a chip with the effective project and its
 * source, and a dialog to set it, clear it (no project) or inherit the
 * parent's again (design.md Projects and inheritance).
 */
export const ProjectTag = ({ workspaceId }: ProjectTagProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const project = useAppSelector((s) => s.wiki.projectByWorkspace[workspaceId] ?? null);
  const names = useAppSelector((s) => s.wiki.projectNames);
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    void dispatch(loadProject(workspaceId));
  }, [dispatch, workspaceId]);
  const apply = async (mode: WikiProjectMode, name: string | null): Promise<void> => {
    const result = await dispatch(setProject({ workspaceId, project: name, mode }));
    if (setProject.rejected.match(result)) {
      setError(result.payload?.message ?? "The project could not be set.");
      return;
    }
    setOpen(false);
    setError(null);
  };
  const trimmed = draft.trim();
  return (
    <div className={styles.root}>
      <Chip
        size="small"
        variant="outlined"
        label={project === null ? "No project" : `Project: ${project.name} (${sourceText(project)})`}
      />
      <Button size="small" className={styles.action} onClick={() => setOpen(true)}>
        Edit project
      </Button>
      {error !== null && !open && (
        <span role="alert" className={styles.error}>
          {error}
        </span>
      )}
      <Dialog open={open} onClose={() => setOpen(false)} fullWidth maxWidth="xs">
        <DialogTitle>Wiki project</DialogTitle>
        <DialogContent>
          <Autocomplete
            freeSolo
            options={names}
            inputValue={draft}
            onInputChange={(_, value) => setDraft(value)}
            renderInput={(params) => <TextField {...params} label="Project name" autoFocus className={styles.projectName} />}
          />
          {error !== null && (
            <p role="alert" className={styles.error}>
              {error}
            </p>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => void apply("clear", null)}>Clear</Button>
          <Button onClick={() => void apply("unset", null)}>Inherit</Button>
          <Button variant="contained" disabled={trimmed === ""} onClick={() => void apply("set", trimmed)}>
            Set
          </Button>
        </DialogActions>
      </Dialog>
    </div>
  );
};
