import { Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle } from "@mui/material";
import { useState, type JSX } from "react";
import type { WikiPage } from "../../api";
import { useAppDispatch } from "../../store";
import { removePage } from "./wikiSlice";
import styles from "./WikiDialog.module.css";

export interface DeletePageDialogProps {
  readonly page: WikiPage;
  readonly onClose: () => void;
}

/** Confirms the removal of a page before `ws wiki rm` runs. */
export const DeletePageDialog = ({ page, onClose }: DeletePageDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const [deleting, setDeleting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const confirm = async (): Promise<void> => {
    setDeleting(true);
    setError(null);
    const result = await dispatch(removePage(page));
    setDeleting(false);
    if (removePage.fulfilled.match(result)) {
      onClose();
      return;
    }
    setError(result.payload?.message ?? "Could not delete the page.");
  };

  return (
    <Dialog open onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>Delete page?</DialogTitle>
      <DialogContent>
        <p>{`"${page.title}" (${page.scope}/${page.path}) will be removed.`}</p>
        {error !== null && <Alert severity="error">{error}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button className={styles.action} onClick={onClose}>Cancel</Button>
        <Button className={styles.action} color="error" variant="contained" disabled={deleting} onClick={() => void confirm()}>
          Delete
        </Button>
      </DialogActions>
    </Dialog>
  );
};
