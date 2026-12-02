import { Checkbox, FormControlLabel, TextField } from "@mui/material";
import { useState, type JSX } from "react";
import type { WikiPage } from "../../api";
import { InlinePanel } from "../../ui/InlinePanel";
import { useAppDispatch } from "../../store";
import { validPagePath } from "./slug";
import { movePage } from "./wikiSlice";

const pathHelp = "Lower-case names separated by slashes, with no .md suffix.";
const unchangedHelp = "Enter a different path to move the page.";

export interface MovePageDialogProps {
  readonly page: WikiPage;
  readonly onClose: () => void;
}

/** Moves a page to a new path in an inline panel under the page header; links to the old path are rewritten unless the box is cleared. */
export const MovePageDialog = ({ page, onClose }: MovePageDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [newPath, setNewPath] = useState(page.path);
  const [rewrite, setRewrite] = useState(true);
  const [moving, setMoving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const valid = validPagePath(newPath);
  const unchanged = newPath === page.path;
  const help = !valid ? pathHelp : unchanged ? unchangedHelp : undefined;

  const submit = async (): Promise<void> => {
    if (!valid || unchanged) {
      return;
    }
    setMoving(true);
    setError(null);
    const result = await dispatch(movePage({ page, newPath, rewrite }));
    setMoving(false);
    if (movePage.fulfilled.match(result)) {
      onClose();
      return;
    }
    setError(result.payload?.message ?? "Could not move the page.");
  };

  return (
    <InlinePanel open title="Move page" submitLabel="Move" busy={moving} error={error} onSubmit={submit} onCancel={onClose}>
      <TextField
        label="New path"
        value={newPath}
        onChange={(event) => setNewPath(event.target.value)}
        error={help !== undefined}
        helperText={help}
        fullWidth
        margin="dense"
      />
      <FormControlLabel
        control={<Checkbox checked={rewrite} onChange={(event) => setRewrite(event.target.checked)} />}
        label="Rewrite links to the old path"
      />
    </InlinePanel>
  );
};
