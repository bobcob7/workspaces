import type { JSX } from "react";
import type { RemoteEnvironment } from "../../api";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { removeEnvironment } from "../environments/environmentsSlice";
import { useAppDispatch } from "../../store";

interface RemoveEnvironmentDialogProps {
  readonly environment: RemoteEnvironment;
  readonly onClose: () => void;
}

const plural = (n: number): string => `${n} workspace${n === 1 ? "" : "s"}`;

/** Confirms `ws env rm`; a pending environment is cancelled, not removed. The dialog stays open with ws's message if it fails. */
export const RemoveEnvironmentDialog = ({ environment, onClose }: RemoveEnvironmentDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const pending = environment.state === "pending";
  const confirm = async (): Promise<void> => {
    const result = await dispatch(removeEnvironment(environment.name));
    if (!removeEnvironment.fulfilled.match(result)) {
      throw new Error(result.payload?.message ?? result.error.message ?? "removing the environment failed");
    }
  };
  return (
    <ConfirmDialog
      open
      title={pending ? `Cancel ${environment.name}?` : `Remove ${environment.name}?`}
      confirmLabel={pending ? "Cancel enrollment" : "Remove"}
      cancelLabel="Cancel"
      tone="danger"
      onConfirm={confirm}
      onClose={onClose}
    >
      {pending ? (
        <p>The enrollment code for {environment.name} stops working.</p>
      ) : (
        <p>
          Revokes the certificate of <b>{environment.name}</b>, which has {plural(environment.workspaces ?? 0)}. The machine is disconnected; its
          workspaces stay on it but are no longer listed here.
        </p>
      )}
    </ConfirmDialog>
  );
};
