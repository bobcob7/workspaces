import { Button, Chip } from "@mui/material";
import { useEffect, useState, type JSX } from "react";
import type { WikiProjectRef } from "../../api";
import { InlineEditor } from "../../ui/InlineEditor";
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

const failureOf = (caught: unknown): string => (caught instanceof Error && caught.message ? caught.message : "The project could not be set.");

/**
 * The workspace's wiki project: a chip with the effective project and its source, and an inline editor on the chip to
 * set it, clear it (no project) or inherit the parent's again (design.md Projects and inheritance).
 */
export const ProjectTag = ({ workspaceId }: ProjectTagProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const project = useAppSelector((s) => s.wiki.projectByWorkspace[workspaceId] ?? null);
  const names = useAppSelector((s) => s.wiki.projectNames);
  const [editing, setEditing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    void dispatch(loadProject(workspaceId));
  }, [dispatch, workspaceId]);

  /** Sends one project change; a refusal throws its message so the caller can show it where it happened. */
  const apply = async (mode: WikiProjectMode, name: string | null): Promise<void> => {
    const result = await dispatch(setProject({ workspaceId, project: name, mode }));
    if (setProject.rejected.match(result)) {
      throw new Error(result.payload?.message ?? "The project could not be set.");
    }
    setEditing(false);
  };

  const applyFromButton = async (mode: WikiProjectMode, name: string | null): Promise<void> => {
    setError(null);
    try {
      await apply(mode, name);
    } catch (caught) {
      setError(failureOf(caught));
    }
  };

  return (
    <div className={styles.root}>
      <Chip
        size="small"
        variant="outlined"
        label={project === null ? "No project" : `Project: ${project.name} (${sourceText(project)})`}
      />
      {editing ? (
        <div className={styles.editor}>
          <div className={styles.projectName}>
            <InlineEditor
              autoFocus
              label="Project name"
              value={project?.name ?? ""}
              validate={(value) => (value.trim() === "" ? "Enter a project name, or use Clear." : null)}
              onSave={(value) => apply("set", value.trim())}
              onCancel={() => setEditing(false)}
            />
          </div>
          {names.length > 0 && (
            <ul className={styles.names} aria-label="Known project names">
              {names.map((name) => (
                <li key={name}>
                  <Button size="small" className={styles.action} onClick={() => void applyFromButton("set", name)}>
                    {`Use ${name}`}
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <Button size="small" className={styles.action} onClick={() => void applyFromButton("clear", null)}>
            Clear
          </Button>
          <Button size="small" className={styles.action} onClick={() => void applyFromButton("unset", null)}>
            Inherit
          </Button>
          <Button size="small" variant="text" className={styles.action} onClick={() => setEditing(false)}>
            Cancel
          </Button>
          {error !== null && (
            <p role="alert" className={styles.error}>
              {error}
            </p>
          )}
        </div>
      ) : (
        <Button size="small" className={styles.action} onClick={() => setEditing(true)}>
          Edit project
        </Button>
      )}
    </div>
  );
};
