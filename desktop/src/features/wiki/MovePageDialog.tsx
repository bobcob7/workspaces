import { Alert, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, TextField } from "@mui/material";
import { useState, type JSX } from "react";
import type { WikiPage } from "../../api";
import { useAppDispatch } from "../../store";
import { validPagePath } from "./slug";
import { movePage } from "./wikiSlice";
import styles from "./WikiDialog.module.css";

const pathHelp = "Lower-case names separated by slashes, with no .md suffix.";

export interface MovePageDialogProps {
  readonly page: WikiPage;
  readonly onClose: () => void;
}

/** Moves a page to a new path; links to the old path are rewritten unless the box is cleared. */
export const MovePageDialog = ({ page, onClose }: MovePageDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [newPath, setNewPath] = useState(page.path);
  const [rewrite, setRewrite] = useState(true);
  const [moving, setMoving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const valid = validPagePath(newPath);
  const unchanged = newPath === page.path;

  const submit = async (): Promise<void> => {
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
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Move page</DialogTitle>
      <DialogContent>
        <TextField
          label="New path"
          value={newPath}
          onChange={(event) => setNewPath(event.target.value)}
          error={!valid}
          helperText={valid ? undefined : pathHelp}
          fullWidth
          margin="dense"
        />
        <FormControlLabel
          control={<Checkbox checked={rewrite} onChange={(event) => setRewrite(event.target.checked)} />}
          label="Rewrite links to the old path"
        />
        {error !== null && <Alert severity="error">{error}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button className={styles.action} onClick={onClose}>Cancel</Button>
        <Button className={styles.action} variant="contained" disabled={!valid || unchanged || moving} onClick={() => void submit()}>
          Move
        </Button>
      </DialogActions>
    </Dialog>
  );
};
