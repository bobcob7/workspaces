import { Button } from "@mui/material";
import { useState, type JSX } from "react";
import { ConfirmDialog } from "../../ui/ConfirmDialog";

export interface DraftCancelProps {
  readonly dirty: boolean;
  readonly disabled: boolean;
  /** Clears the draft and closes the drawer. */
  readonly onLeave: () => void;
}

// The footer Cancel of a create drawer. A changed draft asks first, as the drawer's own close does.
export const DraftCancel = ({ dirty, disabled, onLeave }: DraftCancelProps): JSX.Element => {
  const [asking, setAsking] = useState(false);
  return (
    <>
      <Button disabled={disabled} onClick={() => (dirty ? setAsking(true) : onLeave())}>
        Cancel
      </Button>
      <ConfirmDialog
        open={asking}
        title="Discard changes?"
        confirmLabel="Discard"
        cancelLabel="Keep editing"
        tone="danger"
        onConfirm={() => {
          setAsking(false);
          onLeave();
        }}
        onClose={() => setAsking(false)}
      >
        Your changes to this form will be lost.
      </ConfirmDialog>
    </>
  );
};
