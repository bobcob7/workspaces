import type { JSX } from "react";
import type { WikiPage } from "../../api";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { useAppDispatch } from "../../store";
import { removePage } from "./wikiSlice";

export interface DeletePageDialogProps {
  readonly page: WikiPage;
  readonly onClose: () => void;
}

/** Confirms the removal of a page before `ws wiki rm` runs; a refused removal keeps the dialog open with the reason. */
export const DeletePageDialog = ({ page, onClose }: DeletePageDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();

  const remove = async (): Promise<void> => {
    const result = await dispatch(removePage(page));
    if (!removePage.fulfilled.match(result)) {
      throw new Error(result.payload?.message ?? "Could not delete the page.");
    }
  };

  return (
    <ConfirmDialog open title={`Delete page ${page.title}?`} confirmLabel="Delete page" tone="danger" onConfirm={remove} onClose={onClose}>
      <p>{`"${page.title}" (${page.scope}/${page.path}) will be removed.`}</p>
    </ConfirmDialog>
  );
};
