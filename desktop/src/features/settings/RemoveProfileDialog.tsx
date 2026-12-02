import type { JSX } from "react";
import type { ListedProfile } from "../../api";
import { useAppDispatch } from "../../store";
import { ConfirmDialog } from "../../ui/ConfirmDialog";
import { removeProfile } from "./settingsSlice";

export interface RemoveProfileDialogProps {
  readonly profile: ListedProfile;
  readonly onClose: () => void;
}

/**
 * Confirms `ws review profiles rm`: Delete for a custom profile, which is
 * gone for good, or Reset to built-in for an edited one, whose built-in
 * comes back. A failed removal keeps the dialog open with ws's message.
 */
export const RemoveProfileDialog = ({ profile, onClose }: RemoveProfileDialogProps): JSX.Element => {
  const dispatch = useAppDispatch();
  const reset = profile.source === "override";
  const confirm = async (): Promise<void> => {
    const result = await dispatch(removeProfile(profile.name));
    if (!removeProfile.fulfilled.match(result)) {
      throw new Error(result.payload?.message ?? result.error.message ?? "removing the profile failed");
    }
  };
  return (
    <ConfirmDialog
      open
      title={reset ? `Reset ${profile.name} to built-in?` : `Delete ${profile.name}?`}
      confirmLabel={reset ? "Reset to built-in" : "Delete"}
      tone={reset ? "default" : "danger"}
      onConfirm={confirm}
      onClose={onClose}
    >
      {reset ? (
        <p>
          Deletes your edited copy. The built-in <b>{profile.name}</b> comes back, with ws&apos;s description, file patterns, and guide. Its
          Runs and Model here stay as they are.
        </p>
      ) : (
        <p>
          Deletes the <b>{profile.name}</b> profile from your review profiles. It isn&apos;t built in, so nothing comes back, and its Runs
          and Model here go too.
        </p>
      )}
      <p>Reviews already running keep the guide they started with.</p>
    </ConfirmDialog>
  );
};
